package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// version is stamped at build time via -ldflags "-X main.version=v1.2.3".
// A plain `go build` leaves it as "dev".
var version = "dev"

// main parses the command, loads config, and dispatches. It orchestrates only:
// the per-command work lives in commands.go, every HTTP call in client.go, and
// the human-readable output in render.go.
func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cmd, args := os.Args[1], os.Args[2:]
	switch cmd {
	case "help", "-h", "--help":
		usage()
		return
	case "version", "--version", "-v":
		fmt.Println(version)
		return
	case "config":
		cmdConfig()
		return
	case "login":
		cmdLogin(args)
		return
	}

	cfg, err := loadConfig()
	if err != nil {
		fail(err)
	}
	warnInsecureBaseURL(cfg.BaseURL)
	if err := cfg.requireCredentials(); err != nil {
		fail(err)
	}
	client := newClient(cfg)

	switch cmd {
	case "status":
		cmdStatus(client, args)
	case "systems":
		cmdSystems(client, args)
	case "search":
		cmdSearch(client, args)
	case "info":
		cmdInfo(client, args)
	case "media":
		cmdMedia(client, args)
	case "verify":
		cmdVerify(client, args)
	case "api":
		cmdAPI(client, args)
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", cmd)
		usage()
		os.Exit(2)
	}
}

// cmdConfig is a non-secret doctor: it reports the resolved base URL, the env
// files consulted, and for each of the four credentials only whether it is set
// and how many characters it has. It NEVER prints a credential value.
func cmdConfig() {
	candidates := envFileCandidates()
	_, used := loadEnvFiles(candidates)
	cfg, _ := loadConfig()

	fmt.Printf("base url:     %s\n", cfg.BaseURL)
	fmt.Printf("softname:     %s\n", cfg.SoftName)
	fmt.Printf("env files:    %s\n", strings.Join(candidates, ", "))
	fmt.Printf("loaded from:  %s\n", orNone(used))
	reportCredential("devid", cfg.DevID, "SCREENSCRAPER_DEVID")
	reportCredential("devpassword", cfg.DevPassword, "SCREENSCRAPER_DEVPASSWORD")
	reportCredential("ssid", cfg.SSID, "SCREENSCRAPER_SSID")
	reportCredential("sspassword", cfg.SSPassword, "SCREENSCRAPER_SSPASSWORD")
}

// reportCredential prints presence and length only — the value is deliberately
// never shown, so `screenscraper config` is safe to paste into a bug report.
func reportCredential(label, value, envVar string) {
	if value == "" {
		fmt.Printf("%-12s  MISSING — set %s or run `screenscraper login`\n", label+":", envVar)
		return
	}
	fmt.Printf("%-12s  set (%d chars)\n", label+":", len(value))
}

// cmdLogin is the onboarding step: it collects the four credentials (from flags
// or interactive stdin prompts), validates them against the live API via
// ssuserInfos.php, and writes them to the per-user config file. Existing keys in
// that file are preserved. Prompts go to stderr so stdout stays clean if piped.
func cmdLogin(args []string) {
	o := parseOpts(args)

	// Seed from any already-configured value so `login` can fill only the gaps,
	// then let flags and prompts override. The existing values come from env/
	// dotenv via loadConfig and are never echoed back.
	cfg, _ := loadConfig()
	devID := firstNonEmpty(o.get("devid"), cfg.DevID, prompt("ScreenScraper devid"))
	devPassword := firstNonEmpty(o.get("devpassword"), cfg.DevPassword, promptSecret("ScreenScraper devpassword"))
	ssID := firstNonEmpty(o.get("ssid"), cfg.SSID, prompt("ScreenScraper user (ssid)"))
	ssPassword := firstNonEmpty(o.get("sspassword"), cfg.SSPassword, promptSecret("ScreenScraper user password (sspassword)"))

	loginCfg := Config{
		BaseURL:     cfg.BaseURL,
		SoftName:    cfg.SoftName,
		DevID:       strings.TrimSpace(devID),
		DevPassword: strings.TrimSpace(devPassword),
		SSID:        strings.TrimSpace(ssID),
		SSPassword:  strings.TrimSpace(ssPassword),
	}
	if missing := loginCfg.missingCredentials(); len(missing) > 0 {
		fail(fmt.Errorf("missing %s — pass them as flags or enter them when prompted", strings.Join(missing, ", ")))
	}

	client := newClient(loginCfg)
	user, err := client.userInfo()
	if err != nil {
		// A wrong credential surfaces as ScreenScraper's plaintext login error.
		fail(fmt.Errorf("credentials rejected by ScreenScraper: %w", err))
	}

	path := configWritePath()
	if err := writeCredentials(path, loginCfg); err != nil {
		fail(err)
	}
	fmt.Printf("credentials validated (user id %s) and saved to %s\n", orDash(user.ID), path)
	fmt.Println("run `screenscraper status` to see your quota.")
}

// prompt reads a single line from stdin, printing the label to stderr. The empty
// string is returned when nothing is entered, so firstNonEmpty falls through.
func prompt(label string) string {
	fmt.Fprintf(os.Stderr, "%s: ", label)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(line)
}

// promptSecret reads a secret from stdin. There is no portable stdlib way to
// disable terminal echo without a cgo/term dependency, and this tool is
// stdlib-only, so the line is read normally — but it is NEVER echoed back by the
// program itself, and the prompt notes the value is sensitive.
func promptSecret(label string) string {
	return prompt(label + " (input is not hidden)")
}

// writeCredentials stores the four secrets (plus a non-default base URL or
// softname, if set) as SCREENSCRAPER_* keys in a dotenv file, creating the
// directory 0700 and the file 0600. Existing keys in the file are preserved;
// only the ones we own are set or replaced.
func writeCredentials(path string, cfg Config) error {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create config dir: %w", err)
		}
	}
	vals := parseEnvFile(path)
	vals["SCREENSCRAPER_DEVID"] = cfg.DevID
	vals["SCREENSCRAPER_DEVPASSWORD"] = cfg.DevPassword
	vals["SCREENSCRAPER_SSID"] = cfg.SSID
	vals["SCREENSCRAPER_SSPASSWORD"] = cfg.SSPassword

	var b strings.Builder
	for _, k := range sortedKeys(vals) {
		fmt.Fprintf(&b, "%s=%s\n", k, vals[k])
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func orNone(s string) string {
	if s == "" {
		return "(none found — credentials must come from the environment)"
	}
	return s
}

// --- Flag parsing ----------------------------------------------------------

// opts is the forgiving, order-independent flag set shared by all commands.
// Boolean flags land in bools, valued flags in flags, and everything else is a
// positional. Everything after a bare "--" is captured verbatim in rest, so a
// value that looks like a flag (or an `api` key=value with leading dashes) can
// still be passed through.
type opts struct {
	flags map[string]string
	bools map[string]bool
	pos   []string
	rest  []string
}

// parseOpts splits args into flags, bools, and positionals. Both `--flag value`
// and `--flag=value` are accepted; a `--flag` with no following value (or
// followed by another flag) is treated as a bool. -j is the short form of
// --json. The first bare "--" ends flag parsing and passes the remainder
// through untouched.
func parseOpts(args []string) opts {
	o := opts{flags: map[string]string{}, bools: map[string]bool{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			o.rest = append(o.rest, args[i+1:]...)
			return o
		case arg == "--json" || arg == "-j":
			o.bools["json"] = true
		case arg == "--yes" || arg == "-y" || arg == "--force":
			o.bools["yes"] = true
		case strings.HasPrefix(arg, "--") && strings.Contains(arg, "="):
			key, val, _ := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
			o.flags[key] = val
		case strings.HasPrefix(arg, "--"):
			key := strings.TrimPrefix(arg, "--")
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				o.flags[key] = args[i+1]
				i++
			} else {
				o.bools[key] = true
			}
		default:
			o.pos = append(o.pos, arg)
		}
	}
	return o
}

func (o opts) json() bool          { return o.bools["json"] }
func (o opts) get(k string) string { return o.flags[k] }

// posAt returns the i-th positional argument or the empty string, so a command
// can read an optional positional without a bounds check.
func posAt(pos []string, i int) string {
	if i < len(pos) {
		return pos[i]
	}
	return ""
}

// firstPos returns the first positional or aborts with a usage hint — the
// commands that need an argument (search/info/media/verify) all want exactly
// one leading reference.
func firstPos(o opts, what string) string {
	if len(o.pos) == 0 {
		fail(fmt.Errorf("missing %s argument", what))
	}
	return o.pos[0]
}

// expandHome resolves a leading ~ to the user's home directory.
func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func usage() {
	fmt.Fprint(os.Stderr, `screenscraper - ScreenScraper.fr metadata & media CLI

Setup & status:
  screenscraper login [--devid .. --devpassword .. --ssid .. --sspassword ..]
                                       Validate credentials and save them (onboarding)
  screenscraper config                 Doctor: base URL, env files, credential presence (never values)
  screenscraper status [--json]        Account + daily request quota
  screenscraper version                Print the CLI version

Lookup:
  screenscraper systems [--json]                       List supported systems (id + name)
  screenscraper search <name> [--system <id>] [--json] Fuzzy game search
  screenscraper info <name> [--system <id>] [--lang de] [--json]
  screenscraper info --crc <v> | --md5 <v> | --sha1 <v> | --gameid <v> [--lang de] [--json]
                                       Full game record (name, year, dev/publisher, genre, players, rating, synopsis, media)

Media:
  screenscraper media <gameid> --type <ss|box-2D|box-3D|wheel|video|marquee|sstitle|fanart>
                 [--region wor] [--out <path>]         Download one media file

ROM identification:
  screenscraper verify <romfile> [--system <id>] [--json]
                                       Hash a ROM (CRC32/MD5/SHA1) and identify it in the DB

Escape hatch:
  screenscraper api <endpoint.php> [key=value ...] [--json]
                                       Signed request to any endpoint; prints the raw JSON

Config (env vars override the dotenv files):
  SCREENSCRAPER_DEVID         developer id      (request via the ScreenScraper forum)
  SCREENSCRAPER_DEVPASSWORD   developer password
  SCREENSCRAPER_SSID          your member account name
  SCREENSCRAPER_SSPASSWORD    your member account password
  SCREENSCRAPER_SOFTNAME      optional, defaults to screenscraper-cli
  SCREENSCRAPER_BASE_URL      optional, defaults to https://api.screenscraper.fr/api2/
  SCREENSCRAPER_ENV_FILE      optional, pin a single dotenv file

This tool fetches metadata and media. It does NOT provide or download ROMs.
`)
}
