package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// doorTester is a program with a key, as Claude Code or Codex.
type doorTester struct {
	t       *testing.T
	handler http.Handler
	path    string
	host    string
	key     string
	header  map[string]string
}

// ask sends one message, and gives its result or error.
func (d *doorTester) ask(method string, params map[string]any) (int, map[string]any) {
	d.t.Helper()
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	return d.send("POST", string(data))
}

func (d *doorTester) send(method, body string) (int, map[string]any) {
	d.t.Helper()
	r := httptest.NewRequest(method, firstNonEmpty(d.host, "http://demo.example")+d.path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if d.key != "" {
		r.Header.Set("Authorization", "Bearer "+d.key)
	}
	for name, value := range d.header {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	d.handler.ServeHTTP(w, r)
	var answer struct {
		Result map[string]any `json:"result"`
		Error  map[string]any `json:"error"`
	}
	json.Unmarshal(w.Body.Bytes(), &answer)
	if answer.Error != nil {
		return w.Code, answer.Error
	}
	return w.Code, answer.Result
}

// use uses a tool, as a program that begins with initialize does.
func (d *doorTester) use(name string, args map[string]any) (string, bool) {
	d.t.Helper()
	code, result := d.ask("tools/call", map[string]any{"name": name, "arguments": args})
	content, _ := result["content"].([]any)
	if code != http.StatusOK || len(content) != 1 {
		d.t.Fatalf("%s: %d %v", name, code, result)
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	return text, result["isError"] == false
}

// shows is use, with a picture beside the arguments.
func (d *doorTester) shows(name string, args map[string]any, picture string) (string, bool) {
	d.t.Helper()
	code, result := d.ask("tools/call", map[string]any{"name": name, "arguments": args, "_meta": map[string]any{doorPictureMeta: picture}})
	content, _ := result["content"].([]any)
	if code != http.StatusOK || len(content) != 1 {
		d.t.Fatalf("%s: %d %v", name, code, result)
	}
	text, _ := content[0].(map[string]any)["text"].(string)
	return text, result["isError"] == false
}

// pictured are the tools that say they take a picture.
func (d *doorTester) pictured() string {
	_, result := d.ask("tools/list", nil)
	names := []string{}
	for _, one := range result["tools"].([]any) {
		tool := one.(map[string]any)
		if meta, _ := tool["_meta"].(map[string]any); meta[doorPictureMeta] != nil {
			names = append(names, tool["name"].(string))
		}
	}
	return strings.Join(names, " ")
}

func doorTestPicture(t *testing.T, wide, high int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, image.NewGray(image.Rect(0, 0, wide, high)), nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func (d *doorTester) says(name string, args map[string]any, want ...string) string {
	d.t.Helper()
	text, ok := d.use(name, args)
	for _, words := range want {
		ok = ok && strings.Contains(text, words)
	}
	if !ok {
		d.t.Errorf("%s %v: %s", name, args, text)
	}
	return text
}

func (d *doorTester) refuses(name string, args map[string]any, want string) {
	d.t.Helper()
	if text, ok := d.use(name, args); ok || !strings.Contains(text, want) {
		d.t.Errorf("%s %v: %t %s", name, args, ok, text)
	}
}

func (d *doorTester) names() string {
	_, result := d.ask("tools/list", nil)
	list, _ := result["tools"].([]any)
	names := []string{}
	for _, one := range list {
		names = append(names, one.(map[string]any)["name"].(string))
	}
	return strings.Join(names, " ")
}

// doorShort makes what the door waits for short.
func doorShort(t *testing.T) {
	slack, looks, begins, first := doorSlackAfter, doorLooksEach, doorBegins, doorPageFirst
	doorSlackAfter, doorLooksEach, doorBegins, doorPageFirst = 30*time.Millisecond, 10*time.Millisecond, 200*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() {
		time.Sleep(50 * time.Millisecond) // what waits beside the test
		doorSlackAfter, doorLooksEach, doorBegins, doorPageFirst = slack, looks, begins, first
	})
}

func TestDoorKeys(t *testing.T) {
	book := doorBook{filepath.Join(t.TempDir(), "new", "doors.json")}
	secret, err := book.add(doorKey{Name: "  Claude\nCode: ", Person: "anna"}, "day")
	if err != nil {
		t.Fatal(err)
	}
	key, ok := book.find(secret)
	if !ok || key.Name != "Claude Code" || key.by() != "From Claude Code: " || time.Until(key.Ends) > 24*time.Hour || time.Until(key.Ends) < 23*time.Hour {
		t.Errorf("%+v", key)
	}
	if data, _ := os.ReadFile(book.path); bytes.Contains(data, []byte(secret)) || !bytes.Contains(data, []byte(secret[:8])) {
		t.Errorf("the file: %s", data)
	}
	if info, _ := os.Stat(book.path); info.Mode().Perm() != 0o600 {
		t.Errorf("%v", info.Mode())
	}
	for _, wrong := range []string{"", secret + "x", key.Hash, key.Start} {
		if _, ok := book.find(wrong); ok {
			t.Errorf("%q is a key", wrong)
		}
	}
	for name, lasts := range map[string]string{"": "day", "x": "year", "  : ": "day"} {
		if _, err := book.add(doorKey{Name: name, Person: "anna"}, lasts); err == nil {
			t.Errorf("a key with %q %q", name, lasts)
		}
	}
	// One that ended is none, and leaves its place.
	book.change(func(keys []doorKey) ([]doorKey, error) {
		keys[0].Ends = time.Now().Add(-time.Second)
		return keys, nil
	})
	if _, ok := book.find(secret); ok || len(book.of("anna")) != 0 {
		t.Error("it still works")
	}
	for range doorKeysMine {
		if _, err := book.add(doorKey{Name: "x", Person: "anna"}, "always"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := book.add(doorKey{Name: "x", Person: "anna"}, "always"); err == nil {
		t.Error("too many")
	}
	bobs, _ := book.add(doorKey{Name: "x", Person: "bob"}, "always")
	bob, _ := book.find(bobs)
	book.used(bob)
	if bob, _ = book.find(bobs); bob.Used.IsZero() || !bob.Ends.IsZero() {
		t.Errorf("%+v", bob)
	}
	book.drop("anna", bob.ID) // not theirs
	if _, ok := book.find(bobs); !ok || len(book.of("anna")) != doorKeysMine {
		t.Error("anna ended bob's key")
	}
	if book.drop("anna", ""); len(book.of("anna")) != 0 || len(book.of("bob")) != 1 {
		t.Error("anna's keys are there")
	}
}

// The door speaks the version of today and those before it.
func TestDoorSpeaks(t *testing.T) {
	book, desk := doorBook{filepath.Join(t.TempDir(), "doors.json")}, &doorDesk{}
	secret, _ := book.add(doorKey{Name: "x", Person: "anna"}, "hour")
	tools := []pageTool{{Name: "look", About: "Look.", Args: chatObject([]string{}, map[string]any{}), Do: toolDo(func(context.Context, toolAsk) (string, error) { return "seen", nil })}}
	d := &doorTester{t: t, path: "/mcp", key: secret, handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		doorServe(w, r, func(*http.Request) bool { return false }, book, desk, func(doorKey) (mcpServer, error) { return mcpServer{"demo", "Be kind.", tools}, nil })
	})}

	// Older ones.
	code, result := d.ask("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "x", "version": "1"}})
	if code != 200 || result["protocolVersion"] != "2025-06-18" || result["instructions"] != "Be kind." || result["resultType"] != nil {
		t.Errorf("%d %v", code, result)
	}
	if _, result := d.ask("initialize", map[string]any{"protocolVersion": "2099-01-01"}); result["protocolVersion"] != mcpOlder[0] {
		t.Errorf("%v", result)
	}
	if code, _ := d.send("POST", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted {
		t.Errorf("%d", code)
	}
	d.header = map[string]string{"MCP-Protocol-Version": "2025-06-18"}
	if code, result := d.ask("ping", nil); code != 200 || len(result) != 0 {
		t.Errorf("%d %v", code, result)
	}
	if names := d.names(); names != "look" {
		t.Error(names)
	}
	if text, ok := d.use("look", nil); !ok || text != "seen" {
		t.Errorf("%t %s", ok, text)
	}
	if _, result := d.ask("tools/call", map[string]any{"name": "delete"}); result["code"] != float64(mcpWrong) {
		t.Errorf("%v", result)
	}
	if code, result := d.ask("resources/list", nil); code != 200 || result["code"] != float64(mcpNoMethod) {
		t.Errorf("%d %v", code, result)
	}
	for _, method := range []string{"GET", "DELETE"} {
		if code, _ := d.send(method, ""); code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", method, code)
		}
	}
	if code, _ := d.send("POST", `[{"jsonrpc"`); code != http.StatusBadRequest {
		t.Errorf("%d", code)
	}

	// Today's: each message says its version, in the header too.
	meta := map[string]any{"io.modelcontextprotocol/protocolVersion": mcpVersion, "io.modelcontextprotocol/clientCapabilities": map[string]any{}}
	d.header = map[string]string{"MCP-Protocol-Version": mcpVersion, "Mcp-Method": "server/discover"}
	code, result = d.ask("server/discover", map[string]any{"_meta": meta})
	if versions, _ := result["supportedVersions"].([]any); code != 200 || result["resultType"] != "complete" || len(versions) != 4 || versions[0] != mcpVersion || result["cacheScope"] != "private" || result["instructions"] != "Be kind." {
		t.Errorf("%d %v", code, result)
	}
	d.header["Mcp-Method"] = "tools/list"
	if code, result := d.ask("tools/list", map[string]any{"_meta": meta}); code != 200 || result["ttlMs"] == nil || result["tools"] == nil {
		t.Errorf("%d %v", code, result)
	}
	d.header["Mcp-Method"], d.header["Mcp-Name"] = "tools/call", "=?base64?"+base64.StdEncoding.EncodeToString([]byte("look"))+"?="
	if code, result := d.ask("tools/call", map[string]any{"_meta": meta, "name": "look"}); code != 200 || result["isError"] != false || result["resultType"] != "complete" {
		t.Errorf("%d %v", code, result)
	}
	for what, wrong := range map[string]struct {
		name, value string
		code        int
	}{
		"another tool": {"Mcp-Name", "open", mcpHeader}, "another method": {"Mcp-Method", "tools/list", mcpHeader}, "another version": {"MCP-Protocol-Version", "2025-06-18", mcpHeader},
	} {
		was := d.header[wrong.name]
		d.header[wrong.name] = wrong.value
		if code, result := d.ask("tools/call", map[string]any{"_meta": meta, "name": "look"}); code != http.StatusBadRequest || result["code"] != float64(wrong.code) {
			t.Errorf("%s: %d %v", what, code, result)
		}
		d.header[wrong.name] = was
	}
	d.header["Mcp-Method"] = "tools/call"
	if code, result := d.ask("tools/call", map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": mcpVersion}, "name": "look"}); code != http.StatusBadRequest || result["code"] != float64(mcpWrong) {
		t.Errorf("%d %v", code, result)
	}
	d.header["MCP-Protocol-Version"] = "2031-01-01"
	meta["io.modelcontextprotocol/protocolVersion"] = "2031-01-01"
	code, result = d.ask("tools/call", map[string]any{"_meta": meta, "name": "look"})
	if data, _ := result["data"].(map[string]any); code != http.StatusBadRequest || result["code"] != float64(mcpOtherVersion) || data["requested"] != "2031-01-01" {
		t.Errorf("%d %v", code, result)
	}
	d.header["MCP-Protocol-Version"], d.header["Mcp-Method"] = mcpVersion, "initialize"
	meta["io.modelcontextprotocol/protocolVersion"] = mcpVersion
	if code, result := d.ask("initialize", map[string]any{"_meta": meta}); code != http.StatusNotFound || result["code"] != float64(mcpNoMethod) {
		t.Errorf("%d %v", code, result)
	}

	// No web page gets in, nobody without a key, and nobody too often.
	d.header = map[string]string{"Origin": "https://evil.example"}
	if code, _ := d.ask("ping", nil); code != http.StatusForbidden {
		t.Errorf("%d", code)
	}
	d.header = nil
	for range doorCallsMost {
		code, _ = d.ask("ping", nil)
	}
	if code != http.StatusTooManyRequests {
		t.Errorf("%d", code)
	}
	d.key = "hid_wrong"
	if code, result := d.ask("ping", nil); code != http.StatusUnauthorized || !strings.Contains(result["message"].(string), "Connect a program") {
		t.Errorf("%d %v", code, result)
	}
}

func TestDevDoor(t *testing.T) {
	doorShort(t)
	b, ran := appTestDevPage(t)
	var status atomic.Value
	status.Store("working")
	box := appDevBoxExec
	appDevBoxExec = func(team string, command ...string) (string, error) {
		if strings.HasPrefix(strings.Join(command, " "), "herdr pane list") {
			return `{"result":{"panes":[{"pane_id":"w2:p1","agent":"claude","agent_status":"` + status.Load().(string) + `","focused":true}]}}`, nil
		}
		return box(team, command...)
	}
	t.Cleanup(func() { appDevBoxExec = box })
	b.running = func(string) bool { return true }
	handler := b.devPageHandler()
	makes := func(ask map[string]any) string {
		t.Helper()
		code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/doors", ask)
		var made struct{ Key string }
		if json.Unmarshal([]byte(body), &made); code != 200 || made.Key == "" {
			t.Fatalf("%d %s", code, body)
		}
		return made.Key
	}
	if code, _ := appTestDevPageCall(t, handler, "", "POST", "api/doors", map[string]any{"name": "x", "lasts": "day"}); code != http.StatusUnauthorized {
		t.Errorf("a stranger's key: %d", code)
	}
	d := &doorTester{t: t, handler: handler, path: appDevPagePrefix + "mcp", key: makes(map[string]any{"name": "Claude Code", "lasts": "day"})}
	if names := d.names(); names != "look open start tell news answer stop change ask_for" {
		t.Error(names)
	}
	if _, result := d.ask("initialize", nil); !strings.Contains(result["instructions"].(string), `the app "payments"`) {
		t.Errorf("%v", result)
	}

	// The page isn't open: the door writes tasks, and tells the coder itself.
	d.says("start", map[string]any{"what": "task", "name": "A chart for sales", "text": "Show the sales of each month."}, "task #1")
	d.says("look", map[string]any{"what": "task", "name": "1"}, "Show the sales of each month.")
	d.refuses("open", map[string]any{"what": "panel", "name": "keys"}, "here open takes one of: work")
	d.says("look", map[string]any{"what": "overview"})
	*ran = nil
	open := d.says("open", map[string]any{"what": "work", "name": "sales"})
	if strings.Contains(strings.Join(*ran, "\n"), "focus") {
		t.Errorf("the page's workspace was moved: %s", open)
	}
	d.says("tell", map[string]any{"text": "Make the button green"}, "The coder of «")
	if queue := b.devQueue("w2"); len(queue) != 1 || queue[0].Text != "From Claude Code: Make the button green" || queue[0].By != "Olga" {
		t.Errorf("the coder hears %+v", queue)
	}
	// With a picture, which the coder finds in its box.
	picture := doorTestPicture(t, 640, 400)
	if names := d.pictured(); names != "tell" {
		t.Errorf("a picture may go with %q", names)
	}
	if text, ok := d.shows("tell", map[string]any{"text": "This one"}, base64.StdEncoding.EncodeToString(picture)); !ok || !strings.HasSuffix(text, "The picture is with it.") {
		t.Errorf("%t %s", ok, text)
	}
	queue := b.devQueue("w2")
	if len(queue) != 2 || queue[1].Shown != "From Claude Code: This one" {
		t.Fatalf("%+v", queue)
	}
	_, at, _ := strings.Cut(queue[1].Text, "\n\nAttached, in the box: /box/home/")
	if saved, err := os.ReadFile(filepath.Join(appDevHome("payments"), at)); err != nil || !bytes.Equal(saved, picture) || !strings.HasSuffix(at, ".jpg") {
		t.Errorf("%q: %v", queue[1].Text, err)
	}
	for what, wrong := range map[string]string{
		"isn't in base64": "not a picture!",
		"isn't a JPEG":    base64.StdEncoding.EncodeToString([]byte("<svg onload=alert(1)>")),
		"larger than":     base64.StdEncoding.EncodeToString(append(slices.Clone(picture), make([]byte, doorPictureMost)...)),
		"pixels a side":   base64.StdEncoding.EncodeToString(doorTestPicture(t, doorPictureSide+1, 1)),
	} {
		if text, ok := d.shows("tell", map[string]any{"text": "This one"}, wrong); ok || !strings.Contains(text, what) || !strings.Contains(text, "Nothing was passed on") {
			t.Errorf("%s: %t %s", what, ok, text)
		}
	}
	if text, ok := d.shows("start", map[string]any{"what": "task", "text": "x"}, base64.StdEncoding.EncodeToString(picture)); ok || !strings.Contains(text, "takes no picture") {
		t.Errorf("%t %s", ok, text)
	}
	if queue := b.devQueue("w2"); len(queue) != 2 {
		t.Errorf("a wrong picture's words were passed on: %+v", queue)
	}
	d.says("news", map[string]any{})

	// It waits until the coder is done.
	go func() { time.Sleep(60 * time.Millisecond); status.Store("idle") }()
	began := time.Now()
	d.says("news", map[string]any{"wait": 5})
	if took := time.Since(began); took < 50*time.Millisecond || took > 3*time.Second {
		t.Errorf("news took %v", took)
	}

	// To throw away is the person's: on the page, or a word in Slack.
	d.says("ask_for", map[string]any{"what": "discard"}, "Nothing is done until they press")
	d.says("ask_for", map[string]any{"what": "discard"}) // once is enough
	_, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/state", nil)
	var state struct{ Wishes []doorWish }
	if json.Unmarshal([]byte(body), &state); len(state.Wishes) != 1 || state.Wishes[0].From != "Claude Code" || state.Wishes[0].Words != "throw away the work in «#1 A chart for sales»" || state.Wishes[0].Args["what"] != "discard" {
		t.Fatalf("%+v", state.Wishes)
	}
	d.says("news", nil, "«#1 A chart for sales». It waits for them")
	if code, _ := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/doors/wish", map[string]any{"id": state.Wishes[0].ID, "state": "done", "told": "It is thrown away."}); code != 200 {
		t.Errorf("%d", code)
	}
	d.says("news", map[string]any{"wait": 5}, "They pressed the button. The page says: «It is thrown away.»")
	if text, _ := d.use("news", nil); strings.Contains(text, "thrown away") {
		t.Errorf("said twice: %s", text)
	}

	// One that only looks, and one for a workspace.
	looks := &doorTester{t: t, handler: handler, path: d.path, key: makes(map[string]any{"name": "Looks", "lasts": "hour", "looks": true})}
	if names := looks.names(); names != "look open news" {
		t.Error(names)
	}
	one := &doorTester{t: t, handler: handler, path: d.path, key: makes(map[string]any{"name": "One", "lasts": "hour", "workspace": "w2", "called": "the chart"})}
	if names := one.names(); names != "look start tell news answer stop change ask_for" {
		t.Error(names)
	}
	one.refuses("look", map[string]any{"what": "tasks"}, "here look takes one of")
	one.refuses("start", map[string]any{"what": "task", "text": "x"}, "here start takes one of")
	one.refuses("tell", map[string]any{"text": "x", "work": "invoices"}, "no workspace is called")

	// The list, and the end of a key; and of the person's access.
	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "GET", "api/doors", nil)
	var got struct {
		Keys []doorKeyView
		URL  string
	}
	json.Unmarshal([]byte(body), &got)
	if code != 200 || len(got.Keys) != 3 || got.Keys[0].OfName != "the chart" || got.Keys[2].Used.IsZero() || strings.Contains(body, "hash") {
		t.Errorf("%d %s", code, body)
	}
	appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/doors/end", map[string]any{"id": got.Keys[0].ID})
	if code, _ := one.ask("ping", nil); code != http.StatusUnauthorized {
		t.Errorf("%d", code)
	}
	config, _ := loadApp("payments")
	config.Owners, config.Developers = []string{"U0OTHER001"}, nil
	if err := saveApp(config); err != nil {
		t.Fatal(err)
	}
	if code, result := d.ask("ping", nil); code != http.StatusUnauthorized || !strings.Contains(result["message"].(string), "isn't one of the app's owners") {
		t.Errorf("%d %v", code, result)
	}
}

func TestChatDoor(t *testing.T) {
	doorShort(t)
	w := newChatWorld(t)
	anna := w.login("U0ANNA0001")
	makes := func(ask map[string]any) string {
		t.Helper()
		var made struct{ Key string }
		if err := anna.call(t.Context(), "POST", "/api/doors", ask, &made); err != nil || !strings.HasPrefix(made.Key, doorKeyPrefix) {
			t.Fatal(made, err)
		}
		return made.Key
	}
	d := &doorTester{t: t, handler: w.s, host: w.page.URL, path: "/mcp", key: makes(map[string]any{"name": "Claude Code", "lasts": "day", "zone": "Europe/Stockholm"})}
	if names := d.names(); names != "look open start tell news answer stop change ask_for" {
		t.Error(names)
	}
	if me, err := anna.me(t.Context()); err != nil || !me.Doors {
		t.Errorf("%+v %v", me, err)
	}

	// A new chat, with nobody at the page: asked, answered, named and kept.
	if _, err := anna.save(t.Context(), "project", "project00001", "", map[string]any{"name": "Kitchen", "instructions": "Answer in rhymes", "files": []map[string]string{{"id": "file00000001", "name": "plan.pdf"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := anna.save(t.Context(), "index", "file00000001", "", []string{"The wall is four metres."}); err != nil {
		t.Fatal(err)
	}
	d.says("start", map[string]any{"what": "chat", "text": "What is grout?", "project": "kitchen"}, "It is the open chat now")
	d.says("news", map[string]any{"wait": 5}, "«Hello there.»")
	if asked := w.models.all(); !strings.Contains(asked, "From Claude Code: What is grout?") || !strings.Contains(asked, "Answer in rhymes") || !strings.Contains(asked, "The wall is four metres.") {
		t.Errorf("the model heard %s", asked)
	}
	list, err := anna.chats(t.Context())
	if err != nil || len(list) != 1 || list[0].Untitled || list[0].Title != "Hello there" && list[0].Title != "Hello there." || !list[0].Unread || list[0].Project != "project00001" || list[0].Model != chatTestModel {
		t.Fatalf("%+v %v", list, err)
	}
	read := func(id string) chatDocument {
		t.Helper()
		var doc chatDocument
		if _, err := anna.load(t.Context(), "chat", id, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	said := func(doc chatDocument) string {
		lines := []string{}
		for _, message := range doc.branch() {
			lines = append(lines, message.Role+": "+message.text())
		}
		return strings.Join(lines, "\n")
	}
	if got := said(read(list[0].ID)); got != "user: From Claude Code: What is grout?\nassistant: Hello there." {
		t.Errorf("%s", got)
	}

	// The page changes the chat while it answers: both are kept.
	hold := make(chan struct{})
	w.answers(func(_ map[string]any, rw http.ResponseWriter, _ *http.Request) {
		<-hold
		chatStream(rw, 0.01, "In blue ", "too.")
	})
	d.says("tell", map[string]any{"text": "And in blue?"}, "answers now")
	d.refuses("tell", map[string]any{"text": "And in red?"}, "still answering")
	d.says("news", nil, "is still being answered")
	doc := chatDocument{}
	rev, _ := anna.load(t.Context(), "chat", list[0].ID, &doc)
	doc.Messages["pagemessage1"] = &chatMessage{ID: "pagemessage1", Role: "user", At: time.Now(), Parts: []chatMessagePart{{T: "text", Text: "Another branch"}}}
	if _, err := anna.save(t.Context(), "chat", list[0].ID, rev, doc); err != nil {
		t.Fatal(err)
	}
	close(hold)
	d.says("news", map[string]any{"wait": 5}, "«In blue too.»")
	if doc = read(list[0].ID); !strings.HasSuffix(said(doc), "user: From Claude Code: And in blue?\nassistant: In blue too.") || doc.Messages["pagemessage1"] == nil || len(doc.Messages) != 5 {
		t.Errorf("%s", said(doc))
	}
	if left, _ := os.ReadDir(chatItemDir(anna.person, chatInbox)); len(left) != 0 {
		t.Errorf("%d in the inbox", len(left))
	}

	// With a picture: the model gets it, and the chat keeps it. A model that
	// reads none gets the words, and the program hears that.
	picture := doorTestPicture(t, 64, 40)
	coded := base64.StdEncoding.EncodeToString(picture)
	if text, ok := d.shows("tell", map[string]any{"text": "What is this?"}, coded); !ok || !strings.HasSuffix(text, "The picture is with it.") {
		t.Errorf("%t %s", ok, text)
	}
	d.says("news", map[string]any{"wait": 5}, "«In blue too.»")
	if asked := w.models.all(); !strings.Contains(asked, "data:image/jpeg;base64,"+coded) {
		t.Error("the model didn't see the picture")
	}
	doc = read(list[0].ID)
	parts := doc.Messages[doc.Messages[doc.Head].Parent].Parts
	if len(parts) != 2 || parts[1].T != "image" || parts[1].URL != "" || parts[1].Mime != "image/jpeg" {
		t.Fatalf("%+v", parts)
	}
	if kept, err := anna.file(t.Context(), parts[1].File); err != nil || !bytes.Equal(kept, picture) {
		t.Errorf("the chat kept %d bytes, %v", len(kept), err)
	}
	w.set(func(c *chatConfig) { c.Models = []string{"anthropic/claude-sonnet-9", "qwen/qwen4-small"} })
	d.says("change", map[string]any{"what": "model", "to": "small"})
	if text, ok := d.shows("tell", map[string]any{"text": "And this?"}, coded); !ok || !strings.HasSuffix(text, "Without the picture: this model reads none.") {
		t.Errorf("%t %s", ok, text)
	}
	d.says("news", map[string]any{"wait": 5}, "«In blue too.»")
	if doc = read(list[0].ID); len(doc.Messages[doc.Messages[doc.Head].Parent].Parts) != 1 {
		t.Error("the chat keeps a picture that its model didn't get")
	}
	d.says("change", map[string]any{"what": "model", "to": "sonnet"})
	w.set(func(c *chatConfig) { c.Models = []string{"anthropic/claude-sonnet-9"} })

	// What came while nobody was there is kept before it is looked at: an
	// answer, and a job's result, which is a chat of its own.
	event := []chatEvent{{T: chatEventText, D: "From the inbox."}, {T: chatEventDone}}
	for id, left := range map[string]chatLeft{
		"run00000001": {What: "answer", Run: "run00000001", Chat: list[0].ID, Parent: doc.Head, Model: chatTestModel, At: time.Now(), Events: event},
		"run00000002": {What: "job", Run: "run00000002", Chat: "run00000002", Model: chatTestModel, At: time.Now(), Events: event, Job: "job000000001", Title: "Rules", Task: "What changed?"},
		"run00000003": {What: "answer", Run: "run00000003", Chat: "deletedchat1", Model: chatTestModel, At: time.Now(), Events: event},
	} {
		data, _ := json.Marshal(left)
		if err := chatDeliver(anna.person, id, data); err != nil {
			t.Fatal(err)
		}
	}
	d.says("look", map[string]any{"what": "chats"}, "«Rules»")
	d.says("look", map[string]any{"what": "chat", "name": "Rules"}, "What changed?", "From the inbox.")
	if !strings.HasSuffix(said(read(list[0].ID)), "From the inbox.") {
		t.Errorf("%s", said(read(list[0].ID)))
	}
	if left, _ := os.ReadDir(chatItemDir(anna.person, chatInbox)); len(left) != 0 {
		t.Errorf("%d in the inbox", len(left))
	}

	// What only the org's own model heard stays, and so does such a chat.
	own := chatDocument{V: 1, Head: "m2", Messages: map[string]*chatMessage{
		"m1": {ID: "m1", Role: "user", Parts: []chatMessagePart{{T: "text", Text: "What does Bob earn?"}}},
		"m2": {ID: "m2", Parent: "m1", Role: "assistant", Model: "own:farm/qwen4", Parts: []chatMessagePart{{T: "text", Text: "A lot."}}}}}
	anna.save(t.Context(), "chat", "chat00000002", "", own)
	anna.save(t.Context(), "meta", "chat00000002", "", chatMeta{Title: "Salaries", Model: "own:farm/qwen4", Made: time.Now(), Changed: time.Now()})
	if text := d.says("open", map[string]any{"what": "chat", "name": "salaries"}, "stays in the org"); strings.Contains(text, "earn") {
		t.Error(text)
	}
	if text := d.says("news", nil, "stays in the org"); strings.Contains(text, "A lot") {
		t.Error(text)
	}
	d.refuses("change", map[string]any{"what": "model", "to": "sonnet"}, "stays there")

	// What the org wants a person to look at isn't sent.
	w.set(func(c *chatConfig) { c.Rules = []chatRule{{Name: "project names", Words: []string{"bluebird"}}} })
	d.says("open", map[string]any{"what": "new_chat"})
	asked := w.models.count()
	d.refuses("tell", map[string]any{"text": "What is Bluebird?"}, "asks the person to look")
	if w.models.count() != asked {
		t.Error("it was sent")
	}

	// Deleting is the person's own: on the page, or first a word in Slack,
	// which has no word of the chat.
	d.says("ask_for", map[string]any{"what": "delete_chat", "name": "Rules"}, "delete the chat «Rules»")
	chatEventually(t, "a word in Slack", func() bool { return strings.Contains(w.slack.told("U0ANNA0001"), "Claude Code") })
	if told := w.slack.told("U0ANNA0001"); strings.Contains(told, "Rules") {
		t.Error(told)
	}
	var now struct {
		Wishes []doorWish
		Turn   int
	}
	if err := anna.call(t.Context(), "GET", "/api/doors/now", nil, &now); err != nil || len(now.Wishes) != 1 || now.Wishes[0].Args["id"] != "run00000002" || now.Turn == 0 {
		t.Fatalf("%+v %v", now, err)
	}
	bob := w.login("U0BOB00001")
	if err := bob.call(t.Context(), "POST", "/api/doors/wish/"+now.Wishes[0].ID, map[string]any{"state": "done"}, nil); err == nil {
		t.Error("bob answered for anna")
	}
	if err := anna.call(t.Context(), "POST", "/api/doors/wish/"+now.Wishes[0].ID, map[string]any{"state": "no"}, nil); err != nil {
		t.Fatal(err)
	}
	d.says("news", nil, "They said no", "No chat is open")

	// A key for one chat sees no other.
	one := &doorTester{t: t, handler: w.s, host: w.page.URL, path: "/mcp", key: makes(map[string]any{"name": "One", "lasts": "hour", "chat": list[0].ID})}
	if names := one.names(); names != "look tell news answer stop change ask_for" {
		t.Error(names)
	}
	one.says("look", map[string]any{"what": "chat"}, "In blue too.")
	one.refuses("look", map[string]any{"what": "chat", "name": "Rules"}, "no chat")
	one.refuses("look", map[string]any{"what": "chats"}, "here look takes one of")
	one.refuses("tell", map[string]any{"text": "x", "name": "Rules"}, "no chat")
	if err := anna.call(t.Context(), "POST", "/api/doors", map[string]any{"name": "x", "lasts": "hour", "chat": "otherchat001"}, nil); err == nil {
		t.Error("a key for a chat that isn't there")
	}
	data, _ := os.ReadFile(chatDoors().path)
	if bytes.Contains(data, []byte("Kitchen")) || bytes.Contains(data, []byte("grout")) {
		t.Errorf("%s", data)
	}

	// Stopping what is being written.
	hold = make(chan struct{})
	w.answers(func(_ map[string]any, rw http.ResponseWriter, r *http.Request) {
		select {
		case <-hold:
		case <-r.Context().Done():
		}
	})
	one.says("tell", map[string]any{"text": "A long one"})
	one.says("stop", nil, "It is stopped")
	one.says("news", map[string]any{"wait": 5}, "stopped")
	close(hold)

	// Who may not use the chat has no door, and who deletes all has no keys.
	w.slack.mu.Lock()
	w.slack.gone["U0ANNA0001"] = true
	w.slack.mu.Unlock()
	w.s.door.forget()
	if code, _ := d.ask("ping", nil); code != http.StatusUnauthorized {
		t.Errorf("%d", code)
	}
	w.slack.mu.Lock()
	delete(w.slack.gone, "U0ANNA0001")
	w.slack.mu.Unlock()
	w.s.door.forget()
	if err := anna.call(t.Context(), "POST", "/api/delete-all", map[string]any{"sure": "delete my chats"}, nil); err != nil {
		t.Fatal(err)
	}
	if code, _ := d.ask("ping", nil); code != http.StatusUnauthorized || len(chatDoors().of(anna.person)) != 0 {
		t.Errorf("%d", code)
	}
	chatEventually(t, "a word that all is deleted", func() bool { return strings.Contains(w.slack.told("U0ANNA0001"), "was deleted") })
	if strings.Contains(w.log.String(), "grout") {
		t.Errorf("the log: %s", w.log)
	}
}
