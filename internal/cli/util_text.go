package cli

import (
	"bytes"
	"io"
	"os"
	"strings"
)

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

// fileTail is a file's last max bytes, from the start of a line; none
// when it can't be read.
func fileTail(path string, max int64) []byte {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil
	}
	start := info.Size() - max
	if start > 0 {
		file.Seek(start, io.SeekStart)
	}
	data, _ := io.ReadAll(file)
	if start > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	return data
}
