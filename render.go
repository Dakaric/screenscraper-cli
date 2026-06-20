package main

import (
	"fmt"
	"sort"
	"strings"
)

// orDash renders an empty string as "-" so a sparse record still lines up.
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// --- status ----------------------------------------------------------------

// renderUser summarizes the account/quota info for `status`. The request counts
// are the figure most callers want (ScreenScraper enforces a daily quota), so
// they lead.
func renderUser(u SSUser) string {
	var b strings.Builder
	fmt.Fprintf(&b, "user id:    %s\n", orDash(u.ID))
	fmt.Fprintf(&b, "level:      %s\n", orDash(u.Niveau))
	fmt.Fprintf(&b, "requests:   %s / %s today\n", orDash(u.RequestsToday), orDash(u.MaxRequestsPerDay))
	fmt.Fprintf(&b, "per minute: %s max\n", orDash(u.MaxRequestsPerMin))
	fmt.Fprintf(&b, "threads:    %s max", orDash(u.MaxThreads))
	return b.String()
}

// --- systems ---------------------------------------------------------------

func renderSystemLine(s System) string {
	return fmt.Sprintf("#%-6s %s", s.ID.String(), orDash(s.name()))
}

// --- search ----------------------------------------------------------------

// renderSearchLine shows one search hit: id, the world/EU/US-preferred name, and
// the system id so a caller can pick the right match to feed `info`/`media`.
func renderSearchLine(r SearchResult) string {
	name := pickRegion(r.Noms, "wor", "eu", "us", "ss")
	sys := r.Systeme.Text
	if sys == "" {
		sys = "system " + r.Systeme.ID.String()
	}
	return fmt.Sprintf("#%-7s %-40s %s", r.ID.String(), orDash(name), orDash(sys))
}

// --- info ------------------------------------------------------------------

// renderGame is the curated human view of a full game record. lang selects the
// synopsis/genre language (German preferred per the CLI's default). Region
// preference for the title and release year is world → EU → US → ScreenScraper.
func renderGame(g Game, lang string) string {
	var b strings.Builder
	name := pickRegion(g.Noms, "wor", "eu", "us", "ss")
	fmt.Fprintf(&b, "#%s  %s\n", g.ID.String(), orDash(name))
	fmt.Fprintf(&b, "  year:       %s\n", orDash(year(pickRegion(g.Dates, "wor", "eu", "us", "ss"))))
	fmt.Fprintf(&b, "  developer:  %s\n", orDash(g.Developpeur.value()))
	fmt.Fprintf(&b, "  publisher:  %s\n", orDash(g.Editeur.value()))
	fmt.Fprintf(&b, "  genre:      %s\n", orDash(genreNames(g.Genres, lang)))
	fmt.Fprintf(&b, "  players:    %s\n", orDash(g.Joueurs.value()))
	fmt.Fprintf(&b, "  rating:     %s\n", orDash(g.Note.value()))
	fmt.Fprintf(&b, "  synopsis:   %s\n", orDash(oneLine(pickLang(g.Synopsis, lang))))
	fmt.Fprintf(&b, "  media:      %s", orDash(mediaTypes(g.Medias)))
	return b.String()
}

// year extracts the leading 4-digit year from a ScreenScraper date string, which
// arrives in mixed formats ("1991", "1991-01-01", "1991-12-25T…"). It returns
// the raw value when no year is found rather than dropping information.
func year(date string) string {
	if len(date) >= 4 && isDigits(date[:4]) {
		return date[:4]
	}
	return date
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// oneLine collapses a multi-paragraph synopsis to a single spaced line so the
// text output stays a tidy table; the full text is available via --json.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// mediaTypes lists the distinct media types available for a game (sorted), so a
// caller knows what they can pass to `media --type` without dumping every URL.
func mediaTypes(medias []Media) string {
	seen := map[string]bool{}
	var types []string
	for _, m := range medias {
		if m.Type != "" && !seen[m.Type] {
			seen[m.Type] = true
			types = append(types, m.Type)
		}
	}
	sort.Strings(types)
	return strings.Join(types, ", ")
}

// --- media -----------------------------------------------------------------

// pickMedia chooses the media entry matching mediaType and, when given, region.
// A region preference is honored first; if no entry matches the region, the
// first entry of the requested type is returned so a common type (e.g. video,
// which often has no region) is still found. The bool reports whether anything
// matched at all.
func pickMedia(medias []Media, mediaType, region string) (Media, bool) {
	var typeMatch *Media
	for i := range medias {
		if medias[i].Type != mediaType {
			continue
		}
		if region != "" && medias[i].Region == region {
			return medias[i], true
		}
		if typeMatch == nil {
			typeMatch = &medias[i]
		}
	}
	if typeMatch != nil {
		return *typeMatch, true
	}
	return Media{}, false
}
