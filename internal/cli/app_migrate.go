package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Until v2.6.67 an app was a team, and its boxes were team-<name> and
// team-<name>-dev. hi no longer moves such an app to the new names (its
// services, folders, and addresses); what is left is the watcher's
// record, which an app that hasn't started since still has under the
// old box names.

// migrateAppWatchState gives the watcher's record of each box under its
// old name to the box's new name: how far it read the box's network log,
// and what it has seen there. Without it the watcher would read the dev
// box's whole log again and take every site an owner ever allowed for new.
func migrateAppWatchState(name, folder string) {
	renamed := func(key string) (string, bool) {
		old := "box:team-" + name
		i := strings.Index(key, old)
		if i < 0 {
			return "", false
		}
		rest := key[i+len(old):]
		if rest != "" && rest[0] != '-' && rest[0] != ':' {
			return "", false
		}
		return key[:i] + "box:app-" + name + rest, true
	}
	carry := func(values map[string]any) (changed bool) {
		for key, value := range values {
			if next, ok := renamed(key); ok {
				if _, there := values[next]; !there {
					values[next] = value
				}
				delete(values, key)
				changed = true
			}
		}
		return changed
	}
	rewrite := func(path string, fields func(map[string]any) []map[string]any) {
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		var state map[string]any
		if json.Unmarshal(data, &state) != nil {
			return
		}
		changed := false
		for _, values := range fields(state) {
			changed = carry(values) || changed
		}
		// Only a file with an old name in it: this ran at each hi app up,
		// and wrote over what the app's service had just saved there.
		if !changed {
			return
		}
		writeJSONFile(path, state, 0o600)
	}
	field := func(state map[string]any, keys ...string) map[string]any {
		var current any = state
		for _, key := range keys {
			next, ok := current.(map[string]any)
			if !ok {
				return nil
			}
			current = next[key]
		}
		values, _ := current.(map[string]any)
		return values
	}
	rewrite(filepath.Join(folder, "watch", "state.json"), func(state map[string]any) []map[string]any {
		return []map[string]any{field(state, "teams", name, "logs_kept"), field(state, "teams", name, "net_seen")}
	})
	rewrite(filepath.Join(folder, "run", "watch.json"), func(state map[string]any) []map[string]any {
		return []map[string]any{field(state, "logs_kept")}
	})
}
