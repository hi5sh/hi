package cli

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClipRunesCountsCharactersAndKeepsThemWhole(t *testing.T) {
	for _, c := range []struct {
		text string
		max  int
		want string
	}{
		{"short", 10, "short"},
		{"exactly 10", 10, "exactly 10"},
		{"eleven long", 10, "eleven lo…"},
		{"räksmörgås", 10, "räksmörgås"}, // 10 characters, 13 bytes
		{"räksmörgåsar", 10, "räksmörgå…"},
		{"a word and more", 8, "a word…"}, // no space before the …
		{"anything", 0, ""},
	} {
		if got := clipRunes(c.text, c.max); got != c.want {
			t.Errorf("clipRunes(%q, %d) = %q, want %q", c.text, c.max, got, c.want)
		}
	}
}

// These cut at a byte: a purpose or a path with å, ö or an emoji came out
// with half a character, which JSON and Slack don't take.
func TestCutsThatWereAtAByteKeepCharactersWhole(t *testing.T) {
	purpose := strings.Repeat("å", 100) // 200 bytes
	description, _ := appManifestData(appConfig{Name: "payments", Purpose: purpose})["display_information"].(map[string]any)["description"].(string)
	if !utf8.ValidString(description) || utf8.RuneCountInString(description) != 100 {
		t.Errorf("a purpose of 100 characters: %d characters, valid %v", utf8.RuneCountInString(description), utf8.ValidString(description))
	}
	if got := clipPath(strings.Repeat("ö", 60)); !utf8.ValidString(got) || utf8.RuneCountInString(got) != 40 {
		t.Errorf("clipPath: %q", got)
	}
}
