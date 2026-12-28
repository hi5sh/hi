package cli

// Pages and memory: tools that change nothing on the server. A page (a
// document, a drawing, a small program) is what the model wrote in the
// tool's call; the browser shows it, in a closed frame when it runs. What
// is remembered is the call too: the browser keeps it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const (
	chatPageMost     = 400_000 // letters in a page
	chatRememberMost = 1000
)

// chatPages are the pages that a chat's messages have, by ID: the same
// that the browser makes of them (helper/chat/src/pages.jsx). A change is
// tried on them before the model is told that it worked.
func chatPages(messages []map[string]any) map[string]string {
	// Only the calls that worked count, and their answers follow them.
	failed := map[string]bool{}
	for _, message := range messages {
		if message["role"] == "tool" {
			text, _ := message["content"].(string)
			id, _ := message["tool_call_id"].(string)
			failed[id] = !strings.HasPrefix(text, chatPageDone)
		}
	}
	pages := map[string]string{}
	for _, message := range messages {
		calls, _ := message["tool_calls"].([]map[string]any)
		for _, call := range calls {
			id, _ := call["id"].(string)
			function, _ := call["function"].(map[string]any)
			name, _ := function["name"].(string)
			args, _ := function["arguments"].(string)
			if bad, answered := failed[id]; bad || !answered {
				continue
			}
			switch name {
			case "make_page":
				var ask chatPageAsk
				if json.Unmarshal([]byte(args), &ask) == nil {
					pages[ask.ID] = ask.Content
				}
			case "change_page":
				var ask chatPageChange
				if json.Unmarshal([]byte(args), &ask) == nil {
					if next, err := ask.on(pages[ask.ID]); err == nil {
						pages[ask.ID] = next
					}
				}
			}
		}
	}
	return pages
}

// chatPageDone begins the answer of a page's call that worked.
const chatPageDone = "The person sees "

type chatPageAsk struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Content string `json:"content"`
}

type chatPageChange struct {
	ID    string `json:"id"`
	Edits []struct {
		Find    string `json:"find"`
		Replace string `json:"replace"`
	} `json:"edits"`
}

// on makes the changes: each text it finds is there exactly once.
func (c chatPageChange) on(content string) (string, error) {
	if len(c.Edits) == 0 {
		return "", errors.New("give edits")
	}
	for i, edit := range c.Edits {
		switch n := strings.Count(content, edit.Find); {
		case edit.Find == "" || n == 0:
			return "", fmt.Errorf("edit %d: its find isn't in the page; copy it exactly", i+1)
		case n > 1:
			return "", fmt.Errorf("edit %d: its find is in the page %d times; take more of the text around it", i+1, n)
		}
		content = strings.Replace(content, edit.Find, edit.Replace, 1)
	}
	return content, nil
}

func chatPageTools(turn *chatTurn) []chatTool {
	pages := chatPages(turn.messages)
	return []chatTool{{
		Name: "make_page",
		About: "Make a page beside the chat: for something to keep, use or read on its own, such as a document, a table to work with, a drawing, a diagram, or a small program. Not for a normal answer. " +
			"An html page is one file with its style and script inside. It runs in a closed frame: no network at all, so no libraries, fonts or pictures from other addresses, and no storage. " +
			"It can show the pictures of this chat by their name, as <img src=\"chat:red-lamp.jpg\">: those the person gave, that fetch_file brought, and that code made; a markdown page too, as ![A red lamp](chat:red-lamp.jpg). Draw charts and diagrams as SVG or on a canvas. It must look right in a narrow and a wide window. " +
			"With the id of a page that is there, it is that page's next version. Don't repeat the page's content in your answer.",
		Args: chatObject([]string{"id", "title", "kind", "content"}, map[string]any{
			"id":      chatText("A short name in small letters and hyphens"),
			"title":   chatText("What the person sees as its name"),
			"kind":    map[string]any{"type": "string", "enum": []string{"html", "markdown", "svg", "text"}, "description": "markdown for documents, html for what works or needs a layout"},
			"content": chatText("The whole page"),
		}),
		Do: func(_ context.Context, args json.RawMessage) (string, any, error) {
			var ask chatPageAsk
			switch err := json.Unmarshal(args, &ask); {
			case err != nil || strings.TrimSpace(ask.ID) == "" || strings.TrimSpace(ask.Content) == "":
				return "", nil, errors.New("give id, title, kind and content")
			case !slices.Contains([]string{"html", "markdown", "svg", "text"}, ask.Kind):
				return "", nil, errors.New("kind is html, markdown, svg or text")
			case len(ask.Content) > chatPageMost:
				return "", nil, fmt.Errorf("a page has at most %d letters", chatPageMost)
			}
			pages[ask.ID] = ask.Content
			return chatPageDone + "the page now.", nil, nil
		},
	}, {
		Name:  "change_page",
		About: "Change a page that is there, for a small change; each find is a text that is in the page exactly once. For large changes, make_page with the same id.",
		Args: chatObject([]string{"id", "edits"}, map[string]any{
			"id": chatText("The page's id"),
			"edits": map[string]any{"type": "array", "items": chatObject([]string{"find", "replace"}, map[string]any{
				"find": chatText("The text to replace, exactly as it is"), "replace": chatText("The new text"),
			})},
		}),
		Do: func(_ context.Context, args json.RawMessage) (string, any, error) {
			var ask chatPageChange
			if json.Unmarshal(args, &ask) != nil {
				return "", nil, errors.New("give id and edits")
			}
			content, ok := pages[ask.ID]
			if !ok {
				return "", nil, fmt.Errorf("there is no page %q here; make_page makes one", ask.ID)
			}
			next, err := ask.on(content)
			if err != nil {
				return "", nil, err
			}
			pages[ask.ID] = next
			return chatPageDone + "the new version now.", nil, nil
		},
	}}
}

func chatMemoryTools() []chatTool {
	return []chatTool{{
		Name:  "remember",
		About: "Remember something about the person for their later chats: who they are, what they work on, how they like answers. One short sentence. Only what they said themselves and that stays true for weeks; never passwords, health, or anything about other people; not what is remembered already. When they ask you to remember something, always.",
		Args:  chatObject([]string{"text"}, map[string]any{"text": chatText("The sentence, in the person's language")}),
		Do: func(_ context.Context, args json.RawMessage) (string, any, error) {
			var ask struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(args, &ask) != nil || strings.TrimSpace(ask.Text) == "" {
				return "", nil, errors.New("give a text")
			}
			if len(ask.Text) > chatRememberMost {
				return "", nil, errors.New("this is too long to remember: one short sentence")
			}
			return "It is remembered. The person can see and delete it in Settings.", nil, nil
		},
	}}
}

// chatFramePolicy is what a page may do: run what is in it, and nothing
// else. It has its own origin (sandbox), so it can't reach the chat, and
// no address at all, so it can carry nothing away.
const chatFramePolicy = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' data: blob:; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; media-src data: blob:; worker-src blob:; connect-src 'none'; form-action 'none'; frame-ancestors 'self'; base-uri 'none'"

// chatFramePage waits for the page's content, and becomes it. WebRTC is
// the one way out that no browser's policy closes. It is taken away here,
// but a page made with bad intent gets it back through a frame of its
// own, and could then send out what is in the page itself; never the
// chat, which it can't reach.
const chatFramePage = `<!doctype html><meta charset="utf-8"><title>Page</title><script>
for (const n of ["RTCPeerConnection", "webkitRTCPeerConnection", "RTCDataChannel", "WebTransport"]) { try { Object.defineProperty(window, n, { value: undefined, configurable: false, writable: false }); } catch {} }
addEventListener("message", (e) => {
  if (e.source !== parent || !e.data || typeof e.data.content !== "string") return;
  const svg = e.data.kind === "svg";
  document.open();
  document.write(svg ? '<!doctype html><meta charset="utf-8"><style>body{margin:0;min-height:100vh;display:grid;place-items:center}svg{max-width:100%;max-height:100vh}</style>' + e.data.content : e.data.content);
  document.close();
}, { once: true });
parent.postMessage("ready", "*");
</script>`

func (s *chatServer) frameRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /frame", func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Type", "text/html; charset=utf-8")
		header.Set("Content-Security-Policy", chatFramePolicy)
		header.Set("X-DNS-Prefetch-Control", "off")
		header.Set("Cache-Control", "no-cache")
		w.Write([]byte(chatFramePage))
	})
}
