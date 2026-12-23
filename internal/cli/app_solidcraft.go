package cli

// 3D models in the apps: SolidCraft, a CAD program whose command line
// reads STEP and other CAD files, measures them, and makes GLB files that
// three.js shows (the hi-dev-3d skill). hi server solidcraft on downloads
// one copy for the machine, at the version hi pins, checked against its
// SHA-256. Every app's boxes get it read-only, with SOLIDCRAFT_CLI; an app
// that doesn't use it runs nothing more. It is a program the app starts
// for a file and that ends, not a service.
//
// Spec: docs/specs/approved/hi_3d.md.

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// solidcraftVersion is the release hi tested. A newer one comes with a
	// hi release, after docs/releasing.md's check of its measurements: it
	// has a release almost every day, and they change what files measure.
	solidcraftVersion = "0.70.0"
	// solidcraftProgram is the one file the boxes need.
	solidcraftProgram = "solidcraft-cli"
	// appSolidcraftDir is where a box has it.
	appSolidcraftDir = "/opt/solidcraft"
	// solidcraftMost is more than the unpacked program is (446 MB).
	solidcraftMost = 1 << 30
)

// solidcraftArchive is a Linux build of solidcraftVersion: its name on
// the release for this machine, and its SHA-256 from the release's
// SHA256SUMS.txt.
type solidcraftArchive struct{ arch, sum string }

// solidcraftArchives are by Go's name for the architecture; tests replace
// them, and solidcraftReleases.
var (
	solidcraftArchives = map[string]solidcraftArchive{
		"amd64": {"x86_64", "673912e367351a49bf4f58559508be53e22372fbb785bbdb9a438c5c567003ff"},
		"arm64": {"aarch64", "88be6365f720b97118a545456805373cf9fb6390f538cf6041dc90c267381fda"},
	}
	solidcraftReleases = "https://github.com/tangency-labs/solidcraft/releases/download"
)

// solidcraftHome holds the machine's copies, a folder for each version.
func solidcraftHome() string { return filepath.Join(hiShareDir(), "solidcraft") }

func solidcraftInstalled(version string) bool {
	return fileExists(filepath.Join(solidcraftHome(), version, solidcraftProgram))
}

// solidcraftInUse is the version new boxes get: the one hi pins, or while
// that isn't downloaded the newest copy here; "" when it is off.
func solidcraftInUse() string {
	if !loadAppsSettings().SolidCraft {
		return ""
	}
	if solidcraftInstalled(solidcraftVersion) {
		return solidcraftVersion
	}
	if kept := solidcraftKept(); len(kept) > 0 {
		return kept[0]
	}
	return ""
}

// solidcraftView is SolidCraft on the admin page: whether it is on, the
// version new boxes get, and the one this hi has.
type solidcraftView struct {
	On      bool   `json:"on"`
	Version string `json:"version,omitempty"`
	Pinned  string `json:"pinned"`
}

func solidcraftViewOf() solidcraftView {
	return solidcraftView{On: loadAppsSettings().SolidCraft, Version: solidcraftInUse(), Pinned: solidcraftVersion}
}

// solidcraftKept are the copies here, the last downloaded first.
func solidcraftKept() []string {
	entries, _ := os.ReadDir(solidcraftHome())
	var versions []string
	at := map[string]time.Time{}
	for _, entry := range entries {
		if !entry.IsDir() || !solidcraftInstalled(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		at[entry.Name()] = info.ModTime()
		i := 0
		for i < len(versions) && at[versions[i]].After(info.ModTime()) {
			i++
		}
		versions = append(versions[:i], append([]string{entry.Name()}, versions[i:]...)...)
	}
	return versions
}

// appSolidcraftMount gives a box the machine's copy, or nothing.
func appSolidcraftMount() []string {
	version := solidcraftInUse()
	if version == "" {
		return nil
	}
	return []string{"-v", filepath.Join(solidcraftHome(), version) + ":" + appSolidcraftDir + ":ro"}
}

// appSolidcraftEnv is what every app box and the dev box get with it. The
// second is for SolidCraft's Python and TypeScript packages, which would
// download a copy of their own. The command line itself asks for no
// updates and counts no usage: only the desktop app does.
func appSolidcraftEnv() map[string]string {
	if solidcraftInUse() == "" {
		return nil
	}
	return map[string]string{
		"SOLIDCRAFT_CLI":         appSolidcraftDir + "/" + solidcraftProgram,
		"SOLIDCRAFT_NO_DOWNLOAD": "1",
	}
}

// solidcraftReady says the pinned version is here, its editor too.
func solidcraftReady() bool {
	return solidcraftInstalled(solidcraftVersion) && solidcraftWebInstalled(solidcraftVersion)
}

// solidcraftInstall downloads what isn't here of the pinned version: the
// program, and its editor for the apps' pages. The apps start at once
// after an update: one downloads, the others wait.
func solidcraftInstall(ctx context.Context, stdout io.Writer) error {
	if solidcraftReady() {
		return nil
	}
	if err := os.MkdirAll(solidcraftHome(), 0o700); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(solidcraftHome(), ".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	if !solidcraftInstalled(solidcraftVersion) {
		if err := solidcraftInstallProgram(ctx, stdout); err != nil {
			return err
		}
	}
	if !solidcraftWebInstalled(solidcraftVersion) {
		return solidcraftInstallWeb(ctx, stdout)
	}
	return nil
}

// solidcraftInstallProgram is solidcraftInstall's first part, with the
// lock.
func solidcraftInstallProgram(ctx context.Context, stdout io.Writer) error {
	archive, ok := solidcraftArchives[runtime.GOARCH]
	if !ok || runtime.GOOS != "linux" {
		return fmt.Errorf("SolidCraft has no build hi can use for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	fmt.Fprintf(stdout, "Downloading SolidCraft %s (about 160 MB, 450 MB unpacked)...\n", solidcraftVersion)
	partial := filepath.Join(solidcraftHome(), ".part")
	os.RemoveAll(partial)
	defer os.RemoveAll(partial)
	if err := os.MkdirAll(partial, 0o755); err != nil {
		return err
	}
	name := fmt.Sprintf("solidcraft-cli-%s-linux-%s.tar.gz", solidcraftVersion, archive.arch)
	file := filepath.Join(partial, ".archive")
	if err := solidcraftDownload(ctx, solidcraftReleases+"/v"+solidcraftVersion+"/"+name, archive.sum, file); err != nil {
		return fmt.Errorf("SolidCraft %s: %w", solidcraftVersion, err)
	}
	if err := solidcraftUnpack(file, partial); err != nil {
		return fmt.Errorf("SolidCraft %s: unpacking it: %w", solidcraftVersion, err)
	}
	os.Remove(file)
	place := filepath.Join(solidcraftHome(), solidcraftVersion)
	os.RemoveAll(place) // a folder without the program
	if err := os.Rename(partial, place); err != nil {
		return err
	}
	// The boxes that run keep the copy they started with, so the one
	// before this stays; what is older goes.
	if kept := solidcraftKept(); len(kept) > 2 {
		for _, old := range kept[2:] {
			os.RemoveAll(filepath.Join(solidcraftHome(), old))
		}
	}
	return nil
}

// solidcraftDownload saves url at file, and fails unless its SHA-256 is
// sum.
func solidcraftDownload(ctx context.Context, url, sum, file string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", url, response.Status)
	}
	out, err := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, hash), io.LimitReader(response.Body, solidcraftMost))
	if closed := out.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return fmt.Errorf("the download stopped: %w", err)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != sum {
		return fmt.Errorf("the download isn't the file hi knows (SHA-256 %s, expected %s), so hi didn't keep it", got, sum)
	}
	return nil
}

// solidcraftUnpack puts the archive's files, all in one folder there,
// into dir: the program and its licences.
func solidcraftUnpack(file, dir string) error {
	in, err := os.Open(file)
	if err != nil {
		return err
	}
	defer in.Close()
	unzipped, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	reader := tar.NewReader(io.LimitReader(unzipped, solidcraftMost))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := path.Base(header.Name)
		if header.Typeflag != tar.TypeReg || strings.HasPrefix(name, ".") {
			continue
		}
		mode := os.FileMode(0o644)
		if name == solidcraftProgram {
			mode = 0o755
		}
		out, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, reader)
		if closed := out.Close(); err == nil {
			err = closed
		}
		if err != nil {
			return err
		}
	}
	if !fileExists(filepath.Join(dir, solidcraftProgram)) {
		return errors.New("the archive has no " + solidcraftProgram)
	}
	return nil
}

// appKeepSolidcraft downloads the pinned version as an app starts, when
// hi was updated to one that pins another, or that has the editor too.
// Without it the boxes keep the copy that is here.
func appKeepSolidcraft(stderr io.Writer) {
	if !loadAppsSettings().SolidCraft || solidcraftReady() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := solidcraftInstall(ctx, stderr); err != nil {
		fmt.Fprintf(stderr, "hi: %v; the apps' boxes have %s\n", err, firstNonEmpty(solidcraftInUse(), "none"))
	}
}

// serverSolidcraftCommand is hi server solidcraft [on|off].
func serverSolidcraftCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi server solidcraft [on|off]"}
	if len(args) > 1 {
		return usage
	}
	if len(args) == 1 {
		if args[0] != "on" && args[0] != "off" {
			return usage
		}
		on := args[0] == "on"
		if on {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
			defer cancel()
			if err := solidcraftInstall(ctx, stdout); err != nil {
				return err
			}
		}
		// Read after the download, which took a while.
		settings := loadAppsSettings()
		changed := settings.SolidCraft != on
		settings.SolidCraft = on
		if err := saveAppsSettings(settings); err != nil {
			return err
		}
		if changed {
			defer solidcraftNext(on, stdout)
		}
	}
	switch version := solidcraftInUse(); {
	case version == "":
		fmt.Fprintln(stdout, "SolidCraft is off: the apps on this machine can't read CAD files. hi server solidcraft on turns it on.")
	case version != solidcraftVersion:
		fmt.Fprintf(stdout, "SolidCraft is on: %s. This hi has %s, which hi server solidcraft on downloads.\n", version, solidcraftVersion)
	default:
		fmt.Fprintf(stdout, "SolidCraft is on: %s, in every app's boxes at $SOLIDCRAFT_CLI.\n", version)
		if solidcraftWebInstalled(version) {
			fmt.Fprintf(stdout, "Its editor is at %s on each app's address.\n", solidcraftWebPrefix)
		} else {
			fmt.Fprintln(stdout, "Its editor for the apps' pages isn't downloaded. hi server solidcraft on downloads it.")
		}
	}
	return nil
}

// solidcraftNext says what happens to the boxes that run now.
func solidcraftNext(on bool, stdout io.Writer) {
	fmt.Fprintln(stdout, "Production and Stage of each running app move to a new box with this change within a few minutes, on the same version and address.")
	names := adminAppNames()
	if len(names) == 0 {
		return
	}
	word := map[bool]string{true: "gets it", false: "loses it"}[on]
	fmt.Fprintf(stdout, "A dev box %s when it restarts, which stops the agents at work in it; their conversations come back:\n", word)
	for _, name := range names {
		fmt.Fprintf(stdout, "  hi app dev %s restart\n", name)
	}
}
