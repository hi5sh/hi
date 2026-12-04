package cli

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// The audit log: one file, audit.jsonl, in the server's folder (or the
// vault's, on a machine with no server). It is a year's: when a line of
// a new year comes, the old year's goes to audit-2026.jsonl beside it,
// and stays. The page and the commands read the whole file on each
// look, and it grew for ever.

const auditLogFile = "audit.jsonl"

var auditLogMu sync.Mutex

func auditLogYearPath(dir string, year int) string {
	return filepath.Join(dir, "audit-"+time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006")+".jsonl")
}

// auditAppend writes one line at the log's end.
func auditAppend(dir string, entry auditEntry) {
	auditLogMu.Lock()
	defer auditLogMu.Unlock()
	path := filepath.Join(dir, auditLogFile)
	if first, ok := auditFirst(path); ok && first.Time.UTC().Year() < entry.Time.UTC().Year() {
		// Never over a year that is set aside already.
		if aside := auditLogYearPath(dir, first.Time.UTC().Year()); !fileExists(aside) {
			os.Rename(path, aside)
		}
	}
	data, _ := json.Marshal(entry)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	file.Write(append(data, '\n'))
	file.Close()
}

// auditFirst is a log file's first line.
func auditFirst(path string) (auditEntry, bool) {
	file, err := os.Open(path)
	if err != nil {
		return auditEntry{}, false
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	var entry auditEntry
	if !scanner.Scan() || json.Unmarshal(scanner.Bytes(), &entry) != nil || entry.Time.IsZero() {
		return auditEntry{}, false
	}
	return entry, true
}

// auditRead is the log's lines since a time, oldest first: of the years
// set aside that since reaches into, then this year's. With no time, it
// is this year's and the one before.
func auditRead(dir string, since time.Time) []auditEntry {
	from := since.UTC().Year()
	if since.IsZero() {
		from = computeNow().UTC().Year() - 1
	}
	var entries []auditEntry
	years, _ := filepath.Glob(filepath.Join(dir, "audit-????.jsonl"))
	sort.Strings(years)
	for _, path := range years {
		if path >= auditLogYearPath(dir, from) {
			entries = auditReadFile(path, since, entries)
		}
	}
	return auditReadFile(filepath.Join(dir, auditLogFile), since, entries)
}

func auditReadFile(path string, since time.Time, entries []auditEntry) []auditEntry {
	file, err := os.Open(path)
	if err != nil {
		return entries
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		var entry auditEntry
		if json.Unmarshal(scanner.Bytes(), &entry) == nil && !entry.Time.Before(since) {
			entries = append(entries, entry)
		}
	}
	return entries
}

// auditLine is an entry as the commands print it, after its time.
func auditLine(entry auditEntry) string {
	text := strings.TrimSpace(entry.Actor + " " + entry.Action + " " + entry.Subject)
	if entry.Detail != "" {
		text += ": " + entry.Detail
	}
	return text
}
