package cli

// The machine's web box (hi-web): Firecrawl Local and Chromium in a
// container of their own, as a user service, answering only on this
// machine's loopback and only with its token. hi server firecrawl
// --local on builds its image (Firecrawl Local from crates.io), writes
// the service, and starts it; --local update builds the newest Firecrawl
// Local and moves the service to it; --local off stops it. Nothing goes
// from it to Firecrawl Cloud: hi does the fallback.
//
// Spec: docs/specs/approved/hi_web_reader.md (release 3).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	appWebBoxUnit = "hi-web.service"
	appWebBoxName = "hi-web"
	// appWebLocalVersion is the Firecrawl Local a machine's first web box
	// builds. An update builds a newer one, which the machine's settings
	// keep (appsFirecrawl.LocalVersion).
	appWebLocalVersion = "0.1.1"
)

// appWebLocalVersionPattern is a version hi builds: it goes into the
// Containerfile, so nothing else does.
var appWebLocalVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// localVersion is the Firecrawl Local this machine's web box builds.
func (f appsFirecrawl) localVersion() string {
	return firstNonEmpty(f.LocalVersion, appWebLocalVersion)
}

// appWebBoxContainerfile builds Firecrawl Local, then runs it beside
// Debian's Chromium as a user of its own.
func appWebBoxContainerfile(version string) string {
	return `FROM docker.io/library/rust:1-bookworm AS build
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends pkg-config libssl-dev && rm -rf /var/lib/apt/lists/*
RUN cargo install firecrawl-local --version ` + version + ` --locked --root /out

FROM docker.io/library/debian:bookworm-slim
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends chromium ca-certificates fonts-liberation fonts-noto-core && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/bin/firecrawl-local /usr/local/bin/firecrawl-local
RUN useradd -m web
USER web
ENV FIRECRAWL_CLOUD=off FIRECRAWL_CHROME_PATH=/usr/bin/chromium FIRECRAWL_NO_TELEMETRY=1
ENTRYPOINT ["firecrawl-local"]
`
}

func appWebBoxImage(version string) string {
	digest := sha256.Sum256([]byte(appWebBoxContainerfile(version)))
	return "localhost/hi-web:" + hex.EncodeToString(digest[:])[:12]
}

func appWebBoxEnvPath() string { return filepath.Join(appsDir(), "web", "env") }

func appWebBoxUnitPath() string {
	return filepath.Join(filepath.Dir(appUnitPath("x")), appWebBoxUnit)
}

// appWebBoxRunArgs is the service's engine command.
func appWebBoxRunArgs(engine boxEngine, version string) []string {
	return []string{engine.bin, "run", "--rm", "--replace", "--name", appWebBoxName,
		"-p", fmt.Sprintf("127.0.0.1:%d:3002", appWebLocalPort),
		"--env-file", appWebBoxEnvPath(),
		"--memory", "3g", "--pids-limit", "2048", "--shm-size", "1g",
		// Chromium keeps its own sandbox, which needs the engine's default
		// capabilities (not --cap-drop ALL); nothing in the box gains more.
		"--security-opt", "no-new-privileges",
		appWebBoxImage(version), "serve", "--host", "0.0.0.0", "--port", "3002"}
}

// appWebBoxOn builds the image of this Firecrawl Local, writes the token
// and the service, and starts it. fresh builds it from the newest base
// images and Debian's current Chromium, not from what the engine kept.
// Tests replace it, and appWebBoxRemoveImage.
var appWebBoxOn = func(version string, fresh bool, stdout, stderr io.Writer) error {
	if !appWebLocalVersionPattern.MatchString(version) {
		return fmt.Errorf("%q isn't a version of Firecrawl Local", version)
	}
	engine, _, err := detectBoxEngine()
	if err != nil {
		return err
	}
	image := appWebBoxImage(version)
	if !engine.exists("image", image) {
		fmt.Fprintf(stdout, "Building the web box's image %s: Firecrawl Local %s and Chromium (about ten minutes)...\n", image, version)
		dir, err := os.MkdirTemp("", "hi-web-image-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if err := os.WriteFile(filepath.Join(dir, "Containerfile"), []byte(appWebBoxContainerfile(version)), 0o644); err != nil {
			return err
		}
		args := []string{"build"}
		if fresh {
			args = append(args, "--pull", "--no-cache")
		}
		args = append(args, "-t", image, "-f", filepath.Join(dir, "Containerfile"), dir)
		if err := engine.interactive(nil, stdout, stderr, args...); err != nil {
			return fmt.Errorf("building the web box's image failed: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(appWebLocalTokenPath()), 0o700); err != nil {
		return err
	}
	token, err := os.ReadFile(appWebLocalTokenPath())
	if err != nil || len(strings.TrimSpace(string(token))) < 32 {
		token = []byte(randomHex(32))
		if err := writeFileAtomic(appWebLocalTokenPath(), token, 0o600); err != nil {
			return err
		}
	}
	env := "FIRECRAWL_LOCAL_TOKEN=" + strings.TrimSpace(string(token)) + "\nFIRECRAWL_CLOUD=off\nFIRECRAWL_NO_TELEMETRY=1\n"
	if err := writeFileAtomic(appWebBoxEnvPath(), []byte(env), 0o600); err != nil {
		return err
	}
	unit := fmt.Sprintf(`[Unit]
Description=hi web box: Firecrawl Local for the apps' web reads (hi server firecrawl)
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=%s
ExecStop=%s stop -t 10 %s
Restart=always
RestartSec=10

[Install]
WantedBy=default.target
`, strings.Join(appWebBoxRunArgs(engine, version), " "), engine.bin, appWebBoxName)
	if err := os.MkdirAll(filepath.Dir(appWebBoxUnitPath()), 0o700); err != nil {
		return err
	}
	if err := writeFileAtomic(appWebBoxUnitPath(), []byte(unit), 0o644); err != nil {
		return err
	}
	if out, err := appSystemctl("daemon-reload"); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %s", out)
	}
	if out, err := appSystemctl("enable", "--now", appWebBoxUnit); err != nil {
		return fmt.Errorf("starting %s: %s", appWebBoxUnit, out)
	}
	if out, err := appSystemctl("restart", appWebBoxUnit); err != nil {
		return fmt.Errorf("starting %s: %s", appWebBoxUnit, out)
	}
	return nil
}

// appWebBoxOff stops the service and removes it; the image stays.
func appWebBoxOff() error {
	if fileExists(appWebBoxUnitPath()) {
		appSystemctl("disable", "--now", appWebBoxUnit)
		os.Remove(appWebBoxUnitPath())
		appSystemctl("daemon-reload")
	}
	return nil
}

// appWebBoxRemoveImage removes an older version's image, once the web box
// runs a newer one: each is about a gigabyte.
var appWebBoxRemoveImage = func(version string) {
	if engine, _, err := detectBoxEngine(); err == nil {
		engine.output("rmi", appWebBoxImage(version))
	}
}

// appWebLocalNewest is the newest Firecrawl Local on crates.io, where the
// web box builds it from; tests replace it.
var appWebLocalNewest = func() (string, error) {
	request, _ := http.NewRequest(http.MethodGet, "https://crates.io/api/v1/crates/firecrawl-local", nil)
	// crates.io refuses a request that doesn't say what sends it.
	request.Header.Set("User-Agent", "hi (https://hi5.sh)")
	response, err := (&http.Client{Timeout: 20 * time.Second}).Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	var answer struct {
		Crate struct {
			MaxStableVersion string `json:"max_stable_version"`
		} `json:"crate"`
	}
	json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&answer)
	newest := answer.Crate.MaxStableVersion
	if response.StatusCode != http.StatusOK || !appWebLocalVersionPattern.MatchString(newest) {
		return "", fmt.Errorf("crates.io didn't say Firecrawl Local's newest version (%s)", response.Status)
	}
	return newest, nil
}

// appWebLocalNewestCache is the newest version as last read: the admin
// page asks for the view often, and crates.io needn't hear each time.
var appWebLocalNewestCache struct {
	mu      sync.Mutex
	newest  string
	problem string
	at      time.Time
	reading bool
}

// cachedWebLocalNewest is the newest Firecrawl Local, or why it isn't
// known; "" before the first read. A read an hour old starts a new one,
// in the background. fresh reads it now.
func cachedWebLocalNewest(fresh bool) (string, string) {
	c := &appWebLocalNewestCache
	store := func(newest string, err error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.newest, c.problem, c.at, c.reading = newest, "", time.Now(), false
		if err != nil {
			c.problem = err.Error()
		}
	}
	if fresh {
		store(appWebLocalNewest())
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.newest, c.problem
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) > time.Hour && !c.reading {
		c.reading = true
		read := appWebLocalNewest
		go func() { store(read()) }()
	}
	return c.newest, c.problem
}

// appWebBoxUpdate builds the newest Firecrawl Local and moves the web box
// to it; the old box serves the apps while the new one builds. It says
// the version the box runs after it.
func appWebBoxUpdate(current string, stdout, stderr io.Writer) (string, error) {
	newest, problem := cachedWebLocalNewest(true)
	if newest == "" {
		return current, errors.New("the newest Firecrawl Local isn't known: " + problem)
	}
	if !agentOlder(current, newest) {
		fmt.Fprintf(stdout, "Firecrawl Local %s is the newest.\n", current)
		return current, nil
	}
	fmt.Fprintf(stdout, "Updating the web box from Firecrawl Local %s to %s. The apps read through %s until the new one starts.\n", current, newest, current)
	if err := appWebBoxOn(newest, true, stdout, stderr); err != nil {
		return current, err
	}
	appWebBoxRemoveImage(current)
	fmt.Fprintf(stdout, "The web box runs Firecrawl Local %s now.\n", newest)
	return newest, nil
}
