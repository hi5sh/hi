package cli

import (
	"bytes"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newAppKeysTest(t *testing.T) {
	t.Helper()
	setupAppTest(t)
	saved := appCheckOpenRouterKey
	appCheckOpenRouterKey = func(key string) error {
		if key == "sk-or-bad" {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	t.Cleanup(func() { appCheckOpenRouterKey = saved })
	file := filepath.Join(t.TempDir(), "app.json")
	writeSkillTestFile(t, file, `{"purpose": "x", "channel": "C07PAYMENTS", "owners": ["U07OWNER1"]}`, 0o600)
	t.Setenv("HI_APP_SLACK_BOT_TOKEN", "xoxb-bot")
	t.Setenv("HI_APP_SLACK_APP_TOKEN", "xapp-app")
	t.Setenv("HI_APP_OPENROUTER_API_KEY", "sk-or-team")
	if err := appNew([]string{"payments", "--from", file}, strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestAppKey(t *testing.T) {
	newAppKeysTest(t)
	if secrets, _ := loadAppSecrets("payments"); secrets.OpenRouterAPIKey != "sk-or-team" {
		t.Fatalf("hi app new --from keeps the app's key: %+v", secrets)
	}
	if key, _ := appOpenRouterKey("payments"); key != "sk-or-team" {
		t.Fatal(key)
	}
	keys := filepath.Join(appKeysDir("payments"), "openrouter.env")

	// Back to this machine's key.
	var out bytes.Buffer
	if err := appKey([]string{"payments", "openrouter", "--unset"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if key, _ := appOpenRouterKey("payments"); key != "sk-or-real" || fileExists(keys) {
		t.Fatal(key, fileExists(keys))
	}
	// A key OpenRouter refuses isn't kept.
	if err := appKey([]string{"payments", "openrouter"}, strings.NewReader("sk-or-bad\n"), &out); err == nil {
		t.Fatal("a refused key was kept")
	}
	if err := appKey([]string{"payments", "openrouter"}, strings.NewReader("sk-or-new\n"), &out); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(keys)
	if string(data) != "OPENROUTER_API_KEY=sk-or-new\n" || strings.Contains(out.String(), "sk-or-new") {
		t.Fatalf("%q %q", data, out.String())
	}
	if err := appKey([]string{"payments", "anthropic"}, strings.NewReader(""), &out); err == nil {
		t.Fatal("only openrouter")
	}
}

func TestAppKeySlack(t *testing.T) {
	newAppKeysTest(t)
	// An app from before the server's Slack app, with one of its own.
	config, _ := loadApp("payments")
	config.Slack, config.OpsChannel = "", ""
	if err := saveApp(config); err != nil {
		t.Fatal(err)
	}
	if err := updateAppSecretsFile("payments", func(secrets *appSecrets) error {
		secrets.SlackBotToken, secrets.SlackAppToken = "xoxb-bot", "xapp-app"
		return nil
	}, false); err != nil {
		t.Fatal(err)
	}
	saved := appSystemctl
	appSystemctl = func(args ...string) (string, error) { return "inactive", nil }
	defer func() { appSystemctl = saved }()
	before, _ := loadAppSecrets("payments")
	var out bytes.Buffer
	// A token that isn't a bot token isn't taken.
	if err := appKey([]string{"payments", "slack"}, strings.NewReader("\nxapp-wrong\n"), &out); err == nil || !strings.Contains(err.Error(), "starts with xoxb-") {
		t.Fatal(err)
	}
	// Enter keeps the app token, asked first.
	if err := appKey([]string{"payments", "slack"}, strings.NewReader("\nxoxb-new-bot\n"), &out); err != nil {
		t.Fatal(err, out.String())
	}
	after, _ := loadAppSecrets("payments")
	if after.SlackBotToken != "xoxb-new-bot" || after.SlackAppToken != before.SlackAppToken ||
		!strings.Contains(out.String(), "hi app up payments") || strings.Contains(out.String(), "xoxb-new-bot") {
		t.Fatalf("%+v %q", after, out.String())
	}
	out.Reset()
	if err := appKey([]string{"payments", "slack"}, strings.NewReader("\n\n"), &out); err != nil || !strings.Contains(out.String(), "Nothing changed") {
		t.Fatal(err, out.String())
	}
	// Slack refusing it, in the end, changes nothing.
	saved2 := appSlack
	appSlack = fakeAppSlack{badBot: true}
	defer func() { appSlack = saved2 }()
	if err := appKey([]string{"payments", "slack"}, strings.NewReader("\nxoxb-refused\n"), &out); err == nil {
		t.Fatal("a refused token was taken")
	}
	if kept, _ := loadAppSecrets("payments"); kept.SlackBotToken != "xoxb-new-bot" {
		t.Fatal(kept.SlackBotToken)
	}
}

func TestAppEnv(t *testing.T) {
	newAppKeysTest(t)
	var out bytes.Buffer
	if err := appEnv([]string{"payments"}, strings.NewReader(""), &out); err != nil || !strings.Contains(out.String(), "no settings") {
		t.Fatal(err, out.String())
	}
	before := appSettingsStamp("payments")
	// KEY alone asks for the value.
	if err := appEnv([]string{"payments", "WEATHER_API_KEY=w-123", "MAPS_KEY"}, strings.NewReader("m-456\n"), &out); err != nil {
		t.Fatal(err)
	}
	secrets, _ := loadAppSecrets("payments")
	if secrets.Env["WEATHER_API_KEY"] != "w-123" || secrets.Env["MAPS_KEY"] != "m-456" || secrets.OpenRouterAPIKey != "sk-or-team" {
		t.Fatalf("%+v", secrets)
	}
	// They reach the boxes' settings files; nothing restarts unless the
	// app asked to (on_settings_change).
	if appSettingsStamp("payments") != before {
		t.Fatal("new settings restart the app's boxes, which didn't ask for it")
	}
	if !strings.Contains(out.String(), "with no restart") {
		t.Fatal(out.String())
	}
	if err := appEnv([]string{"payments", "--on-change", "restart"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	restartStamp := appSettingsStamp("payments")
	appEnv([]string{"payments", "MAPS_KEY=m-789"}, strings.NewReader(""), &out)
	if appSettingsStamp("payments") == restartStamp {
		t.Fatal("new settings don't change the stamp of an app that asked to restart")
	}
	out.Reset()
	for _, mode := range []string{"SIGHUP", "signal SIGUSR1", "files"} {
		if err := appEnv([]string{"payments", "--on-change", mode}, strings.NewReader(""), &out); err != nil {
			t.Fatal(mode, err)
		}
	}
	if config, _ := loadApp("payments"); config.OnSettingsChange != "" || !strings.Contains(out.String(), "sends the app SIGHUP") {
		t.Fatal(config.OnSettingsChange, out.String())
	}
	for _, bad := range []string{"SIGKILL", "reboot", ""} {
		if err := appEnv([]string{"payments", "--on-change", bad}, strings.NewReader(""), &out); err == nil && bad != "" {
			t.Errorf("--on-change %q was taken", bad)
		}
	}
	// The list has names, never values.
	out.Reset()
	appEnv([]string{"payments"}, strings.NewReader(""), &out)
	if !strings.Contains(out.String(), "MAPS_KEY, WEATHER_API_KEY") || strings.Contains(out.String(), "w-123") {
		t.Fatal(out.String())
	}
	for _, bad := range []string{"PORT=1", "OPENROUTER_API_KEY=x", "1X=y", "A-B=c", "MULTI=a\nb"} {
		if err := appEnv([]string{"payments", bad}, strings.NewReader(""), &out); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	if err := appEnv([]string{"payments", "--unset", "MAPS_KEY"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if err := appEnv([]string{"payments", "--unset", "MAPS_KEY"}, strings.NewReader(""), &out); err == nil {
		t.Fatal("removing a setting that isn't there")
	}

	// The app's box gets the settings, the models, and its address, with
	// the placeholder for a key; the engine is given none of the settings.
	env := appBoxEnv("payments", appSlotPreview, 8080)
	if env["WEATHER_API_KEY"] != "w-123" || env["MAPS_KEY"] != "" || env["PORT"] != "8080" || env["OPENROUTER_API_KEY"] != boxClaudePlacehold ||
		env["OPENROUTER_BASE_URL"] != "http://127.0.0.1:3129/api/v1" || env["HI_PUBLIC_URL_FILE"] != appBoxAddressFile {
		t.Fatalf("%v", env)
	}
	for _, value := range env {
		if strings.Contains(value, "sk-or") {
			t.Fatalf("the app's box gets the key: %v", env)
		}
	}
	own := appBoxOwnEnv("payments", appSlotPreview, 8080)
	if _, ok := own["WEATHER_API_KEY"]; ok || own["PORT"] != "8080" || own[appSettingsDirEnv] != appBoxSettingsDir {
		t.Fatalf("the engine is given %v", own)
	}
	file, err := writeAppEnvFile("payments", own)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(file)
	if data, _ := os.ReadFile(file); strings.Contains(string(data), "w-123") {
		t.Fatal("a setting's value is in the engine's env file:", string(data))
	}
	// The settings are files in the runtime folder, one a name and all of
	// them in settings.env, readable by hi alone.
	dir, changed, err := writeAppSlotSettings("payments", appSlotPreview)
	if err != nil || !changed {
		t.Fatal(err, changed)
	}
	if !strings.HasPrefix(dir, os.Getenv("XDG_RUNTIME_DIR")) {
		t.Fatalf("the settings are in %s, not in memory", dir)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "settings", "WEATHER_API_KEY"))
	info, _ := os.Stat(filepath.Join(dir, "settings", "WEATHER_API_KEY"))
	envText, _ := os.ReadFile(filepath.Join(dir, "settings.env"))
	if string(data) != "w-123" || info.Mode().Perm() != 0o400 || !strings.Contains(string(envText), "WEATHER_API_KEY=w-123\n") {
		t.Fatal(string(data), info.Mode(), string(envText))
	}
	if _, changed, _ := writeAppSlotSettings("payments", appSlotPreview); changed {
		t.Fatal("the same settings were written again")
	}
	appEnv([]string{"payments", "--unset", "WEATHER_API_KEY"}, strings.NewReader(""), &out)
	if _, changed, _ := writeAppSlotSettings("payments", appSlotPreview); !changed {
		t.Fatal("a removed setting didn't change the folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "settings", "WEATHER_API_KEY")); err == nil {
		t.Fatal("a removed setting's file is still there")
	}
	// In the box: the app's environment gets them, hi's own names first.
	box := t.TempDir()
	os.WriteFile(filepath.Join(box, "MAPS_KEY"), []byte("new"), 0o400)
	os.WriteFile(filepath.Join(box, "PORT"), []byte("1"), 0o400)
	os.WriteFile(filepath.Join(box, ".MAPS_KEY.tmp-1"), []byte("half"), 0o400)
	merged := strings.Join(boxEnvWithSettings([]string{"MAPS_KEY=old", "PORT=8080", "A=b"}, box), "\n")
	if merged != "PORT=8080\nA=b\nMAPS_KEY=new" {
		t.Fatalf("%q", merged)
	}
}

func TestOnSettingsChange(t *testing.T) {
	for text, want := range map[string]string{"": "/", "files": "/", "restart": "restart/", "SIGHUP": "signal/SIGHUP",
		"signal SIGUSR2": "signal/SIGUSR2", "hup": "signal/SIGHUP"} {
		kind, signal, err := appOnSettingsChange(text)
		if err != nil || kind+"/"+signal != want {
			t.Errorf("%q: %s/%s %v", text, kind, signal, err)
		}
	}
	for _, bad := range []string{"SIGKILL", "SIGTERM", "stop"} {
		if _, _, err := appOnSettingsChange(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}

// A change reaches a running box's settings files within the broker's
// minute; an app that asked for a signal gets it, once.
func TestSettingsSync(t *testing.T) {
	newAppKeysTest(t)
	var out bytes.Buffer
	b := &appBroker{team: "payments"}
	var signalled []string
	b.running = func(string) bool { return true }
	b.signalBox = func(container, signal string) error {
		signalled = append(signalled, container+" "+signal)
		return nil
	}
	saveAppSlot("payments", appPreview{Slot: appSlotProduction, Container: "hi-app-payments-production-1"})
	appEnv([]string{"payments", "--on-change", "SIGHUP"}, strings.NewReader(""), &out)
	appEnv([]string{"payments", "--production", "MARKET_KEY=k-1"}, strings.NewReader(""), &out)
	b.syncSettings(io.Discard)
	b.syncSettings(io.Discard)
	dir := appSlotSettingsDir("payments", appSlotProduction)
	if data, _ := os.ReadFile(filepath.Join(dir, "settings", "MARKET_KEY")); string(data) != "k-1" {
		t.Fatalf("%q", data)
	}
	if len(signalled) != 1 || signalled[0] != "hi-app-payments-production-1 SIGHUP" {
		t.Fatal(signalled)
	}
	// The files an older hi kept on disk go once no box mounts them.
	old := appSlotFilesDir("payments", appSlotProduction)
	os.MkdirAll(old, 0o700)
	os.WriteFile(filepath.Join(old, "MONGODB_CERT"), []byte("key"), 0o600)
	saved := appBoxMounts
	defer func() { appBoxMounts = saved }()
	appBoxMounts = func(b *appBroker, container string) (string, error) { return old + "\n", nil }
	b.syncSettings(io.Discard)
	if _, err := os.Stat(old); err != nil {
		t.Fatal("files a running box mounts were removed")
	}
	appBoxMounts = func(b *appBroker, container string) (string, error) { return dir + "\n", nil }
	b.syncSettings(io.Discard)
	if _, err := os.Stat(old); err == nil {
		t.Fatal("the files on disk stayed")
	}
}

// A file setting, such as a certificate with its key: hi keeps it, and
// the app's box gets it read-only, with its path in the variable.
func TestAppEnvFile(t *testing.T) {
	newAppKeysTest(t)
	pem := "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n-----BEGIN PRIVATE KEY-----\nMIIE\n-----END PRIVATE KEY-----\n"
	cert := filepath.Join(t.TempDir(), "user-X509-cert.pem")
	os.WriteFile(cert, []byte(pem), 0o600)
	var out bytes.Buffer
	before := appSettingsStamp("payments")
	if err := appEnv([]string{"payments", "--file", "MONGODB_CERT=" + cert, "MONGODB_URI=mongodb+srv://db.example.com/"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "$MONGODB_CERT is /hi-files/MONGODB_CERT") || strings.Contains(out.String(), "MIIB") {
		t.Fatal(out.String())
	}
	if appSettingsStamp("payments") != before {
		t.Fatal("a new file restarts the app's boxes, which didn't ask for it")
	}
	out.Reset()
	appEnv([]string{"payments"}, strings.NewReader(""), &out)
	if !strings.Contains(out.String(), "MONGODB_CERT (a file), MONGODB_URI") {
		t.Fatal(out.String())
	}
	// A name is a value or a file; the file must be one, and small.
	big := filepath.Join(t.TempDir(), "big")
	os.WriteFile(big, make([]byte, appFileSettingMax+1), 0o600)
	for _, bad := range [][]string{{"MONGODB_CERT=x"}, {"--file", "MONGODB_URI=" + cert}, {"--file", "PORT=" + cert},
		{"--file", "X=" + big}, {"--file", "X=" + filepath.Dir(cert)}, {"--file", "X"}, {"--file"}} {
		if err := appEnv(append([]string{"payments"}, bad...), strings.NewReader(""), &out); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	// The preview gets its own, a test database's; production keeps it.
	test := filepath.Join(t.TempDir(), "test.pem")
	os.WriteFile(test, []byte("the preview's"), 0o600)
	if err := appEnv([]string{"payments", "--preview", "--file", "MONGODB_CERT=" + test}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	for slot, want := range map[string]string{appSlotPreview: "the preview's", appSlotProduction: pem} {
		env := appBoxEnv("payments", slot, 8080)
		if env["MONGODB_CERT"] != "/hi-files/MONGODB_CERT" {
			t.Fatalf("%s: %v", slot, env)
		}
		dir, err := writeAppFiles("payments", slot)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(filepath.Join(dir, "MONGODB_CERT"))
		info, _ := os.Stat(filepath.Join(dir, "MONGODB_CERT"))
		if string(data) != want || info.Mode().Perm() != 0o400 {
			t.Fatalf("%s: %q %v", slot, data, info.Mode())
		}
		file, _ := writeAppEnvFile("payments", appBoxOwnEnv("payments", slot, 8080))
		envText, _ := os.ReadFile(file)
		os.Remove(file)
		if strings.Contains(string(envText), "MIIB") || strings.Contains(string(envText), "the preview's") {
			t.Fatal("a file's content is in the environment")
		}
	}
	// The agents' preview values don't overwrite an owner's file.
	b := &appBroker{team: "payments"}
	if _, err := b.devSetting(appDevSettingRequest{Key: "MONGODB_CERT", Value: "x"}); err == nil {
		t.Fatal("an agent replaced a file with a value")
	}
	// Removed, it's gone from the box's folder at its next start.
	if err := appEnv([]string{"payments", "--unset", "MONGODB_CERT"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	dir, _ := writeAppFiles("payments", appSlotProduction)
	if _, err := os.Stat(filepath.Join(dir, "MONGODB_CERT")); err == nil {
		t.Fatal("a removed file is still there")
	}
	if env := appBoxEnv("payments", appSlotProduction, 8080); env["MONGODB_CERT"] != "" {
		t.Fatal(env)
	}
}

// The dev box gets its own settings and none of the app's, so its agents
// never hold production's keys.
func TestAppEnvDev(t *testing.T) {
	newAppKeysTest(t)
	prod := filepath.Join(t.TempDir(), "prod.pem")
	dev := filepath.Join(t.TempDir(), "dev.pem")
	os.WriteFile(prod, []byte("production's key"), 0o600)
	os.WriteFile(dev, []byte("the test database's key"), 0o600)
	var out bytes.Buffer
	before := appSettingsStamp("payments")
	for _, args := range [][]string{
		{"--file", "MONGODB_CERT=" + prod, "MONGODB_URI=mongodb+srv://prod.example.com/"},
		{"--dev", "--file", "MONGODB_CERT=" + dev, "MONGODB_URI=mongodb+srv://test.example.com/"},
		{"--dev", "DEBUG=1"},
	} {
		out.Reset()
		if err := appEnv(append([]string{"payments"}, args...), strings.NewReader(""), &out); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(out.String(), "dev box gets its own DEBUG") || !strings.Contains(out.String(), "hi app dev payments restart") {
		t.Fatal(out.String())
	}
	got := appTestDevSettings("payments")
	if got["MONGODB_CERT"] != "/hi-files/MONGODB_CERT" || got["MONGODB_URI"] != "mongodb+srv://test.example.com/" || got["DEBUG"] != "1" || len(got) != 3 {
		t.Fatal(got)
	}
	dir, err := writeAppFiles("payments", appSlotDev)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "MONGODB_CERT")); string(data) != "the test database's key" {
		t.Fatalf("%q", data)
	}
	// The app's boxes keep their own; the dev box's don't restart them.
	if env := appBoxEnv("payments", appSlotProduction, 8080); env["MONGODB_URI"] != "mongodb+srv://prod.example.com/" || env["DEBUG"] != "" {
		t.Fatal(env)
	}
	secrets, _ := loadAppSecrets("payments")
	secrets.EnvDev, secrets.FilesDev = nil, nil
	saveAppSecrets("payments", secrets)
	afterApp := appSettingsStamp("payments")
	appEnv([]string{"payments", "--dev", "DEBUG=2"}, strings.NewReader(""), &out)
	if appSettingsStamp("payments") != afterApp || afterApp != before {
		t.Fatal("settings restart production, which didn't ask for it")
	}
	appEnv([]string{"payments", "--dev", "--file", "MONGODB_CERT=" + dev}, strings.NewReader(""), &out)
	out.Reset()
	appEnv([]string{"payments"}, strings.NewReader(""), &out)
	if !strings.Contains(out.String(), "DEBUG (the dev box only)") || !strings.Contains(out.String(), "MONGODB_CERT (a file, the dev box has its own)") {
		t.Fatal(out.String())
	}
	// --dev --unset takes the dev box's alone; --unset takes it everywhere.
	appEnv([]string{"payments", "--dev", "--unset", "MONGODB_CERT"}, strings.NewReader(""), &out)
	if s, _ := loadAppSecrets("payments"); s.FilesDev["MONGODB_CERT"] != "" || s.Files["MONGODB_CERT"] == "" {
		t.Fatal(s.FilesDev, s.Files)
	}
	appEnv([]string{"payments", "--dev", "--file", "MONGODB_CERT=" + dev}, strings.NewReader(""), &out)
	appEnv([]string{"payments", "--unset", "MONGODB_CERT"}, strings.NewReader(""), &out)
	if s, _ := loadAppSecrets("payments"); len(s.FilesDev)+len(s.Files) != 0 {
		t.Fatal(s.FilesDev, s.Files)
	}
}

func TestAppModelsProxy(t *testing.T) {
	newAppKeysTest(t)
	var seen []string
	openrouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+" "+r.Header.Get("Authorization"))
		io.WriteString(w, "ok")
	}))
	defer openrouter.Close()
	proxy := httptest.NewServer(newAppModelsProxy("payments", openrouter.URL, appSlotProduction))
	defer proxy.Close()
	ask := func(path string) int {
		request, _ := http.NewRequest("POST", proxy.URL+path, strings.NewReader("{}"))
		request.Header.Set("Authorization", "Bearer "+boxClaudePlacehold)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	if ask("/api/v1/chat/completions") != 200 {
		t.Fatal(seen)
	}
	// The machine's key once the team's is removed, without a restart.
	appKey([]string{"payments", "openrouter", "--unset"}, strings.NewReader(""), io.Discard)
	ask("/api/v1/images")
	if ask("/elsewhere") != http.StatusNotFound {
		t.Fatal("only OpenRouter's API")
	}
	if strings.Join(seen, "\n") != "/api/v1/chat/completions Bearer sk-or-team\n/api/v1/images Bearer sk-or-real" {
		t.Fatal(seen)
	}
}

func TestBoxOpenRouterInjectorAppKeyFirst(t *testing.T) {
	dir := t.TempDir()
	team, hermes := filepath.Join(dir, "team.env"), filepath.Join(dir, "hermes.env")
	writeSkillTestFile(t, hermes, "OPENROUTER_API_KEY=sk-or-machine\n", 0o600)
	var keys []string
	openrouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Authorization"))
	}))
	defer openrouter.Close()
	var logged bytes.Buffer
	injector := httptest.NewServer(newBoxOpenRouterInjector(team+","+hermes, openrouter.URL, &boxNetworkLog{file: &logged}))
	defer injector.Close()
	call := func() {
		request, _ := http.NewRequest("POST", injector.URL+"/api/v1/chat/completions", nil)
		request.Header.Set("Authorization", "Bearer "+boxClaudePlacehold)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
	}
	call()
	writeSkillTestFile(t, team, "OPENROUTER_API_KEY=sk-or-team\n", 0o600)
	call()
	if strings.Join(keys, ",") != "Bearer sk-or-machine,Bearer sk-or-team" {
		t.Fatal(keys)
	}
}

func TestRunAppRelaysModels(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "models.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "models "+r.URL.Path) })}
	go server.Serve(listener)
	defer server.Close()
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	port := strconv.Itoa(free.Addr().(*net.TCPAddr).Port)
	free.Close()

	done := make(chan int, 1)
	go func() { done <- runAppFirst([]string{socket, port, "sleep 3; exit 3"}, io.Discard) }()
	var body []byte
	for start := time.Now(); time.Since(start) < 2*time.Second; time.Sleep(50 * time.Millisecond) {
		response, err := http.Get("http://127.0.0.1:" + port + "/api/v1/models")
		if err == nil {
			body, _ = io.ReadAll(response.Body)
			response.Body.Close()
			break
		}
	}
	if string(body) != "models /api/v1/models" {
		t.Fatalf("%q", body)
	}
	if code := <-done; code != 3 {
		t.Fatal("the app's exit status:", code)
	}
}

// An app with a key of its own doesn't need this machine's: hi app new and
// hi app up check the app's key, and only refuse when there is none at all.
func TestAppWithItsOwnKeyNeedsNoMachineKey(t *testing.T) {
	setupAppTest(t)
	saved := appCheckOpenRouterKey
	appCheckOpenRouterKey = func(string) error { return nil }
	t.Cleanup(func() { appCheckOpenRouterKey = saved })
	writeSkillTestFile(t, hermesEnvPath(), "SLACK_BOT_TOKEN=x\n", 0o600) // Hermes here has no OpenRouter key
	file := filepath.Join(t.TempDir(), "app.json")
	writeSkillTestFile(t, file, `{"purpose": "x", "channel": "C07PAYMENTS", "owners": ["U07OWNER1"]}`, 0o600)
	t.Setenv("HI_APP_SLACK_BOT_TOKEN", "xoxb-bot")
	t.Setenv("HI_APP_SLACK_APP_TOKEN", "xapp-app")
	t.Setenv("HI_APP_OPENROUTER_API_KEY", "")
	err := appNew([]string{"orders", "--from", file}, strings.NewReader(""), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "the app has no OpenRouter key") || !strings.Contains(err.Error(), "hi app key orders openrouter") {
		t.Fatalf("no key anywhere: %v", err)
	}
	t.Setenv("HI_APP_OPENROUTER_API_KEY", "sk-or-own")
	if err := appNew([]string{"payments", "--from", file}, strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := appHasOpenRouterKey("payments"); err != nil {
		t.Fatal(err)
	}
	saveAppSecrets("payments", appSecrets{})
	if err := appHasOpenRouterKey("payments"); err == nil {
		t.Fatal("up with no key anywhere")
	}
}

// A command that loaded the secrets, then waited at a prompt, writes only
// what it changed: the service's ChatGPT refresh meanwhile stays.
func TestAppSecretsKeepWhatChangedMeanwhile(t *testing.T) {
	setupAppTest(t)
	newAppTestBroker(t)
	saveAppSecrets("payments", appSecrets{SlackBotToken: "xoxb-1", ChatGPT: &appChatGPTGrant{RefreshToken: "rt-old"}})
	stale, err := loadAppSecrets("payments")
	if err != nil {
		t.Fatal(err)
	}
	// The service refreshes the grant while the command waits.
	updateAppSecrets("payments", func(s *appSecrets) error {
		s.ChatGPT = &appChatGPTGrant{RefreshToken: "rt-new"}
		return nil
	})
	stale.OpenRouterAPIKey = "sk-or-new"
	if err := saveAppSecrets("payments", stale); err != nil {
		t.Fatal(err)
	}
	now, _ := loadAppSecrets("payments")
	if now.ChatGPT == nil || now.ChatGPT.RefreshToken != "rt-new" || now.OpenRouterAPIKey != "sk-or-new" || now.SlackBotToken != "xoxb-server" {
		t.Fatalf("secrets: %+v %+v", now, now.ChatGPT)
	}
}

// app.json is never left empty: a value JSON can't hold is refused.
func TestAppSaveRefusesWhatJSONCantHold(t *testing.T) {
	setupAppTest(t)
	newAppTestBroker(t)
	config, err := loadApp("payments")
	if err != nil {
		t.Fatal(err)
	}
	config.PreviewModelUSD = math.Inf(1)
	if err := saveApp(config); err == nil {
		t.Fatal("saved inf")
	}
	if _, err := loadApp("payments"); err != nil {
		t.Fatalf("app.json after: %v", err)
	}
}
