package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const updateRepository = "hi5sh/hi"

// These are replaced in tests.
var (
	updateAPIBase      = "https://api.github.com"
	updateDownloadBase = "https://github.com"
	updateExecutable   = os.Executable
)

var releaseTagPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

func runUpdate(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("hi update", flag.ContinueOnError)
	flags.SetOutput(stderr)
	requested := flags.String("version", "", "install this release, such as v0.7.0")
	check := flags.Bool("check", false, "only report whether an update is available")
	restart := flags.Bool("restart", false, "restart a hi server or app service that runs the old version, without asking")
	noRestart := flags.Bool("no-restart", false, "never restart a hi server or app service; print the command instead")
	back := flags.Bool("back", false, "put back the hi from before the last update")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || (*restart && *noRestart) || (*back && (*check || *requested != "")) {
		fmt.Fprintln(stderr, "usage: hi update [--version vX.Y.Z] [--check] [--restart | --no-restart]\n       hi update --back [--restart | --no-restart]")
		return 2
	}
	mode := "ask"
	switch {
	case *restart:
		mode = "yes"
	case *noRestart || *check:
		mode = "no"
	}
	if !*check && machineHasApps() {
		if err := appNeedsServer("This machine's apps"); err != nil {
			return exitCode(fmt.Errorf("%w\nhi update waits until it has one: the apps couldn't start again on the new hi", err), stderr)
		}
	}
	if *back {
		if err := updateBack(stdout); err != nil {
			return exitCode(err, stderr)
		}
	} else if err := update(*requested, *check, stdout); err != nil {
		return exitCode(err, stderr)
	}
	// An org server started before this update still runs the old binary,
	// also when this update found nothing new to install.
	if path, err := updateExecutable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			path = resolved
		}
		installed := version
		if output, err := exec.Command(path, "version").Output(); err == nil {
			installed = strings.TrimPrefix(strings.TrimSpace(string(output)), "hi ")
		}
		err := restartStaleServers(path, installed, mode, stdin, stdout, stderr)
		orgUpdateNotes(stdout)
		if err != nil && !*back && fileExists(previousBinary(path)) {
			// A service that didn't come back on the new hi has a way home.
			err = fmt.Errorf("%w\nTo put back the hi from before this update and restart on it: hi update --back --restart", err)
		}
		return exitCode(err, stderr)
	}
	return 0
}

// orgUpdateNotes says, after an update on the org server's machine, what
// it still needs: an owner, and the terminal wall's sessions removed.
func orgUpdateNotes(stdout io.Writer) {
	if dir, err := orgDirectory(""); err == nil && fileExists(filepath.Join(dir, "config.json")) && loadOrgPeople(dir).Owner == nil {
		fmt.Fprintln(stdout, orgNoOwnerLine+".")
	}
	walls, _ := filepath.Glob(filepath.Join(systemdUnitDir, "hi-wall-*.service"))
	for _, path := range walls {
		unit := filepath.Base(path)
		fmt.Fprintf(stdout, "The terminal wall is gone from hi: %s still shows the old dashboard. Make a wall link on the admin page (Server, Wall screens), then remove it:\n"+
			"  sudo systemctl disable --now %s && sudo rm %s\n", unit, unit, path)
	}
	if len(walls) > 0 {
		fmt.Fprintln(stdout, "  and, with no wall session left, its account: sudo userdel -r hi-wall")
	}
}

func update(requested string, check bool, stdout io.Writer) error {
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		return fmt.Errorf("releases exist for linux/amd64 and linux/arm64, not %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if requested != "" && !releaseTagPattern.MatchString(requested) {
		return usageError{fmt.Sprintf("invalid version %q; use a release tag such as v0.7.0", requested)}
	}

	target := requested
	if target == "" {
		latest, err := latestRelease()
		if err != nil {
			return err
		}
		target = latest
	}
	if target == version || (requested == "" && olderRelease(target, version)) {
		// The latest-release redirect can lag behind a new release for a few
		// minutes; a bare update never goes backwards.
		fmt.Fprintf(stdout, "hi %s is up to date.\n", version)
		return nil
	}
	if check {
		fmt.Fprintf(stdout, "hi %s is available (installed: %s). Run `hi update` to install it.\n", target, version)
		return nil
	}

	path, err := updatablePath()
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Updating hi %s to %s...\n", version, target)
	if err := replaceBinary(path, target); err != nil {
		return err
	}

	// Report what the new binary says it is, not what we asked for.
	output, err := exec.Command(path, "version").Output()
	if err != nil {
		return fmt.Errorf("installed %s at %s, but it did not run: %w", target, path, err)
	}
	fmt.Fprintf(stdout, "Updated %s to %s at %s.\n", version, strings.TrimPrefix(strings.TrimSpace(string(output)), "hi "), path)
	if home, err := os.UserHomeDir(); err == nil {
		if _, err := os.Stat(filepath.Join(home, skillDirectory, "SKILL.md")); err == nil {
			fmt.Fprintln(stdout, "Refresh your agent skill with `hi skill --global`, and `hi skill` in projects that have one.")
		}
	}
	return nil
}

// previousBinary is where the hi from before the last update is kept,
// beside the one at path so that putting it back is one rename.
func previousBinary(path string) string {
	return filepath.Join(filepath.Dir(path), ".hi.previous")
}

// updateBack puts back the hi from before the last update, and keeps the
// one it replaces in its place, so a second --back undoes the first.
func updateBack(stdout io.Writer) error {
	path, err := updatablePath()
	if err != nil {
		return err
	}
	previous := previousBinary(path)
	if !fileExists(previous) {
		return errors.New("there is no hi to go back to: hi keeps the one from before each update, from v2.6.363 on")
	}
	output, err := exec.Command(previous, "version").Output()
	if err != nil {
		return fmt.Errorf("the hi from before the update, at %s, does not run (%v); nothing was changed", previous, err)
	}
	// A copy, not a link: a running hi's /proc entry must still say its
	// file is gone, which is how hi update finds what to restart.
	aside, err := os.CreateTemp(filepath.Dir(path), ".hi-update-*")
	if err != nil {
		return fmt.Errorf("cannot write to %s: %w", filepath.Dir(path), err)
	}
	aside.Close()
	defer os.Remove(aside.Name())
	if err := copyBinary(path, aside.Name()); err != nil {
		return err
	}
	if err := os.Rename(previous, path); err != nil {
		return err
	}
	if err := os.Rename(aside.Name(), previous); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Went back from %s to %s at %s. hi update --back again undoes this.\n", version, strings.TrimPrefix(strings.TrimSpace(string(output)), "hi "), path)
	return nil
}

// copyBinary copies a hi with its mode, and has it on disk before it
// answers.
func copyBinary(from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	target, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		return err
	}
	if err := target.Chmod(info.Mode().Perm()); err != nil {
		target.Close()
		return err
	}
	if err := target.Sync(); err != nil {
		target.Close()
		return err
	}
	return target.Close()
}

// latestRelease finds the newest release. GitHub redirects
// /releases/latest to the release's tag page, which is not rate-limited like
// the API (60 unauthenticated calls an hour per address). The redirect can
// be stale, so when it says nothing is newer than this hi, the API has the
// last word; it's also the fallback.
func latestRelease() (string, error) {
	tag, err := latestReleaseFromRedirect(30*time.Second, version)
	if err == nil && olderRelease(version, tag) {
		return tag, nil
	}
	api, apiErr := latestReleaseFromAPI()
	switch {
	case apiErr != nil && err != nil:
		return "", apiErr
	case apiErr != nil:
		return tag, nil
	case err == nil && olderRelease(api, tag):
		return tag, nil
	}
	return api, nil
}

func latestReleaseFromAPI() (string, error) {
	var release struct {
		TagName string `json:"tag_name"`
	}
	url := fmt.Sprintf("%s/repos/%s/releases/latest", updateAPIBase, updateRepository)
	data, err := httpGet(url, 30*time.Second, 1<<20)
	if err != nil {
		return "", fmt.Errorf("find the latest release: %w", err)
	}
	if err := json.Unmarshal(data, &release); err != nil || !releaseTagPattern.MatchString(release.TagName) {
		return "", fmt.Errorf("find the latest release: unexpected answer from GitHub")
	}
	return release.TagName, nil
}

// latestReleaseFromRedirect asks the redirect with several Accept headers,
// each of which GitHub caches on its own, and takes the newest answer: on
// 2026-10-30, */* still gave v2.6.50 minutes after text/html gave v2.6.51,
// and on 2026-10-14 a request without Accept gave v2.6.1 after v2.6.2.
// asking as hi at current: a goroutine passes its own copy of version.
func latestReleaseFromRedirect(timeout time.Duration, current string) (string, error) {
	newest, err := "", error(nil)
	for _, accept := range []string{"*/*", "text/html", "application/json"} {
		tag, askErr := latestReleaseRedirect(timeout, accept, current)
		if askErr != nil {
			err = askErr
			continue
		}
		if newest == "" || olderRelease(newest, tag) {
			newest = tag
		}
	}
	if newest == "" {
		return "", err
	}
	return newest, nil
}

func latestReleaseRedirect(timeout time.Duration, accept, current string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	url := fmt.Sprintf("%s/%s/releases/latest", updateDownloadBase, updateRepository)
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", "hi/"+current)
	request.Header.Set("Accept", accept)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	response.Body.Close()
	location := response.Header.Get("Location")
	tag := location[strings.LastIndex(location, "/")+1:]
	if response.StatusCode/100 != 3 || !strings.Contains(location, "/releases/tag/") || !releaseTagPattern.MatchString(tag) {
		return "", fmt.Errorf("no release redirect (HTTP %d)", response.StatusCode)
	}
	return tag, nil
}

// updatablePath is the running binary, if hi may replace it: a regular file
// owned by the current user in a directory the user can write to.
func updatablePath() (string, error) {
	executable, err := updateExecutable()
	if err != nil {
		return "", err
	}
	path, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file; reinstall with the installer", path)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && int(stat.Uid) != os.Geteuid() {
		return "", fmt.Errorf("%s belongs to another user; update it as that user", path)
	}
	return path, nil
}

// replaceBinary downloads a release next to path, verifies its checksum,
// runs it once, keeps the hi it replaces (previousBinary), and renames it
// over path. Any failure leaves path untouched.
func replaceBinary(path, tag string) error {
	asset := "hi-linux-" + runtime.GOARCH
	base := fmt.Sprintf("%s/%s/releases/download/%s/", updateDownloadBase, updateRepository, tag)

	sums, err := httpGet(base+"checksums.txt", time.Minute, 1<<20)
	if err != nil {
		return fmt.Errorf("download checksums for %s: %w", tag, err)
	}
	expected := checksumFor(sums, asset)
	if expected == "" {
		return fmt.Errorf("the %s checksums do not list %s", tag, asset)
	}

	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".hi-update-*")
	if err != nil {
		return fmt.Errorf("cannot write to %s: %w", directory, err)
	}
	defer os.Remove(temporary.Name())

	if err := download(base+asset, temporary); err != nil {
		temporary.Close()
		return fmt.Errorf("download %s %s: %w", tag, asset, err)
	}
	if _, err := temporary.Seek(0, io.SeekStart); err != nil {
		temporary.Close()
		return err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, temporary); err != nil {
		temporary.Close()
		return err
	}
	// On disk before it takes the old one's place: a power cut right after
	// the rename must not leave an empty hi.
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if actual := hex.EncodeToString(hash.Sum(nil)); actual != expected {
		return fmt.Errorf("checksum mismatch for %s %s; nothing was changed", tag, asset)
	}

	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if err := os.Chmod(temporary.Name(), info.Mode().Perm()|0o100); err != nil {
		return err
	}
	// It runs before it replaces a hi that does.
	if err := exec.Command(temporary.Name(), "version").Run(); err != nil {
		return fmt.Errorf("the downloaded %s %s does not run on this machine (%v); nothing was changed", tag, asset, err)
	}
	// hi update --back puts this one back.
	kept, err := os.CreateTemp(directory, ".hi-update-*")
	if err != nil {
		return fmt.Errorf("cannot write to %s: %w", directory, err)
	}
	kept.Close()
	defer os.Remove(kept.Name())
	if err := copyBinary(path, kept.Name()); err != nil {
		return fmt.Errorf("keep the hi from before the update: %w; nothing was changed", err)
	}
	if err := os.Rename(kept.Name(), previousBinary(path)); err != nil {
		return fmt.Errorf("keep the hi from before the update: %w; nothing was changed", err)
	}
	return os.Rename(temporary.Name(), path)
}

// olderRelease reports whether release tag a is older than b. Versions that
// are not release tags, such as development builds, are never newer.
func olderRelease(a, b string) bool {
	if !releaseTagPattern.MatchString(a) || !releaseTagPattern.MatchString(b) {
		return false
	}
	var left, right [3]int
	fmt.Sscanf(a, "v%d.%d.%d", &left[0], &left[1], &left[2])
	fmt.Sscanf(b, "v%d.%d.%d", &right[0], &right[1], &right[2])
	for i := range left {
		if left[i] != right[i] {
			return left[i] < right[i]
		}
	}
	return false
}

func checksumFor(sums []byte, asset string) string {
	scanner := bufio.NewScanner(bytes.NewReader(sums))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset && len(fields[0]) == 64 {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

func httpGet(url string, timeout time.Duration, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "hi/"+version)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusNotFound {
			return nil, errors.New("not found (does that release exist?)")
		}
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	return io.ReadAll(io.LimitReader(response.Body, limit))
}

func download(url string, destination io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "hi/"+version)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}
	_, err = io.Copy(destination, io.LimitReader(response.Body, 200<<20))
	return err
}
