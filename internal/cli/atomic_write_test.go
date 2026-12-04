package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// countSyncs counts what writeFileAtomic and writeFileDurable put on disk,
// by name.
func countSyncs(t *testing.T) *[]string {
	t.Helper()
	var synced []string
	previous := fileSync
	fileSync = func(file *os.File) error {
		synced = append(synced, file.Name())
		return previous(file)
	}
	t.Cleanup(func() { fileSync = previous })
	return &synced
}

// The data is on disk before the rename: a power cut never leaves an
// empty file under the name.
func TestWriteFileAtomicSyncsBeforeTheRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "versions.json")
	writeTestFile(t, path, "old", 0o600)
	synced := countSyncs(t)
	previous := fileSync
	fileSync = func(file *os.File) error {
		if got := readTestFile(t, path); got != "old" {
			t.Errorf("at the sync the name already holds %q", got)
		}
		return previous(file)
	}
	if err := writeFileAtomic(path, []byte("new"), 0o640); err != nil {
		t.Fatal(err)
	}
	if len(*synced) != 1 || filepath.Dir((*synced)[0]) != dir || (*synced)[0] == path {
		t.Fatalf("synced %q, want the temporary file", *synced)
	}
	if info, _ := os.Stat(path); readTestFile(t, path) != "new" || info.Mode().Perm() != 0o640 {
		t.Fatalf("the file: %q %v", readTestFile(t, path), info.Mode().Perm())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("left behind: %v", entries)
	}
}

// A key's folder entry is on disk too, and a key that is there is
// replaced in one step, also when it is read-only.
func TestWriteFileDurableSyncsTheFolder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "key")
	writeTestFile(t, path, "old", 0o400)
	synced := countSyncs(t)
	if err := writeFileDurable(path, []byte("new"), 0o400); err != nil {
		t.Fatal(err)
	}
	if len(*synced) != 2 || (*synced)[1] != dir {
		t.Fatalf("synced %q, want the file and then %s", *synced, dir)
	}
	if info, _ := os.Stat(path); readTestFile(t, path) != "new" || info.Mode().Perm() != 0o400 {
		t.Fatalf("the key: %q %v", readTestFile(t, path), info.Mode().Perm())
	}
}

// The server's key goes through it.
func TestServerKeyIsWrittenDurably(t *testing.T) {
	synced := countSyncs(t)
	dir := t.TempDir()
	if _, err := loadServerKey(dir); err != nil {
		t.Fatal(err)
	}
	if len(*synced) != 2 || (*synced)[1] != dir {
		t.Fatalf("the server's key: synced %q", *synced)
	}
}
