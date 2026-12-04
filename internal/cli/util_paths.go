package cli

import (
	"os"
	"path/filepath"
)

// Where hi keeps its files: the XDG folders, each with its default
// under the home folder.

// xdgHome is an XDG folder: the variable's value, or the default under
// the home folder. With no home folder it gives the error, and the
// default as a relative path, as each of its callers once made it.
func xdgHome(variable string, fallback ...string) (string, error) {
	if base := os.Getenv(variable); base != "" {
		return base, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(append([]string{home}, fallback...)...), err
}

// xdgState is for what hi can make again or does without: logs, records
// of what runs. ~/.local/state by default.
func xdgState() (string, error) { return xdgHome("XDG_STATE_HOME", ".local", "state") }

// xdgConfig is for settings. ~/.config by default.
func xdgConfig() (string, error) { return xdgHome("XDG_CONFIG_HOME", ".config") }

// xdgData is for what hi keeps: apps, models, the admin page's files.
// ~/.local/share by default.
func xdgData() (string, error) { return xdgHome("XDG_DATA_HOME", ".local", "share") }
