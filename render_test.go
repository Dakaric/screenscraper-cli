package main

import (
	"strings"
	"testing"
)

// TestRenderGameEmptyNoPanic guards the renderer's nil-safety: a sparse API
// response (missing names, synopsis, publisher, players, …) must render without
// panicking on a nil *textValue or an empty slice. renderGame does several
// pointer derefs, so this would only surface at runtime otherwise.
func TestRenderGameEmptyNoPanic(t *testing.T) {
	_ = renderGame(Game{}, "de")
	_ = renderUser(SSUser{})
}

// TestRenderGamePicksGermanSynopsis verifies the populated path: the German
// synopsis is chosen over the English one, and the name is shown.
func TestRenderGamePicksGermanSynopsis(t *testing.T) {
	g := Game{
		Noms:  []localized{{Region: "wor", Text: "Super Mario World"}},
		Dates: []localized{{Region: "wor", Text: "1990"}},
		Synopsis: []localized{
			{Langue: "en", Text: "English text"},
			{Langue: "de", Text: "Deutscher Text"},
		},
		Editeur: &textValue{Text: "Nintendo"},
	}
	out := renderGame(g, "de")
	if !strings.Contains(out, "Super Mario World") {
		t.Errorf("render missing name: %q", out)
	}
	if !strings.Contains(out, "Deutscher Text") {
		t.Errorf("render should pick German synopsis, got: %q", out)
	}
	if strings.Contains(out, "English text") {
		t.Errorf("render should not show English when German exists: %q", out)
	}
}
