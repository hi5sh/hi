package cli

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	hi "github.com/hi5sh/hi"
)

// The board asks whether the app answers, to load a page's frame again.
func TestAppDevCanvasAnswers(t *testing.T) {
	b, _ := appTestDevPage(t)
	page := b.devPageHandler()
	ask := func(key, slot, path string) (int, appCanvasAnswer) {
		t.Helper()
		status, body := appTestDevPageCall(t, page, key, "GET", "api/canvas/answers?slot="+slot+"&path="+url.QueryEscape(path), nil)
		var answer appCanvasAnswer
		json.Unmarshal([]byte(body), &answer)
		return status, answer
	}
	os.Remove(appSlotPath("payments", appSlotProduction))
	if status, answer := ask(appTestOwnerKey, "production", "/"); status != http.StatusOK || answer.Up {
		t.Fatal("before it is there: ", status, answer)
	}
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/orders?open=1":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		case "/moved":
			http.Redirect(w, r, "http://127.0.0.1:1/", http.StatusFound)
		case "/list.json":
			w.Header().Set("Content-Type", "application/json")
		default:
			http.NotFound(w, r)
		}
	}))
	port := app.Listener.Addr().(*net.TCPAddr).Port
	os.MkdirAll(filepath.Dir(appSlotPath("payments", appSlotProduction)), 0o700)
	if err := saveAppSlot("payments", appPreview{Slot: appSlotProduction, HostPort: port}); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]appCanvasAnswer{
		"/orders?open=1#top": {Up: true, Page: true}, "/moved": {Up: true}, "/list.json": {Up: true}, "/none": {Up: true},
	} {
		if status, answer := ask(appTestOwnerKey, "production", path); status != http.StatusOK || answer != want {
			t.Errorf("%s: %d %+v", path, status, answer)
		}
	}
	for _, bad := range [][2]string{{"docs", "/"}, {"production", ""}, {"production", "orders"}, {"production", "//evil.example/"}, {"production", "http://evil.example/"}} {
		if status, _ := ask(appTestOwnerKey, bad[0], bad[1]); status != http.StatusBadRequest {
			t.Error(bad, status)
		}
	}
	if status, _ := ask(appTestAskerKey, "production", "/"); status == http.StatusOK {
		t.Error("someone who doesn't build asked")
	}
	app.Close()
	if status, answer := ask(appTestOwnerKey, "production", "/orders"); status != http.StatusOK || answer.Up {
		t.Fatal("stopped: ", status, answer)
	}
	if !strings.Contains(string(hi.AppCanvasScript), `"canvas/answers?slot="`) {
		t.Error("the board doesn't ask")
	}
}
