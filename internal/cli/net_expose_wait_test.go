package cli

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNetExposeWaitsForARestart(t *testing.T) {
	wait, every := netExposeDialWait, netExposeDialEvery
	defer func() { netExposeDialWait, netExposeDialEvery = wait, every }()
	netExposeDialWait, netExposeDialEvery = 3*time.Second, 20*time.Millisecond

	// A port that answers only after a moment, as a service that restarts.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	go func() {
		time.Sleep(300 * time.Millisecond)
		again, err := net.Listen("tcp", address)
		if err != nil {
			return
		}
		http.Serve(again, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "back") }))
	}()
	relay := httptest.NewServer(newNetExposeRelayTo(func() string { return "http://" + address }, "", time.Time{}, io.Discard, nil, nil))
	defer relay.Close()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	probeValue := netExposeProbeValue()
	if len(probeValue) < 32 || netExposeProbeValue() != probeValue {
		t.Fatalf("the check's value: %q", probeValue)
	}
	get := func(page, probe bool) (int, string) {
		t.Helper()
		request, _ := http.NewRequest("GET", relay.URL+"/orders", nil)
		if page {
			request.Header.Set("Sec-Fetch-Dest", "document")
		}
		if probe {
			request.Header.Set(netExposeProbeHeader, probeValue)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(body)
	}
	if status, body := get(true, false); status != 200 || body != "back" {
		t.Fatal(status, body)
	}

	// Still down after the wait: a page that reloads itself, or a short
	// error; hi's own check doesn't wait and sees what it always has.
	netExposeDialWait = 100 * time.Millisecond
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	address = dead.Addr().String()
	dead.Close()
	if status, body := get(true, false); status != http.StatusServiceUnavailable || !strings.Contains(body, `<meta http-equiv="refresh" content="5">`) || !strings.Contains(body, "/orders") {
		t.Fatal(status, body)
	}
	if status, body := get(false, false); status != http.StatusServiceUnavailable || !strings.Contains(body, "probably restarting") {
		t.Fatal(status, body)
	}
	// A page in a frame reloads itself too: the dev page's Preview and board.
	framed, _ := http.NewRequest("GET", relay.URL+"/orders", nil)
	framed.Header.Set("Sec-Fetch-Dest", "iframe")
	response, err := http.DefaultClient.Do(framed)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), `<meta http-equiv="refresh" content="5">`) {
		t.Fatal("in a frame: ", response.StatusCode, string(body))
	}
	// A visitor who sends the header with a value of their own is a
	// visitor: any value passed for hi's check, and kept them out of the
	// log of requests.
	probeValue = "1"
	if status, body := get(false, true); status != http.StatusServiceUnavailable || !strings.Contains(body, "probably restarting") {
		t.Fatal("a visitor's own header: ", status, body)
	}
	probeValue = netExposeProbeValue()
	netExposeDialWait = time.Hour
	started := time.Now()
	if status, body := get(false, true); status != http.StatusBadGateway || !strings.Contains(body, "nothing answers on") || time.Since(started) > 5*time.Second {
		t.Fatal(status, body)
	}
}

// The link's key comes from a file, and the background half reads its
// options from a file it removes: neither is on a command line, which
// every user of the machine can read.
func TestNetExposeKeepsTheKeyOffTheCommandLine(t *testing.T) {
	file := filepath.Join(t.TempDir(), "link.key")
	os.WriteFile(file, []byte("rsRBVGgndWebrISOCchVlw\n"), 0o600)
	options, _, err := parseNetExpose([]string{"8080", "--link", "--key-file", file})
	if err != nil || options.Secret != "rsRBVGgndWebrISOCchVlw" {
		t.Fatalf("%+v %v", options, err)
	}
	if _, _, err := parseNetExpose([]string{"8080", "--link", "--key-file", file + ".none"}); err == nil {
		t.Fatal("a key file that isn't there")
	}
	// The app's own calls use the file.
	for _, source := range []string{"app_devpage.go", "app_preview.go"} {
		data, _ := os.ReadFile(source)
		if strings.Contains(string(data), `"--key", key`) {
			t.Errorf("%s gives the key as an argument", source)
		}
	}
	data, _ := os.ReadFile("net_expose.go")
	if strings.Contains(string(data), `"__run", string(encoded)`) {
		t.Error("the background half gets its options, with the key, as an argument")
	}
	// A file of options that can't be read ends the background half.
	var out bytes.Buffer
	if code := runNetExpose([]string{"__run", "@" + file + ".none"}, strings.NewReader(""), &out, &out); code != 2 {
		t.Fatalf("exit %d", code)
	}
}

// On a --vpn address, which is http, the link's key becomes a cookie the
// browser sends back: one marked Secure it never did, and the link let
// nobody in.
func TestNetExposeLinkOnAPlainAddress(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "app", Value: "1", Secure: true, HttpOnly: true})
		io.WriteString(w, "in")
	}))
	defer app.Close()
	relay := httptest.NewServer(netExposePlainCookies(newNetExposeRelayTo(func() string { return app.URL }, "s3cret-key-s3cret", time.Now().Add(time.Hour), io.Discard, nil, nil)))
	defer relay.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	response, err := client.Get(relay.URL + "/?hi_key=s3cret-key-s3cret")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || string(body) != "in" {
		t.Fatalf("the link: %d %q", response.StatusCode, body)
	}
	address, _ := url.Parse(relay.URL)
	names := map[string]bool{}
	for _, cookie := range jar.Cookies(address) {
		names[cookie.Name] = true
	}
	if !names[netExposeKeyCookie] || !names["app"] {
		t.Fatalf("cookies the browser keeps for an http address: %v", names)
	}
}
