package cli

// The machine's web box (hi-web): Firecrawl Local and Chromium in a
// container of their own, as a user service, answering only on this
// machine's loopback and only with its token. hi server firecrawl
// --local on builds its image (Firecrawl Local from crates.io, at the
// version below), writes the service, and starts it; --local off stops
// it. Nothing goes from it to Firecrawl Cloud: hi does the fallback.
//
// Spec: docs/specs/ideas/hi_web_reader.md (release 3).

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	appWebBoxUnit = "hi-web.service"
	appWebBoxName = "hi-web"
	// appWebLocalVersion is the Firecrawl Local the image builds.
	appWebLocalVersion = "0.1.1"
)

// appWebBoxContainerfile builds Firecrawl Local, then runs it beside
// Debian's Chromium as a user of its own.
var appWebBoxContainerfile = `FROM docker.io/library/rust:1-bookworm AS build
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends pkg-config libssl-dev && rm -rf /var/lib/apt/lists/*
RUN cargo install firecrawl-local --version ` + appWebLocalVersion + ` --locked --root /out

FROM docker.io/library/debian:bookworm-slim
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends chromium ca-certificates fonts-liberation fonts-noto-core && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/bin/firecrawl-local /usr/local/bin/firecrawl-local
RUN useradd -m web
USER web
ENV FIRECRAWL_CLOUD=off FIRECRAWL_CHROME_PATH=/usr/bin/chromium FIRECRAWL_NO_TELEMETRY=1
ENTRYPOINT ["firecrawl-local"]
`

func appWebBoxImage() string {
	digest := sha256.Sum256([]byte(appWebBoxContainerfile))
	return "localhost/hi-web:" + hex.EncodeToString(digest[:])[:12]
}

func appWebBoxEnvPath() string { return filepath.Join(appsDir(), "web", "env") }

func appWebBoxUnitPath() string {
	return filepath.Join(filepath.Dir(appUnitPath("x")), appWebBoxUnit)
}

// appWebBoxRunArgs is the service's engine command.
func appWebBoxRunArgs(engine boxEngine) []string {
	return []string{engine.bin, "run", "--rm", "--replace", "--name", appWebBoxName,
		"-p", fmt.Sprintf("127.0.0.1:%d:3002", appWebLocalPort),
		"--env-file", appWebBoxEnvPath(),
		"--memory", "3g", "--pids-limit", "2048", "--shm-size", "1g",
		// Chromium keeps its own sandbox, which needs the engine's default
		// capabilities (not --cap-drop ALL); nothing in the box gains more.
		"--security-opt", "no-new-privileges",
		appWebBoxImage(), "serve", "--host", "0.0.0.0", "--port", "3002"}
}

// appWebBoxOn builds the image, writes the token and the service, and
// starts it.
func appWebBoxOn(stdout, stderr io.Writer) error {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return err
	}
	image := appWebBoxImage()
	if !engine.exists("image", image) {
		fmt.Fprintf(stdout, "Building the web box's image %s: Firecrawl Local %s and Chromium (once, about ten minutes)...\n", image, appWebLocalVersion)
		dir, err := os.MkdirTemp("", "hi-web-image-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if err := os.WriteFile(filepath.Join(dir, "Containerfile"), []byte(appWebBoxContainerfile), 0o644); err != nil {
			return err
		}
		if err := engine.interactive(nil, stdout, stderr, "build", "-t", image, "-f", filepath.Join(dir, "Containerfile"), dir); err != nil {
			return fmt.Errorf("building the web box's image failed: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(appWebLocalTokenPath()), 0o700); err != nil {
		return err
	}
	token, err := os.ReadFile(appWebLocalTokenPath())
	if err != nil || len(strings.TrimSpace(string(token))) < 32 {
		secret := make([]byte, 32)
		rand.Read(secret)
		token = []byte(hex.EncodeToString(secret))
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
`, strings.Join(appWebBoxRunArgs(engine), " "), engine.bin, appWebBoxName)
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
