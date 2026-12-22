package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A file on the board: kept once, named by what is in it, on a part under
// a name of its own, and gone a week after no board names it.
func TestAppCanvasFiles(t *testing.T) {
	setupAppTest(t)
	const team = "payments"
	if err := os.MkdirAll(appDir(team), 0o700); err != nil {
		t.Fatal(err)
	}
	keep := func(name, data string) appCanvasFile {
		t.Helper()
		file, err := keepAppCanvasFile(team, name, strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	shot, again := keep("a.png", "one"), keep("b.png", "one")
	if shot.ID != again.ID || !strings.HasSuffix(shot.ID, ".png") || shot.Size != 3 {
		t.Fatalf("%+v %+v", shot, again)
	}
	if odd := keep("../../x[1].ta r.gz\n", "two"); odd.Name != "-..-x-1-.ta r.gz" || filepath.Base(odd.ID) != odd.ID {
		t.Fatalf("%+v", odd)
	}
	for name, data := range map[string]string{"empty": "", "big": string(bytes.Repeat([]byte("x"), appMaxAttachment+1))} {
		if _, err := keepAppCanvasFile(team, name, strings.NewReader(data)); err == nil {
			t.Error(name + " was kept")
		}
	}
	// On a part: two of one name get names of their own; what isn't a
	// file's id is refused.
	csv := keep("a.png", "three")
	put := func(v string) error {
		_, _, err := changeAppCanvas(team, func(c *appCanvas) error {
			return c.apply([]appCanvasOp{{Op: "add", On: "parts", ID: "prices", V: []byte(v)}}, "Olga")
		})
		return err
	}
	if err := put(`{"given": [{"id": "` + shot.ID + `", "name": "a.png"}, {"id": "` + csv.ID + `", "name": "A.png"}]}`); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../dev-canvas.json", "", shot.ID + "/../x"} {
		if put(`{"given": [{"id": "`+bad+`", "name": "a"}]}`) == nil {
			t.Errorf("%q is on the board", bad)
		}
	}
	b := &appBroker{team: team}
	files, err := b.canvasGiven("prices")
	if err != nil || len(files) != 2 || files[0].Name != "a.png" || files[1].Name != "A-2.png" || string(files[1].Data) != "three" {
		t.Fatalf("%v %+v", err, files)
	}
	board, _ := loadAppCanvas(team)
	if box := board.box("prices"); box.w != 252 || box.h != 184 {
		t.Fatalf("%+v has no room for its picture", box)
	}
	// The box's side: saved where the agent can look.
	home := t.TempDir()
	t.Setenv("HOME", home)
	var out bytes.Buffer
	if err := appSaveCanvasFiles("prices", files, &out); err != nil || !fileExists(filepath.Join(home, "hi/canvas/prices/A-2.png")) {
		t.Fatal(err, out.String())
	}
	if text, err := board.text(appCanvasFacts{}, "prices"); err != nil || !strings.Contains(text, "hi dev canvas files prices") {
		t.Fatal(err, text)
	}
	// The one no board names goes after a week; one a release's board
	// names stays.
	if err := keepAppCanvasAt(team, 1); err != nil {
		t.Fatal(err)
	}
	if err := put(`{"given": []}`); err != nil {
		t.Fatal(err)
	}
	count := func() int { entries, _ := os.ReadDir(appCanvasFilesDir(team)); return len(entries) }
	if sweepAppCanvasFiles(team, time.Now()); count() != 3 {
		t.Fatal(count())
	}
	if sweepAppCanvasFiles(team, time.Now().Add(8*24*time.Hour)); count() != 2 {
		t.Fatal(count())
	}
}

// A web page or an SVG someone drops is a download, never a page on the
// dev page's address; a picture is shown, and kept by the browser.
func TestAppCanvasFileServed(t *testing.T) {
	setupAppTest(t)
	const team = "payments"
	if err := os.MkdirAll(appDir(team), 0o700); err != nil {
		t.Fatal(err)
	}
	mux, may := http.NewServeMux(), true
	b := &appBroker{team: team}
	b.devCanvasFileRoutes(mux, func(w http.ResponseWriter, _ *http.Request) (appPersonKey, bool) {
		if !may {
			w.WriteHeader(http.StatusUnauthorized)
		}
		return appPersonKey{}, may
	}, func(w http.ResponseWriter, code int, _ any) { w.WriteHeader(code) }, func(w http.ResponseWriter, code int, _ error) { w.WriteHeader(code) })
	ask := func(method, query, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, appDevPagePrefix+"api/canvas/file?"+query, strings.NewReader(body)))
		return w
	}
	for name, download := range map[string]bool{"a.html": true, "a.svg": true, "a.png": false} {
		file, err := keepAppCanvasFile(team, name, strings.NewReader("<script>1</script>"))
		if err != nil {
			t.Fatal(err)
		}
		w := ask("GET", "id="+file.ID+"&name=my+"+name, "")
		head := w.Header()
		if w.Code != http.StatusOK || strings.HasPrefix(head.Get("Content-Disposition"), "attachment") != download || head.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.HasPrefix(head.Get("Content-Security-Policy"), "sandbox;") || strings.Contains(head.Get("Content-Type"), "html") || strings.Contains(head.Get("Content-Type"), "svg") {
			t.Errorf("%s: %d %v", name, w.Code, head)
		}
	}
	for _, id := range []string{"../dev-canvas.json", "", strings.Repeat("0", 32)} {
		if w := ask("GET", "id="+id, ""); w.Code != http.StatusNotFound {
			t.Errorf("%q: %d", id, w.Code)
		}
	}
	may = false
	if ask("GET", "id=x", "").Code != http.StatusUnauthorized || ask("POST", "name=a.png", "x").Code != http.StatusUnauthorized {
		t.Error("someone who can't build got in")
	}
}
