package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A browser shows a page in a frame by these rules, so hi says the same.
func TestAppCanvasMayFrame(t *testing.T) {
	const page = "https://payments-dev.apps.example.com"
	for _, c := range []struct {
		csp, xfo string
		want     bool
	}{
		{"", "", true},
		{"", "SAMEORIGIN", false},
		{"", "deny", false},
		{"", "ALLOW-FROM https://a.example", true}, // browsers don't know it
		{"default-src 'self'", "DENY", false},
		{"frame-ancestors 'none'", "", false},
		{"frame-ancestors 'self' https://app.other.example", "", false},
		{"frame-ancestors *", "DENY", true}, // frame-ancestors is the one that counts
		{"script-src 'self'; Frame-Ancestors https:", "", true},
		{"frame-ancestors http:", "", false},
		{"frame-ancestors https://*.apps.example.com", "", true},
		{"frame-ancestors *.example.com", "", true},
		{"frame-ancestors payments-dev.apps.example.com:*", "", true},
		{"frame-ancestors https://apps.example.com", "", false},
		{"frame-ancestors *, frame-ancestors 'none'", "", false}, // each policy has to allow it
	} {
		header := http.Header{}
		if c.csp != "" {
			header.Set("Content-Security-Policy", c.csp)
		}
		if c.xfo != "" {
			header.Set("X-Frame-Options", c.xfo)
		}
		if got := appCanvasMayFrame(header, page); got != c.want {
			t.Errorf("%q %q: %v", c.csp, c.xfo, got)
		}
	}
	// What a site only reports, it allows.
	if !appCanvasMayFrame(http.Header{"Content-Security-Policy-Report-Only": {"frame-ancestors 'none'"}}, page) {
		t.Error("a report-only policy counted")
	}
}

func TestAppCanvasSays(t *testing.T) {
	for _, c := range []struct{ data, ext, want string }{
		{"part,price\nBolt,4.20\n", ".csv", "part,price\nBolt,4.20"},
		{"\ufeffHej\r\n\x00\x07d\u00e5", ".txt", "Hej\nd\u00e5"},
		{"\xff\xfeH\x00i\x00", ".txt", ""},
		{"<b>x</b>", ".html", ""},
		{"", ".txt", ""},
		{strings.Repeat("\u00e5", 5000), ".md", strings.Repeat("\u00e5", appCanvasMaxSays)},
		{"x" + strings.Repeat("\u00e5", 5000), ".md", "x" + strings.Repeat("\u00e5", appCanvasMaxSays-1)},
	} {
		if got := appCanvasSays([]byte(c.data), c.ext); got != c.want {
			t.Errorf("%.20q %s: %.60q", c.data, c.ext, got)
		}
	}
}

// linkTest is a small web, and a web box that reads it.
func linkTest(t *testing.T) (site string, asked *[]string) {
	setupAppTest(t)
	if err := os.MkdirAll(appDir("payments"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := saveApp(appConfig{Name: "payments"}); err != nil {
		t.Fatal(err)
	}
	asked = &[]string{}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked = append(*asked, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/robots.txt":
			w.Write([]byte("User-agent: *\nDisallow: /private\n"))
		case "/shut":
			w.Header().Set("X-Frame-Options", "DENY")
			fallthrough
		case "/open", "/private/x":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(`<html><head><title>Price &amp; list</title><meta name="description" content="All our prices"></head><body>x</body></html>`))
		case "/plan.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("png"))
		case "/robot-check":
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	t.Cleanup(web.Close)
	var tall bytes.Buffer
	png.Encode(&tall, image.NewGray(image.Rect(0, 0, 80, 5000)))
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		decodeBody(r, 1<<20, &body)
		*asked = append(*asked, "box "+strings.TrimPrefix(body["url"].(string), "http://shop.example"))
		status := 200
		if strings.HasSuffix(body["url"].(string), "/robot-check") {
			status = 403
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
			"markdown": "# Prices\n\nBolt 4.20", "screenshot": "data:image/png;base64," + base64.StdEncoding.EncodeToString(tall.Bytes()),
			"metadata": map[string]any{"title": "Prices", "statusCode": status}}})
	}))
	t.Cleanup(box.Close)

	host := strings.TrimPrefix(web.URL, "http://")
	client, look, local, robots := appCanvasWebClient, boxLookupIP, appWebLocalURL, appWebRobotsFetch
	t.Cleanup(func() {
		appCanvasWebClient, boxLookupIP, appWebLocalURL, appWebRobotsFetch = client, look, local, robots
		appWebRobotsCache.mu.Lock()
		clear(appWebRobotsCache.by)
		appWebRobotsCache.mu.Unlock()
	})
	appCanvasWebClient = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, host)
	}}}
	appWebLocalURL = func() string { return box.URL }
	appWebRobotsFetch = func(string) (int, string, error) { return 200, "User-agent: *\nDisallow: /private\n", nil }
	boxLookupIP = func(_ context.Context, name string) ([]net.IP, error) {
		switch name {
		case "shop.example":
			return []net.IP{net.IPv4(93, 184, 216, 34)}, nil
		case "wiki.corp.example":
			return []net.IP{net.IPv4(10, 0, 0, 7)}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: name}
	}
	return "http://shop.example", asked
}

func TestReadAppCanvasLink(t *testing.T) {
	site, asked := linkTest(t)
	const page = "http://dev.example" // over http, as the small web is
	read := func(raw string) (appCanvasLink, string) {
		t.Helper()
		*asked = nil
		link, err := readAppCanvasLink(context.Background(), "payments", raw, page)
		if err != nil {
			t.Fatal(raw, err)
		}
		last := link.Files[len(link.Files)-1]
		data, _ := os.ReadFile(filepath.Join(appCanvasFilesDir("payments"), last.ID))
		return link, string(data)
	}
	// A page: the top of its picture, and its text.
	link, text := read(site + "/open")
	if len(link.Files) != 2 || link.Title != "Price & list" || link.Why != "" || !link.Files[0].Live || link.Files[0].URL != site+"/open" ||
		link.Files[0].Name != "shop.example-open.png" || link.Files[1].Says != "All our prices" || !strings.Contains(text, "Bolt 4.20") || !strings.Contains(text, "isn't asked of you") {
		t.Fatalf("%+v\n%s", link, text)
	}
	data, _ := os.ReadFile(filepath.Join(appCanvasFilesDir("payments"), link.Files[0].ID))
	if size, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || size.Height != appCanvasMaxTall {
		t.Fatal(size, err)
	}
	if link, _ = read(site + "/shut"); link.Files[0].Live {
		t.Error("a site that refuses frames is live")
	}
	// A check for robots: a person can pass it, so it may be live.
	if link, _ = read(site + "/robot-check"); !link.Files[0].Live || !strings.Contains(link.Why, "403") {
		t.Errorf("%+v", link)
	}
	// robots.txt says no: hi asks only whether a frame may show it.
	link, text = read(site + "/private/x")
	if len(link.Files) != 1 || !link.Files[0].Live || !strings.Contains(link.Why, "robots.txt") || !strings.Contains(text, "could not read") || !reflect.DeepEqual(*asked, []string{"HEAD /private/x"}) {
		t.Errorf("%+v %v\n%s", link, *asked, text)
	}
	// Inside the network, and a name nobody has: nothing is asked.
	for _, raw := range []string{"http://wiki.corp.example/x", "http://nowhere.example/"} {
		if link, text = read(raw); len(*asked) != 0 || len(link.Files) != 1 || !link.Files[0].Live || link.Why == "" || !strings.Contains(text, raw) {
			t.Errorf("%s: %+v %v", raw, link, *asked)
		}
	}
	// A picture's address is the picture.
	if link, _ = read(site + "/plan.png"); len(link.Files) != 1 || link.Files[0].Name != "plan.png" || link.Files[0].Live || !appCanvasPicture.MatchString(link.Files[0].ID) {
		t.Errorf("%+v", link)
	}
	// Without a web box, the address and what the page says of itself.
	appWebLocalURL = func() string { return "" }
	if link, _ = read(site + "/open"); len(link.Files) != 1 || link.Title != "Price & list" || !strings.Contains(link.Why, "takes no pictures") {
		t.Errorf("%+v", link)
	}
	for _, raw := range []string{"javascript:alert(1)", "file:///etc/passwd", "shop.example", "", "https://", "https://a.example/" + strings.Repeat("x", appCanvasMaxURL)} {
		if _, err := readAppCanvasLink(context.Background(), "payments", raw, page); err == nil {
			t.Errorf("%.40q is a link", raw)
		}
	}
}

// Only people put pages and files on the board: a page that is live there
// loads in everyone's browser, which is a way out past the box's sites.
func TestAppCanvasAgentsGiveNothing(t *testing.T) {
	kind := reflect.TypeFor[appCanvasDrawPart]()
	for i := range kind.NumField() {
		if name := strings.ToLower(kind.Field(i).Name); name == "given" || name == "url" || name == "live" {
			t.Errorf("an agent can set %s on a part", name)
		}
	}
	setupAppTest(t)
	if err := os.MkdirAll(appDir("payments"), 0o700); err != nil {
		t.Fatal(err)
	}
	set := func(v string) (appCanvas, error) {
		board, _, err := changeAppCanvas("payments", func(c *appCanvas) error {
			return c.apply([]appCanvasOp{{Op: "add", On: "parts", ID: "a", V: []byte(v)}}, "Olga")
		})
		if board == nil {
			return appCanvas{}, err
		}
		return *board, err
	}
	id := strings.Repeat("0", 32) + ".md"
	if _, err := set(`{"given":[{"id":"` + id + `","name":"a.md","url":"javascript:alert(1)","live":true}]}`); err == nil {
		t.Error("a script is a link")
	}
	board, err := set(`{"given":[{"id":"` + id + `","name":"a.md","url":"https://me:secret@a.example/x","live":true},{"id":"` + strings.Repeat("1", 32) + `","name":"b","live":true}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if given := board.Parts["a"].Given; given[0].URL != "https://a.example/x" || !given[0].Live || given[1].Live {
		t.Errorf("%+v", given)
	}
}

func TestAppCanvasLiveServed(t *testing.T) {
	setupAppTest(t)
	mux, b := http.NewServeMux(), &appBroker{team: "payments"}
	b.devCanvasLinkRoutes(mux, func(http.ResponseWriter, *http.Request) (appPersonKey, bool) { return appPersonKey{}, true },
		func(w http.ResponseWriter, code int, _ any) { w.WriteHeader(code) }, func(w http.ResponseWriter, code int, _ error) { w.WriteHeader(code) })
	ask := func(raw, dest, from string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", appDevPagePrefix+"api/canvas/live?url="+url.QueryEscape(raw), nil)
		r.Header.Set("Sec-Fetch-Dest", dest)
		r.Header.Set("Sec-Fetch-Site", from)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	w := ask(`https://a.example/?q="><script>alert(1)</script>`, "iframe", "same-origin")
	if body := w.Body.String(); w.Code != 200 || strings.Contains(body, "<script") || strings.Count(body, "<iframe") != 1 || strings.Contains(body, "allow-top-navigation") ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'") {
		t.Error(w.Code, body, w.Header())
	}
	for _, c := range [][3]string{{"https://a.example", "document", "none"}, {"https://a.example", "iframe", "cross-site"}, {"https://a.example", "", ""}} {
		if w := ask(c[0], c[1], c[2]); w.Code != http.StatusForbidden {
			t.Errorf("%v: %d", c, w.Code)
		}
	}
	if w := ask("javascript:alert(1)", "iframe", "same-origin"); w.Code != http.StatusBadRequest {
		t.Error(w.Code)
	}
}
