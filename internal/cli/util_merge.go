package cli

import (
	"bytes"
	"encoding/json"
)

// jsonRead is the JSON a settings value was read as, or last saved as:
// what a save needs to tell this writer's changes from another's. Copies
// of the value share it.
type jsonRead struct{ data []byte }

// jsonMergeChanges puts what differs between was and now, a writer's own
// changes, onto current, the settings as another writer left them. All
// three are JSON objects written the same way (json.Marshal of one type).
// A name whose value is itself an object, a map of people say, is merged
// name by name too, depth levels down; below that, and for a list, the
// writer's value replaces the other's.
func jsonMergeChanges(was, current, now []byte, depth int) []byte {
	var before, onDisk, after map[string]json.RawMessage
	if depth <= 0 || json.Unmarshal(was, &before) != nil || json.Unmarshal(current, &onDisk) != nil || json.Unmarshal(now, &after) != nil ||
		before == nil || onDisk == nil || after == nil {
		return now
	}
	for name, value := range after {
		old, had := before[name]
		if had && bytes.Equal(old, value) {
			continue
		}
		if theirs, has := onDisk[name]; has {
			if !had {
				old = json.RawMessage("{}") // new to both: each one's names are its changes
			}
			value = jsonMergeChanges(old, theirs, value, depth-1)
		}
		onDisk[name] = value
	}
	for name := range before {
		if _, kept := after[name]; !kept {
			delete(onDisk, name)
		}
	}
	merged, err := json.Marshal(onDisk)
	if err != nil {
		return now
	}
	return merged
}
