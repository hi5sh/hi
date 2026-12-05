package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// hi app machines: the machines an app can move to.

func appAuthorizedKeys() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ssh", "authorized_keys")
}

var appMachineName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)

func appMachinesCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi app machines [add <machine> <key> | rm <machine>]"}
	switch {
	case len(args) == 0:
		key, err := appEnsureMoveKey()
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "This machine's key for moving apps:\n  %s\n\n", key)
		fmt.Fprintf(stdout, "To let it move apps to another machine with hi, run there, as the account that runs hi:\n  hi app machines add %s %s\n", appMoveThisMachine(), key)
		var to []string
		for _, machine := range loadAppMoveTo() {
			to = append(to, machine.Name)
		}
		if len(to) > 0 {
			fmt.Fprintf(stdout, "\nThis machine moves apps to: %s.\n", strings.Join(to, ", "))
		}
		from := appMachinesFrom()
		if len(from) == 0 {
			fmt.Fprintln(stdout, "\nThis machine takes apps from no other machine.")
		} else {
			fmt.Fprintf(stdout, "\nThis machine takes apps from: %s.\n", strings.Join(from, ", "))
		}
		return nil
	case args[0] == "add" && len(args) >= 4:
		return appMachinesAdd(args[1], strings.Join(args[2:], " "), stdout)
	case args[0] == "rm" && len(args) == 2:
		removed, err := appMachinesRemove(args[1])
		if err != nil {
			return err
		}
		if !removed {
			return fmt.Errorf("this machine doesn't take apps from %s", args[1])
		}
		fmt.Fprintf(stdout, "This machine no longer takes apps from %s.\n", args[1])
		return nil
	}
	return usage
}

// appMachinesFrom are the machines whose keys may send apps here.
func appMachinesFrom() []string {
	data, _ := os.ReadFile(appAuthorizedKeys())
	var names []string
	for _, line := range strings.Split(string(data), "\n") {
		if _, after, ok := strings.Cut(line, appMoveKeyMarker); ok {
			names = append(names, strings.TrimSpace(after))
		}
	}
	return names
}

// appMachinesAdd lets machine's key send apps here: a line in
// authorized_keys that runs only hi app __receive.
func appMachinesAdd(machine, key string, stdout io.Writer) error {
	if !appMachineName.MatchString(machine) {
		return fmt.Errorf("%q isn't a machine's name", machine)
	}
	fields := strings.Fields(key)
	if len(fields) < 2 || fields[0] != "ssh-ed25519" {
		return errors.New("the key should be the ssh-ed25519 line that hi app machines prints on the other machine")
	}
	if _, err := base64.StdEncoding.DecodeString(fields[1]); err != nil {
		return errors.New("the key isn't a key: copy the whole line hi app machines printed")
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	if _, err := appMachinesRemove(machine); err != nil {
		return err
	}
	line := fmt.Sprintf("restrict,command=\"%s app __receive %s\" %s %s %s%s\n", executable, machine, fields[0], fields[1], appMoveKeyMarker, machine)
	if err := os.MkdirAll(filepath.Dir(appAuthorizedKeys()), 0o700); err != nil {
		return err
	}
	// A file whose last line has no end would get the key on that line,
	// where sshd reads neither.
	if existing, err := os.ReadFile(appAuthorizedKeys()); err == nil && len(existing) > 0 && existing[len(existing)-1] != '\n' {
		line = "\n" + line
	}
	file, err := os.OpenFile(appAuthorizedKeys(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.WriteString(line); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "This machine takes apps from %s now. Its key runs only hi's receiving end here, not a shell.\n", machine)
	return nil
}

func appMachinesRemove(machine string) (bool, error) {
	data, err := os.ReadFile(appAuthorizedKeys())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var kept []string
	removed := false
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if strings.HasSuffix(strings.TrimSpace(line), appMoveKeyMarker+machine) {
			removed = true
			continue
		}
		kept = append(kept, line)
	}
	if !removed {
		return false, nil
	}
	return true, writeFileAtomic(appAuthorizedKeys(), []byte(strings.Join(kept, "\n")+"\n"), 0o600)
}
