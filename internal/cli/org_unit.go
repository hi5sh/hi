package cli

import (
	"fmt"
	"path/filepath"
)

// The server's user service, beside the admin page's and the apps'.
const orgUnit = "hi-server.service"

// systemdUnitDir is replaced in tests.
var systemdUnitDir = "/etc/systemd/system"

// orgStateParent is ~/.local/state/hi, or $XDG_STATE_HOME/hi.
func orgStateParent() (string, error) {
	base, err := xdgState()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "hi"), nil
}

// orgRestartLine is how to restart the server on this machine.
func orgRestartLine() string {
	if orgUserUnitHere() {
		return "systemctl --user restart " + orgUnit
	}
	return "restart `hi server run`"
}

// orgUserUnitPath is hi-server.service as a user service.
func orgUserUnitPath() string { return userUnitPath(orgUnit) }

func userUnitPath(unit string) string {
	base, _ := xdgConfig()
	return filepath.Join(base, "systemd", "user", unit)
}

// orgUserUnitHere says whether the server is a user service here.
func orgUserUnitHere() bool { return fileExists(orgUserUnitPath()) }

// orgUserUnitText is the org server's user service. It can't wait for
// netbird.service, a system one, so it starts again until NetBird's
// address is there.
func orgUserUnitText(executable, dir string) string {
	return fmt.Sprintf(`[Unit]
Description=hi server
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Environment=HI_ORG_DIR=%s
ExecStart=%s server run
Restart=always
RestartSec=5
NotifyAccess=main
FileDescriptorStoreMax=1
FileDescriptorStorePreserve=yes

[Install]
WantedBy=default.target
`, dir, executable)
}
