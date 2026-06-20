package main

import "testing"

func TestParseOptsValueForms(t *testing.T) {
	// Both --flag value and --flag=value must yield the same flag, and bare
	// positionals must be collected in order.
	o := parseOpts([]string{"sonic", "--system", "1", "--lang=de", "--json"})
	if got := o.get("system"); got != "1" {
		t.Errorf("system = %q, want 1 (--flag value form)", got)
	}
	if got := o.get("lang"); got != "de" {
		t.Errorf("lang = %q, want de (--flag=value form)", got)
	}
	if !o.json() {
		t.Error("--json should set the json bool")
	}
	if posAt(o.pos, 0) != "sonic" {
		t.Errorf("first positional = %q, want sonic", posAt(o.pos, 0))
	}
}

func TestParseOptsShortJSON(t *testing.T) {
	if !parseOpts([]string{"-j"}).json() {
		t.Error("-j should be the short form of --json")
	}
}

func TestParseOptsBareDoubleDashPassthrough(t *testing.T) {
	// Everything after a bare -- is captured verbatim, so a value that looks
	// like a flag survives.
	o := parseOpts([]string{"api", "jeuInfos.php", "--", "--weird=value"})
	if len(o.rest) != 1 || o.rest[0] != "--weird=value" {
		t.Errorf("rest = %v, want the passthrough token", o.rest)
	}
}

func TestParseOptsTrailingFlagIsBool(t *testing.T) {
	// A --flag with no following value (end of args) is a bool, not a valued
	// flag swallowing the next positional.
	o := parseOpts([]string{"--yes"})
	if o.get("custom") != "" {
		t.Error("no valued flag expected")
	}
	if !o.bools["yes"] {
		t.Error("--yes should be a bool")
	}
}
