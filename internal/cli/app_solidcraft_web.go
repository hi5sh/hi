package cli

// SolidCraft's editor in an app's page: its web app, at /__hi/cad/ on each
// of the app's addresses while SolidCraft is on. The app frames it from
// its own origin, hands it a design, and takes the changed one back (the
// hi-dev-3d skill's editor.ts). It runs in the person's browser: the
// server only sends its files, which are SolidCraft's own, unchanged.
//
// Spec: docs/specs/approved/hi_3d.md, release 3.

import (
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// solidcraftWebPrefix is where an app's address has the editor.
const solidcraftWebPrefix = appHelperPrefix + "cad/"

// solidcraftWebSum is the web app's SHA-256, from the release's
// SHA256SUMS.txt; tests replace it.
var solidcraftWebSum = "8169939c56a73eb402a2c26e2c24f401381677247ccf441db238fad8417b860d"

// solidcraftWebDir holds a version's web app, each file compressed as
// <name>.gz: the largest is 278 MB, and 97 MB so.
func solidcraftWebDir(version string) string {
	return filepath.Join(solidcraftHome(), version, "web")
}

func solidcraftWebInstalled(version string) bool {
	return fileExists(filepath.Join(solidcraftWebDir(version), "index.html.gz"))
}

// solidcraftInstallWeb adds the web app to the pinned version's folder.
// solidcraftInstall calls it, with the lock.
func solidcraftInstallWeb(ctx context.Context, stdout io.Writer) error {
	fmt.Fprintf(stdout, "Downloading SolidCraft's editor %s (about 120 MB)...\n", solidcraftVersion)
	partial := filepath.Join(solidcraftHome(), ".part-web")
	os.RemoveAll(partial)
	defer os.RemoveAll(partial)
	if err := os.MkdirAll(partial, 0o755); err != nil {
		return err
	}
	file := filepath.Join(solidcraftHome(), ".part-web.zip")
	defer os.Remove(file)
	name := fmt.Sprintf("solidcraft-web-%s.zip", solidcraftVersion)
	if err := solidcraftDownload(ctx, solidcraftReleases+"/v"+solidcraftVersion+"/"+name, solidcraftWebSum, file); err != nil {
		return fmt.Errorf("SolidCraft's editor %s: %w", solidcraftVersion, err)
	}
	if err := solidcraftUnpackWeb(file, partial); err != nil {
		return fmt.Errorf("SolidCraft's editor %s: unpacking it: %w", solidcraftVersion, err)
	}
	place := solidcraftWebDir(solidcraftVersion)
	os.RemoveAll(place) // a folder without the page
	return os.Rename(partial, place)
}

// solidcraftUnpackWeb puts the archive's files, all under one folder
// there, into dir, each as a .gz.
func solidcraftUnpackWeb(file, dir string) error {
	archive, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer archive.Close()
	for _, entry := range archive.File {
		_, name, _ := strings.Cut(entry.Name, "/")
		if !entry.Mode().IsRegular() || name == "" {
			continue
		}
		if !filepath.IsLocal(name) {
			return fmt.Errorf("it has a file outside its folder: %q", entry.Name)
		}
		place := filepath.Join(dir, filepath.FromSlash(name)+".gz")
		if err := os.MkdirAll(filepath.Dir(place), 0o755); err != nil {
			return err
		}
		if err := solidcraftGzip(entry, place); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	if !fileExists(filepath.Join(dir, "index.html.gz")) {
		return errors.New("the archive has no index.html")
	}
	return nil
}

// solidcraftGzip writes a file of the archive as a .gz. Both hold the same
// deflate stream, so it is copied and not compressed again, which would
// take a server's processor half a minute.
func solidcraftGzip(entry *zip.File, place string) error {
	if entry.Method != zip.Deflate || entry.UncompressedSize64 > solidcraftMost {
		return fmt.Errorf("hi can't keep it: method %d, %d bytes", entry.Method, entry.UncompressedSize64)
	}
	stream, err := entry.OpenRaw()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(place, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	// RFC 1952: a header with nothing in it, the stream, and the
	// contents' CRC-32 and size.
	_, err = out.Write([]byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 255})
	if err == nil {
		_, err = io.Copy(out, stream)
	}
	if err == nil {
		end := binary.LittleEndian.AppendUint32(nil, entry.CRC32)
		_, err = out.Write(binary.LittleEndian.AppendUint32(end, uint32(entry.UncompressedSize64)))
	}
	if closed := out.Close(); err == nil {
		err = closed
	}
	return err
}

// solidcraftWebTypes are the types of the web app's files. A browser
// compiles the program as it arrives only when it is application/wasm.
var solidcraftWebTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".json":        "application/json",
	".webmanifest": "application/manifest+json",
	".wasm":        "application/wasm",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".ttf":         "font/ttf",
	".otf":         "font/otf",
	".txt":         "text/plain; charset=utf-8",
	".md":          "text/plain; charset=utf-8",
}

// solidcraftHashed is a file with its hash in its name, which never
// changes.
var solidcraftHashed = regexp.MustCompile(`-[0-9a-f]{16}(_bg)?\.[a-z]+$`)

// solidcraftWebPolicy keeps the editor to the app's own address: it needs
// nothing from elsewhere, and a design can't make it call anyone.
const solidcraftWebPolicy = "default-src 'self'; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; worker-src 'self' blob:; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' data: blob:; object-src 'none'; base-uri 'none'; form-action 'none'"

// solidcraftWeb answers under solidcraftWebPrefix.
func solidcraftWeb(w http.ResponseWriter, r *http.Request) {
	version := solidcraftInUse()
	name := strings.TrimPrefix(path.Clean("/"+strings.TrimPrefix(r.URL.Path, solidcraftWebPrefix)), "/")
	if name == "" {
		name = "index.html"
	}
	if version == "" {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(filepath.Join(solidcraftWebDir(version), filepath.FromSlash(name)+".gz"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	kind := solidcraftWebTypes[path.Ext(name)]
	if kind == "" {
		kind = "application/octet-stream"
	}
	header := w.Header()
	header.Set("Content-Type", kind)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", solidcraftWebPolicy)
	header.Set("Vary", "Accept-Encoding")
	etag := `"` + version + `"`
	header.Set("ETag", etag)
	if solidcraftHashed.MatchString(name) {
		header.Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		header.Set("Cache-Control", "no-cache")
	}
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	var body io.Reader = file
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		header.Set("Content-Encoding", "gzip")
		if info, err := file.Stat(); err == nil {
			header.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		}
	} else if body, err = gzip.NewReader(file); err != nil {
		http.Error(w, "the file is damaged: hi server solidcraft on", http.StatusInternalServerError)
		return
	}
	if r.Method != http.MethodHead {
		io.Copy(w, body)
	}
}
