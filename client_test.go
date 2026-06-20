package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestGetURLAuthParamsWinOverCallerParams locks the invariant that the six auth
// params are applied last: the `api` passthrough forwards arbitrary key=value, so
// a caller must never be able to override output=json or the credentials.
func TestGetURLAuthParamsWinOverCallerParams(t *testing.T) {
	c := newClient(Config{
		BaseURL: "https://api.screenscraper.fr/api2/", SoftName: "screenscraper-cli",
		DevID: "dev", DevPassword: "devpw", SSID: "user", SSPassword: "userpw",
	})
	raw := c.getURL("jeuInfos.php", url.Values{
		"output": {"xml"}, "ssid": {"attacker"}, "gameid": {"5"},
	})
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	q := u.Query()
	if q.Get("output") != "json" {
		t.Errorf("output = %q, want json (auth must win over caller)", q.Get("output"))
	}
	if q.Get("ssid") != "user" {
		t.Errorf("ssid = %q, want user (credentials must not be overridable)", q.Get("ssid"))
	}
	if q.Get("gameid") != "5" {
		t.Errorf("gameid = %q, want 5 (non-colliding caller param must survive)", q.Get("gameid"))
	}
}

// newTestClient points a Client at an httptest server so the HTTP plumbing,
// the six-parameter auth, the envelope decoding, and the plaintext-error
// handling are exercised without touching ScreenScraper.
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return newClient(Config{
		BaseURL:     normalizeBaseURL(ts.URL),
		SoftName:    "screenscraper-cli",
		DevID:       "dev",
		DevPassword: "devpw",
		SSID:        "user",
		SSPassword:  "userpw",
	})
}

func TestAuthParamsAttachedToEveryRequest(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		// All six mandatory parameters must ride on every call.
		for k, want := range map[string]string{
			"devid":       "dev",
			"devpassword": "devpw",
			"softname":    "screenscraper-cli",
			"output":      "json",
			"ssid":        "user",
			"sspassword":  "userpw",
		} {
			if got := q.Get(k); got != want {
				t.Errorf("query %s = %q, want %q", k, got, want)
			}
		}
		w.Write([]byte(`{"response":{"ssuser":{"id":"42"}}}`))
	})

	user, err := c.userInfo()
	if err != nil {
		t.Fatalf("userInfo: %v", err)
	}
	if user.ID != "42" {
		t.Errorf("user id = %q, want 42", user.ID)
	}
}

func TestGameInfoDecodesEnvelopeAndPicksGermanSynopsis(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jeuInfos.php" {
			t.Errorf("path = %q, want /jeuInfos.php", r.URL.Path)
		}
		w.Write([]byte(`{"response":{"jeu":{
			"id":"3",
			"noms":[{"region":"wor","text":"Sonic"},{"region":"us","text":"Sonic US"}],
			"dates":[{"region":"wor","text":"1991-06-23"}],
			"synopsis":[{"langue":"en","text":"English text"},{"langue":"de","text":"Deutscher Text"}],
			"genres":[{"noms":[{"langue":"de","text":"Plattformer"},{"langue":"en","text":"Platformer"}]}],
			"editeur":{"text":"Sega"},
			"developpeur":{"text":"Sonic Team"},
			"joueurs":{"text":"1"},
			"note":{"text":"18"},
			"medias":[{"type":"ss","region":"wor","url":"http://x/ss.png","format":"png"}]
		}}}`))
	})

	game, err := c.gameInfo(map[string][]string{"gameid": {"3"}})
	if err != nil {
		t.Fatalf("gameInfo: %v", err)
	}
	if got := pickLang(game.Synopsis, "de"); got != "Deutscher Text" {
		t.Errorf("synopsis = %q, want the German entry", got)
	}
	if got := pickRegion(game.Noms, "wor", "eu", "us"); got != "Sonic" {
		t.Errorf("name = %q, want the world title", got)
	}
	if got := game.Editeur.value(); got != "Sega" {
		t.Errorf("publisher = %q, want Sega", got)
	}
	if got := genreNames(game.Genres, "de"); got != "Plattformer" {
		t.Errorf("genre = %q, want the German genre name", got)
	}
}

func TestPlaintextErrorIsAnError(t *testing.T) {
	// ScreenScraper frequently returns a plaintext error with a 200 status. It
	// must surface as an error, never as an empty (but "successful") result.
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Erreur de login : Vérifier les identifiants utilisateurs !"))
	})

	_, err := c.userInfo()
	if err == nil {
		t.Fatal("expected an error for a plaintext error body")
	}
	if !strings.Contains(err.Error(), "Erreur de login") {
		t.Errorf("error = %q, want it to carry the server's message", err.Error())
	}
}

func TestAPIClosedPlaintextIsAnError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("API closed"))
	})

	if _, err := c.systems(); err == nil {
		t.Fatal("expected an error for an 'API closed' body")
	}
}

func TestSearchDecodesHits(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("recherche"); got != "sonic" {
			t.Errorf("recherche = %q, want sonic", got)
		}
		if got := r.URL.Query().Get("systemeid"); got != "1" {
			t.Errorf("systemeid = %q, want 1", got)
		}
		w.Write([]byte(`{"response":{"jeux":[
			{"id":"3","noms":[{"region":"wor","text":"Sonic"}],"systeme":{"id":"1","text":"Master System"}},
			{"id":"4","noms":[{"region":"us","text":"Sonic 2"}],"systeme":{"id":"1"}}
		]}}`))
	})

	results, err := c.search("sonic", "1")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 2 || results[0].ID.String() != "3" {
		t.Fatalf("unexpected results: %+v", results)
	}
	if got := pickRegion(results[1].Noms, "wor", "eu", "us"); got != "Sonic 2" {
		t.Errorf("second hit name = %q, want Sonic 2 (US fallback)", got)
	}
}

func TestSystemsName(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"response":{"systemes":[
			{"id":1,"noms":{"nom_eu":"Mega Drive","nom_us":"Genesis"}},
			{"id":2,"noms":{"nom_us":"Genesis only"}}
		]}}`))
	})

	systems, err := c.systems()
	if err != nil {
		t.Fatalf("systems: %v", err)
	}
	if got := systems[0].name(); got != "Mega Drive" {
		t.Errorf("system 1 name = %q, want Mega Drive (EU preferred)", got)
	}
	if got := systems[1].name(); got != "Genesis only" {
		t.Errorf("system 2 name = %q, want the US fallback", got)
	}
}

func TestDownloadMediaSurfacesPlaintextError(t *testing.T) {
	// A media URL can answer a plaintext quota error with a 200 status; that must
	// not be written to a file as if it were the image.
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Erreur : quota dépassé"))
	})

	if _, err := c.downloadMedia(c.cfg.BaseURL); err == nil {
		t.Fatal("expected an error for a plaintext media body")
	}
}

func TestDownloadMediaReturnsBinary(t *testing.T) {
	want := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A} // PNG header
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write(want)
	})

	got, err := c.downloadMedia(c.cfg.BaseURL)
	if err != nil {
		t.Fatalf("downloadMedia: %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("media bytes = %v, want the PNG header", got)
	}
}

func TestNonJSONBodyIsRejected(t *testing.T) {
	// A 200 body that is neither JSON nor a known phrase is still not the
	// output=json envelope we asked for, so it must be an error.
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>maintenance</html>"))
	})

	if _, err := c.userInfo(); err == nil {
		t.Fatal("expected an error for a non-JSON 200 body")
	}
}
