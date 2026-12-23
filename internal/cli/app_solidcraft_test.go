package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// setupSolidcraftTest serves a small archive as SolidCraft's release, for
// a machine with no copy, and counts the downloads.
func setupSolidcraftTest(t *testing.T) *int {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	var archive bytes.Buffer
	zipped := gzip.NewWriter(&archive)
	files := tar.NewWriter(zipped)
	folder := "solidcraft-cli-" + solidcraftVersion + "-linux-x/"
	files.WriteHeader(&tar.Header{Name: folder, Typeflag: tar.TypeDir, Mode: 0o755})
	for name, text := range map[string]string{"solidcraft-cli": "the program", "LICENSE-MIT": "MIT"} {
		files.WriteHeader(&tar.Header{Name: folder + name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(text))})
		files.Write([]byte(text))
	}
	files.WriteHeader(&tar.Header{Name: folder + "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	files.Close()
	zipped.Close()
	var editor bytes.Buffer
	web := zip.NewWriter(&editor)
	web.Create("solidcraft-web-x/fonts/")
	for name, text := range solidcraftTestWeb {
		file, _ := web.Create("solidcraft-web-x/" + name)
		io.WriteString(file, text)
	}
	web.Close()
	downloads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downloads++
		switch r.URL.Path {
		case "/v" + solidcraftVersion + "/solidcraft-cli-" + solidcraftVersion + "-linux-x.tar.gz":
			w.Write(archive.Bytes())
		case "/v" + solidcraftVersion + "/solidcraft-web-" + solidcraftVersion + ".zip":
			w.Write(editor.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	sum, webSum := sha256.Sum256(archive.Bytes()), sha256.Sum256(editor.Bytes())
	archives, releases, editorSum := solidcraftArchives, solidcraftReleases, solidcraftWebSum
	solidcraftWebSum = hex.EncodeToString(webSum[:])
	solidcraftArchives = map[string]solidcraftArchive{runtime.GOARCH: {"x", hex.EncodeToString(sum[:])}}
	solidcraftReleases = server.URL
	t.Cleanup(func() { solidcraftArchives, solidcraftReleases, solidcraftWebSum = archives, releases, editorSum })
	return &downloads
}

// solidcraftTestWeb is a small web app, in the shape of SolidCraft's.
var solidcraftTestWeb = map[string]string{
	"index.html": "<head></head>" + strings.Repeat("the editor ", 100),
	"sw.js":      "// the worker",
	"solidcraft-web-0123456789abcdef_bg.wasm": strings.Repeat("wasm", 5000),
	"fonts/noto/a.ttf":                        "a font",
}

func TestServerSolidcraft(t *testing.T) {
	setupAppTest(t)
	downloads := setupSolidcraftTest(t)
	os.MkdirAll(appDir("payments"), 0o700)
	if err := saveApp(testAppConfig()); err != nil {
		t.Fatal(err)
	}
	stamp := appSettingsStamp("payments")
	if appSolidcraftMount() != nil || appSolidcraftEnv() != nil || appBoxOwnEnv("payments", appSlotProduction, 8080)["SOLIDCRAFT_CLI"] != "" {
		t.Fatal("the boxes have it before it is on")
	}
	var out strings.Builder
	if err := serverSolidcraftCommand(nil, &out); err != nil || !strings.Contains(out.String(), "SolidCraft is off") {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err := serverSolidcraftCommand([]string{"on"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SolidCraft is on: " + solidcraftVersion, "hi app dev payments restart", "Its editor is at /__hi/cad/"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in %s", want, out.String())
		}
	}
	home := filepath.Join(solidcraftHome(), solidcraftVersion)
	if info, err := os.Stat(filepath.Join(home, "solidcraft-cli")); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatal("the program can't be run:", err)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 3 {
		t.Fatalf("more than the program, its licence, and the editor: %v", entries)
	}
	if got := strings.Join(appSolidcraftMount(), " "); got != "-v "+home+":/opt/solidcraft:ro" {
		t.Fatal(got)
	}
	for _, env := range []map[string]string{appBoxOwnEnv("payments", appSlotProduction, 8080), appDevEnv("payments", "10.0.0.2")} {
		if env["SOLIDCRAFT_CLI"] != "/opt/solidcraft/solidcraft-cli" || env["SOLIDCRAFT_NO_DOWNLOAD"] != "1" {
			t.Fatal(env)
		}
		for key := range appSolidcraftEnv() {
			if !appBoxEnvReserved[key] {
				t.Errorf("an app's own setting could replace %s", key)
			}
		}
	}
	// The running boxes move to one that has it.
	if appSettingsStamp("payments") == stamp {
		t.Fatal("the running boxes stay without it")
	}
	// Once on, nothing is downloaded or said again.
	out.Reset()
	if err := serverSolidcraftCommand([]string{"on"}, &out); err != nil || *downloads != 2 || strings.Contains(out.String(), "restart") {
		t.Fatal(err, *downloads, out.String())
	}
	if err := serverSolidcraftCommand([]string{"off"}, io.Discard); err != nil || appSolidcraftMount() != nil || appSettingsStamp("payments") != stamp {
		t.Fatal("still in the boxes after off", err)
	}
	if err := serverSolidcraftCommand([]string{"maybe"}, io.Discard); err == nil {
		t.Fatal("no usage error")
	}
}

func TestAdminSolidcraft(t *testing.T) {
	a := setupAdminTest(t)
	setupSolidcraftTest(t)
	cookie := a.signIn(t, "Olga")
	var state adminStateView
	if a.get(t, cookie, "/api/state", &state); state.SolidCraft != (solidcraftView{Pinned: solidcraftVersion}) {
		t.Fatalf("before it is on: %+v", state.SolidCraft)
	}
	for on, word := range map[bool]string{true: "on", false: "off"} {
		var job adminJob
		if code := a.post(t, cookie, "/api/solidcraft", map[string]bool{"on": on}, &job); code != http.StatusOK || strings.Join(job.Args, " ") != "server solidcraft "+word || job.By != "Olga" {
			t.Fatalf("turn it %s: %d %+v", word, code, job)
		}
	}
	if err := serverSolidcraftCommand([]string{"on"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if a.get(t, cookie, "/api/state", &state); state.SolidCraft != (solidcraftView{On: true, Version: solidcraftVersion, Pinned: solidcraftVersion}) {
		t.Fatalf("when it is on: %+v", state.SolidCraft)
	}
}

func TestSolidcraftRefusesAnotherFile(t *testing.T) {
	setupAppTest(t)
	setupSolidcraftTest(t)
	solidcraftArchives = map[string]solidcraftArchive{runtime.GOARCH: {"x", strings.Repeat("0", 64)}}
	err := serverSolidcraftCommand([]string{"on"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "isn't the file hi knows") {
		t.Fatal(err)
	}
	if loadAppsSettings().SolidCraft || len(solidcraftKept()) > 0 || fileExists(filepath.Join(solidcraftHome(), ".part")) {
		t.Fatal("something of it stayed")
	}
}

// A new hi pins another version: the boxes keep the old copy until the
// new one is here, and only the copy before it stays.
func TestSolidcraftFollowsHi(t *testing.T) {
	setupAppTest(t)
	setupSolidcraftTest(t)
	for i, version := range []string{"0.1.0", "0.2.0"} {
		dir := filepath.Join(solidcraftHome(), version)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "solidcraft-cli"), nil, 0o755)
		at := time.Now().Add(time.Duration(i-5) * time.Hour)
		os.Chtimes(dir, at, at)
	}
	settings := loadAppsSettings()
	settings.SolidCraft = true
	saveAppsSettings(settings)
	if solidcraftInUse() != "0.2.0" {
		t.Fatal(solidcraftInUse())
	}
	releases := solidcraftReleases
	solidcraftReleases += "/gone"
	var said strings.Builder
	appKeepSolidcraft(&said)
	if solidcraftInUse() != "0.2.0" || !strings.Contains(said.String(), "the apps' boxes have 0.2.0") {
		t.Fatal(solidcraftInUse(), said.String())
	}
	solidcraftReleases = releases
	if err := solidcraftInstall(context.Background(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(solidcraftKept(), " "); solidcraftInUse() != solidcraftVersion || got != solidcraftVersion+" 0.2.0" {
		t.Fatal(solidcraftInUse(), got)
	}
}

func TestSolidcraftInTheBoxesAndTheBill(t *testing.T) {
	setupAppTest(t)
	setupSolidcraftTest(t)
	b := newAppTestBroker(t)
	os.WriteFile(filepath.Join(b.repo, "Makefile"), []byte("run:\n\t./serve\n"), 0o644)
	boxGit(b.repo, "add", "-A")
	boxGit(b.repo, "commit", "-q", "-m", "app")
	saveAppVersions("payments", appVersions{Production: 1, Releases: []appRelease{{Version: 1, Commit: boxGit(b.repo, "rev-parse", "HEAD")}}})
	bill, _, err := appProductionBom("payments", appTestBomTools())
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(bill); strings.Contains(string(data), "solidcraft") {
		t.Fatal("the bill lists it while it is off")
	}
	if err := serverSolidcraftCommand([]string{"on"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	bill, _, _ = appProductionBom("payments", appTestBomTools())
	if data, _ := os.ReadFile(bill); !strings.Contains(string(data), "pkg:github/tangency-labs/solidcraft@v"+solidcraftVersion) {
		t.Fatal("the bill doesn't list it")
	}
}

// Production's box is started with it, and without it once it is off.
func TestSolidcraftIsMountedInTheApp(t *testing.T) {
	setupAppTest(t)
	setupSolidcraftTest(t)
	b := newAppTestBroker(t)
	dir := t.TempDir()
	podman, log := filepath.Join(dir, "podman"), filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\nwhile [ $# -gt 0 ]; do [ \"$1\" = --env-file ] && cat \"$2\" >> " + log + "; shift; done\n"
	os.WriteFile(podman, []byte(script), 0o755)
	t.Setenv("INVOCATION_ID", "")
	command, look := boxCommand, boxLookPath
	boxCommand = func(io.Reader, io.Writer, io.Writer, string, ...string) error { return nil }
	boxLookPath = func(name string) (string, error) {
		if name == "podman" {
			return podman, nil
		}
		return "", os.ErrNotExist
	}
	t.Cleanup(func() { boxCommand, boxLookPath = command, look })
	for _, turn := range []string{"on", "off"} {
		os.Remove(log)
		if err := serverSolidcraftCommand([]string{turn}, io.Discard); err != nil {
			t.Fatal(err)
		}
		if err := b.startApp(appSlotProduction, "hi-app-payments", dir, dir, dir, "make run", 8080, 18080); err != nil {
			t.Fatal(err)
		}
		started, _ := os.ReadFile(log)
		for _, want := range []string{solidcraftVersion + ":/opt/solidcraft:ro --env-file", "SOLIDCRAFT_CLI=/opt/solidcraft/solidcraft-cli"} {
			if strings.Contains(string(started), want) != (turn == "on") {
				t.Errorf("%s: %q: %s", turn, want, started)
			}
		}
	}
}

// The skill's code goes to the dev box beside its SKILL.md.
func TestAppDevKitWritesASkillsFiles(t *testing.T) {
	setupAppTest(t)
	home := t.TempDir()
	if err := installAppDevKit(testAppConfig(), home); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"SKILL.md", "making.md", "models.md", "solidcraft.ts", "convert.ts", "parts.ts", "design-chat.ts", "pointing.ts", "viewer.ts", "editing.md", "designs.ts", "editor.ts"} {
		want, _ := appDevSkills.ReadFile("skills/hi/app/hi-dev-3d/" + name)
		got, err := os.ReadFile(filepath.Join(home, ".claude", "skills", "hi-dev-3d", name))
		if err != nil || len(want) == 0 || !bytes.Equal(got, want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A machine that had SolidCraft before hi served its editor gets only the
// editor, and an app's address serves it as it came, the helper on or off.
func TestSolidcraftEditorOnTheAppsAddress(t *testing.T) {
	setupAppTest(t)
	downloads := setupSolidcraftTest(t)
	place := filepath.Join(solidcraftHome(), solidcraftVersion)
	os.MkdirAll(place, 0o755)
	os.WriteFile(filepath.Join(place, solidcraftProgram), []byte("kept"), 0o755)
	handler := (&appBroker{team: "payments"}).webHandler(appSlotProduction)
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		request := httptest.NewRequest("GET", path, nil)
		for i := 0; i+1 < len(header); i += 2 {
			request.Header.Set(header[i], header[i+1])
		}
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, request)
		return answer
	}
	if answer := get("/__hi/cad/"); answer.Code != http.StatusNotFound {
		t.Fatal("served while off:", answer.Code)
	}
	settings := loadAppsSettings()
	settings.SolidCraft = true
	saveAppsSettings(settings)
	if answer := get("/__hi/cad/"); answer.Code != http.StatusNotFound {
		t.Fatal("served before it is here:", answer.Code)
	}
	appKeepSolidcraft(io.Discard)
	if program, _ := os.ReadFile(filepath.Join(place, solidcraftProgram)); *downloads != 1 || string(program) != "kept" {
		t.Fatal(*downloads, "downloads, and the program is", string(program))
	}
	for name, text := range solidcraftTestWeb {
		if answer := get("/__hi/cad/" + name); answer.Code != http.StatusOK || answer.Body.String() != text || answer.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: %d %q", name, answer.Code, answer.Header())
		}
		answer := get("/__hi/cad/"+name, "Accept-Encoding", "gzip, br")
		unzipped, err := gzip.NewReader(answer.Body)
		if err != nil || answer.Header().Get("Content-Encoding") != "gzip" || answer.Header().Get("Content-Length") == "" {
			t.Fatal(name, err, answer.Header())
		}
		// The reader checks the CRC-32 and size hi wrote.
		if got, err := io.ReadAll(unzipped); err != nil || string(got) != text {
			t.Errorf("%s compressed: %v", name, err)
		}
	}
	page, program := get("/__hi/cad/"), get("/__hi/cad/solidcraft-web-0123456789abcdef_bg.wasm")
	if page.Header().Get("Content-Type") != "text/html; charset=utf-8" || page.Header().Get("Cache-Control") != "no-cache" || !strings.Contains(page.Header().Get("Content-Security-Policy"), "connect-src 'self' ") {
		t.Error(page.Header())
	}
	if program.Header().Get("Content-Type") != "application/wasm" || !strings.Contains(program.Header().Get("Cache-Control"), "immutable") {
		t.Error(program.Header())
	}
	if again := get("/__hi/cad/sw.js", "If-None-Match", page.Header().Get("ETag")); again.Code != http.StatusNotModified {
		t.Error(again.Code)
	}
	for _, path := range []string{"/__hi/cad/../../../" + solidcraftProgram, "/__hi/cad/%2e%2e/" + solidcraftProgram, "/__hi/cad/none.js", "/__hi/cad/fonts"} {
		if answer := get(path); answer.Code == http.StatusOK {
			t.Errorf("%s: %s", path, answer.Body.String())
		}
	}
	if !strings.Contains(strings.Join(appExposeHelperArgs("payments", appSlotProduction), " "), "--route-always /__hi/cad/=unix:") {
		t.Error("the public relay doesn't route it with the helper off")
	}
	if appInternalHelper("payments", appSlotProduction).route("/__hi/cad/sw.js", false) == nil {
		t.Error("the internal relay doesn't route it with the helper off")
	}
}
