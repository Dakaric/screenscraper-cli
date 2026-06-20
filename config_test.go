package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeEnv(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write env: %v", err)
	}
	return path
}

// pinEnvFile points the config loader at exactly one dotenv file and clears the
// credential env vars, so a test never picks up the developer's real
// ~/.claude/.env.
func pinEnvFile(t *testing.T, path string) {
	t.Helper()
	t.Setenv("SCREENSCRAPER_ENV_FILE", path)
	for _, k := range []string{
		"SCREENSCRAPER_DEVID", "SCREENSCRAPER_DEVPASSWORD",
		"SCREENSCRAPER_SSID", "SCREENSCRAPER_SSPASSWORD",
		"SCREENSCRAPER_BASE_URL", "SCREENSCRAPER_SOFTNAME",
	} {
		t.Setenv(k, "")
	}
}

func TestParseEnvFile(t *testing.T) {
	path := writeEnv(t, `
# a comment
export SCREENSCRAPER_DEVID="my-dev-id"
SCREENSCRAPER_SSID = 'my-user'
EMPTY=
`)
	vals := parseEnvFile(path)

	if vals["SCREENSCRAPER_DEVID"] != "my-dev-id" {
		t.Errorf("devid = %q, want my-dev-id (export prefix + quotes stripped)", vals["SCREENSCRAPER_DEVID"])
	}
	if vals["SCREENSCRAPER_SSID"] != "my-user" {
		t.Errorf("ssid = %q, want trimmed single-quoted value", vals["SCREENSCRAPER_SSID"])
	}
	if _, ok := vals["EMPTY"]; !ok {
		t.Error("EMPTY key should be present even with empty value")
	}
}

func TestParseEnvFileMissing(t *testing.T) {
	if got := parseEnvFile(filepath.Join(t.TempDir(), "nope.env")); len(got) != 0 {
		t.Errorf("missing file should yield empty map, got %v", got)
	}
}

func TestLoadConfigFromFile(t *testing.T) {
	pinEnvFile(t, writeEnv(t, "SCREENSCRAPER_DEVID=fd\nSCREENSCRAPER_DEVPASSWORD=fp\nSCREENSCRAPER_SSID=fu\nSCREENSCRAPER_SSPASSWORD=fup\n"))

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.DevID != "fd" || cfg.SSPassword != "fup" {
		t.Errorf("credentials not loaded from file: %+v", cfg)
	}
	if cfg.BaseURL != defaultBaseURL {
		t.Errorf("base url = %q, want default %q", cfg.BaseURL, defaultBaseURL)
	}
	if len(cfg.missingCredentials()) != 0 {
		t.Errorf("missing = %v, want none", cfg.missingCredentials())
	}
}

func TestLoadConfigEnvOverridesFile(t *testing.T) {
	pinEnvFile(t, writeEnv(t, "SCREENSCRAPER_DEVID=file-dev\n"))
	t.Setenv("SCREENSCRAPER_DEVID", "env-dev")

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.DevID != "env-dev" {
		t.Errorf("devid = %q, want env-dev (env must win over file)", cfg.DevID)
	}
}

func TestMissingCredentialsReported(t *testing.T) {
	pinEnvFile(t, writeEnv(t, "SCREENSCRAPER_DEVID=only-dev\n"))

	cfg, err := loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if got := len(cfg.missingCredentials()); got != 3 {
		t.Errorf("missing count = %d, want 3 (only devid set)", got)
	}
	if err := cfg.requireCredentials(); err == nil {
		t.Error("expected requireCredentials to fail with three missing")
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	cases := map[string]string{
		"https://x/api2":   "https://x/api2/",
		"https://x/api2/":  "https://x/api2/",
		"https://x/api2//": "https://x/api2/",
	}
	for in, want := range cases {
		if got := normalizeBaseURL(in); got != want {
			t.Errorf("normalizeBaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnvFileCandidatesPinned(t *testing.T) {
	t.Setenv("SCREENSCRAPER_ENV_FILE", "/tmp/pinned/env")
	got := envFileCandidates()
	if len(got) != 1 || got[0] != "/tmp/pinned/env" {
		t.Errorf("pinned candidates = %v, want exactly [/tmp/pinned/env]", got)
	}
}

func TestWriteCredentialsRoundTripAndPerms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "env")
	cfg := Config{DevID: "d", DevPassword: "dp", SSID: "u", SSPassword: "up"}
	if err := writeCredentials(path, cfg); err != nil {
		t.Fatalf("writeCredentials: %v", err)
	}

	vals := parseEnvFile(path)
	if vals["SCREENSCRAPER_DEVID"] != "d" || vals["SCREENSCRAPER_SSPASSWORD"] != "up" {
		t.Errorf("written credentials not round-tripped: %v", vals)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	// Unix file permissions don't carry meaning on Windows.
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("file perm = %o, want 600 (credential file must be private)", perm)
		}
	}
}

func TestWriteCredentialsPreservesOtherKeys(t *testing.T) {
	path := writeEnv(t, "OTHER=keep\nSCREENSCRAPER_DEVID=old\n")
	cfg := Config{DevID: "new", DevPassword: "dp", SSID: "u", SSPassword: "up"}
	if err := writeCredentials(path, cfg); err != nil {
		t.Fatalf("writeCredentials: %v", err)
	}
	vals := parseEnvFile(path)
	if vals["SCREENSCRAPER_DEVID"] != "new" {
		t.Errorf("devid = %q, want new", vals["SCREENSCRAPER_DEVID"])
	}
	if vals["OTHER"] != "keep" {
		t.Errorf("OTHER = %q, want keep (existing keys preserved)", vals["OTHER"])
	}
}
