package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// What this device remembers of the machines it started.

func computeStateDirectory() (string, error) {
	base, err := xdgState()
	if err != nil {
		return "", err
	}
	directory := filepath.Join(base, "hi", "compute")
	return directory, os.MkdirAll(directory, 0o700)
}

func computeStatePath() (string, error) {
	directory, err := computeStateDirectory()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, "instances.json"), nil
}

func loadComputeRecords() (map[string]computeRecord, error) {
	path, err := computeStatePath()
	if err != nil {
		return nil, err
	}
	records := map[string]computeRecord{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return records, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return records, nil
}

func writeComputeRecords(records map[string]computeRecord) error {
	path, err := computeStatePath()
	if err != nil {
		return err
	}
	return writeJSONFile(path, records, 0o600)
}

// changeComputeRecords changes instances.json in one step that no other
// hi on this machine can be in the middle of: read, change, write, under
// a lock on a file beside it. Without it two hi compute commands at once
// could each write the list without the other's record, and a machine
// whose record is lost has no watcher to stop it at its limit.
func changeComputeRecords(change func(records map[string]computeRecord) bool) error {
	path, err := computeStatePath()
	if err != nil {
		return err
	}
	unlock, err := lockFile(path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	records, err := loadComputeRecords()
	if err != nil {
		return err
	}
	if !change(records) {
		return nil
	}
	return writeComputeRecords(records)
}

func saveComputeRecord(record computeRecord) error {
	return changeComputeRecords(func(records map[string]computeRecord) bool {
		records[record.Name] = record
		return true
	})
}

func removeComputeRecord(name string) error {
	return changeComputeRecords(func(records map[string]computeRecord) bool {
		_, ok := records[name]
		delete(records, name)
		return ok
	})
}

// computeUnsure is a provider's failure that doesn't say whether the
// machine was made: no answer in time, a connection that dropped, a 5xx.
// A record of such a start is kept, with its limit.
type computeUnsure struct{ error }

func (e computeUnsure) Unwrap() error { return e.error }
