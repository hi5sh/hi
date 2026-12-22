package cli

// Pictures and files on the board (docs/specs/approved/
// hi_app_dev_canvas.md, release 6): what someone dropped on it or pasted.
// A part has them ("given"), and its task takes them to the agent that
// builds it. They are in dev-canvas-files, in the app's folder, each named
// by what is in it, so the same file twice is kept once.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	appCanvasMaxGiven = 20        // files on one part
	appCanvasMaxFiles = 500 << 20 // all the board's files together
	// appCanvasFileRest is how long a file no board names stays: someone
	// can undo what took it off.
	appCanvasFileRest = 7 * 24 * time.Hour
)

// appCanvasFile is a file on the board: ID is its name in
// dev-canvas-files, Name what the person's file was called.
type appCanvasFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	// URL is the page it was read from (app_devcanvas_links.go), and Live
	// says a frame may show that page.
	URL  string `json:"url,omitempty"`
	Live bool   `json:"live,omitempty"`
	// Says is how a text begins, for its part to show.
	Says string `json:"says,omitempty"`
}

var (
	appCanvasFileID  = regexp.MustCompile(`^[0-9a-f]{32}(?:\.[a-z0-9]{1,8})?$`)
	appCanvasPicture = regexp.MustCompile(`\.(?:png|jpe?g|gif|webp)$`)
	appCanvasFileExt = regexp.MustCompile(`^\.[a-z0-9]{1,8}$`)
)

func appCanvasFilesDir(team string) string { return filepath.Join(appDir(team), "dev-canvas-files") }

// faced says a part shows one of its files: a picture, a page, or how a
// text begins.
func (p *appCanvasPart) faced() bool {
	return slices.ContainsFunc(p.Given, func(file appCanvasFile) bool {
		return appCanvasPicture.MatchString(file.ID) || file.Live || file.Says != ""
	})
}

// tidyGiven checks a part's files, and gives each a name of its own.
func (p *appCanvasPart) tidyGiven() error {
	if len(p.Given) > appCanvasMaxGiven {
		return fmt.Errorf("a part holds %d files at most", appCanvasMaxGiven)
	}
	taken := map[string]bool{}
	for i := range p.Given {
		file := &p.Given[i]
		if !appCanvasFileID.MatchString(file.ID) {
			return fmt.Errorf("%q isn't a file on the board", file.ID)
		}
		if file.URL != "" {
			address, err := appCanvasURL(file.URL)
			if err != nil {
				return err
			}
			file.URL = address.String()
		}
		file.Live = file.Live && file.URL != ""
		file.Says = appCanvasTidySays(file.Says)
		name := appCanvasFileName(file.Name)
		ext := filepath.Ext(name)
		for n, base := 2, strings.TrimSuffix(name, ext); taken[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s-%d%s", base, n, ext)
		}
		taken[strings.ToLower(name)] = true
		file.Name = name
	}
	return nil
}

// appCanvasFileName is a file's name, fit for a folder and for a task's
// text, where it stands in brackets.
func appCanvasFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r < ' ' || r == 0x7f:
			return -1
		case strings.ContainsRune(`/\[]`, r):
			return '-'
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.Join(strings.Fields(name), " "), ".")
	if ext := filepath.Ext(name); len([]rune(name)) > 120 && len(ext) < 20 {
		name = string([]rune(name)[:100]) + ext
	} else if len([]rune(name)) > 120 {
		name = string([]rune(name)[:120])
	}
	return firstNonEmpty(name, "file")
}

// keepAppCanvasFile keeps a file for the board.
func keepAppCanvasFile(team, name string, from io.Reader) (appCanvasFile, error) {
	data, err := io.ReadAll(io.LimitReader(from, appMaxAttachment+1))
	switch {
	case err != nil:
		return appCanvasFile{}, err
	case len(data) == 0:
		return appCanvasFile{}, fmt.Errorf("%s is empty", appCanvasFileName(name))
	case len(data) > appMaxAttachment:
		return appCanvasFile{}, fmt.Errorf("%s is larger than %d MB", appCanvasFileName(name), appMaxAttachment>>20)
	}
	sum := sha256.Sum256(data)
	file := appCanvasFile{ID: hex.EncodeToString(sum[:16]), Name: appCanvasFileName(name), Size: int64(len(data))}
	if ext := strings.ToLower(filepath.Ext(file.Name)); appCanvasFileExt.MatchString(ext) {
		file.ID += ext
		file.Says = appCanvasSays(data, ext)
	}
	unlock, err := lockFile(appCanvasPath(team) + ".lock")
	if err != nil {
		return appCanvasFile{}, err
	}
	defer unlock()
	dir := appCanvasFilesDir(team)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return appCanvasFile{}, err
	}
	path := filepath.Join(dir, file.ID)
	if fileExists(path) { // as new: a rest that starts now
		return file, os.Chtimes(path, time.Now(), time.Now())
	}
	if left := sweepAppCanvasFiles(team, time.Now()); left+file.Size > appCanvasMaxFiles {
		return appCanvasFile{}, fmt.Errorf("the board's files come to %s, the most it holds. Take some off", formatDataSize(appCanvasMaxFiles))
	}
	return file, writeFileAtomic(path, data, 0o600)
}

// sweepAppCanvasFiles removes the files that no board names, now's or a
// release's, once they have rested, and returns how much is left. When a
// board can't be read, nothing goes.
func sweepAppCanvasFiles(team string, now time.Time) int64 {
	entries, _ := os.ReadDir(appCanvasFilesDir(team))
	boards, readable := [][]byte{}, true
	paths := []string{appCanvasPath(team)}
	for _, version := range appCanvasPast(team) {
		paths = append(paths, appCanvasPastPath(team, version))
	}
	var left int64
	for i, entry := range entries {
		if i == 0 { // no files, nothing to read
			for _, path := range paths {
				data, err := os.ReadFile(path)
				readable = readable && (err == nil || errors.Is(err, os.ErrNotExist))
				boards = append(boards, data)
			}
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		named := !appCanvasFileID.MatchString(entry.Name()) || slices.ContainsFunc(boards, func(board []byte) bool { return bytes.Contains(board, []byte(entry.Name())) })
		if readable && !named && now.Sub(info.ModTime()) > appCanvasFileRest && os.Remove(filepath.Join(appCanvasFilesDir(team), entry.Name())) == nil {
			continue
		}
		left += info.Size()
	}
	return left
}

// readAppCanvasFiles reads files of the board, to go with a task or to an
// agent.
func readAppCanvasFiles(team string, files []appCanvasFile) ([]appAttachment, error) {
	var out []appAttachment
	var total int64
	for _, file := range files {
		if !appCanvasFileID.MatchString(file.ID) {
			return nil, fmt.Errorf("%q isn't a file on the board", file.ID)
		}
		path := filepath.Join(appCanvasFilesDir(team), file.ID)
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("hi doesn't have %s any more. Take it off the part and add it again", appCanvasFileName(file.Name))
		}
		if total += info.Size(); total > appMaxAttachments {
			return nil, fmt.Errorf("the files come to more than %d MB, the most one task takes", appMaxAttachments>>20)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		out = append(out, appAttachment{Name: appCanvasFileName(file.Name), Data: data})
	}
	return out, nil
}

// devCanvasFileRoutes keep and send the board's files on the dev page.
func (b *appBroker) devCanvasFileRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	mux.HandleFunc("POST "+appDevPagePrefix+"api/canvas/file", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		file, err := keepAppCanvasFile(b.team, r.URL.Query().Get("name"), r.Body)
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, file)
	})
	mux.HandleFunc("GET "+appDevPagePrefix+"api/canvas/file", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		id := r.URL.Query().Get("id")
		path := filepath.Join(appCanvasFilesDir(b.team), id)
		if !appCanvasFileID.MatchString(id) || !fileExists(path) {
			failure(w, http.StatusNotFound, errors.New("hi doesn't have this file any more"))
			return
		}
		appDevAttachmentHeaders(w, path, appCanvasFileName(r.URL.Query().Get("name")))
		// What is in it is in its name: it never changes.
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		http.ServeFile(w, r, path)
	})
}

// canvasGiven are a part's files, for hi dev canvas files.
func (b *appBroker) canvasGiven(id string) ([]appAttachment, error) {
	board, err := loadAppCanvas(b.team)
	if err != nil {
		return nil, err
	}
	part := board.Parts[id]
	if part == nil {
		return nil, fmt.Errorf("%q isn't on the board; the parts are %s", id, strings.Join(board.partIDs(), ", "))
	}
	if len(part.Given) == 0 {
		return nil, fmt.Errorf("%s has no pictures or files", id)
	}
	return readAppCanvasFiles(b.team, part.Given)
}

// appSaveCanvasFiles writes a part's files in a box, to
// ~/hi/canvas/<part>/, and says where.
func appSaveCanvasFiles(part string, files []appAttachment, stdout io.Writer) error {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "hi", "canvas", part)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "What people put on %s, in %s:\n", part, dir)
	for _, file := range files {
		path := filepath.Join(dir, filepath.Base(file.Name))
		if err := os.WriteFile(path, file.Data, 0o600); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "  %s\n", path)
	}
	return nil
}
