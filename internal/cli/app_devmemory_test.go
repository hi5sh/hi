package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// setupDevMemory is an app with a dev box's home, whose Hindsight finds
// what found says, and hi dev memory as an agent runs it.
func setupDevMemory(t *testing.T) (*fakeHindsight, func(args ...string) (string, error)) {
	t.Helper()
	appTestHooksReset(t)
	b, _ := appTestDevPage(t)
	fake := &fakeHindsight{answer: map[string]string{}}
	savedCall, savedRunning := appHindsightCall, appHindsightRunning
	appHindsightCall, appHindsightRunning = fake.call, func(string) bool { return true }
	t.Cleanup(func() { appHindsightCall, appHindsightRunning = savedCall, savedRunning })
	os.MkdirAll(appDevHome("payments"), 0o700)
	server := httptest.NewUnstartedServer(b.devHandler())
	dir, _ := os.MkdirTemp("", "mm")
	t.Cleanup(func() { os.RemoveAll(dir) })
	socket := filepath.Join(dir, "dev.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	t.Setenv(appDevSocketEnv, socket)
	t.Setenv("HERDR_WORKSPACE_ID", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	return fake, func(args ...string) (string, error) {
		var out bytes.Buffer
		err := appDevClient(append([]string{"memory"}, args...), strings.NewReader(""), &out)
		return out.String(), err
	}
}

// devMemoryFinds is Hindsight's answer to a search: notes and how alike.
func devMemoryFinds(pairs ...any) string {
	var results []map[string]any
	for i := 0; i < len(pairs); i += 2 {
		results = append(results, map[string]any{"document_id": pairs[i], "scores": map[string]any{"semantic": pairs[i+1], "keyword": nil}})
	}
	data, _ := json.Marshal(map[string]any{"results": results})
	return string(data)
}

func devMemoryHook(t *testing.T, input string) string {
	t.Helper()
	var out bytes.Buffer
	appDevHookClient([]string{"claude"}, strings.NewReader(input), &out)
	if out.Len() == 0 {
		return ""
	}
	var answer struct {
		Output struct{ HookEventName, AdditionalContext string } `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &answer); err != nil || !strings.Contains(input, `"`+answer.Output.HookEventName+`"`) {
		t.Fatal(err, out.String())
	}
	return answer.Output.AdditionalContext
}

func TestDevMemoryKeep(t *testing.T) {
	fake, memory := setupDevMemory(t)
	if out, err := memory(); err != nil || !strings.Contains(out, "The memory is empty") {
		t.Fatal(out, err)
	}
	out, err := memory("keep", "Finance files end with a SUM line", "Their import refuses a file without it. Olga found out.")
	if err != nil || out != "Kept as m-1: Finance files end with a SUM line\n" {
		t.Fatal(out, err)
	}
	// The bank: whole notes, no model, no reranker, before the first one.
	calls := fake.take()
	if len(calls) < 3 || calls[0].Method != "PUT" || calls[1].Method != "PATCH" || calls[2].Method != "POST" {
		t.Fatalf("%+v", calls)
	}
	setup, _ := json.Marshal([]any{calls[0].JSON, calls[1].JSON, calls[2].JSON})
	for _, want := range []string{`"retain_extraction_mode":"chunks"`, `"enable_observations":false`, `"enable_reranking":false`, `"document_id":"m-1"`, `SUM line\nTheir import`} {
		if !strings.Contains(string(setup), want) {
			t.Fatalf("%s isn't in %s", want, setup)
		}
	}
	if !strings.Contains(calls[0].Path, "payments-dev") {
		t.Fatal(calls[0].Path)
	}
	// One text only: its first sentence is the title.
	if out, err := memory("keep", "The shop's week starts on Sunday. Karl wants it so."); err != nil || !strings.HasPrefix(out, "Kept as m-2: The shop's week starts on Sunday\n") {
		t.Fatal(out, err)
	}
	// Said again, it is the same note.
	if out, err := memory("keep", "The shop's week starts on Sunday. Karl wants it so."); err != nil || !strings.HasPrefix(out, "Kept as m-2:") {
		t.Fatal(out, err)
	}
	// One near it is shown; put in place of it, the old words are out of
	// the search and still on record.
	fake.answer["POST /memories/recall"] = devMemoryFinds("m-3", 0.9, "m-1", 0.8, "m-2", 0.2)
	out, err = memory("keep", "Finance files end with TOTAL", "Their new import wants TOTAL. Olga.")
	if err != nil || !strings.Contains(out, "Kept as m-3") || !strings.Contains(out, "- m-1 (") || strings.Contains(out, "- m-2 (") || strings.Contains(out, "- m-3 (") {
		t.Fatal(out, err)
	}
	fake.take()
	out, err = memory("keep", "Finance files end with TOTAL", "Their import wants TOTAL now. Olga.", "--replace", "m-1")
	if err != nil || !strings.Contains(out, "Kept as m-1: Finance files end with TOTAL\nIt is in place of: Their import refuses") {
		t.Fatal(out, err)
	}
	stored, _ := json.Marshal(fake.take()[0].JSON)
	if !strings.Contains(string(stored), `"document_id":"m-1"`) || !strings.Contains(string(stored), `"update_mode":"replace"`) {
		t.Fatal(string(stored))
	}
	if out, err := memory("show", "m-1", "m-2"); err != nil || !strings.Contains(out, "no longer: Their import refuses") || !strings.Contains(out, "- m-2 (") {
		t.Fatal(out, err)
	}
	if out, err := memory("rm", "m-3"); err != nil || out != "m-3 is gone.\n" {
		t.Fatal(out, err)
	}
	if calls := fake.take(); len(calls) != 1 || calls[0].Method != "DELETE" || !strings.HasSuffix(calls[0].Path, "/documents/m-3") {
		t.Fatalf("%+v", calls)
	}
	if out, err := memory(); err != nil || out != "m-1 Finance files end with TOTAL\nm-2 The shop's week starts on Sunday\n" {
		t.Fatal(out, err)
	}
	// What isn't kept: too long, a setting's value, an option as a text.
	secrets, _ := loadAppSecrets("payments")
	secrets.EnvProduction = map[string]string{"BANK_KEY": "bk-0123456789abcdef"}
	if err := saveAppSecrets("payments", secrets); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][]string{
		{"keep", "Long", strings.Repeat("a", appDevMemoryMaxText+1)},
		{"keep", strings.Repeat("t", appDevMemoryTitle+1), "a"},
		{"keep", "The bank's key", "It is bk-0123456789abcdef in production"},
		{"keep", "a", "b", "c"}, {"keep", "--help-me"}, {"keep"}, {"keep", "x", "y", "--replace", "m-9"},
		{"rm", "m-9"}, {"show", "m-9"}, {"show"}, {"nonsense"},
	} {
		if out, err := memory(c...); err == nil || strings.Contains(err.Error(), "bk-0123") {
			t.Fatalf("%.60v: %s %v", c, out, err)
		}
	}
	if notes := loadAppDevMemory("payments").Notes; len(notes) != 2 {
		t.Fatalf("%+v", notes)
	}
}

// What comes by itself: the titles at a start, the notes a message
// matches, once a session, and those a task matches.
func TestDevMemoryComes(t *testing.T) {
	fake, memory := setupDevMemory(t)
	start := `{"hook_event_name":"SessionStart","source":"startup","session_id":"s-1"}`
	message := `{"hook_event_name":"UserPromptSubmit","session_id":"s-1","prompt":"Send the parcels"}`
	if text := devMemoryHook(t, start) + devMemoryHook(t, message); text != "" {
		t.Fatal("an empty memory said", text)
	}
	memory("keep", "Carrier takes 20 parcels a call", "It drops the rest without a word.")
	memory("keep", "No prices in customer mails", "Many orders are gifts. Olga.")
	text := devMemoryHook(t, start)
	if !strings.Contains(text, "\nm-1 Carrier takes 20 parcels a call\n") || !strings.Contains(text, "m-2 No prices") || strings.Contains(text, "drops the rest") {
		t.Fatal(text)
	}
	if text := devMemoryHook(t, `{"hook_event_name":"SessionStart","source":"resume","session_id":"s-1"}`); text != "" {
		t.Fatal("a resumed session has them:", text)
	}
	fake.answer["POST /memories/recall"] = devMemoryFinds("m-2", 0.35, "m-1", 0.62, "m-77", 0.9)
	text = devMemoryHook(t, message)
	if !strings.Contains(text, "drops the rest") || strings.Contains(text, "gifts") || !strings.HasPrefix(text, appDevMemoryIntro) {
		t.Fatal(text)
	}
	if text := devMemoryHook(t, message); text != "" {
		t.Fatal("twice in a session:", text)
	}
	memory("keep", "Carrier takes 25 parcels a call", "It drops the rest. Since today.", "--replace", "m-1")
	if text := devMemoryHook(t, message); !strings.Contains(text, "Since today") {
		t.Fatal("changed since:", text)
	}
	devMemoryHook(t, `{"hook_event_name":"SessionStart","source":"compact","session_id":"s-1"}`)
	if text := devMemoryHook(t, message); !strings.Contains(text, "Since today") {
		t.Fatal("after a compaction:", text)
	}
	// Asked for, the floor is lower.
	if out, err := memory("recall", "mails"); err != nil || !strings.Contains(out, "gifts") {
		t.Fatal(out, err)
	}
	// A task.
	ticket := appTicket{Number: 1, Title: "Send the parcels"}
	if text := appDevMemoryTask("payments", "s-2", ticket); !strings.Contains(text, "Since today") {
		t.Fatal(text)
	}
	if text := appDevMemoryTask("payments", "s-1", ticket); text != "" {
		t.Fatal("the session has it:", text)
	}
	// Hindsight down: the titles still come, a message goes on, and a note
	// is kept, for the bank later.
	appHindsightRunning = func(string) bool { return false }
	if devMemoryHook(t, start) == "" || devMemoryHook(t, message) != "" || appDevMemoryTask("payments", "s-3", ticket) != "" {
		t.Fatal("without Hindsight")
	}
	if out, err := memory("keep", "Karl writes the texts", "Ask Karl."); err != nil || !strings.HasPrefix(out, "Kept as m-3") {
		t.Fatal(out, err)
	}
	if _, err := memory("recall", "texts"); err == nil {
		t.Fatal("recall without Hindsight")
	}
	appHindsightRunning = func(string) bool { return true }
	fake.take()
	config, _ := loadApp("payments")
	if err := appDevMemorySync(config); err != nil {
		t.Fatal(err)
	}
	if calls := fake.take(); len(calls) != 1 || !strings.Contains(fmt.Sprint(calls[0].JSON), "Ask Karl") {
		t.Fatalf("%+v", calls)
	}
	// Off: nothing comes, and hi dev memory says who turns it on.
	config.DevMemory = "off"
	saveApp(config)
	if devMemoryHook(t, start)+devMemoryHook(t, message)+appDevMemoryTask("payments", "s-4", ticket) != "" {
		t.Fatal("off")
	}
	if _, err := memory(); err == nil || !strings.Contains(err.Error(), "memory on") {
		t.Fatal(err)
	}
}

func TestDevMemoryTitlesFit(t *testing.T) {
	var notes []appDevMemoryNote
	for i := range 400 {
		notes = append(notes, appDevMemoryNote{ID: fmt.Sprintf("m-%d", i), Title: strings.Repeat("ö", 60), Kept: time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC)})
	}
	text := appDevMemoryStart(notes)
	if len([]rune(text)) > 10000 || !strings.Contains(text, "m-399 ") || strings.Contains(text, "m-0 ") || !strings.Contains(text, " older: hi dev memory\n") {
		t.Fatal(len([]rune(text)), text[len(text)-200:])
	}
	// Newest first within a day too: a busy day's last notes come before its first.
	if strings.Index(text, "m-399 ") > strings.Index(text, "m-398 ") {
		t.Fatal(text[:300])
	}
}

// A rule for all work has no topic a search could find it by: its title
// comes first, also when newer notes fill the list.
func TestDevMemoryAlways(t *testing.T) {
	_, memory := setupDevMemory(t)
	memory("keep", "--always", "Ship nothing before 14 January", "Customers test dev until then.")
	memory("keep", "The week starts on Sunday", "The shop's week starts on Sunday.")
	const first = "For all work:\nm-1 Ship nothing before 14 January\nThe others, newest first:\nm-2 The week starts on Sunday\n"
	if out, err := memory(); err != nil || out != first {
		t.Fatal(out, err)
	}
	if text := devMemoryHook(t, `{"hook_event_name":"SessionStart","session_id":"s1","source":"startup"}`); !strings.HasSuffix(text, first) {
		t.Fatal(text)
	}
	// It stays one when its words change, and becomes one when said again.
	memory("keep", "Ship nothing before 20 January", "The workshop is longer.", "--replace", "m-1")
	memory("keep", "The week starts on Sunday", "The shop's week starts on Sunday.", "--always")
	if out, _ := memory(); out != "For all work:\nm-1 Ship nothing before 20 January\nm-2 The week starts on Sunday\n" {
		t.Fatal(out)
	}
	notes := loadAppDevMemory("payments").Notes[:1]
	for i := range 400 {
		notes = append(notes, appDevMemoryNote{ID: fmt.Sprintf("n-%d", i), Title: strings.Repeat("ö", 60), Kept: time.Date(2027, 1, 1, i, 0, 0, 0, time.UTC)})
	}
	if text := appDevMemoryStart(notes); len([]rune(text)) > 10000 || !strings.Contains(text, "For all work:\nm-1 Ship nothing before 20 January\nThe others, newest first:\nn-399 ") {
		t.Fatal(len([]rune(text)), text[:400])
	}
}

// The bank lost: made again from the notes, in the same search.
func TestDevMemoryBankAgain(t *testing.T) {
	fake, memory := setupDevMemory(t)
	memory("keep", "One", "The first fact.")
	fake.take()
	lost, call := true, appHindsightCall
	appHindsightCall = func(team string, request appHindsightRequest) (int, []byte, error) {
		if lost && strings.HasSuffix(request.Path, "/recall") {
			lost = false
			fake.call(team, request)
			return 404, []byte(`{"detail":"no bank"}`), nil
		}
		return call(team, request)
	}
	fake.answer["POST /memories/recall"] = devMemoryFinds("m-1", 0.5)
	if out, err := memory("recall", "the first"); err != nil || !strings.Contains(out, "The first fact.") {
		t.Fatal(out, err)
	}
	var did []string
	for _, each := range fake.take() {
		did = append(did, each.Method)
	}
	if strings.Join(did, " ") != "POST PUT PATCH POST POST" {
		t.Fatal(did)
	}
}

// Claude Code's own memory: its notes are taken over once, its files
// stay, it is off while hi's is on, and an owner's own choice stays.
func TestDevMemoryClaudesOwn(t *testing.T) {
	setupDevMemory(t)
	home := appDevHome("payments")
	dir := appDevClaudeMemoryDir(home)
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "MEMORY.md"), []byte("- [Week](week.md)\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "week.md"), []byte("---\nname: week\ndescription: \"The week starts on Sunday\"\nmetadata:\n  type: feedback\n  modified: 2026-11-30T10:00:00Z\n---\n\nThe shop's week starts on Sunday.\n"), 0o600)
	os.Symlink("/etc/hostname", filepath.Join(dir, "out.md"))
	settings := func() map[string]any {
		read := map[string]any{}
		readJSONFile(filepath.Join(home, ".claude", "settings.json"), &read)
		return read
	}
	config, _ := loadApp("payments")
	for range 2 {
		if err := appDevMemoryHome(config, home); err != nil {
			t.Fatal(err)
		}
	}
	notes := loadAppDevMemory("payments").Notes
	if len(notes) != 1 || notes[0].Title != "The week starts on Sunday" || notes[0].Text != "The shop's week starts on Sunday." || notes[0].day() != "2026-11-30" || !notes[0].Always {
		t.Fatalf("%+v", notes)
	}
	if !fileExists(filepath.Join(dir, "week.md")) || settings()["autoMemoryEnabled"] != false {
		t.Fatal(settings())
	}
	// One removed here doesn't come back from its file.
	if err := appDevMemoryRemove(config, notes[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := appDevMemoryHome(config, home); err != nil || len(loadAppDevMemory("payments").Notes) != 0 {
		t.Fatal(err, "a removed note came back")
	}
	block := func() string {
		data, _ := os.ReadFile(filepath.Join(home, ".codex", "AGENTS.md"))
		return string(data)
	}
	var out bytes.Buffer
	if err := appDevMemoryCommand(config, []string{"off"}, &out); err != nil {
		t.Fatal(err)
	}
	if _, set := settings()["autoMemoryEnabled"]; set || strings.Contains(block(), "## The app's memory") {
		t.Fatal(settings(), block())
	}
	config, _ = loadApp("payments")
	if err := appDevMemoryCommand(config, []string{"on"}, &out); err != nil || settings()["autoMemoryEnabled"] != false || !strings.Contains(block(), "## The app's memory") {
		t.Fatal(err, settings())
	}
	// An owner turned Claude's own on: it stays, on and off.
	os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"autoMemoryEnabled":true}`), 0o600)
	config, _ = loadApp("payments")
	for _, each := range []string{"off", "on"} {
		if err := appDevMemoryCommand(config, []string{each}, &out); err != nil || settings()["autoMemoryEnabled"] != true {
			t.Fatal(each, err, settings())
		}
		config, _ = loadApp("payments")
	}
	// No Hindsight, no memory of hi's.
	config.Memory = "off"
	if appDevMemoryOn(config) || appDevMemoryCommand(config, []string{"on"}, &out) == nil {
		t.Fatal("without Hindsight")
	}
}
