package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Client is the sole owner of the ScreenScraper API: it knows the base URL, the
// six-parameter auth scheme, the response envelopes ({"response":{...}}), and
// ScreenScraper's habit of returning plaintext errors with a 200 status. No
// other part of the program builds a request, attaches credentials, or talks
// HTTP to ScreenScraper — commands call typed methods or the generic get(),
// never raw URLs.
type Client struct {
	cfg  Config
	http *http.Client
}

func newClient(cfg Config) *Client {
	return &Client{
		cfg:  cfg,
		http: &http.Client{Timeout: 30 * time.Second},
	}
}

// --- Response shapes -------------------------------------------------------
//
// ScreenScraper returns almost every value as a STRING, even numeric ids and
// counts, and many fields are localized arrays ({region|langue, text}). The
// structs below are deliberately permissive: optional pointers and []item
// slices, so a missing field decodes to a zero value instead of failing. The
// pickRegion/pickLang helpers turn the localized arrays into one display string.

// SSUser is the account info from ssuserInfos.php (response.ssuser). Every field
// is a string as ScreenScraper sends it; the CLI does not do arithmetic on them.
type SSUser struct {
	ID                string `json:"id"`
	Niveau            string `json:"niveau"`
	MaxThreads        string `json:"maxthreads"`
	RequestsToday     string `json:"requeststoday"`
	MaxRequestsPerDay string `json:"maxrequestsperday"`
	MaxRequestsPerMin string `json:"maxrequestspermin"`
}

// System is one platform from systemesListe.php. The id can arrive as a number
// or a string depending on the field, so it is decoded as json.Number and
// rendered as text. noms is an object of localized names; the CLI shows the
// first non-empty one.
type System struct {
	ID   json.Number       `json:"id"`
	Noms map[string]string `json:"noms"`
}

// name returns a single display name for a system, preferring the EU then US
// then any other localized variant.
func (s System) name() string {
	for _, key := range []string{"nom_eu", "nom_us", "nom_wor", "nom_ss", "nom_recalbox", "nom_retropie", "nom_launchbox", "nom_hyperspin"} {
		if v := s.Noms[key]; v != "" {
			return v
		}
	}
	for _, v := range s.Noms {
		if v != "" {
			return v
		}
	}
	return ""
}

// localized is the recurring {region|langue, text} shape used by names, dates,
// synopses, and genre names. Only one of Region/Langue is populated per field
// family, so both are decoded and the picker uses whichever it was asked for.
type localized struct {
	Region string `json:"region"`
	Langue string `json:"langue"`
	Text   string `json:"text"`
}

// textValue is the {text: "..."} wrapper ScreenScraper uses for scalar game
// attributes (editeur, developpeur, joueurs, note). A pointer to it is nil when
// the attribute is absent, which the renderer treats as "-".
type textValue struct {
	Text string `json:"text"`
}

func (t *textValue) value() string {
	if t == nil {
		return ""
	}
	return t.Text
}

// Genre groups its own localized names; a game can have several genres.
type Genre struct {
	Noms []localized `json:"noms"`
}

// Media is one downloadable asset: a typed, regioned URL that already carries
// its own auth, so it can be GET'd directly without re-signing.
type Media struct {
	Type   string `json:"type"`
	Region string `json:"region"`
	URL    string `json:"url"`
	Format string `json:"format"`
}

// SearchResult is one hit from jeuRecherche.php. systeme is an object with an id
// and names; only the id is needed to disambiguate, so it is captured loosely.
type SearchResult struct {
	ID      json.Number `json:"id"`
	Noms    []localized `json:"noms"`
	Systeme struct {
		ID   json.Number `json:"id"`
		Text string      `json:"text"`
	} `json:"systeme"`
}

// Game is the full record from jeuInfos.php (response.jeu). It is the richest
// shape in the API; the CLI renders a curated subset and exposes the rest via
// `--json` and the `api` passthrough.
type Game struct {
	ID          json.Number `json:"id"`
	Noms        []localized `json:"noms"`
	Dates       []localized `json:"dates"`
	Synopsis    []localized `json:"synopsis"`
	Genres      []Genre     `json:"genres"`
	Editeur     *textValue  `json:"editeur"`
	Developpeur *textValue  `json:"developpeur"`
	Joueurs     *textValue  `json:"joueurs"`
	Note        *textValue  `json:"note"`
	Medias      []Media     `json:"medias"`
}

// --- Localization pickers --------------------------------------------------

// pickRegion returns the text of the first localized entry whose region matches
// one of prefs (in order), falling back to the first entry of any region. It is
// the single owner of region preference for names and dates, so "show the world
// title, else EU, else US, else whatever exists" lives in one place.
func pickRegion(items []localized, prefs ...string) string {
	for _, want := range prefs {
		for _, it := range items {
			if it.Region == want && it.Text != "" {
				return it.Text
			}
		}
	}
	for _, it := range items {
		if it.Text != "" {
			return it.Text
		}
	}
	return ""
}

// pickLang returns the text of the first localized entry whose language is lang,
// falling back to English and then the first non-empty entry. It owns language
// preference for synopses and genre names so the fallback chain is not
// re-decided per call site.
func pickLang(items []localized, lang string) string {
	for _, want := range []string{lang, "en"} {
		for _, it := range items {
			if it.Langue == want && it.Text != "" {
				return it.Text
			}
		}
	}
	for _, it := range items {
		if it.Text != "" {
			return it.Text
		}
	}
	return ""
}

// genreNames renders the localized genre names as a comma-separated list,
// preferring lang then English per genre.
func genreNames(genres []Genre, lang string) string {
	var names []string
	for _, g := range genres {
		if name := pickLang(g.Noms, lang); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// --- Auth ------------------------------------------------------------------

// authParams returns the six mandatory query parameters ScreenScraper requires
// on EVERY call. It is the single place credentials enter a request; building
// them here (rather than in each command) guarantees no endpoint is ever called
// unsigned and no secret is assembled by hand elsewhere. output=json fixes the
// response format the decoders expect.
func (c *Client) authParams() url.Values {
	v := url.Values{}
	v.Set("devid", c.cfg.DevID)
	v.Set("devpassword", c.cfg.DevPassword)
	v.Set("softname", c.cfg.SoftName)
	v.Set("output", "json")
	v.Set("ssid", c.cfg.SSID)
	v.Set("sspassword", c.cfg.SSPassword)
	return v
}

// --- HTTP plumbing ---------------------------------------------------------

// get issues a signed GET to endpoint (e.g. "jeuInfos.php") with the caller's
// extra parameters merged onto the six auth params, then validates the body. It
// is the single choke point for ScreenScraper's quirks:
//
//   - Errors arrive as PLAINTEXT, frequently with a 200 status (e.g.
//     "Erreur de login : Vérifier les identifiants utilisateurs !", "API closed").
//     A plaintext error must never be silently treated as an empty result, so the
//     body is screened by looksLikeError before any JSON decode is attempted.
//   - A non-2xx status is surfaced with the (trimmed) body so the cause is visible.
//   - Only after those checks is the JSON envelope decoded into out.
//
// The returned error never contains a credential: getURL strips them and the
// plaintext bodies ScreenScraper sends do not echo the password.
func (c *Client) get(endpoint string, params url.Values, out any) error {
	body, err := c.getRaw(endpoint, params)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		// A body that survived looksLikeError but still will not decode is an
		// unexpected non-JSON payload; show a trimmed, credential-free excerpt.
		return fmt.Errorf("unexpected response from %s: %s", endpoint, excerpt(body))
	}
	return nil
}

// getRaw performs the request and the plaintext/status screening, returning the
// validated raw body. Both the typed get() and the `api` passthrough use it, so
// the error-detection rule lives in exactly one place.
func (c *Client) getRaw(endpoint string, params url.Values) ([]byte, error) {
	full := c.getURL(endpoint, params)
	resp, err := c.http.Get(full)
	if err != nil {
		// err from http.Client can embed the request URL (with credentials);
		// replace it with a credential-free message.
		return nil, fmt.Errorf("request to %s failed", endpoint)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	trimmed := strings.TrimSpace(string(body))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// ScreenScraper uses real HTTP error codes too; the body is usually the
		// human-readable reason. 401/403/430 mean rejected credentials.
		if msg := apiErrorMessage(trimmed); msg != "" {
			return nil, fmt.Errorf("screenscraper (HTTP %d): %s", resp.StatusCode, msg)
		}
		return nil, fmt.Errorf("screenscraper (HTTP %d): %s", resp.StatusCode, endpoint)
	}

	// The decisive check: a 200 can still carry a plaintext error. Reject it
	// here so callers never see an empty Game/User as if the call succeeded.
	if looksLikeError(trimmed) {
		return nil, fmt.Errorf("screenscraper: %s", apiErrorMessage(trimmed))
	}
	return []byte(trimmed), nil
}

// getURL assembles the full request URL: base + endpoint, the caller's params
// first and the six auth params applied LAST so they always win. That way a
// caller — notably the `api` passthrough, which forwards arbitrary key=value —
// can never clobber output=json or override the credentials by passing a
// colliding key. This is the only function that ever puts credentials into a URL.
func (c *Client) getURL(endpoint string, params url.Values) string {
	v := url.Values{}
	for key, vals := range params {
		v[key] = vals
	}
	for key, vals := range c.authParams() {
		v[key] = vals
	}
	return c.cfg.BaseURL + endpoint + "?" + v.Encode()
}

// looksLikeError reports whether a 200-status body is actually one of
// ScreenScraper's plaintext error strings rather than JSON. The two signals are:
// the body does not start like JSON ('{' or '['), or it begins with a known
// error prefix. ScreenScraper's error strings are French ("Erreur …") and a few
// English/operational ones ("API closed", "API totalement fermée", quota
// messages), so both vocabularies are screened.
func looksLikeError(trimmed string) bool {
	if trimmed == "" {
		return true
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return false
	}
	// Non-JSON body: by definition not the envelope we asked for (output=json),
	// so treat it as an error regardless of exact wording.
	return true
}

// errorPhrases are substrings ScreenScraper uses in its plaintext error bodies.
// They cover the French API errors ("Erreur …") and the operational English ones
// ("API closed", quota messages). They are matched case-insensitively against a
// short non-JSON body where the "not JSON ⇒ error" shortcut is unsafe (media
// downloads, which are otherwise binary).
var errorPhrases = []string{
	"erreur", "api closed", "api totalement", "api fermée", "api fermee",
	"closed", "maxthreads", "quota", "non trouvé", "non trouve",
}

// isPlaintextAPIError reports whether a short, non-JSON body is one of
// ScreenScraper's plaintext error strings. It is used where the content is
// expected to be binary (media), so it cannot assume "not JSON ⇒ error" the way
// looksLikeError does for the JSON endpoints. Anything larger than a few KB is
// assumed to be real media regardless of its first bytes.
func isPlaintextAPIError(body []byte) bool {
	const maxErrLen = 2048
	if len(body) == 0 {
		return true
	}
	if len(body) > maxErrLen {
		return false
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return true
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, p := range errorPhrases {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

// apiErrorMessage normalizes a plaintext error body into a single trimmed line
// for display, collapsing internal whitespace so a multi-line PHP notice reads
// cleanly. It never includes anything but the server's own text.
func apiErrorMessage(trimmed string) string {
	if trimmed == "" {
		return "empty response"
	}
	return excerpt([]byte(trimmed))
}

// excerpt returns a one-line, length-capped view of a body for error messages,
// so a stray HTML page or stack trace does not flood the terminal.
func excerpt(body []byte) string {
	s := strings.Join(strings.Fields(string(body)), " ")
	const max = 300
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

// --- Typed endpoints -------------------------------------------------------

// userInfo fetches the account/quota info (ssuserInfos.php). It also doubles as
// the credential validator used by `login`: a bad credential makes the API
// return a plaintext "Erreur de login …", which get() turns into an error.
func (c *Client) userInfo() (SSUser, error) {
	var env struct {
		Response struct {
			SSUser SSUser `json:"ssuser"`
		} `json:"response"`
	}
	err := c.get("ssuserInfos.php", nil, &env)
	return env.Response.SSUser, err
}

// systems lists every supported platform (systemesListe.php).
func (c *Client) systems() ([]System, error) {
	var env struct {
		Response struct {
			Systemes []System `json:"systemes"`
		} `json:"response"`
	}
	err := c.get("systemesListe.php", nil, &env)
	return env.Response.Systemes, err
}

// search runs a fuzzy game search (jeuRecherche.php). systemeID is optional;
// when empty it is omitted so the search spans all systems.
func (c *Client) search(name, systemeID string) ([]SearchResult, error) {
	params := url.Values{}
	params.Set("recherche", name)
	if systemeID != "" {
		params.Set("systemeid", systemeID)
	}
	var env struct {
		Response struct {
			Jeux []SearchResult `json:"jeux"`
		} `json:"response"`
	}
	err := c.get("jeuRecherche.php", params, &env)
	return env.Response.Jeux, err
}

// gameInfo is the core lookup (jeuInfos.php). Every identification parameter is
// optional and additive — more of them (a hash, a rom name+size, a system id)
// makes the match more precise — so the caller passes a pre-built params set and
// this method only adds the envelope decoding. Callers must include at least one
// identifier; an empty params set returns whatever ScreenScraper makes of it.
func (c *Client) gameInfo(params url.Values) (Game, error) {
	var env struct {
		Response struct {
			Jeu Game `json:"jeu"`
		} `json:"response"`
	}
	err := c.get("jeuInfos.php", params, &env)
	return env.Response.Jeu, err
}

// downloadMedia GETs a media URL produced by jeuInfos. Those URLs already carry
// their own auth, so they are fetched verbatim — no auth params are appended. A
// non-2xx response is surfaced rather than written to a file.
func (c *Client) downloadMedia(mediaURL string) ([]byte, error) {
	resp, err := c.http.Get(mediaURL)
	if err != nil {
		return nil, fmt.Errorf("media download failed")
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("media download (HTTP %d): %s", resp.StatusCode, apiErrorMessage(strings.TrimSpace(string(body))))
	}
	// A media endpoint can also answer a plaintext error with a 200 status (a
	// quota hit mid-download). Unlike the JSON endpoints, real media is binary,
	// so "not JSON" cannot stand in for "error" here — a short body that matches
	// a known ScreenScraper error phrase is the precise signal.
	if isPlaintextAPIError(body) {
		return nil, fmt.Errorf("screenscraper: %s", apiErrorMessage(strings.TrimSpace(string(body))))
	}
	return body, nil
}
