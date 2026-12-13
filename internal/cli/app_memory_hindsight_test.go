package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupHindsightTest(t *testing.T) (data string, reembeds *int) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	data = filepath.Join(t.TempDir(), "memory")
	n := 0
	saved := appHindsightReembed
	appHindsightReembed = func(engine boxEngine, folder, image string) error {
		n++
		if folder != data || image != appHindsightImage() {
			t.Errorf("re-embedded %s with %s", folder, image)
		}
		return nil
	}
	t.Cleanup(func() { appHindsightReembed = saved })
	return data, &n
}

func TestAppHindsightVersion(t *testing.T) {
	setupHindsightTest(t)
	if appHindsightVersion() != appHindsightTested || appHindsightImage() != "ghcr.io/vectorize-io/hindsight:"+appHindsightTested {
		t.Fatalf("version %s, image %s", appHindsightVersion(), appHindsightImage())
	}
	os.MkdirAll(hiShareDir(), 0o700)
	for text, want := range map[string]string{"9.0.1\n": "9.0.1", "0.10.3": appHindsightTested, "latest": appHindsightTested} {
		os.WriteFile(appHindsightVersionFile(), []byte(text), 0o644)
		if got := appHindsightVersion(); got != want {
			t.Errorf("version file %q: %s, want %s", text, got, want)
		}
	}
	os.WriteFile(appHindsightVersionFile(), []byte("9.0.1\n"), 0o644)
	if appHindsightImage() != "ghcr.io/vectorize-io/hindsight:9.0.1" || !strings.HasPrefix(appHindsightWant(), "9.0.1 ") {
		t.Fatalf("image %s, want %s", appHindsightImage(), appHindsightWant())
	}
}

func TestAppMoveMemory(t *testing.T) {
	data, reembeds := setupHindsightTest(t)
	engine := boxEngine{name: "podman", bin: "podman"}
	var out bytes.Buffer

	// A new app: nothing to move, the folder is stamped.
	os.MkdirAll(data, 0o700)
	if err := appMoveMemory(engine, "lamp", data, &out); err != nil || *reembeds != 0 || appMemoryStamp(data) != appHindsightWant() {
		t.Fatalf("new: %v, %d, %q", err, *reembeds, appMemoryStamp(data))
	}

	// A folder hi filled before stamps: copied, embedded again.
	os.Remove(filepath.Join(data, appHindsightStampName))
	os.MkdirAll(filepath.Join(data, "instances"), 0o700)
	os.WriteFile(filepath.Join(data, "instances", "facts"), []byte("old"), 0o600)
	if appMemoryStamp(data) != appHindsightLegacy {
		t.Fatalf("legacy stamp %q", appMemoryStamp(data))
	}
	if err := appMoveMemory(engine, "lamp", data, &out); err != nil {
		t.Fatal(err)
	}
	backup := data + ".before-0.10.3"
	if got, _ := os.ReadFile(filepath.Join(backup, "instances", "facts")); string(got) != "old" {
		t.Fatalf("no copy before: %q", got)
	}
	if *reembeds != 1 || appMemoryStamp(data) != appHindsightWant() || !strings.Contains(out.String(), "embedded again") || !strings.Contains(out.String(), backup) {
		t.Fatalf("moved: %d, %q, %q", *reembeds, appMemoryStamp(data), out.String())
	}

	// Moved: nothing again.
	if err := appMoveMemory(engine, "lamp", data, &out); err != nil || *reembeds != 1 {
		t.Fatalf("again: %v, %d", err, *reembeds)
	}

	// A newer version with the same models: copied, not embedded again.
	os.WriteFile(filepath.Join(data, appHindsightStampName), []byte("1.0.0 "+appHindsightEmbedModel+" "+appHindsightRerankModel+"\n"), 0o600)
	if err := appMoveMemory(engine, "lamp", data, &out); err != nil || *reembeds != 1 || !fileExists(data+".before-1.0.0") || fileExists(backup) {
		t.Fatalf("version only: %v, %d", err, *reembeds)
	}

	// Data of a newer Hindsight than this machine runs: refused.
	os.WriteFile(filepath.Join(data, appHindsightStampName), []byte("99.0.0 "+appHindsightEmbedModel+" "+appHindsightRerankModel+"\n"), 0o600)
	if err := appMoveMemory(engine, "lamp", data, &out); err == nil || !strings.Contains(err.Error(), "newer than") {
		t.Fatalf("newer: %v", err)
	}

	// Embedding again fails: the box stays off, tried again an hour after.
	os.WriteFile(filepath.Join(data, appHindsightStampName), []byte(appHindsightLegacy+"\n"), 0o600)
	appHindsightReembed = func(boxEngine, string, string) error { return errors.New("embedding the memory's facts again: killed") }
	if err := appMoveMemory(engine, "lamp", data, &out); err == nil || !strings.Contains(err.Error(), "killed") {
		t.Fatalf("failed: %v", err)
	}
	if err := appMoveMemory(engine, "lamp", data, &out); err == nil || !strings.Contains(err.Error(), "an hour after") {
		t.Fatalf("within the hour: %v", err)
	}
	os.WriteFile(filepath.Join(data, appHindsightFailedName), []byte(time.Now().Add(-2*time.Hour).UTC().Format(time.RFC3339)), 0o600)
	appHindsightReembed = func(boxEngine, string, string) error { return nil }
	if err := appMoveMemory(engine, "lamp", data, &out); err != nil || fileExists(filepath.Join(data, appHindsightFailedName)) || appMemoryStamp(data) != appHindsightWant() {
		t.Fatalf("after the hour: %v", err)
	}
}

func TestAppHindsightModels(t *testing.T) {
	setupHindsightTest(t)
	var downloads [][]string
	saved := appHindsightDownload
	appHindsightDownload = func(engine boxEngine, image string, models []string) error {
		downloads = append(downloads, models)
		for _, m := range models {
			os.MkdirAll(filepath.Join(appHindsightModelsDir(), "models--"+strings.ReplaceAll(m, "/", "--"), "snapshots", "abc"), 0o755)
		}
		return nil
	}
	t.Cleanup(func() { appHindsightDownload = saved })
	engine := boxEngine{name: "podman", bin: "podman"}
	for range 2 {
		if err := appHindsightModels(engine, appHindsightImage()); err != nil {
			t.Fatal(err)
		}
	}
	if len(downloads) != 1 || len(downloads[0]) != 2 {
		t.Fatalf("downloads %q", downloads)
	}
	env := strings.Join(appHindsightEnv(), " ")
	if appHindsightBoxLabel() != appHindsightWant()+" rerank=100/256" {
		t.Fatalf("label %s", appHindsightBoxLabel())
	}
	for _, want := range []string{"--shm-size 1g", "HINDSIGHT_API_RERANKER_MAX_CANDIDATES=100", "HINDSIGHT_API_RERANKER_MAX_TOKENS_PER_CANDIDATE=256", appHindsightModelsDir() + ":/hi-models:ro", "HF_HUB_OFFLINE=1", "HINDSIGHT_API_RERANKER_LOCAL_MODEL=" + appHindsightRerankModel} {
		if !strings.Contains(env, want) {
			t.Errorf("no %s in %s", want, env)
		}
	}
}

func TestAppHindsightSiteOnceForManyApps(t *testing.T) {
	// The apps start at once after an update: one installs the client,
	// the others find it there.
	setupHindsightTest(t)
	dir := t.TempDir()
	count := filepath.Join(dir, "runs")
	python := filepath.Join(dir, "python")
	script := "#!/bin/sh\necho run >> " + count + "\nwhile [ \"$1\" != --target ]; do shift; done\nsleep 0.3\nmkdir -p \"$2/hindsight_client\"\n"
	if err := os.WriteFile(python, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	runtime := hermesRuntime{Command: []string{python}}
	errs := make(chan error, 8)
	for range 8 {
		go func() {
			site, err := appHindsightSiteFor(runtime, "1.3.2")
			if err == nil && !fileExists(filepath.Join(site, "hindsight_client")) {
				err = errors.New("no client in " + site)
			}
			errs <- err
		}()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if data, _ := os.ReadFile(count); strings.Count(string(data), "run") != 1 {
		t.Fatalf("installed %d times", strings.Count(string(data), "run"))
	}
}
