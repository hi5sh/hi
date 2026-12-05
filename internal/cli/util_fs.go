package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
)

// Files hi keeps its state in: written whole or not at all, and JSON in
// one form.

// writeFileAtomic writes path whole or not at all, so a reader never sees
// half of it, through a temporary file of its own, so two writers of one
// file never write into each other's. It is for hi's own folders; a folder
// a box writes in takes boxedWriteFile.
//
// The data is on disk before the rename, so a power cut leaves the old
// file or the new one, never an empty one. A file that must also be there
// after a power cut that follows at once takes writeFileDurable.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := file.Name()
	_, err = file.Write(data)
	if err == nil {
		err = file.Chmod(mode)
	}
	if err == nil {
		err = fileSync(file)
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// fileSync puts a file's data on disk. Tests replace it.
var fileSync = func(file *os.File) error { return file.Sync() }

// writeJSONFile writes a value as JSON, indented, with a last line end,
// whole or not at all.
func writeJSONFile(path string, value any, mode os.FileMode) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(data, '\n'), mode)
}

// lockFile takes the lock that is the file at path, made when it isn't
// there, and waits for it: one process at a time, and one goroutine of a
// process. The lock is held until the function it gives back is called;
// a process that dies lets it go.
func lockFile(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil {
		file.Close()
		return nil, err
	}
	return func() {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
	}, nil
}

// readJSONFile reads a JSON file into a value, and says whether it did.
// A file that isn't there, or isn't JSON, leaves the value as far as it
// was read: most of hi's files start empty, and their readers go on
// with what they have.
func readJSONFile(path string, into any) bool {
	data, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(data, into) == nil
}
