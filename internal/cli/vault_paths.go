package cli

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// Where the vault keeps its files.

// vaultData is one version of a path: names and string values, and
// files as bytes. JSON lists the names whose value is JSON hi keeps as
// text (a sign-in's settings, say), so the file it came from reads back
// the same.
type vaultData struct {
	Values map[string]string `json:"values,omitempty"`
	Files  map[string][]byte `json:"files,omitempty"`
	JSON   []string          `json:"json,omitempty"`
}

func (d vaultData) empty() bool { return len(d.Values) == 0 && len(d.Files) == 0 }

func (d vaultData) names() []string {
	names := []string{}
	for name := range d.Values {
		names = append(names, name)
	}
	for name := range d.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// changedNames are the names whose value differs between a and b.
func changedNames(a, b vaultData) []string {
	seen := map[string]bool{}
	var changed []string
	check := func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		av, aok := a.Values[name]
		bv, bok := b.Values[name]
		af, afok := a.Files[name]
		bf, bfok := b.Files[name]
		if aok != bok || av != bv || afok != bfok || !bytes.Equal(af, bf) || slices.Contains(a.JSON, name) != slices.Contains(b.JSON, name) {
			changed = append(changed, name)
		}
	}
	for _, name := range a.names() {
		check(name)
	}
	for _, name := range b.names() {
		check(name)
	}
	sort.Strings(changed)
	return changed
}

// vaultPathFile is one path on disk: every version, encrypted.
type vaultPathFile struct {
	Path string `json:"path"`
	// Removed marks a removed app's path: kept, read by nothing, until
	// the app comes back or is purged.
	Removed  *time.Time     `json:"removed,omitempty"`
	Versions []vaultVersion `json:"versions"`
}

type vaultVersion struct {
	Version int       `json:"version"`
	Time    time.Time `json:"time"`
	By      string    `json:"by"`
	// Changed is which names this version changed; never a value.
	Changed []string `json:"changed,omitempty"`
	// Rollback is the version this one put back, if it did.
	Rollback  int        `json:"rollback,omitempty"`
	Sealed    []byte     `json:"sealed,omitempty"`
	Forgotten *time.Time `json:"forgotten,omitempty"`
}

func validVaultPath(path string) bool {
	if !strings.HasPrefix(path, "hi/") || strings.Contains(path, "//") || strings.HasSuffix(path, "/") {
		return false
	}
	for _, r := range path {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '/' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return !strings.Contains(path, "..")
}

func vaultPathFileName(dir, path string) string {
	return filepath.Join(dir, "paths", strings.ReplaceAll(path, "/", "+")+".json")
}

func (v *vaultStore) loadLocal(path string) (vaultPathFile, error) {
	file := vaultPathFile{Path: path}
	data, err := os.ReadFile(vaultPathFileName(v.dir, path))
	if errors.Is(err, fs.ErrNotExist) {
		return file, nil
	}
	if err != nil {
		return file, err
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return file, fmt.Errorf("the vault's %s: %w", path, err)
	}
	return file, nil
}

func (v *vaultStore) save(file vaultPathFile) error {
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(v.dir, "paths"), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(vaultPathFileName(v.dir, file.Path), append(data, '\n'), 0o600)
}

func (v *vaultStore) decryptLocal(path string, version vaultVersion) (vaultData, error) {
	var data vaultData
	if version.Forgotten != nil {
		return data, fmt.Errorf("version %d of %s was forgotten", version.Version, path)
	}
	plain, err := v.openVersion(path, version.Version, version.Sealed)
	if err != nil {
		var locked vaultLockedError
		if errors.As(err, &locked) {
			return data, err
		}
		return data, fmt.Errorf("version %d of %s doesn't decrypt: it was changed on disk", version.Version, path)
	}
	if err := json.Unmarshal(plain, &data); err != nil {
		return data, err
	}
	return data, nil
}

// get is a path's latest version; ok is false for a path that isn't
// there, is empty, or is a removed app's.
func (v *vaultStore) getLocal(path string) (vaultData, int, bool, error) {
	file, err := v.loadLocal(path)
	if err != nil || len(file.Versions) == 0 || file.Removed != nil {
		return vaultData{}, 0, false, err
	}
	latest := file.Versions[len(file.Versions)-1]
	data, err := v.decryptLocal(path, latest)
	if err != nil {
		return data, 0, false, err
	}
	return data, latest.Version, !data.empty(), nil
}

// getLocal and putLocal are the built-in store's own, even when hi's
// paths moved to a team's store: its login, and what hi read from
// connected stores.
func (v *vaultStore) putLocal(path string, data vaultData, by string) error {
	unlock, err := vaultLock()
	if err != nil {
		return err
	}
	defer unlock()
	return v.addVersionLocal(path, data, by, 0)
}

// put writes a new version of path, if it changed; an empty one is a
// version too, so removing every name stays in the history.
func (v *vaultStore) put(path string, data vaultData, by string) error {
	unlock, err := vaultLock()
	if err != nil {
		return err
	}
	defer unlock()
	return v.putLocked(path, data, by)
}

func (v *vaultStore) putLocked(path string, data vaultData, by string) error {
	return v.addVersion(path, data, by, 0)
}

func (v *vaultStore) addVersionLocal(path string, data vaultData, by string, rollback int) error {
	if !validVaultPath(path) {
		return fmt.Errorf("%q isn't a vault path", path)
	}
	file, err := v.loadLocal(path)
	if err != nil {
		return err
	}
	var before vaultData
	if n := len(file.Versions); n > 0 {
		if before, err = v.decryptLocal(path, file.Versions[n-1]); err != nil && file.Versions[n-1].Forgotten == nil {
			return err
		}
	}
	changed := changedNames(before, data)
	if len(file.Versions) > 0 && len(changed) == 0 && file.Removed == nil && rollback == 0 {
		return nil
	}
	if len(file.Versions) == 0 && data.empty() {
		return nil
	}
	file.Removed = nil
	number := 1
	if n := len(file.Versions); n > 0 {
		number = file.Versions[n-1].Version + 1
	}
	plain, err := json.Marshal(data)
	if err != nil {
		return err
	}
	sealed, err := v.sealVersion(path, number, plain)
	if err != nil {
		return err
	}
	file.Versions = append(file.Versions, vaultVersion{Version: number, Time: computeNow().UTC(), By: by, Changed: changed, Rollback: rollback, Sealed: sealed})
	return v.save(file)
}

// rollback puts version back as a new version.
func (v *vaultStore) rollbackLocal(path string, version int, by string) error {
	unlock, err := vaultLock()
	if err != nil {
		return err
	}
	defer unlock()
	file, err := v.loadLocal(path)
	if err != nil {
		return err
	}
	for _, each := range file.Versions {
		if each.Version != version {
			continue
		}
		data, err := v.decryptLocal(path, each)
		if err != nil {
			return err
		}
		return v.addVersionLocal(path, data, by, version)
	}
	return fmt.Errorf("%s has no version %d (hi server vault history %s)", path, version, path)
}

// forget destroys one version's value; its entry stays. The current
// version can't be forgotten: the secret would be gone with no value.
func (v *vaultStore) forgetLocal(path string, version int) error {
	unlock, err := vaultLock()
	if err != nil {
		return err
	}
	defer unlock()
	file, err := v.loadLocal(path)
	if err != nil {
		return err
	}
	for i := range file.Versions {
		if file.Versions[i].Version != version {
			continue
		}
		if i == len(file.Versions)-1 {
			return fmt.Errorf("version %d is %s's current one; set a new value first, then forget this one", version, path)
		}
		if file.Versions[i].Forgotten != nil {
			return nil
		}
		now := computeNow().UTC()
		file.Versions[i].Forgotten = &now
		file.Versions[i].Sealed = nil
		return v.save(file)
	}
	return fmt.Errorf("%s has no version %d (hi server vault history %s)", path, version, path)
}

// paths lists every path under prefix, removed apps' too.
func (v *vaultStore) pathsLocal(prefix string) ([]vaultPathFile, error) {
	entries, err := os.ReadDir(filepath.Join(v.dir, "paths"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var files []vaultPathFile
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok {
			continue
		}
		path := strings.ReplaceAll(name, "+", "/")
		if prefix != "" && path != prefix && !strings.HasPrefix(path, strings.TrimSuffix(prefix, "/")+"/") {
			continue
		}
		file, err := v.loadLocal(path)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// markRemoved keeps a removed app's paths, read by nothing.
func (v *vaultStore) markRemoved(prefix string) (int, error) {
	unlock, err := vaultLock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	files, err := v.pathsLocal(prefix)
	if err != nil {
		return 0, err
	}
	n := 0
	now := computeNow().UTC()
	for _, file := range files {
		if file.Removed != nil {
			continue
		}
		file.Removed = &now
		if err := v.save(file); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// revive gives a removed app's paths back to it.
func (v *vaultStore) revive(prefix string) (int, error) {
	unlock, err := vaultLock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	files, err := v.pathsLocal(prefix)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, file := range files {
		if file.Removed == nil {
			continue
		}
		file.Removed = nil
		if err := v.save(file); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// purge deletes every path under prefix, versions and all.
func (v *vaultStore) purgeLocal(prefix string) (int, error) {
	unlock, err := vaultLock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	files, err := v.pathsLocal(prefix)
	if err != nil {
		return 0, err
	}
	for _, file := range files {
		if err := os.Remove(vaultPathFileName(v.dir, file.Path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
	}
	return len(files), nil
}

// vaultAudit puts a line in hi's audit log, the server's where this
// machine has one, else the vault's own; never a value.
func vaultAudit(actor, action, subject, detail string) {
	dir := vaultDir()
	if server, err := orgDirectory(""); err == nil && fileExists(filepath.Join(server, "state.json")) {
		dir = server
	}
	auditAppend(dir, auditEntry{Time: computeNow().UTC(), Actor: actor, Action: action, Subject: subject, Detail: detail})
}
