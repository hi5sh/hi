package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A local model as a user service.

func serveQuadletDir() string {
	return filepath.Join(hiUserConfigBase(), "containers", "systemd")
}

func serveUserUnitDir() string {
	return filepath.Join(hiUserConfigBase(), "systemd", "user")
}

func hiUserConfigBase() string {
	base, _ := xdgConfig()
	return base
}

type serveUnit struct{ name, content string }

// quadletValue quotes one word of a unit's Exec= line, as systemd reads
// it, and escapes its specifiers.
func quadletValue(word string) string {
	escaped := strings.ReplaceAll(word, "%", "%%")
	escaped = strings.ReplaceAll(escaped, "$", "$$")
	if word != "" && !strings.ContainsAny(word, " \t\"'\\;") {
		return escaped
	}
	escaped = strings.ReplaceAll(escaped, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func quadletPath(path string) string {
	return strings.ReplaceAll(path, "%", "%%")
}

// serveUnits are a served thing's Quadlet files. Without autostart they
// have no [Install], so a stopped one stays stopped after a reboot.
func serveUnits(record servedModel, executable, modelsDir string, autostart bool) []serveUnit {
	name := "hi-serve-" + record.Name
	label := "Label=hi.serve=" + record.Name + "\n"
	install := ""
	if autostart {
		install = "\n[Install]\nWantedBy=default.target\n"
	}
	header := "# Written by hi serve for " + record.Name + "; hi serve rm removes it.\n"
	exec := make([]string, len(record.Args))
	for i, arg := range record.Args {
		exec[i] = quadletValue(arg)
	}
	devices, boxArgs := backendUnitLines(backendOf(record))
	box := header + "[Unit]\nDescription=hi serve " + record.Name + ": " + record.Model + "\n\n[Container]\n" +
		"ContainerName=" + name + "\n" +
		"Image=" + record.Image + "\n" +
		"Pull=never\n" +
		"Exec=" + strings.Join(exec, " ") + "\n" +
		"Volume=" + quadletPath(filepath.Join(modelsDir, record.ModelDir)) + ":/models:ro\n" +
		"Network=" + name + ".network\n" +
		devices +
		"UserNS=keep-id\nSecurityLabelDisable=true\n" +
		"Tmpfs=/tmp\nDropCapability=ALL\nNoNewPrivileges=true\nPidsLimit=4096\n" +
		fmt.Sprintf("PodmanArgs=--memory=%dm --oom-score-adj=1000%s\n", record.Memory>>20, boxArgs) +
		label +
		"\n[Service]\nRestart=on-failure\n# The kernel killed it for memory: it stays stopped, beside the app it was killed for.\nRestartPreventExitStatus=137\nTimeoutStartSec=300\n" +
		install
	frontExec := fmt.Sprintf("Exec=serve __front :%d http://%s:%d", serveBoxPort, name, serveBoxPort)
	publish := fmt.Sprintf("PublishPort=127.0.0.1:%d:%d\n", record.Port, serveBoxPort)
	keys, retry := "", ""
	if record.servesShared() {
		frontExec += fmt.Sprintf(" --shared :%d --keys %s", serveFrontPort, serveFrontKeys)
		publish += fmt.Sprintf("PublishPort=%s:%d:%d\n", record.Address, record.Port, serveFrontPort)
		keys = "Volume=" + quadletPath(serveKeysDir(record.Name)) + ":" + serveFrontKeys + ":ro\n"
		// At boot the NetBird address may come up after it: try again until then.
		retry = "RestartSec=10\n"
	}
	// BindsTo: a box that stopped on its own, killed for memory, takes its
	// front with it, which Requires didn't, and the front held the port.
	front := header + "[Unit]\nDescription=hi serve " + record.Name + ": its front\nBindsTo=" + name + ".service\nAfter=" + name + ".service\nStartLimitIntervalSec=0\n\n[Container]\n" +
		"ContainerName=" + name + "-front\n" +
		"Image=" + record.Image + "\n" +
		"Pull=never\n" +
		frontExec + "\n" +
		"Volume=" + quadletPath(executable) + ":/usr/local/bin/hi:ro\n" +
		keys +
		"Network=" + name + ".network\n" +
		"Network=" + name + "-front.network\n" +
		publish +
		"UserNS=keep-id\nSecurityLabelDisable=true\nReadOnly=true\nDropCapability=ALL\nNoNewPrivileges=true\nPidsLimit=256\n" +
		// --entrypoint, not Entrypoint=, which Quadlet only has from Podman 5.
		"PodmanArgs=--memory=256m --entrypoint=/usr/local/bin/hi\n" +
		label +
		"\n[Service]\nRestart=on-failure\n" + retry +
		install
	return []serveUnit{
		{name + ".network", header + "[Network]\nNetworkName=" + name + "\nInternal=true\n" + label},
		{name + "-front.network", header + "[Network]\nNetworkName=" + name + "-front\n" + label},
		{name + ".container", box},
		{name + "-front.container", front},
	}
}

func writeServeUnits(record servedModel, autostart bool) error {
	executable, err := serveExecutable()
	if err != nil {
		return err
	}
	modelsDir, err := serveModelsDir()
	if err != nil {
		return err
	}
	dir := serveQuadletDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, unit := range serveUnits(record, executable, modelsDir, autostart) {
		if err := os.WriteFile(filepath.Join(dir, unit.name), []byte(unit.content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ownsUnits reports whether a served thing's unit files are hi serve's,
// by their label.
func ownsUnits(name string) bool {
	data, err := os.ReadFile(filepath.Join(serveQuadletDir(), "hi-serve-"+name+".container"))
	return err == nil && strings.Contains(string(data), "\nLabel=hi.serve="+name+"\n")
}

// writeMaxTimer stops a served thing at its --max, also when the machine
// was off then: the timer is persistent.
func writeMaxTimer(record servedModel) error {
	executable, err := serveExecutable()
	if err != nil {
		return err
	}
	dir := serveUserUnitDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := "hi-serve-" + record.Name + "-max"
	header := "# Written by hi serve for " + record.Name + "; hi serve stop and rm remove it.\n"
	timer := header + "[Unit]\nDescription=hi serve " + record.Name + ": stop at its --max\n\n[Timer]\n" +
		"OnCalendar=" + record.Deadline.UTC().Format("2006-01-02 15:04:05") + " UTC\nPersistent=true\n\n[Install]\nWantedBy=timers.target\n"
	service := header + "[Unit]\nDescription=hi serve " + record.Name + ": stop at its --max\n\n[Service]\nType=oneshot\n" +
		"ExecStart=" + quadletValue(executable) + " serve stop " + record.Name + "\n"
	if err := os.WriteFile(filepath.Join(dir, name+".timer"), []byte(timer), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, name+".service"), []byte(service), 0o644); err != nil {
		return err
	}
	if _, err := serveSystemctl("daemon-reload"); err != nil {
		return err
	}
	_, err = serveSystemctl("enable", "--now", name+".timer")
	return err
}

func removeMaxTimer(name string) {
	unit := "hi-serve-" + name + "-max"
	dir := serveUserUnitDir()
	if !fileExists(filepath.Join(dir, unit+".timer")) {
		return
	}
	serveSystemctl("disable", "--now", unit+".timer")
	os.Remove(filepath.Join(dir, unit+".timer"))
	os.Remove(filepath.Join(dir, unit+".service"))
}

// stopLocalUnits stops a served thing and keeps it from starting at boot.
func stopLocalUnits(record servedModel) error {
	removeMaxTimer(record.Name)
	if err := writeServeUnits(record, false); err != nil {
		return err
	}
	serveSystemctl("daemon-reload")
	units := []string{"hi-serve-" + record.Name + "-front.service", "hi-serve-" + record.Name + ".service"}
	_, err := serveSystemctl(append([]string{"stop"}, units...)...)
	// A cleanup that failed after a clean exit leaves the units failed.
	serveSystemctl(append([]string{"reset-failed"}, units...)...)
	return err
}
