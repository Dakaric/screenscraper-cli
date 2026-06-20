package main

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// defaultBaseURL is the ScreenScraper API2 root. It rarely changes, so
// SCREENSCRAPER_BASE_URL is optional and only needed to point the CLI elsewhere
// (a proxy, a mock server in tests). The trailing slash matters: every endpoint
// path is appended to it directly (e.g. base + "ssuserInfos.php").
const defaultBaseURL = "https://api.screenscraper.fr/api2/"

// defaultSoftName is the value ScreenScraper expects in the `softname` query
// parameter — it identifies the calling software in their logs and quota
// accounting. A caller can override it via SCREENSCRAPER_SOFTNAME, but it is not
// a credential and is fine to show.
const defaultSoftName = "screenscraper-cli"

// Config holds everything needed to sign and route a ScreenScraper request.
//
// ScreenScraper authenticates every single call with SIX query parameters, four
// of which are secret: a developer pair (DevID/DevPassword, issued by the
// ScreenScraper forum) and a user pair (SSID/SSPassword, the member account).
// The CLI never sends a body or a header for auth — it is all in the query
// string — so the Config is the single source of those four secrets plus the
// non-secret base URL and softname.
type Config struct {
	BaseURL     string
	SoftName    string
	DevID       string
	DevPassword string
	SSID        string
	SSPassword  string
}

// loadConfig resolves the base URL, softname, and the four credentials. A real
// environment variable always wins over the dotenv files; the dotenv candidates
// (see envFileCandidates) are only a fallback so a headless/CI setup can supply
// everything through the environment. Missing credentials are NOT an error here:
// `login` and `config` need to run without a complete config, and the command
// layer reports the specific missing value when an API call actually needs it.
func loadConfig() (Config, error) {
	fileVals, _ := loadEnvFiles(envFileCandidates())

	cfg := Config{
		BaseURL:     firstNonEmpty(os.Getenv("SCREENSCRAPER_BASE_URL"), fileVals["SCREENSCRAPER_BASE_URL"], defaultBaseURL),
		SoftName:    firstNonEmpty(os.Getenv("SCREENSCRAPER_SOFTNAME"), fileVals["SCREENSCRAPER_SOFTNAME"], defaultSoftName),
		DevID:       firstNonEmpty(os.Getenv("SCREENSCRAPER_DEVID"), fileVals["SCREENSCRAPER_DEVID"]),
		DevPassword: firstNonEmpty(os.Getenv("SCREENSCRAPER_DEVPASSWORD"), fileVals["SCREENSCRAPER_DEVPASSWORD"]),
		SSID:        firstNonEmpty(os.Getenv("SCREENSCRAPER_SSID"), fileVals["SCREENSCRAPER_SSID"]),
		SSPassword:  firstNonEmpty(os.Getenv("SCREENSCRAPER_SSPASSWORD"), fileVals["SCREENSCRAPER_SSPASSWORD"]),
	}
	cfg.BaseURL = normalizeBaseURL(cfg.BaseURL)
	return cfg, nil
}

// missingCredentials lists which of the four required secrets are absent, so a
// command can fail with a precise, actionable message instead of letting the
// API reject the call with an opaque plaintext error. The names match the env
// vars a caller would set.
func (c Config) missingCredentials() []string {
	var missing []string
	if c.DevID == "" {
		missing = append(missing, "SCREENSCRAPER_DEVID")
	}
	if c.DevPassword == "" {
		missing = append(missing, "SCREENSCRAPER_DEVPASSWORD")
	}
	if c.SSID == "" {
		missing = append(missing, "SCREENSCRAPER_SSID")
	}
	if c.SSPassword == "" {
		missing = append(missing, "SCREENSCRAPER_SSPASSWORD")
	}
	return missing
}

// requireCredentials aborts with a single helpful message when any of the four
// secrets is missing, pointing at the two ways to supply them. It is the guard
// every live command calls before touching the API.
func (c Config) requireCredentials() error {
	if missing := c.missingCredentials(); len(missing) > 0 {
		return fmt.Errorf("missing credentials (%s) — run `screenscraper login`, or set the SCREENSCRAPER_* env vars",
			strings.Join(missing, ", "))
	}
	return nil
}

// normalizeBaseURL guarantees a single trailing slash so endpoint paths can be
// appended directly. ScreenScraper's API root ends in a slash by design
// (api2/), and a missing or doubled one would produce a 404.
func normalizeBaseURL(base string) string {
	return strings.TrimRight(base, "/") + "/"
}

// envFileCandidates lists the dotenv files consulted, most specific first. A
// real SCREENSCRAPER_* env var still overrides all of them. When
// SCREENSCRAPER_ENV_FILE is set it is used exclusively, so a caller can pin one
// file (handy for tests and multi-account setups).
func envFileCandidates() []string {
	if p := os.Getenv("SCREENSCRAPER_ENV_FILE"); p != "" {
		return []string{p}
	}
	var paths []string
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		paths = append(paths, filepath.Join(xdg, "screenscraper", "env"))
	}
	if appdata := os.Getenv("APPDATA"); appdata != "" { // Windows
		paths = append(paths, filepath.Join(appdata, "screenscraper", "env"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths,
			filepath.Join(home, ".config", "screenscraper", "env"),
			filepath.Join(home, ".claude", ".env"),
		)
	}
	return dedupe(paths)
}

// dedupe removes duplicate paths while preserving order, so a doctor listing
// does not show the same file twice (e.g. when XDG_CONFIG_HOME already points at
// ~/.config).
func dedupe(paths []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// configWritePath is where `screenscraper login` stores the credentials: this
// tool's per-user config file, OS-appropriate (APPDATA on Windows, XDG/.config
// on Unix). SCREENSCRAPER_ENV_FILE pins it explicitly.
func configWritePath() string {
	if p := os.Getenv("SCREENSCRAPER_ENV_FILE"); p != "" {
		return p
	}
	if runtime.GOOS == "windows" {
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			return filepath.Join(appdata, "screenscraper", "env")
		}
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "screenscraper", "env")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".config", "screenscraper", "env")
	}
	return "screenscraper.env"
}

// loadEnvFiles parses each candidate, merging values with earlier files winning,
// and reports the first file that contributed any value (for the doctor output).
func loadEnvFiles(paths []string) (map[string]string, string) {
	merged := map[string]string{}
	used := ""
	for _, p := range paths {
		vals := parseEnvFile(p)
		if len(vals) > 0 && used == "" {
			used = p
		}
		for k, v := range vals {
			if _, ok := merged[k]; !ok {
				merged[k] = v
			}
		}
	}
	return merged, used
}

// parseEnvFile reads a dotenv-style file into a map. A missing or unreadable
// file is not an error: it yields an empty map so env vars can still satisfy the
// config. Lines may use an optional "export " prefix and quoted values.
func parseEnvFile(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		out[key] = val
	}
	return out
}

// warnInsecureBaseURL prints a one-line stderr warning when the resolved base
// URL would send the credentials over plaintext http to a non-loopback host.
// ScreenScraper carries all four secrets in the query string, so an http base
// URL leaks them in the clear (and into proxy/server logs). It never blocks — a
// local mock server on http is occasionally legitimate — but the leak must not
// be silent. The URL itself is logged; the credentials are not (they are not in
// the base URL).
func warnInsecureBaseURL(base string) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" {
		return
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1", "":
		return
	}
	fmt.Fprintf(os.Stderr, "warning: SCREENSCRAPER_BASE_URL is http:// (%s) — your credentials travel in the query string and would be sent in plaintext\n", base)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
