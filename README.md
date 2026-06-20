<p align="center">
  <a href="https://github.com/Dakaric/screenscraper-cli/actions/workflows/ci.yml"><img src="https://github.com/Dakaric/screenscraper-cli/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/Dakaric/screenscraper-cli/releases/latest"><img src="https://img.shields.io/github/v/release/Dakaric/screenscraper-cli?sort=semver&display_name=tag" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/Dakaric/screenscraper-cli?color=blue" alt="License: MIT"></a>
  <img src="https://img.shields.io/github/go-mod/go-version/Dakaric/screenscraper-cli?logo=go&logoColor=white" alt="Go version">
  <img src="https://img.shields.io/badge/dependencies-0-brightgreen" alt="Zero external dependencies">
</p>

# screenscraper

A small, fast, dependency-free CLI for the [ScreenScraper.fr](https://www.screenscraper.fr/) API — look up game metadata, identify a ROM by its hash, and download box art, screenshots, wheels, videos and more.

Written in Go, standard library only. Single static binary. Runs on macOS, Linux, and Windows.

> Unofficial. Not affiliated with or endorsed by ScreenScraper. It talks to the public ScreenScraper API with credentials you provide.
>
> **This tool fetches metadata and media. It does NOT provide, host, or download ROMs.**

## Install

### From source (needs [Go](https://go.dev/dl/) 1.24+)

```sh
git clone https://github.com/Dakaric/screenscraper-cli.git
cd screenscraper-cli
go build -o screenscraper .
```

### Prebuilt binary

Grab the matching archive from the [Releases](https://github.com/Dakaric/screenscraper-cli/releases) page, unpack it, and put `screenscraper` (or `screenscraper.exe`) anywhere on your PATH.

Every release ships a `SHA256SUMS` file. Verify a download before trusting it:

```sh
sha256sum -c SHA256SUMS --ignore-missing     # Linux
shasum -a 256 -c SHA256SUMS --ignore-missing # macOS
```

## Onboarding

ScreenScraper authenticates **every** call with two credential pairs:

1. **A developer pair** (`devid` / `devpassword`). This is per-application, not
   per-user. You request it from the ScreenScraper team in the developer thread of
   their forum:
   **<https://www.screenscraper.fr/forumsujets.php?frub=12>**
   (explain what you're building; they issue a `devid`/`devpassword`).
2. **Your member account** (`ssid` / `sspassword`) — your normal
   ScreenScraper.fr login. A registered account raises your daily request quota
   and unlocks higher-resolution media.

Once you have all four:

```sh
screenscraper login      # prompts for any value you don't pass as a flag,
                         # validates them against the API, and saves them
screenscraper status     # confirms it works and shows your daily quota
```

`screenscraper login` writes the credentials to a private per-user file:

- Linux/macOS: `~/.config/screenscraper/env`
- Windows: `%APPDATA%\screenscraper\env`

You can also skip `login` entirely and export the credentials instead — handy
for CI or a headless setup:

```sh
export SCREENSCRAPER_DEVID=...
export SCREENSCRAPER_DEVPASSWORD=...
export SCREENSCRAPER_SSID=...
export SCREENSCRAPER_SSPASSWORD=...
```

## Usage

```sh
screenscraper version                          # print the CLI version
screenscraper status                           # account + daily request quota
screenscraper systems                          # list supported systems (id + name)

# Find a game
screenscraper search "sonic"                   # fuzzy search across all systems
screenscraper search "sonic" --system 1        # narrow to one system id

# Full metadata (German synopsis/genre by default)
screenscraper info "sonic the hedgehog" --system 1
screenscraper info --gameid 3
screenscraper info --md5 5d41402abc4b2a76b9719d911017c592 --lang en

# Identify a ROM by content (CRC32 + MD5 + SHA1 + name + size)
screenscraper verify ~/roms/megadrive/sonic.bin --system 1

# Download media (the API's URLs already carry auth)
screenscraper media 3 --type box-2D --region wor
screenscraper media 3 --type video --out trailer.mp4

# Anything the typed commands don't cover
screenscraper api jeuInfos.php gameid=3
screenscraper api systemesListe.php
```

Every lookup command takes `--json` for the full, scriptable payload.

### Commands

| Command | What |
|---------|------|
| `login` | Validate credentials against the live API and save them |
| `config` | Doctor: base URL, env files, credential presence (never the values) |
| `status` | Account info + daily request quota (`ssuserInfos.php`) |
| `systems` | List supported systems (`systemesListe.php`) |
| `search <name>` | Fuzzy game search (`jeuRecherche.php`) |
| `info …` | Full game record by name or `--crc`/`--md5`/`--sha1`/`--gameid` (`jeuInfos.php`) |
| `media <gameid> --type …` | Download one media asset |
| `verify <romfile>` | Hash a ROM and identify it in the database |
| `api <endpoint.php> [k=v …]` | Signed passthrough to any endpoint |
| `version` / `help` | Version / usage |

### Media types

The `--type` for `media` is one of the types ScreenScraper reports for a game —
commonly `ss` (in-game screenshot), `sstitle` (title screen), `box-2D`,
`box-3D`, `wheel` (logo), `marquee`, `fanart`, `video`. `screenscraper info`
lists exactly which types are available for a given game.

### Identifying ROMs

`verify` reads the file once, computes its **CRC32 (IEEE)**, **MD5** and
**SHA1**, and sends all three plus the filename and byte size to the API. A
single uncompressed ROM is matched by hash. A **ZIP** usually is not — its hash
is of the archive, not of the inner ROM — so for archives the match falls back
to the filename, and the output says so.

## Safety

- **No credential is ever printed**, not in `config`, not in error messages, and
  not in the `api` passthrough (which shows the response body, never the signed
  URL).
- The credential file is written `0600` inside a `0700` directory.
- Only HTTPS is used. Because ScreenScraper carries the credentials in the query
  string, an `http://` `SCREENSCRAPER_BASE_URL` to a non-local host triggers a
  plaintext-leak warning.
- No telemetry; the only network calls are to the ScreenScraper API and the media
  URLs it returns.

## Configuration reference

| Variable | Purpose |
|----------|---------|
| `SCREENSCRAPER_DEVID` | Developer id (from the ScreenScraper forum) |
| `SCREENSCRAPER_DEVPASSWORD` | Developer password |
| `SCREENSCRAPER_SSID` | Your member account name |
| `SCREENSCRAPER_SSPASSWORD` | Your member account password |
| `SCREENSCRAPER_SOFTNAME` | Software name sent to the API, defaults to `screenscraper-cli` |
| `SCREENSCRAPER_BASE_URL` | API root, defaults to `https://api.screenscraper.fr/api2/` |
| `SCREENSCRAPER_ENV_FILE` | Pin a single dotenv file instead of the default search |

Resolution order: real environment variables first, then the dotenv candidates
(`~/.config/screenscraper/env`, `~/.claude/.env`, and `%APPDATA%\screenscraper\env`
on Windows). `screenscraper config` shows exactly what was found (never the
values).

## Development

```sh
go test ./...        # httptest-backed client, config, render, hashing
go vet ./...
go build -o screenscraper .
```

The code is organized so each layer owns one thing:

- `client.go` — the only owner of the ScreenScraper API: the six-parameter auth, request plumbing, response shapes, and the plaintext-error handling
- `commands.go` — per-command handlers (including ROM hashing)
- `render.go` — human-readable output and the region/language pickers (`--json` bypasses it)
- `config.go` — credential/dotenv resolution
- `main.go` — dispatch, flag parsing, onboarding, the config doctor

Every push and pull request runs `go vet`, `go test -race`, and a build on Linux, macOS, and Windows via [GitHub Actions](.github/workflows/ci.yml).

### Releasing

Releases are cut by pushing a semver tag — [`release.yml`](.github/workflows/release.yml) cross-compiles every target, packages the archives, generates `SHA256SUMS`, and publishes a GitHub Release. The version is stamped into the binary, so `screenscraper version` matches the tag.

```sh
git tag v0.1.0
git push origin v0.1.0
```

## Contributing

Bug reports and pull requests are welcome. For anything security-related, please follow [SECURITY.md](SECURITY.md) instead of opening a public issue.

## License

MIT — see [LICENSE](LICENSE).
