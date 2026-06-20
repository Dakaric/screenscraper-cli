package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestHashBytesKnownVector pins the three hash formats against a known input
// ("hello"). CRC32 is uppercase hex (ScreenScraper's catalog convention), MD5
// and SHA1 are lowercase hex. These are the exact values `verify` sends as the
// crc/md5/sha1 identification parameters, so a format regression would silently
// break every hash match.
func TestHashBytesKnownVector(t *testing.T) {
	d := hashBytes([]byte("hello"))
	if d.CRC32 != "3610A686" {
		t.Errorf("crc32 = %q, want 3610A686 (uppercase IEEE)", d.CRC32)
	}
	if d.MD5 != "5d41402abc4b2a76b9719d911017c592" {
		t.Errorf("md5 = %q, want the known MD5 of 'hello'", d.MD5)
	}
	if d.SHA1 != "aaf4c61ddcc5e8a2dabede0f3b482cd9aea9434d" {
		t.Errorf("sha1 = %q, want the known SHA1 of 'hello'", d.SHA1)
	}
	if d.Size != 5 {
		t.Errorf("size = %d, want 5", d.Size)
	}
}

// TestHashFileMatchesHashBytes proves the streaming file path and the in-memory
// path agree, so reading from disk cannot drift from the tested vector.
func TestHashFileMatchesHashBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rom.bin")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	d, err := hashFile(path)
	if err != nil {
		t.Fatalf("hashFile: %v", err)
	}
	want := hashBytes([]byte("hello"))
	if d != want {
		t.Errorf("hashFile = %+v, want %+v", d, want)
	}
}

func TestPickMediaPrefersRegion(t *testing.T) {
	medias := []Media{
		{Type: "box-2D", Region: "us", URL: "us.png", Format: "png"},
		{Type: "box-2D", Region: "wor", URL: "wor.png", Format: "png"},
		{Type: "ss", Region: "wor", URL: "ss.png", Format: "png"},
	}
	got, ok := pickMedia(medias, "box-2D", "wor")
	if !ok || got.URL != "wor.png" {
		t.Errorf("pickMedia(box-2D, wor) = %+v ok=%v, want the wor entry", got, ok)
	}
}

func TestPickMediaFallsBackToFirstOfType(t *testing.T) {
	// A type that exists but not in the requested region should still resolve to
	// the first entry of that type (videos often carry no region).
	medias := []Media{
		{Type: "video", Region: "", URL: "v.mp4", Format: "mp4"},
	}
	got, ok := pickMedia(medias, "video", "wor")
	if !ok || got.URL != "v.mp4" {
		t.Errorf("pickMedia(video, wor) = %+v ok=%v, want the regionless video", got, ok)
	}
}

func TestPickMediaMiss(t *testing.T) {
	medias := []Media{{Type: "ss", Region: "wor", URL: "ss.png"}}
	if _, ok := pickMedia(medias, "fanart", "wor"); ok {
		t.Error("pickMedia(fanart) should not match when no fanart exists")
	}
}

func TestDefaultMediaName(t *testing.T) {
	got := defaultMediaName("3", Media{Type: "box-2D", Format: "png"})
	if got != "3-box-2D.png" {
		t.Errorf("name = %q, want 3-box-2D.png", got)
	}
	// Missing format falls back to a generic extension rather than "3-ss.".
	if got := defaultMediaName("3", Media{Type: "ss"}); got != "3-ss.bin" {
		t.Errorf("name = %q, want 3-ss.bin", got)
	}
}

func TestMediaTypesSortedUnique(t *testing.T) {
	medias := []Media{
		{Type: "ss"}, {Type: "box-2D"}, {Type: "ss"}, {Type: "wheel"},
	}
	if got := mediaTypes(medias); got != "box-2D, ss, wheel" {
		t.Errorf("mediaTypes = %q, want sorted unique list", got)
	}
}

func TestYearExtraction(t *testing.T) {
	cases := map[string]string{
		"1991":                 "1991",
		"1991-06-23":           "1991",
		"1991-06-23T00:00:00Z": "1991",
		"unknown":              "unknown",
	}
	for in, want := range cases {
		if got := year(in); got != want {
			t.Errorf("year(%q) = %q, want %q", in, got, want)
		}
	}
}
