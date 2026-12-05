package cli

import (
	"bytes"
	"fmt"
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

// unitEnvironment is a unit file's line that sets a variable. A value
// with a space, a quote, a backslash or a percent sign is quoted as
// systemd reads it: plain, systemd took the part after a space for
// another variable, and a percent sign for one of its own names. A value
// with a line break gives no line: it would be more lines of the unit.
func unitEnvironment(name, value string) string {
	if strings.ContainsFunc(value, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return ""
	}
	if !strings.ContainsAny(value, " \"'\\%") {
		return "Environment=" + name + "=" + value + "\n"
	}
	value = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(value)
	return "Environment=\"" + name + "=" + value + "\"\n"
}

// startUserUnit has systemd read the unit files again, start the unit
// at login, and start it now, or again when it runs.
func startUserUnit(unit string, more ...[]string) error {
	steps := append([][]string{{"daemon-reload"}, {"enable", unit}, {"restart", unit}}, more...)
	for _, step := range steps {
		if out, err := appSystemctl(step...); err != nil {
			return fmt.Errorf("systemctl --user %s: %s", strings.Join(step, " "), qFirstLine(out, err.Error()))
		}
	}
	return nil
}
