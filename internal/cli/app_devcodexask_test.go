package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The screen with Codex's Command Center open, as herdr reads it.
const appTestCodexSidebarScreen = `  Command Center  by Project  g     │
   All 3   Needs you 0           ›  │ • I'll replay both models month by month.
  ────────────────────────────────  │     ▸ Ran 3 commands
                                    │
  ~/.cache/hi-review-31348  1       │ • Working (4m 57s • esc to interrupt)
    ● # A second opinion on 8-pl…   │
      Inactive                      │ • Queued follow-up inputs
                                    │   ? 1 question
  /box/repo/  2                     │     shift+← to answer
  › ● Investigate accuracy impro…   │
      Working · 9-investigate-…     │ › Ask Codex to do anything
                                    │
  ^x a focus Command Center         │   ← for agents · ? for shortcuts`

// Codex's Command Center isn't read as part of the conversation.
func TestAppDevScreenMain(t *testing.T) {
	main := appDevScreenMain(appTestCodexSidebarScreen)
	for _, gone := range []string{"Command Center", "hi-review", "Inactive", "second opinion"} {
		if strings.Contains(main, gone) {
			t.Errorf("%q is still there:\n%s", gone, main)
		}
	}
	lines := strings.Split(main, "\n")
	if lines[1] != "• I'll replay both models month by month." || lines[7] != "  ? 1 question" {
		t.Fatalf("%q", lines)
	}
	if appDevCodexAsyncCount(main) != 1 {
		t.Fatal("the question waiting isn't seen")
	}
	// Its top scrolled away: its footer names it.
	scrolled := strings.Join(strings.Split(appTestCodexSidebarScreen, "\n")[3:], "\n")
	if main := appDevScreenMain(scrolled); strings.Contains(main, "hi-review") || appDevCodexAsyncCount(main) != 1 {
		t.Fatal(main)
	}
	// A screen without it stays as it is, a │ in it or not.
	plain := "• A table:\n  │ a │ b │\n› Ask Codex to do anything"
	if appDevScreenMain(plain) != plain {
		t.Fatal(appDevScreenMain(plain))
	}
}

// Codex's question asked while it works: what it asks comes from its
// session, and the answer opens it with shift+← and picks by number.
func TestAppDevCodexAsyncAsk(t *testing.T) {
	home := t.TempDir()
	session := filepath.Join(home, "rollout.jsonl")
	call := func(arguments string) string {
		return `{"timestamp":"2026-12-15T19:00:36Z","type":"response_item","payload":{"type":"function_call","name":"request_user_input_async","arguments":` + arguments + `,"call_id":"c1"}}`
	}
	os.WriteFile(session, []byte(strings.Join([]string{
		call(`"{\"questions\":[{\"title\":\"Which colour?\",\"options\":[\"Red\",\"Blue\"]}]}"`),
		`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"accepted\":true}"}}`,
		call(`"{\"questions\":[{\"title\":\"How often should the replay retrain?\",\"options\":[\"Monthly\",\"Daily, which can take hours\"]}]}"`),
	}, "\n")+"\n"), 0o600)
	questions := appDevCodexAsyncQuestions(home, session)
	if len(questions) != 2 {
		t.Fatalf("%+v", questions)
	}
	screen := appDevScreenMain(appTestCodexSidebarScreen)
	ask := appDevCodexAsyncAsk(screen, questions)
	if ask == nil || ask.Text[0] != "How often should the replay retrain?" || len(ask.Options) != 3 || ask.Options[1].Label != "Daily, which can take hours" || !ask.Options[2].Typed || ask.Progress != "" {
		t.Fatalf("%+v", ask)
	}
	if keys, typed, err := appDevAskKeys(ask, "codex", 1, ""); err != nil || typed || strings.Join(keys, " ") != "shift+left 2" {
		t.Fatal(keys, typed, err)
	}
	if keys, typed, err := appDevAskKeys(ask, "codex", 2, "Weekly"); err != nil || !typed || strings.Join(keys, " ") != "shift+left 3" {
		t.Fatal(keys, typed, err)
	}
	if _, _, err := appDevAskKeys(ask, "codex", 2, " "); err == nil {
		t.Fatal("Other without words")
	}
	// Two waiting: the older first.
	two := strings.Replace(screen, "? 1 question", "? 2 questions", 1)
	if ask := appDevCodexAsyncAsk(two, questions); ask == nil || ask.Text[0] != "Which colour?" || ask.Progress != "1 of 2 questions" {
		t.Fatalf("%+v", ask)
	}
	// None waiting, or the session doesn't have them: no question.
	if appDevCodexAsyncAsk("• Working (3s • esc to interrupt)", questions) != nil || appDevCodexAsyncAsk(screen, nil) != nil {
		t.Fatal("asked what isn't waiting")
	}
}
