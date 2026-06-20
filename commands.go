package main

import (
	"crypto/md5"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// cmdStatus prints the account quota (ssuserInfos.php). It is the cheapest call
// that exercises the credentials, so it doubles as a connection test.
func cmdStatus(c *Client, args []string) {
	o := parseOpts(args)
	user, err := c.userInfo()
	if err != nil {
		fail(err)
	}
	if o.json() {
		printJSON(user)
		return
	}
	fmt.Println(renderUser(user))
}

// cmdSystems lists every supported platform (systemesListe.php). The text view
// is id + name; --json returns the full records for scripting.
func cmdSystems(c *Client, args []string) {
	o := parseOpts(args)
	systems, err := c.systems()
	if err != nil {
		fail(err)
	}
	if o.json() {
		printJSON(systems)
		return
	}
	for _, s := range systems {
		fmt.Println(renderSystemLine(s))
	}
}

// cmdSearch runs a fuzzy game search (jeuRecherche.php). The name is the first
// positional; --system narrows it to one platform id.
func cmdSearch(c *Client, args []string) {
	o := parseOpts(args)
	name := firstPos(o, "<name>")
	results, err := c.search(name, o.get("system"))
	if err != nil {
		fail(err)
	}
	if o.json() {
		printJSON(results)
		return
	}
	if len(results) == 0 {
		fmt.Fprintln(os.Stderr, "no matches")
		return
	}
	for _, r := range results {
		fmt.Println(renderSearchLine(r))
	}
}

// cmdInfo is the headline lookup (jeuInfos.php). A game can be addressed either
// by a search term (positional name, optionally narrowed by --system) or by a
// precise identifier (--crc/--md5/--sha1/--gameid). The identifiers are
// additive, so several may be passed; at least one addressing form is required.
func cmdInfo(c *Client, args []string) {
	o := parseOpts(args)
	params := url.Values{}

	addParam(params, "romnom", posAt(o.pos, 0)) // a name search term maps to romnom
	addParam(params, "crc", o.get("crc"))
	addParam(params, "md5", o.get("md5"))
	addParam(params, "sha1", o.get("sha1"))
	addParam(params, "gameid", o.get("gameid"))
	addParam(params, "systemeid", o.get("system"))

	if len(params) == 0 {
		fail(fmt.Errorf("provide a <name> or one of --crc/--md5/--sha1/--gameid"))
	}

	game, err := c.gameInfo(params)
	if err != nil {
		fail(err)
	}
	if o.json() {
		printJSON(game)
		return
	}
	lang := firstNonEmpty(o.get("lang"), "de")
	fmt.Println(renderGame(game, lang))
}

// cmdMedia downloads one media asset for a game. It looks the game up by id
// (jeuInfos.php), selects the media entry by --type (and optional --region, with
// a fallback to the first of that type), downloads the already-signed URL, and
// writes it. The output path defaults to "<gameid>-<type>.<format>".
func cmdMedia(c *Client, args []string) {
	o := parseOpts(args)
	gameID := firstPos(o, "<gameid>")
	mediaType := o.get("type")
	if mediaType == "" {
		fail(fmt.Errorf("--type is required (e.g. ss, box-2D, box-3D, wheel, video, marquee, sstitle, fanart)"))
	}

	params := url.Values{}
	params.Set("gameid", gameID)
	if sys := o.get("system"); sys != "" {
		params.Set("systemeid", sys)
	}
	game, err := c.gameInfo(params)
	if err != nil {
		fail(err)
	}

	media, ok := pickMedia(game.Medias, mediaType, o.get("region"))
	if !ok {
		fail(fmt.Errorf("no media of type %q found (available: %s)", mediaType, orDash(mediaTypes(game.Medias))))
	}

	data, err := c.downloadMedia(media.URL)
	if err != nil {
		fail(err)
	}

	out := firstNonEmpty(o.get("out"), defaultMediaName(gameID, media))
	out = expandHome(out)
	if err := os.WriteFile(out, data, 0o644); err != nil {
		fail(fmt.Errorf("write %s: %w", out, err))
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%d bytes, type %s, region %s)\n", out, len(data), media.Type, orDash(media.Region))
}

// defaultMediaName builds "<gameid>-<type>.<format>", falling back to "bin" when
// ScreenScraper did not report a format.
func defaultMediaName(gameID string, m Media) string {
	ext := firstNonEmpty(m.Format, "bin")
	return fmt.Sprintf("%s-%s.%s", gameID, m.Type, ext)
}

// cmdVerify identifies a single ROM file by content. It computes all three
// hashes ScreenScraper indexes (CRC32 IEEE, MD5, SHA1) plus the file's basename
// and byte size, and sends every signal to jeuInfos.php — the more identifiers,
// the more reliable the match. A single uncompressed ROM is matched by hash; a
// ZIP usually is not (the hash is of the archive, not the inner ROM), so the
// output notes when only the filename could have matched.
func cmdVerify(c *Client, args []string) {
	o := parseOpts(args)
	path := expandHome(firstPos(o, "<romfile>"))

	digest, err := hashFile(path)
	if err != nil {
		fail(err)
	}

	params := url.Values{}
	params.Set("crc", digest.CRC32)
	params.Set("md5", digest.MD5)
	params.Set("sha1", digest.SHA1)
	params.Set("romnom", filepath.Base(path))
	params.Set("romtaille", fmt.Sprintf("%d", digest.Size))
	if sys := o.get("system"); sys != "" {
		params.Set("systemeid", sys)
	}

	game, gameErr := c.gameInfo(params)
	matched := gameErr == nil && game.ID.String() != "" && game.ID.String() != "0"

	if o.json() {
		printJSON(map[string]any{
			"file":    filepath.Base(path),
			"size":    digest.Size,
			"crc32":   digest.CRC32,
			"md5":     digest.MD5,
			"sha1":    digest.SHA1,
			"matched": matched,
			"game":    game,
		})
		return
	}

	if matched {
		name := pickRegion(game.Noms, "wor", "eu", "us", "ss")
		fmt.Printf("identified as: %s (game id %s)\n", orDash(name), game.ID.String())
		if isLikelyArchive(path) {
			fmt.Println("note: archive matched by filename, not by hash (the hash is of the .zip, not the inner ROM)")
		}
	} else {
		fmt.Println("not found in the database")
		if isLikelyArchive(path) {
			fmt.Println("note: this is an archive — single-file ROMs match by hash; ZIPs typically rely on the filename fallback")
		}
	}
	fmt.Printf("  file:   %s (%d bytes)\n", filepath.Base(path), digest.Size)
	fmt.Printf("  crc32:  %s\n", digest.CRC32)
	fmt.Printf("  md5:    %s\n", digest.MD5)
	fmt.Printf("  sha1:   %s\n", digest.SHA1)
}

// digest holds the three hashes ScreenScraper indexes plus the file size, all
// formatted exactly as the API expects (uppercase hex CRC, lowercase hex
// MD5/SHA1, size in bytes).
type digest struct {
	CRC32 string
	MD5   string
	SHA1  string
	Size  int64
}

// hashFile streams the file once through all three hashers via an io.MultiWriter,
// so a large ROM is read a single time rather than once per algorithm. CRC32 is
// rendered uppercase to match ScreenScraper's catalog convention; MD5 and SHA1
// are lowercase hex.
func hashFile(path string) (digest, error) {
	f, err := os.Open(path)
	if err != nil {
		return digest{}, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	crc := crc32.NewIEEE()
	md := md5.New()
	sha := sha1.New()
	size, err := io.Copy(io.MultiWriter(crc, md, sha), f)
	if err != nil {
		return digest{}, fmt.Errorf("read %s: %w", path, err)
	}
	return digest{
		CRC32: fmt.Sprintf("%08X", crc.Sum32()),
		MD5:   fmt.Sprintf("%x", md.Sum(nil)),
		SHA1:  fmt.Sprintf("%x", sha.Sum(nil)),
		Size:  size,
	}, nil
}

// hashBytes mirrors hashFile for an in-memory buffer, so the test suite can
// assert the three formats against known bytes without touching the filesystem.
// Both paths share the same MultiWriter fan-out, so the formats cannot drift.
func hashBytes(data []byte) digest {
	crc := crc32.NewIEEE()
	md := md5.New()
	sha := sha1.New()
	io.MultiWriter(crc, md, sha).Write(data)
	return digest{
		CRC32: fmt.Sprintf("%08X", crc.Sum32()),
		MD5:   fmt.Sprintf("%x", md.Sum(nil)),
		SHA1:  fmt.Sprintf("%x", sha.Sum(nil)),
		Size:  int64(len(data)),
	}
}

func isLikelyArchive(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".zip", ".7z", ".rar", ".gz", ".tar", ".tgz":
		return true
	}
	return false
}

// addParam sets key only when value is non-empty, so optional identifiers do not
// add blank query parameters that ScreenScraper would otherwise try to match.
func addParam(v url.Values, key, value string) {
	if value != "" {
		v.Set(key, value)
	}
}

// cmdAPI is a low-level passthrough to any ScreenScraper endpoint. It appends
// key=value positionals (after the endpoint) to the six auth params and prints
// the pretty-printed JSON response. The assembled URL is NEVER echoed, because
// it carries the credentials; only the decoded body is shown.
func cmdAPI(c *Client, args []string) {
	o := parseOpts(args)
	if len(o.pos) == 0 {
		fail(fmt.Errorf("usage: screenscraper api <endpoint.php> [key=value ...]   (e.g. api jeuInfos.php gameid=3)"))
	}
	endpoint := o.pos[0]

	params := url.Values{}
	for _, kv := range o.pos[1:] {
		key, val, ok := strings.Cut(kv, "=")
		if !ok {
			fail(fmt.Errorf("argument %q must be key=value", kv))
		}
		params.Set(key, val)
	}
	// Allow --flag style extras too (everything but the reserved --json), so the
	// passthrough can reach parameters that contain characters awkward for the
	// key=value form.
	for k, v := range o.flags {
		params.Set(k, v)
	}

	body, err := c.getRaw(endpoint, params)
	if err != nil {
		fail(err)
	}

	var pretty any
	if json.Unmarshal(body, &pretty) == nil {
		printJSON(pretty)
		return
	}
	// getRaw already rejected plaintext errors, so a non-JSON body here is a
	// surprise worth showing verbatim (still credential-free).
	fmt.Println(string(body))
}
