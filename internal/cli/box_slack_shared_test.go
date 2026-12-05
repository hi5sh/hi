package cli

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// A lead on the server's bot: Socket Mode comes from the server's socket
// for its app, and its calls go on with the server's token, for its own
// channels and the files it was given only.
func TestBoxSlackSharedLead(t *testing.T) {
	dir := t.TempDir()
	ca, err := ensureBoxSlackCA(dir)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, boxSlackEnv), []byte("SLACK_BOT_TOKEN=xoxb-server\n"+boxSlackSharedKey+"=1\n"+boxSlackChannelsKey+"=C1,C2\n"), 0o600)
	allowPath := filepath.Join(dir, "allow")
	os.WriteFile(allowPath, []byte("*\n"), 0o600)
	var logged bytes.Buffer
	networkLog := &boxNetworkLog{file: &logged}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		return nil, io.ErrUnexpectedEOF
	}
	swap, err := loadBoxSlackSwap(dir, dial, networkLog)
	if err != nil || swap == nil {
		t.Fatal(swap, err)
	}
	upstream := &boxSlackTestUpstream{}
	swap.upstream = upstream
	server := httptest.NewServer(&boxEgressProxy{allow: &boxAllowlist{path: allowPath}, log: networkLog, dial: dial, slack: swap})
	defer server.Close()
	proxyURL, _ := url.Parse(server.URL)
	roots := x509.NewCertPool()
	roots.AddCert(ca.Leaf)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL), TLSClientConfig: &tls.Config{RootCAs: roots}}}
	call := func(address, contentType, body string) string {
		t.Helper()
		request, _ := http.NewRequest(http.MethodPost, address, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+boxSlackBotPlacehold)
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(address, err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		return string(data)
	}
	form := "application/x-www-form-urlencoded"

	// Socket Mode: the proxy answers, with a websocket of its own.
	request, _ := http.NewRequest(http.MethodPost, "https://slack.com/api/apps.connections.open", nil)
	request.Header.Set("Authorization", "Bearer "+boxSlackAppPlacehold)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	opened, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if !strings.Contains(string(opened), `"url":"wss://slack.com/__hi/socket"`) || len(upstream.seen) != 0 {
		t.Fatalf("connections.open: %s, Slack saw %v", opened, upstream.seen)
	}

	// Its own channels, with the server's token; another's, refused as
	// Slack would.
	for _, allowed := range []struct{ address, contentType, body string }{
		{"https://slack.com/api/chat.postMessage", form, "channel=C1&text=hi"},
		{"https://slack.com/api/chat.postMessage", "application/json", `{"channel":"C2","text":"hi"}`},
		{"https://slack.com/api/conversations.replies", form, "channel=C1&ts=1.2"},
		{"https://slack.com/api/reactions.add", form, "channel=C2&name=eyes&timestamp=1.2"},
		{"https://slack.com/api/assistant.threads.setStatus", "application/json", `{"channel_id":"C1","thread_ts":"1.2","status":"…"}`},
		{"https://slack.com/api/users.info", form, "user=U1"},
		{"https://slack.com/api/auth.test", "", ""},
		{"https://slack.com/api/files.completeUploadExternal", form, "files=[]&channel_id=C1"},
	} {
		if got := call(allowed.address, allowed.contentType, allowed.body); got != `{"ok":true}` {
			t.Errorf("%s %s: %s", allowed.address, allowed.body, got)
		}
	}
	if last := upstream.seen[len(upstream.seen)-1]; !strings.HasSuffix(last, "Bearer xoxb-server") {
		t.Fatalf("Slack saw %q", last)
	}
	seen := len(upstream.seen)
	for _, refused := range []struct{ address, contentType, body string }{
		{"https://slack.com/api/chat.postMessage", form, "channel=C9&text=hi"},
		{"https://slack.com/api/chat.postMessage", "application/json", `{"channel":"D123","text":"psst"}`},
		{"https://slack.com/api/chat.postMessage", form, "text=nowhere"},
		{"https://slack.com/api/conversations.history", form, "channel=C9"},
		{"https://slack.com/api/conversations.open", form, "users=U1"},
		{"https://slack.com/api/conversations.list", "", ""},
		{"https://slack.com/api/users.list", "", ""},
		{"https://slack.com/api/admin.users.list", "", ""},
		{"https://slack.com/api/files.completeUploadExternal", form, "files=[]&channel_id=C9"},
		{"https://slack.com/api/files.info", form, "file=F0OTHER1"},
	} {
		if got := call(refused.address, refused.contentType, refused.body); !strings.Contains(got, `"ok":false`) {
			t.Errorf("%s %s went on: %s", refused.address, refused.body, got)
		}
	}
	if len(upstream.seen) != seen {
		t.Fatalf("Slack saw refused calls: %v", upstream.seen[seen:])
	}
	if !strings.Contains(logged.String(), "slack-refused chat.postMessage in C9, not the app's") || !strings.Contains(logged.String(), "slack-refused conversations.open isn't for a lead") {
		t.Fatalf("log:\n%s", logged.String())
	}

	// Files: those the lead was given, and uploads.
	if got := call("https://files.slack.com/files-pri/T1-F0GIVEN1/a.png", "", ""); got == `{"ok":true}` {
		t.Fatal("a file the lead wasn't given")
	}
	if got := call("https://files.slack.com/upload/v1/abc", "", "data"); got != `{"ok":true}` {
		t.Fatalf("an upload: %s", got)
	}

	// The websocket: frames from the server's socket, acks back.
	listener, err := net.Listen("unix", filepath.Join(dir, boxSlackSocket))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	acks := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.Write([]byte(`{"type":"hello"}` + "\n"))
		conn.Write([]byte(`{"envelope_id":"e1","type":"events_api","payload":{"event":{"type":"message","channel":"C1","files":[{"id":"F0GIVEN1"}]}}}` + "\n"))
		line, _ := bufio.NewReader(conn).ReadString('\n')
		acks <- strings.TrimSpace(line)
	}()
	dialer := websocket.Dialer{Proxy: http.ProxyURL(proxyURL), TLSClientConfig: &tls.Config{RootCAs: roots}, HandshakeTimeout: 5 * time.Second}
	ws, _, err := dialer.Dial("wss://slack.com"+boxSlackSocketPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	for _, want := range []string{`"hello"`, `"envelope_id":"e1"`} {
		_, frame, err := ws.ReadMessage()
		if err != nil || !strings.Contains(string(frame), want) {
			t.Fatalf("frame %s: %v", frame, err)
		}
	}
	ws.WriteMessage(websocket.TextMessage, []byte(`{"envelope_id":"e1"}`))
	select {
	case ack := <-acks:
		if ack != `{"envelope_id":"e1"}` {
			t.Fatal(ack)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server got no ack")
	}
	// The file the event showed is the lead's to read now.
	if got := call("https://files.slack.com/files-pri/T1-F0GIVEN1/a.png", "", ""); got != `{"ok":true}` {
		t.Fatalf("a file the lead was given: %s", got)
	}
	if got := call("https://slack.com/api/files.info", form, "file=F0GIVEN1"); got != `{"ok":true}` {
		t.Fatalf("files.info of a file the lead was given: %s", got)
	}
}

// boxSlackAnswering is Slack answering with a body per method, gzip when
// asked, as Slack does.
type boxSlackAnswering struct {
	encodings []string
}

func (u *boxSlackAnswering) RoundTrip(r *http.Request) (*http.Response, error) {
	u.encodings = append(u.encodings, r.Header.Get("Accept-Encoding"))
	body := map[string]string{
		"/api/users.conversations":          `{"ok":true,"channels":[{"id":"C1","name":"payments"},{"id":"C9","name":"other-app"},{"id":"C2","name":"payments-ops"}],"response_metadata":{"next_cursor":""}}`,
		"/api/files.completeUploadExternal": `{"ok":true,"files":[{"id":"F0UPLOAD1","title":"chart.png"}]}`,
	}[r.URL.Path]
	header := http.Header{"Content-Type": {"application/json"}}
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		var zipped bytes.Buffer
		w := gzip.NewWriter(&zipped)
		w.Write([]byte(body))
		w.Close()
		header.Set("Content-Encoding", "gzip")
		body = zipped.String()
	}
	return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// A lead hears of its own channels alone, and may read what it uploaded,
// though Hermes asks Slack for gzip.
func TestBoxSlackSharedReadsAnswers(t *testing.T) {
	dir := t.TempDir()
	ensureBoxSlackCA(dir)
	os.WriteFile(filepath.Join(dir, boxSlackEnv), []byte("SLACK_BOT_TOKEN=xoxb-server\n"+boxSlackSharedKey+"=1\n"+boxSlackChannelsKey+"=C1,C2\n"), 0o600)
	swap, err := loadBoxSlackSwap(dir, nil, &boxNetworkLog{file: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	upstream := &boxSlackAnswering{}
	swap.upstream = upstream
	server := httptest.NewServer(swap.handler("slack.com"))
	defer server.Close()
	call := func(method string) string {
		request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/"+method, strings.NewReader("channel_id=C1"))
		request.Header.Set("Authorization", "Bearer "+boxSlackBotPlacehold)
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Accept-Encoding", "gzip, deflate")
		response, err := (&http.Transport{DisableCompression: true}).RoundTrip(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return string(body)
	}
	if got := call("users.conversations"); !strings.Contains(got, `"C1"`) || !strings.Contains(got, `"C2"`) || strings.Contains(got, "C9") || strings.Contains(got, "other-app") {
		t.Fatalf("users.conversations: %s", got)
	}
	call("files.completeUploadExternal")
	if !swap.knowsFile("F0UPLOAD1") {
		t.Fatal("an upload the lead may not read again")
	}
	for _, encoding := range upstream.encodings {
		if encoding != "" {
			t.Fatalf("Slack was asked for %q", encoding)
		}
	}
}

// The filter takes a method's name and nothing else for one, and each
// name it checks has one value: a path that starts as a method a lead
// may call, or a channel given twice, is refused.
func TestBoxSlackSharedFilterTakesNoTricks(t *testing.T) {
	dir := t.TempDir()
	if _, err := ensureBoxSlackCA(dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, boxSlackEnv), []byte("SLACK_BOT_TOKEN=xoxb-server\n"+boxSlackSharedKey+"=1\n"+boxSlackChannelsKey+"=C1,C2\n"), 0o600)
	dial := func(ctx context.Context, network, address string) (net.Conn, error) { return nil, io.ErrUnexpectedEOF }
	swap, err := loadBoxSlackSwap(dir, dial, &boxNetworkLog{file: &bytes.Buffer{}})
	if err != nil || swap == nil {
		t.Fatal(swap, err)
	}
	ask := func(target, contentType, body string) string {
		request := httptest.NewRequest(http.MethodPost, "https://slack.com"+target, strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+boxSlackBotPlacehold)
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		return swap.refuse("slack.com", request)
	}
	form, js := "application/x-www-form-urlencoded", "application/json"
	if why := ask("/api/chat.postMessage", form, "channel=C1&text=hello"); why != "" {
		t.Fatal("a lead's own channel:", why)
	}
	for _, c := range []struct{ target, contentType, body string }{
		{"/api/chat.x/../conversations.list?channel=C1", "", ""},
		{"/api/chat.postMessage/../../admin", form, "channel=C1"},
		{"/api/chat.postMessage%2F..", form, "channel=C1"},
		{"/api/chat.postMessage?channel=C1", js, `{"channel":"C9","text":"x"}`},
		{"/api/chat.postMessage?channel=C9", form, "channel=C1&text=x"},
		{"/api/chat.postMessage", form, "channel=C1&channel=C9&text=x"},
		{"/api/chat.postMessage?channel=C1&channel=C9", "", ""},
	} {
		if why := ask(c.target, c.contentType, c.body); why == "" {
			t.Errorf("%s %s went through", c.target, c.body)
		}
	}
	// The same value twice is one value.
	if why := ask("/api/chat.postMessage?channel=C1", form, "channel=C1&text=hello"); why != "" {
		t.Fatal("one channel, given twice:", why)
	}
}
