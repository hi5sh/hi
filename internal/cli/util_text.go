package cli

import "strings"

// clipRunes fits text in max characters, with … in place of what was cut.
// It counts characters, as Slack and a terminal do, and never cuts one in
// two. For a limit in bytes there is appClipStart; for the end of a text,
// appClipText; for a width on screen, truncate.
func clipRunes(text string, max int) string {
	if len(text) <= max {
		return text // bytes are never fewer than characters
	}
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	if max < 1 {
		return ""
	}
	return strings.TrimRight(string(runes[:max-1]), " ") + "…"
}
