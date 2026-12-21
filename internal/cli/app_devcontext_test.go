package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppDevClaudeWindowOf(t *testing.T) {
	for model, want := range map[string]int{
		"claude-opus-5-5": 1_000_000, "claude-fable-5-2": 1_000_000, "claude-sonnet-4-6": 1_000_000, "claude-opus-4-8": 1_000_000, "claude-opus-4-6": 1_000_000, "": 1_000_000,
		"claude-opus-4-5-20251101": 200_000, "claude-opus-4-1-20250805": 200_000, "claude-opus-4-20250514": 200_000, "claude-sonnet-4-5-20250929": 200_000,
		"claude-sonnet-4-20250514": 200_000, "claude-haiku-4-5-20251001": 200_000, "claude-3-7-sonnet-20250219": 200_000,
	} {
		if got := appDevClaudeWindowOf(model); got != want {
			t.Errorf("%q: %d, not %d", model, got, want)
		}
	}
}

// How full a session is: the latest answer's tokens, read on from where
// the last look stopped; a compaction, and the size it happened at; a
// rewritten file read again.
func TestAppDevSessionContext(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, "s.jsonl")
	add := func(path, text string) {
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		file.WriteString(text)
		file.Close()
	}
	look := func(path, kind string, tokens, window int, compacted bool, auto int) {
		t.Helper()
		got, ok := appDevSessionContext(path, kind)
		limit := window
		if kind == "claude" && window == 1_000_000 && tokens <= 400_000 {
			limit = 400_000
		}
		if kind == "codex" {
			limit = 0
		}
		if !ok || got.Tokens != tokens || got.Window != window || got.Limit != limit || got.Compacted != compacted || got.Auto != auto {
			t.Fatalf("%+v %v", got, ok)
		}
	}
	if _, ok := appDevSessionContext(claude, "claude"); ok {
		t.Fatal("a session with no file says how full it is")
	}
	add(claude, `{"type":"user","message":{"content":"hi"}}`+"\n")
	if _, ok := appDevSessionContext(claude, "claude"); ok {
		t.Fatal("a session with no answer says how full it is")
	}
	add(claude, `{"type":"assistant","message":{"model":"claude-opus-5-5","usage":{"input_tokens":10,"cache_read_input_tokens":50000,"cache_creation_input_tokens":2000,"output_tokens":300}}}`+"\n")
	look(claude, "claude", 52010, 1_000_000, false, 0)
	// A subagent's answer isn't the conversation's; a line half written
	// waits.
	add(claude, `{"type":"assistant","isSidechain":true,"message":{"model":"claude-haiku-5-5","usage":{"input_tokens":900000}}}`+"\n")
	add(claude, `{"type":"assistant","message":{"model":"claude-opus-5-5","usage":{"input_tokens":5,"cache_read_input_tokens":90000`)
	look(claude, "claude", 52010, 1_000_000, false, 0)
	add(claude, `,"cache_creation_input_tokens":0}}}`+"\n")
	look(claude, "claude", 90005, 1_000_000, false, 0)
	add(claude, `{"type":"system","subtype":"compact_boundary","content":"Conversation compacted","compactMetadata":{"trigger":"auto","preTokens":367711,"postTokens":46790}}`+"\n")
	look(claude, "claude", 46790, 1_000_000, true, 367711)
	add(claude, `{"type":"system","subtype":"compact_boundary","compactMetadata":{"trigger":"manual","preTokens":60000,"postTokens":9000}}`+"\n")
	look(claude, "claude", 9000, 1_000_000, true, 367711)
	add(claude, `{"type":"assistant","message":{"model":"claude-sonnet-4-5-20250929","usage":{"input_tokens":12000}}}`+"\n")
	look(claude, "claude", 12000, 200_000, false, 367711)
	// A rewind writes the file again, shorter: read from its start.
	os.WriteFile(claude, []byte(`{"type":"assistant","message":{"model":"claude-opus-5-5","usage":{"input_tokens":700}}}`+"\n"), 0o600)
	look(claude, "claude", 700, 1_000_000, false, 0)
	// Past auto's 400k, the window was raised: the model's whole window.
	add(claude, `{"type":"assistant","message":{"model":"claude-opus-5-5","usage":{"input_tokens":450000}}}`+"\n")
	look(claude, "claude", 450000, 1_000_000, false, 0)

	codex := filepath.Join(dir, "rollout.jsonl")
	add(codex, `{"type":"session_meta","payload":{"cwd":"/box/repo"}}`+"\n")
	add(codex, `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":90000},"last_token_usage":{"input_tokens":31000,"cached_input_tokens":30000},"model_context_window":272000}}}`+"\n")
	look(codex, "codex", 31000, 272000, false, 0)
	add(codex, `{"type":"compacted","payload":{"message":"summary"}}`+"\n")
	look(codex, "codex", 0, 272000, true, 0)
	if _, ok := appDevSessionContext(codex, "agy"); ok {
		t.Fatal("agy's session says how full it is")
	}
}

// Compact: the agent's /compact, now when it waits, from the queue when
// it works. New session: the agent ends, and starts again with an empty
// conversation that says where the work stands.
func TestAppDevCompactAndNewSession(t *testing.T) {
	b, box := appTestWorkDevPage(t)
	handler := b.devPageHandler()
	appTicketDo("payments", appTicketRequest{Action: "add", Title: "Add part search", Author: "Olga"})
	appTicketDo("payments", appTicketRequest{Action: "add", Title: "Hide cell references", Author: "Olga"})
	appTicketDo("payments", appTicketRequest{Action: "add", Title: "Old", Author: "Olga"})
	if _, err := b.sendTasks(appDevSendRequest{Numbers: []int{2, 1, 3}, By: "Olga"}); err != nil {
		t.Fatal(err)
	}
	appTicketDo("payments", appTicketRequest{Action: "close", Number: 3, Author: "Olga"})

	code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/compact", map[string]any{"workspace": "w3"})
	if code != 200 || !strings.Contains(body, "Claude Code is compacting the conversation.") || box.prompts[len(box.prompts)-1] != "/compact" {
		t.Fatal(code, body, box.prompts)
	}
	box.mu.Lock()
	box.status = "working"
	box.mu.Unlock()
	code, body = appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/compact", map[string]any{"workspace": "w3"})
	if queue := b.devQueue("w3"); code != 200 || !strings.Contains(body, "when its current step ends") || len(queue) != 1 || queue[0].Text != "/compact" {
		t.Fatal(code, body, queue)
	}

	wait := appDevStopAgentWait
	appDevStopAgentWait = 0
	t.Cleanup(func() { appDevStopAgentWait = wait })
	code, body = appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/new-session", map[string]any{"workspace": "w3"})
	if code != 200 || !strings.Contains(body, "Claude Code starts a new session in Work, on the same branch.") {
		t.Fatal(code, body)
	}
	all := box.commands()
	stop, run := strings.LastIndex(all, "herdr pane send-keys w3:p1 ctrl+c"), strings.LastIndex(all, "herdr pane run w3:p1 claude --model opus --effort medium 'This is a new session in this workspace, on branch work. The open tasks sent here: #1 Add part search; #2 Hide cell references. See where the work stands")
	if stop < 0 || run < stop {
		t.Fatalf("not stopped, then started again:\n%s", all)
	}
	box.mu.Lock()
	box.agent = ""
	box.mu.Unlock()
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/compact", map[string]any{"workspace": "w3"}); code != 409 || !strings.Contains(body, "no agent runs in this workspace") {
		t.Fatal(code, body)
	}
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/new-session", map[string]any{"workspace": "w1"}); code != 409 || !strings.Contains(body, "a worktree of its own") {
		t.Fatal(code, body)
	}
	if code, body := appTestDevPageCall(t, handler, appTestOwnerKey, "POST", "api/chat/compact", map[string]any{"workspace": "../w3"}); code != 400 {
		t.Fatal(code, body)
	}
	if !appDevDeveloperRoutes["POST "+appDevPagePrefix+"api/chat/compact"] || !appDevDeveloperRoutes["POST "+appDevPagePrefix+"api/chat/new-session"] {
		t.Fatal("a developer can't compact, or start a new session")
	}
}
