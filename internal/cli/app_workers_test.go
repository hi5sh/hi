package cli

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// appTestRelay runs a box's relay until the test ends or stop is called,
// and plays an app that follows the rule: once its workers file goes away
// it says its workers stopped.
func appTestRelay(t *testing.T, dir, box string, grace time.Duration, follows bool) (file string, stop func()) {
	t.Helper()
	file = filepath.Join(t.TempDir(), "hi", "workers")
	done := make(chan struct{})
	var once sync.Once
	var running sync.WaitGroup
	// Stopping waits for the relay to end: it reads appWorkersPoll, which
	// the test puts back after.
	stop = func() { once.Do(func() { close(done) }); running.Wait() }
	t.Cleanup(stop)
	running.Add(1)
	go func() { defer running.Done(); appWorkersRelay(dir, box, file, grace, done, io.Discard) }()
	if follows {
		running.Add(1)
		go func() {
			defer running.Done()
			had := false
			for {
				select {
				case <-done:
					return
				case <-time.After(5 * time.Millisecond):
				}
				switch exists := fileExists(file); {
				case exists:
					had = true
				case had:
					os.WriteFile(file+".stopped", nil, 0o644)
					had = false
				}
			}
		}()
	}
	return file, stop
}

func appTestEventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func appTestYield(t *testing.T, dir, box string, until time.Time) {
	t.Helper()
	data, _ := json.Marshal(appWorkersYield{Box: box, At: time.Now(), Until: until})
	if err := os.WriteFile(filepath.Join(dir, "yield"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTeamWorkersRelayHandsOver(t *testing.T) {
	saved := appWorkersPoll
	appWorkersPoll = 10 * time.Millisecond
	t.Cleanup(func() { appWorkersPoll = saved })
	dir := t.TempDir()

	// One box holds the workers; a second waits.
	old, _ := appTestRelay(t, dir, "old", time.Hour, false)
	appTestEventually(t, "the first box never got the workers", func() bool { return fileExists(old) })
	next, _ := appTestRelay(t, dir, "next", time.Hour, false)
	time.Sleep(100 * time.Millisecond)
	if fileExists(next) || appWorkersFree(dir) || readTeamWorkersHolder(dir).Box != "old" {
		t.Fatal("two boxes hold the workers")
	}

	// The old box yields: its file goes at once, the lock once its app
	// says its workers stopped.
	appTestYield(t, dir, "old", time.Now().Add(time.Hour))
	appTestEventually(t, "the old box's file stayed", func() bool { return !fileExists(old) })
	time.Sleep(50 * time.Millisecond)
	if fileExists(next) {
		t.Fatal("the next box took the workers before the old one's stopped")
	}
	os.WriteFile(old+".stopped", nil, 0o644)
	appTestEventually(t, "the next box never got the workers", func() bool { return fileExists(next) })
	if holder := readTeamWorkersHolder(dir); holder.Box != "next" || holder.Since.IsZero() {
		t.Fatalf("%+v", holder)
	}
	if fileExists(old + ".stopped") {
		t.Fatal("the stopped file stays for next time")
	}

	// The yield gone, the old box doesn't take them back from the next.
	os.Remove(filepath.Join(dir, "yield"))
	time.Sleep(50 * time.Millisecond)
	if fileExists(old) || !fileExists(next) {
		t.Fatal("both boxes hold the workers")
	}
}

func TestTeamWorkersRelayGraceAndWithdrawal(t *testing.T) {
	saved := appWorkersPoll
	appWorkersPoll = 10 * time.Millisecond
	t.Cleanup(func() { appWorkersPoll = saved })

	// An app that ignores the rule lets go after the grace; a deploy that
	// failed gives the box its workers back.
	dir := t.TempDir()
	file, _ := appTestRelay(t, dir, "old", 50*time.Millisecond, false)
	appTestEventually(t, "no workers", func() bool { return fileExists(file) })
	appTestYield(t, dir, "old", time.Now().Add(time.Hour))
	appTestEventually(t, "the lock was kept past the grace", func() bool { return appWorkersFree(dir) })
	if fileExists(file) {
		t.Fatal("a box that let go keeps its file")
	}
	os.Remove(filepath.Join(dir, "yield"))
	appTestEventually(t, "the box never took its workers back", func() bool { return fileExists(file) && !appWorkersFree(dir) })

	// A yield withdrawn before the box let go: its workers carry on.
	dir = t.TempDir()
	file, _ = appTestRelay(t, dir, "old", time.Hour, false)
	appTestEventually(t, "no workers", func() bool { return fileExists(file) })
	appTestYield(t, dir, "old", time.Now().Add(time.Hour))
	appTestEventually(t, "the file stayed", func() bool { return !fileExists(file) })
	os.Remove(filepath.Join(dir, "yield"))
	appTestEventually(t, "the workers didn't carry on", func() bool { return fileExists(file) })

	// A yield past its time, left by a broker that stopped, is ignored.
	appTestYield(t, dir, "old", time.Now().Add(-time.Minute))
	time.Sleep(50 * time.Millisecond)
	if !fileExists(file) {
		t.Fatal("an old yield stopped the workers")
	}

	// The box ending lets go.
	dir = t.TempDir()
	file, stop := appTestRelay(t, dir, "old", time.Hour, false)
	appTestEventually(t, "no workers", func() bool { return fileExists(file) })
	stop()
	appTestEventually(t, "an ended box kept the lock", func() bool { return appWorkersFree(dir) })
}

func TestTeamWorkersGrace(t *testing.T) {
	for value, want := range map[string]time.Duration{
		"": 30 * time.Second, "90": 90 * time.Second, "2m": 2 * time.Minute, "1h": 300 * time.Second,
		"-5": 0, "soon": 30 * time.Second,
	} {
		if got := appWorkersGrace(value); got != want {
			t.Errorf("%q: %s, not %s", value, got, want)
		}
	}
}

func TestTeamAppGetsTheWorkersFile(t *testing.T) {
	setupTeamTest(t)
	newTeamTestBroker(t)
	env := appBoxEnv("payments", appSlotProduction, 8080)
	if env["HI_WORKERS_FILE"] != appBoxWorkersFile {
		t.Fatal(env)
	}
	if !appBoxEnvReserved["HI_WORKERS_FILE"] {
		t.Fatal("the app's settings can set hi's own variable")
	}
	for _, text := range []string{appJobsRule, appAgentsFile} {
		if !strings.Contains(text, "$HI_WORKERS_FILE") {
			t.Errorf("no workers rule in %.60q", text)
		}
	}
}

// A release: the old box's workers stop before the new box starts, and
// the new box takes them. When the new box fails, the old one keeps them.
func TestTeamDeployHandsOverWorkers(t *testing.T) {
	saved := appWorkersPoll
	appWorkersPoll = 10 * time.Millisecond
	t.Cleanup(func() { appWorkersPoll = saved })
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	os.WriteFile(filepath.Join(b.repo, "Makefile"), []byte("run:\n\t./serve\n"), 0o644)
	commit := func(message string) {
		os.WriteFile(filepath.Join(b.repo, "version.txt"), []byte(message), 0o644)
		exec.Command("git", "-C", b.repo, "add", "-A").Run()
		exec.Command("git", "-C", b.repo, "commit", "-q", "-m", message).Run()
	}
	dir := appSlotWorkersDir("payments", appSlotProduction)
	files := map[string]string{}
	stops := map[string]func(){}
	var mu sync.Mutex
	fakeRemove := b.removeApp
	b.removeApp = func(container string) {
		mu.Lock()
		if stop := stops[container]; stop != nil {
			stop()
		}
		mu.Unlock()
		fakeRemove(container)
	}
	fakeApp := b.app
	var failNext bool
	var order []string
	b.app = func(slot, name, src, data, address, command string, port, hostPort int) error {
		mu.Lock()
		defer mu.Unlock()
		os.MkdirAll(dir, 0o700) // as startApp does
		for box, file := range files {
			if fileExists(file) {
				order = append(order, box+" still runs its workers")
			}
		}
		if !appWorkersFree(dir) {
			order = append(order, "the lock is held")
		}
		if failNext {
			return errors.New("it didn't start")
		}
		file, stop := appTestRelay(t, dir, name, time.Hour, true)
		files[name], stops[name] = file, stop
		order = append(order, "started "+name)
		return fakeApp(slot, name, src, data, address, command, port, hostPort)
	}
	show := func() (appPreview, error) {
		return b.show(appPreview{Slot: appSlotProduction, Source: "main", Label: "production"}, "HEAD", time.Hour)
	}

	commit("v1")
	first, err := show()
	if err != nil || !first.Workers {
		t.Fatal(err, first)
	}
	appTestEventually(t, "the first box never got the workers", func() bool { return fileExists(files[first.Container]) })

	commit("v2")
	second, err := show()
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if strings.Join(order, "; ") != "started "+first.Container+"; started "+second.Container {
		t.Fatal(order)
	}
	mu.Unlock()
	appTestEventually(t, "the new box never got the workers", func() bool { return fileExists(files[second.Container]) })
	if fileExists(filepath.Join(dir, "yield")) {
		t.Fatal("the yield stays after the deploy")
	}
	view := appWorkersReport("payments", appSlotProduction, b.running, time.Now())
	if view == nil || view.State != "runs" || view.Box != second.Container {
		t.Fatalf("%+v", view)
	}

	// The next version doesn't start: the box there keeps its workers.
	commit("v3")
	failNext = true
	if _, err := show(); err == nil {
		t.Fatal("a box that didn't start")
	}
	appTestEventually(t, "the box never took its workers back", func() bool { return fileExists(files[second.Container]) })
	if current, _ := loadTeamSlot("payments", appSlotProduction); current.Container != second.Container {
		t.Fatal(current.Container)
	}
}

// A box from a hi before the lock has nothing to hand over: the deploy
// doesn't wait.
func TestTeamHandOverFromAnOlderBox(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	b.running = func(string) bool { return true }
	start := time.Now()
	b.handOverWorkers(appSlotProduction, appPreview{Container: "old"}, true)()
	if time.Since(start) > time.Second || fileExists(filepath.Join(appSlotWorkersDir("payments", appSlotProduction), "yield")) {
		t.Fatal("handed over from a box with no lock")
	}
}

func TestTeamWorkersWaitIsAnIncident(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	channel := &fakeTeamChannel{}
	b.channel = channel
	appTestWakes(b.appBroker)
	b.running = func(string) bool { return true }
	os.MkdirAll(filepath.Join(appDir("payments"), "run"), 0o700)
	saveTeamSlot("payments", appPreview{Slot: appSlotProduction, Label: "production v17", Container: "box-new", Workers: true, Started: time.Now()})
	dir := appSlotWorkersDir("payments", appSlotProduction)
	os.MkdirAll(dir, 0o700)
	hold := func(box string) {
		data, _ := json.Marshal(appWorkersHolder{Box: box, Since: time.Now()})
		os.WriteFile(filepath.Join(dir, "holder"), data, 0o644)
	}
	hold("box-old")
	now := time.Now().Add(time.Minute)
	for _, at := range []time.Duration{0, 4 * time.Minute, 6 * time.Minute, 7 * time.Minute} {
		if err := b.checkWorkers(now.Add(at)); err != nil {
			t.Fatal(err)
		}
	}
	incidents := loadTeamIncidents("payments")
	if len(incidents) != 1 || incidents[0].Kind != "workers" || !strings.Contains(incidents[0].Title, "waited 6 minutes") ||
		!strings.Contains(incidents[0].Detail, "podman rm -f box-old") {
		t.Fatalf("%+v", incidents)
	}
	var text strings.Builder
	printTeamWorkers(appWorkersReport("payments", appSlotProduction, b.running, now), now, &text)
	if !strings.Contains(text.String(), "production v17's box waits for them") || !strings.Contains(text.String(), "box-old holds them") {
		t.Fatal(text.String())
	}

	hold("box-new")
	if err := b.checkWorkers(now.Add(8 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if incident, _ := loadTeamIncident("payments", incidents[0].ID); incident.Status != "closed" {
		t.Fatalf("%+v", incident)
	}
	text.Reset()
	printTeamWorkers(appWorkersReport("payments", appSlotProduction, b.running, now), now, &text)
	if !strings.HasPrefix(text.String(), "Workers: production v17's box runs them") {
		t.Fatal(text.String())
	}
}

func TestTeamWorkersCheckOnce(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	channel := &fakeTeamChannel{}
	b.channel = channel
	woken := appTestWakes(b.appBroker)
	check := func() {
		t.Helper()
		if err := b.checkWorkersRule(); err != nil {
			t.Fatal(err)
		}
	}
	// No jobs reported: no workers hi knows of.
	check()
	if len(*woken) != 0 || !fileExists(appWorkersCheckedPath("payments")) {
		t.Fatal(*woken)
	}
	// Jobs, and dev doesn't follow the rule: the lead is asked once, in
	// the app's own channel, not the ops channel.
	os.Remove(appWorkersCheckedPath("payments"))
	config, _ := loadTeam("payments")
	config.OpsChannel = "C07OPS"
	saveTeam(config)
	writeTeamTestJob(t, appSlotProduction, appJob{Job: "backfill", State: "running", Done: 1, At: time.Now()})
	check()
	check()
	if len(channel.calls) != 1 || !strings.HasPrefix(channel.calls[0], "post "+config.Channel+" ") || len(*woken) != 1 || !strings.HasPrefix((*woken)[0], "hi-workers-check ") || !strings.Contains((*woken)[0], "$HI_WORKERS_FILE.stopped") {
		t.Fatal(channel.calls, *woken)
	}
	// Dev that follows it already isn't asked about.
	os.Remove(appWorkersCheckedPath("payments"))
	os.WriteFile(filepath.Join(b.repo, "workers.ts"), []byte("const file = process.env.HI_WORKERS_FILE\n"), 0o644)
	exec.Command("git", "-C", b.repo, "add", "-A").Run()
	exec.Command("git", "-C", b.repo, "commit", "-q", "-m", "workers").Run()
	check()
	if len(*woken) != 1 {
		t.Fatal(*woken)
	}
}

func TestTeamAppRelayArgs(t *testing.T) {
	var stderr strings.Builder
	if code := runTeamApp([]string{"--workers", "/hi-workers"}, &stderr); code != 2 || !strings.Contains(stderr.String(), "--box") {
		t.Fatal(code, stderr.String())
	}
}

// A production box a stopped deploy left running keeps the workers: after
// the wait, hi removes it itself and says so, rather than asking someone
// at the machine; an incident already open closes once production's box
// has them.
func TestTeamWorkersLeftoverHolderRemoved(t *testing.T) {
	setupTeamTest(t)
	b := newTeamTestBroker(t)
	channel := &fakeTeamChannel{}
	b.channel = channel
	appTestWakes(b.appBroker)
	current, leftover := "hi-box-app-payments-app-production-222", "hi-box-app-payments-app-production-111"
	running := map[string]bool{current: true, leftover: true}
	b.running = func(name string) bool { return running[name] }
	var removed []string
	previous := appRemoveLeftoverBox
	appRemoveLeftoverBox = func(_ *appBroker, name string) error {
		removed = append(removed, name)
		running[name] = false
		return nil
	}
	t.Cleanup(func() { appRemoveLeftoverBox = previous })
	records := captureAppRecords(t)
	os.MkdirAll(filepath.Join(appDir("payments"), "run"), 0o700)
	saveTeamSlot("payments", appPreview{Slot: appSlotProduction, Label: "production v5", Container: current, Workers: true, Started: time.Now()})
	dir := appSlotWorkersDir("payments", appSlotProduction)
	os.MkdirAll(dir, 0o700)
	hold := func(box string) {
		data, _ := json.Marshal(appWorkersHolder{Box: box, Since: time.Now()})
		os.WriteFile(filepath.Join(dir, "holder"), data, 0o644)
	}
	hold(leftover)
	now := time.Now().Add(time.Minute)
	// A handover's few minutes: nothing removed.
	for _, at := range []time.Duration{0, 4 * time.Minute} {
		if err := b.checkWorkers(now.Add(at)); err != nil {
			t.Fatal(err)
		}
	}
	if len(removed) != 0 {
		t.Fatal("removed during the wait:", removed)
	}
	// Past the wait: removed, Activity keeps it (it's mended: the ops
	// channel hears nothing), no incident.
	if err := b.checkWorkers(now.Add(6 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if strings.Join(removed, ",") != leftover || len(loadTeamIncidents("payments")) != 0 || len(channel.calls) != 0 || !strings.Contains(strings.Join(records(), "\n"), "payments: removed "+leftover) {
		t.Fatalf("removed %v, incidents %+v, said %v, noted %v", removed, loadTeamIncidents("payments"), channel.calls, records())
	}
	// Production's box takes them: all is quiet.
	hold(current)
	if err := b.checkWorkers(now.Add(7 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	// A holder that isn't one of the app's own production boxes still
	// opens an incident, for a person to look at.
	hold("hi-box-app-other-app-production-9")
	running["hi-box-app-other-app-production-9"] = true
	for _, at := range []time.Duration{8 * time.Minute, 14 * time.Minute} {
		b.checkWorkers(now.Add(at))
	}
	if len(removed) != 1 || len(loadTeamIncidents("payments")) != 1 {
		t.Fatalf("another app's box: removed %v, incidents %+v", removed, loadTeamIncidents("payments"))
	}
}
