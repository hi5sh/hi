package cli

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const appDevTestKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGv0b7kq0Y1oXz6Yq3m4R9f2cW8u5t1pE3hJ7nL2aB9c ann@laptop"

func setupAppDevTest(t *testing.T) appConfig {
	t.Helper()
	dir := setupAppTest(t)
	t.Setenv("HOME", t.TempDir()) // no sign-ins of this machine's
	folder := filepath.Join(dir, "team-payments")
	os.MkdirAll(folder, 0o700)
	if err := appRegister("payments", folder); err != nil {
		t.Fatal(err)
	}
	config := testAppConfig()
	if err := saveApp(config); err != nil {
		t.Fatal(err)
	}
	return config
}

// IT admins change the owners on the machine; an owner's key is what gets
// them into the dev box, and only owners' keys do.
func TestAppOwners(t *testing.T) {
	setupAppDevTest(t)
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := appOwnersCommand(append([]string{"payments"}, args...), strings.NewReader(""), &out)
		return out.String(), err
	}
	authorized := func() string {
		data, _ := os.ReadFile(filepath.Join(appDevDir("payments"), "ssh", "authorized_keys"))
		return string(data)
	}
	if _, err := run("key", "U07OWNER2", appDevTestKey); err == nil || !strings.Contains(err.Error(), "isn't an owner") {
		t.Fatal("a key for someone who isn't an owner:", err)
	}
	if out, err := run("add", "<@U07OWNER2>"); err != nil || !strings.Contains(out, "is an owner") {
		t.Fatal(out, err)
	}
	if config, _ := loadApp("payments"); strings.Join(config.Owners, ",") != "U07OWNER1,U07OWNER2" {
		t.Fatal(config.Owners)
	}
	for _, bad := range []string{"-----BEGIN OPENSSH PRIVATE KEY-----", "hunter2"} {
		if _, err := run("key", "U07OWNER2", bad); err == nil {
			t.Fatal("took", bad)
		}
	}
	if out, err := run("key", "U07OWNER2", appDevTestKey); err != nil || !strings.Contains(out, "ssh-ed25519 ann@laptop") {
		t.Fatal(out, err)
	}
	if !strings.Contains(authorized(), appDevTestKey) {
		t.Fatal("the box doesn't have the key:", authorized())
	}
	// A new key replaces the old one.
	newer := strings.Replace(appDevTestKey, "ann@laptop", "ann@desktop", 1)
	run("key", "U07OWNER2", newer)
	if got := authorized(); strings.Contains(got, "ann@laptop") || !strings.Contains(got, "ann@desktop") {
		t.Fatal(got)
	}
	if out, _ := run(); !strings.Contains(out, "U07OWNER2") || !strings.Contains(out, "ann@desktop") || !strings.Contains(out, "no SSH key") {
		t.Fatal(out)
	}

	// Removing an owner takes their key out and ends their links.
	people := appPeopleFile{Keys: []appPersonKey{{Key: "k", User: "U07OWNER2", Ends: farFuture()}}}
	saveAppPeople("payments", people)
	if out, err := run("remove", "U07OWNER2"); err != nil || !strings.Contains(out, "links have ended") {
		t.Fatal(out, err)
	}
	if strings.Contains(authorized(), "ann@") || fileExists(appDevKeyPath("payments", "U07OWNER2")) {
		t.Fatal("the key stayed")
	}
	if key := loadAppPeople("payments").Keys[0]; key.Ends.After(time.Now()) {
		t.Fatal("the link still works")
	}
	if _, err := run("remove", "U07OWNER1"); err == nil || !strings.Contains(err.Error(), "only owner") {
		t.Fatal("removed the only owner:", err)
	}

	run("key", "U07OWNER1", appDevTestKey)
	if out, err := run("key", "U07OWNER1", "--remove"); err != nil || strings.Contains(authorized(), "ssh-ed25519") {
		t.Fatal(out, err, authorized())
	}
}

// The service starts the dev box with its proxy, sshd and herdr, and its
// NetBird peer: with the setup key the first time, as the same peer after.
func TestAppDevStart(t *testing.T) {
	config := setupAppDevTest(t)
	repo := filepath.Join(appDir("payments"), "repo")
	os.MkdirAll(repo, 0o700)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "start"}} {
		if out, err := appGit(repo, args...); err != nil {
			t.Fatal(out, err)
		}
	}
	os.MkdirAll(appKeysDir("payments"), 0o700)
	os.WriteFile(filepath.Join(appKeysDir("payments"), appClaudeKeyFile), []byte("token"), 0o600)
	bin := t.TempDir()
	for _, name := range []string{"herdr", "claude", "netbird", "podman"} {
		os.WriteFile(filepath.Join(bin, name), nil, 0o755)
	}
	if err := setAppDevNetBird("payments", "6F1A2B3C-4D5E-6F70-8192-A3B4C5D6E7F8"); err != nil {
		t.Fatal(err)
	}

	var calls []string
	running := map[string]bool{}
	previousCommand, previousLook := boxCommand, boxLookPath
	boxLookPath = func(name string) (string, error) {
		path := filepath.Join(bin, name)
		if !fileExists(path) {
			return "", os.ErrNotExist
		}
		return path, nil
	}
	peerStamp := ""
	boxCommand = func(_ io.Reader, stdout, _ io.Writer, _ string, args ...string) error {
		line := strings.Join(args, " ")
		calls = append(calls, line)
		if args[0] == "inspect" && strings.Contains(line, "hi.peer") {
			stdout.Write([]byte(peerStamp + "\n"))
			return nil
		}
		if args[0] == "container" && args[1] == "inspect" {
			if running[args[len(args)-1]] {
				stdout.Write([]byte("running\n"))
				return nil
			}
			return os.ErrNotExist
		}
		return nil
	}
	t.Cleanup(func() { boxCommand, boxLookPath = previousCommand, previousLook })

	setupSolidcraftTest(t)
	if err := serverSolidcraftCommand([]string{"on"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	hi := filepath.Join(t.TempDir(), "hi")
	os.WriteFile(hi, []byte("hi one"), 0o755)
	if err := startAppDev(config, hi, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	state, ok := loadAppDevState("payments")
	if !ok {
		t.Fatal("no state")
	}
	ip := appDevBoxIP(state.ProxyIP, 3)
	find := func(prefix string) string {
		for _, call := range calls {
			if strings.HasPrefix(call, prefix) {
				return call
			}
		}
		t.Fatalf("no %q in\n%s", prefix, strings.Join(calls, "\n"))
		return ""
	}
	box := find("run -d --init --name hi-box-app-payments-dev ")
	for _, want := range []string{"--ip " + ip, "--userns=keep-id", "--cap-drop=ALL", "/dev/ssh:/box/dev/ssh:ro", "/dev/bin:/box/bin:ro", "/repo:/team/origin:ro", "/dev/repo:/box/repo",
		"-e CLAUDE_CODE_OAUTH_TOKEN=" + boxClaudePlacehold, "-e ANTHROPIC_BASE_URL=http://" + state.ProxyIP, "herdr server", "/usr/sbin/sshd -f /box/dev/ssh/sshd_config",
		// Its DNS is the proxy's; its own settings are files in memory,
		// which herdr gets through hi-env, never the engine.
		"--dns " + state.ProxyIP + " ", "/hi/app-settings/payments/dev:/run/hi:ro", "/hi/app-settings/payments/dev/files:/hi-files:ro", "exec hi-env herdr server",
		// The machine's CAD program, while it is on.
		"/solidcraft/" + solidcraftVersion + ":/opt/solidcraft:ro", "-e SOLIDCRAFT_CLI=/opt/solidcraft/solidcraft-cli"} {
		if !strings.Contains(box, want) {
			t.Errorf("the box lacks %q: %s", want, box)
		}
	}
	if strings.Contains(box, "--env-file") {
		t.Errorf("the box is given an env file: %s", box)
	}
	if target, err := os.Readlink(filepath.Join(appDevDir("payments"), "bin", "hi-env")); err != nil || target != "hi" {
		t.Errorf("hi-env isn't hi in the dev box: %q %v", target, err)
	}
	if data, _ := os.ReadFile(filepath.Join(appDevDir("payments"), "bin", "codex")); string(data) != appDevCodexWrapper {
		t.Errorf("the dev box's codex isn't hi's: %q", data)
	}
	proxy := find("create --name hi-box-app-payments-dev-proxy ")
	if !strings.Contains(proxy, "--sysctl net.ipv4.ip_unprivileged_port_start=53") || !strings.Contains(proxy, boxSelfEnv+"="+state.ProxyIP) || !strings.Contains(proxy, boxTLSPortsEnv+"=27017") {
		t.Errorf("the proxy doesn't answer the box's DNS and MongoDB's port: %s", proxy)
	}
	if !strings.Contains(proxy, "/secrets/team:ro") || !strings.Contains(proxy, "__proxy /state/allow /state/network.log /secrets/team/"+appClaudeKeyFile) {
		t.Errorf("the proxy hasn't the team's Claude sign-in: %s", proxy)
	}
	peer := find("create --init --name hi-box-app-payments-dev-net ")
	for _, want := range []string{"NB_USE_NETSTACK_MODE=true", "--setup-key-file /run/netbird-key", "--hostname payments ", "hi box __forward 127.0.0.1:22 " + ip + ":2222"} {
		if !strings.Contains(peer, want) {
			t.Errorf("the peer lacks %q: %s", want, peer)
		}
	}
	find("network connect --ip " + appDevBoxIP(state.ProxyIP, 4) + " hi-box-app-payments-dev hi-box-app-payments-dev-net")

	home := filepath.Join(appDevDir("payments"), "home")
	if env, _ := os.ReadFile(filepath.Join(home, ".hi-env")); !strings.Contains(string(env), "export ANTHROPIC_BASE_URL=") || !strings.Contains(string(env), ". /run/hi/settings.env") {
		t.Fatal(string(env))
	}
	if profile, _ := os.ReadFile(filepath.Join(home, ".bashrc")); strings.Count(string(profile), ".hi-env") != 2 {
		t.Fatal(string(profile))
	}
	if !fileExists(filepath.Join(appDevDir("payments"), "repo", ".git")) {
		t.Fatal("no clone")
	}

	// Running, and joined: a restart of the service leaves the box, and
	// the used key goes.
	running["hi-box-app-payments-dev"], running["hi-box-app-payments-dev-net"] = true, true
	os.MkdirAll(filepath.Join(appDevDir("payments"), "netbird"), 0o700)
	os.WriteFile(filepath.Join(appDevDir("payments"), "netbird", "default.json"), []byte("{}"), 0o600)
	// The running peer runs what this hi would.
	peerStamp = appPeerStamp(appPeerScript("payments", fmt.Sprintf("%s:%d", ip, appDevSSHPort), true))
	calls = nil
	os.WriteFile(hi, []byte("hi two"), 0o755)
	if err := startAppDev(config, hi, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	// A new hi reaches the running box.
	if data, _ := os.ReadFile(filepath.Join(appDevDir("payments"), "bin", "hi")); string(data) != "hi two" {
		t.Fatalf("the box's hi is %q", data)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "run ") || strings.HasPrefix(call, "rm ") || strings.HasPrefix(call, "create ") {
			t.Fatal("touched a running box:", call)
		}
	}
	if fileExists(filepath.Join(appDevDir("payments"), appDevSetupKey)) {
		t.Fatal("the used setup key stayed")
	}
	// A new box joins as the same peer, without a key.
	running["hi-box-app-payments-dev-net"] = false
	calls = nil
	startAppDevNet(engineForTest(), "payments", "/usr/local/bin/hi", io.Discard)
	if peer := find("create --init --name hi-box-app-payments-dev-net "); strings.Contains(peer, "setup-key") {
		t.Fatal("joined again with a key:", peer)
	}
}

func farFuture() time.Time { return time.Now().AddDate(1, 0, 0) }

func engineForTest() boxEngine { return boxEngine{name: "podman", bin: "podman"} }

// What an owner set in the box's home stays when it starts again.
func TestAppDevHomeKeepsOwnersSettings(t *testing.T) {
	setupAppDevTest(t)
	home := filepath.Join(appDevDir("payments"), "home")
	os.MkdirAll(filepath.Join(home, ".claude"), 0o700)
	os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"permissions":{"defaultMode":"acceptEdits","additionalDirectories":["/data"]},"model":"opus"}`), 0o600)
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"theme":"dark"}`), 0o600)
	for i := 0; i < 2; i++ {
		if err := prepareAppDevHome("payments", "10.234.9.2", appDevEnv("payments", "10.234.9.2")); err != nil {
			t.Fatal(err)
		}
	}
	// ~/hi is a working directory once, beside the owners' own.
	if data, _ := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); !strings.Contains(string(data), "acceptEdits") ||
		!strings.Contains(string(data), `"/data"`) || strings.Count(string(data), `"/box/home/hi"`) != 1 {
		t.Fatal(string(data))
	}
	// Opus and no session recap when nobody chose; an owner's choice stays.
	fresh := t.TempDir()
	os.MkdirAll(filepath.Join(fresh, ".claude"), 0o700)
	if err := appDevClaudeSettings(fresh); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(fresh, ".claude", "settings.json")); !strings.Contains(string(data), `"model": "opus"`) || !strings.Contains(string(data), `"awaySummaryEnabled": false`) {
		t.Fatal(string(data))
	}
	os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"model":"sonnet","awaySummaryEnabled":true}`), 0o600)
	appDevClaudeSettings(home)
	if data, _ := os.ReadFile(filepath.Join(home, ".claude", "settings.json")); !strings.Contains(string(data), `"model": "sonnet"`) || !strings.Contains(string(data), `"awaySummaryEnabled": true`) {
		t.Fatal(string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(home, ".claude.json")); !strings.Contains(string(data), `"theme": "dark"`) || !strings.Contains(string(data), "hasCompletedOnboarding") {
		t.Fatal(string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(home, ".profile")); strings.Count(string(data), appDevSourceLine) != 1 {
		t.Fatal(string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(home, ".gitconfig")); strings.Count(string(data), "[user]") != 1 || !strings.Contains(string(data), "name = payments dev box") || !strings.Contains(string(data), "email = dev-box@payments.invalid") {
		t.Fatal(string(data))
	}
	// An owner's own name stays.
	os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = An Owner\n"), 0o600)
	if err := prepareAppDevHome("payments", "10.234.9.2", appDevEnv("payments", "10.234.9.2")); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(home, ".gitconfig")); string(data) != "[user]\n\tname = An Owner\n" {
		t.Fatal(string(data))
	}
	// herdr's welcome isn't over the Terminal; an owner's own config stays.
	herdr := filepath.Join(home, ".config", "herdr", "config.toml")
	if data, _ := os.ReadFile(herdr); string(data) != "onboarding = false\n" {
		t.Fatalf("%q", data)
	}
	os.WriteFile(herdr, []byte("theme = \"light\"\n"), 0o644)
	if err := prepareAppDevHome("payments", "10.234.9.2", appDevEnv("payments", "10.234.9.2")); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(herdr); string(data) != "theme = \"light\"\n" {
		t.Fatalf("%q", data)
	}
}

// Requests to the box's own addresses skip the proxy, including 0.0.0.0,
// the URL of a server that listens on every address.
func TestAppDevEnvSkipsProxyForLocalAddresses(t *testing.T) {
	env := appDevEnv("payments", "10.234.9.2")
	for _, key := range []string{"NO_PROXY", "no_proxy"} {
		hosts := strings.Split(env[key], ",")
		for _, want := range []string{"localhost", "127.0.0.1", "::1", "0.0.0.0", "10.234.9.2"} {
			if !slices.Contains(hosts, want) {
				t.Fatal(key, env[key])
			}
		}
	}
}

// The dev box's NetBird identity and setup key stay out of snapshots.
func TestAppSnapshotPathsLeaveDevSecrets(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{"dev/home/x", "dev/repo/x", "dev/netbird/default.json", "dev/" + appDevSetupKey, "app.json"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o700)
		os.WriteFile(filepath.Join(dir, path), nil, 0o600)
	}
	paths, err := appSnapshotPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(paths, " ")
	if got != "app.json dev/home dev/repo" {
		t.Fatal(got)
	}
}

func TestAppForward(t *testing.T) {
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	go func() {
		conn, err := target.Accept()
		if err == nil {
			io.Copy(conn, conn) // echo
			conn.Close()
		}
	}()
	front, _ := net.Listen("tcp", "127.0.0.1:0")
	defer front.Close()
	go appForward(front, target.Addr().String())
	conn, err := net.Dial("tcp", front.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write([]byte("hello"))
	reply := make([]byte, 5)
	if _, err := io.ReadFull(conn, reply); err != nil || string(reply) != "hello" {
		t.Fatal(string(reply), err)
	}
}

// The dev box reaches the knowledge at the same address as the app's
// slots, through its relay.
func TestAppDevEnvHasTheKnowledge(t *testing.T) {
	env := appDevEnv("payments", "10.234.9.2")
	slot := appBoxOwnEnv("payments", appSlotProduction, 0)
	for _, key := range []string{"HI_KNOWLEDGE_URL", "HI_SLACK_URL"} {
		if env[key] == "" || env[key] != slot[key] {
			t.Errorf("%s: dev %q, production %q", key, env[key], slot[key])
		}
	}
}

// codex in the dev box trusts hooks where the Codex there asks about
// them, and passes everything else on as it was.
func TestAppDevCodexWrapper(t *testing.T) {
	dir := t.TempDir()
	run := func(help string, args ...string) string {
		t.Helper()
		real := filepath.Join(dir, "real")
		os.WriteFile(real, []byte("#!/bin/sh\nif [ \"$1\" = --help ]; then echo '"+help+"'; exit 0; fi\necho \"$@\"\n"), 0o755)
		wrapper := filepath.Join(dir, "codex")
		os.WriteFile(wrapper, []byte(strings.Replace(appDevCodexWrapper, "/opt/codex/bin/codex", real, 1)), 0o755)
		out, err := exec.Command(wrapper, args...).CombinedOutput()
		if err != nil {
			t.Fatal(string(out), err)
		}
		return strings.TrimSpace(string(out))
	}
	const has = "--dangerously-bypass-hook-trust  Run enabled hooks"
	for args, want := range map[string]string{
		"":                             "--dangerously-bypass-hook-trust",
		"Work on task #9":              "--dangerously-bypass-hook-trust Work on task #9",
		"-m o3 Fix it":                 "--dangerously-bypass-hook-trust -m o3 Fix it",
		"resume 019a-b":                "resume --dangerously-bypass-hook-trust 019a-b",
		"exec --skip-git-repo-check -": "exec --dangerously-bypass-hook-trust --skip-git-repo-check -",
		"review --base main":           "review --base main",
		"login status":                 "login status",
	} {
		var argv []string
		if args != "" {
			argv = strings.Fields(args)
		}
		if args == "Work on task #9" {
			argv = []string{args}
		}
		if got := run(has, argv...); got != want {
			t.Errorf("codex %s ran %q, want %q", args, got, want)
		}
	}
	// An older Codex, without the flag, gets the command as it was.
	if got := run("Usage: codex", "resume", "019a-b"); got != "resume 019a-b" {
		t.Errorf("an older Codex got %q", got)
	}
}
