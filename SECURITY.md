# Security Policy

## Reporting a vulnerability

Please **do not open a public issue** for security problems.

Use GitHub's private vulnerability reporting instead: go to the
[**Security** tab](https://github.com/Dakaric/screenscraper-cli/security) of this
repository and click **Report a vulnerability**. That opens a private advisory
visible only to the maintainers.

Include enough to reproduce: the command, the affected version
(`screenscraper version`), your OS/arch, and the impact you see. You'll get an
acknowledgement, and a fix or mitigation will be coordinated with you before any
public disclosure.

## What this tool touches

`screenscraper` is a thin client; its security surface is small and worth stating
plainly:

- **Your credentials never leave your machine** except in the query string of
  requests to the ScreenScraper API (`api.screenscraper.fr`, or a
  `SCREENSCRAPER_BASE_URL` you set). There is no telemetry and no other network
  call apart from downloading the media URLs the API itself returns.
- ScreenScraper authenticates every call with four secrets in the **query
  string** (`devid`, `devpassword`, `ssid`, `sspassword`). The CLI therefore
  refuses to hide an `http://` base URL: it prints a warning, because plaintext
  http would expose those secrets on the wire and in proxy logs.
- **Credentials are stored locally** in a `0600` dotenv file
  (`~/.config/screenscraper/env`, or `%APPDATA%\screenscraper\env` on Windows),
  inside a `0700` directory. `screenscraper config` reports whether each
  credential is present and its length, but **never prints the value**.
- **Credentials are never logged or echoed** — not in error messages, and not in
  the `api` passthrough, which prints only the decoded response body and never
  the signed request URL.

## Supported versions

This is a single-binary tool with no long-term support branches: fixes land on
`main` and ship in the next tagged release. Always run the
[latest release](https://github.com/Dakaric/screenscraper-cli/releases/latest).
