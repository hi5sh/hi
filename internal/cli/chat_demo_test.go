package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// chatDemoReply is a model that does what its question names, for the
// page's own tests and for looking at the page.
func chatDemoReply(ask map[string]any, w http.ResponseWriter, r *http.Request) {
	messages, _ := ask["messages"].([]any)
	if r.URL.Path == "/embeddings" { // the AI of an app, which says what it costs
		fmt.Fprintf(w, `{"data":[],"usage":{"prompt_tokens":10,"completion_tokens":1,"cost":%s}}`, ask["input"])
		return
	}
	if len(messages) == 0 { // what a stopped answer cost
		io.WriteString(w, `{"data":{"total_cost":0.001}}`)
		return
	}
	system, _ := messages[0].(map[string]any)["content"].(string)
	last := messages[len(messages)-1].(map[string]any)
	text := ""
	switch content := last["content"].(type) {
	case string:
		text = content
	case []any:
		for _, part := range content {
			if one, ok := part.(map[string]any)["text"].(string); ok {
				text += one + "\n"
			}
		}
	}
	tool := func(name string, args map[string]any) {
		w.Header().Set("Content-Type", "text/event-stream")
		data, _ := json.Marshal(args)
		chunk, _ := json.Marshal(map[string]any{"id": "gen-1", "choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call_" + randomHex(4), "function": map[string]any{"name": name, "arguments": string(data)}}}}, "finish_reason": "tool_calls"}}})
		fmt.Fprintf(w, "data: %s\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":50,\"completion_tokens\":30,\"cost\":0.002}}\n\ndata: [DONE]\n\n", chunk)
	}
	switch {
	case strings.HasPrefix(system, "You name chats"):
		chatStream(w, 0.0001, "A chat with a name")
	case last["role"] == "tool":
		chatStream(w, 0.003, "Done: ", text)
	case strings.Contains(text, "an app that answers"):
		tool("build_app", map[string]any{"name": "Tool answers", "about": "Answers questions about the tools.", "brief": "A box for a question, and the answer.", "ai": map[string]any{"why": "answers what you ask about a tool", "each": "about $0.01 a question"}})
	case strings.Contains(text, "an app"):
		tool("build_app", map[string]any{"name": "Tool loans", "about": "A list of who has which tool.", "brief": "One page with the loans. Add one, mark it returned.",
			"reach": []any{map[string]any{"site": "tools.example", "why": "what a tool is worth"}, map[string]any{"site": "files.example", "why": "pictures of tools"}}})
	case strings.Contains(text, "put one in"):
		tool("use_app", map[string]any{"app": chatDemoApp.FindString(system), "tool": "add_note", "args": map[string]any{"text": "A saw for Cy"}})
	case strings.Contains(text, "does nothing"):
		tool("build_app", map[string]any{"app": chatDemoApp.FindString(system), "brief": "The button they pointed at does nothing. Repair it."})
	case strings.Contains(text, "fetch"):
		tool("fetch_file", map[string]any{"url": "https://lamps.example/red.png", "name": "red lamp"})
	case strings.Contains(text, "lamps"):
		tool("make_page", map[string]any{"id": "lamps", "title": "Lamps", "kind": "html", "content": `<!doctype html><h1>Lamps</h1><img src="chat:red lamp.png" alt="a red lamp" onload="document.getElementById('s').textContent='shown '+this.naturalWidth"><p id=s>none</p>`})
	case strings.Contains(text, "a page"):
		tool("make_page", map[string]any{"id": "clock", "title": "A clock", "kind": "html", "content": `<!doctype html><title>Clock</title><style>body{font:20px sans-serif;padding:2rem}</style><h1 id=a>waiting</h1><ul id=l></ul><script>
const say=(t)=>{const l=document.createElement("li");l.textContent=t;document.getElementById("l").append(l)};
document.getElementById("a").textContent="The page runs";
try{say("storage "+localStorage.length)}catch{say("no storage")}
try{say("parent "+parent.document.title)}catch{say("no parent")}
fetch("/api/me").then(()=>say("NETWORK")).catch(()=>say("no network"));
const i=new Image();i.onload=()=>say("PICTURE");i.onerror=()=>say("no picture");i.src="https://example.com/x.png";
</script>`})
	case strings.Contains(text, "change it"):
		tool("change_page", map[string]any{"id": "clock", "edits": []any{map[string]any{"find": "The page runs", "replace": "The page runs again"}}})
	case strings.Contains(text, "code"):
		tool("run_code", map[string]any{"language": "python", "code": "import matplotlib.pyplot as p, os\nprint(sorted(os.listdir('.')))\np.plot([1,4,2]); p.savefig('chart.png')\nopen('sums.csv','w').write('a,b\\n1,2\\n')\nprint(6*7)"})
	case strings.Contains(text, "remember"):
		tool("remember", map[string]any{"text": "They like short answers."})
	case strings.Contains(text, "slowly"):
		w.Header().Set("Content-Type", "text/event-stream")
		for i := range 40 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
			fmt.Fprintf(w, "data: {\"id\":\"gen-1\",\"choices\":[{\"delta\":{\"content\":\"word%d \"}}]}\n\n", i)
			w.(http.Flusher).Flush()
		}
		chatStream(w, 0.01, "the end.")
	case strings.Contains(text, "Markdown"):
		sample := "## A heading\n\nSome **bold** words, `code`, and a [link](https://example.com/a).\n\n| Name | Number |\n|---|---|\n| One | 1 |\n| Two | 2 |\n\n```python\ndef add(a, b):\n    return a + b  # both\n```\n\nThe area is \\(a = \\pi r^2\\), and\n\n\\[ E = mc^2 \\]\n\nIt costs $5 or $10.\n\n![a picture](https://example.com/leak.png?q=secret)\n\n<script>document.title='pwned'</script><img src=x onerror=\"document.title='pwned'\">\n\n[bad](javascript:alert(1))\n"
		var pieces []string
		for len(sample) > 0 {
			n := min(17, len(sample))
			pieces = append(pieces, sample[:n])
			sample = sample[n:]
		}
		chatStream(w, 0.01, pieces...)
	default:
		chatStream(w, 0.01, "You said: ", clipRunes(text, 300))
	}
}

var chatDemoApp = regexp.MustCompile(`tool-loans-[a-z0-9]{6}`)

// chatDemoPage is what the demo's coder builds: an app that keeps notes,
// and tries what it may not do.
const chatDemoPage = `<!doctype html><title>Loans</title><style>body{font:18px sans-serif;padding:1.5rem}</style><h1>Tool loans, part %d</h1>
<form><input id=n aria-label="A loan" name=n><button>Add</button></form><p><button id=b>Remind them</button></p><p id=k></p><ul id=l></ul><script>
const say=(t)=>{const l=document.createElement("li");l.textContent=t;document.getElementById("l").append(l)};
const show=async()=>{document.getElementById("k").textContent=await(await fetch("/notes")).text()};show();
document.forms[0].onsubmit=async(e)=>{e.preventDefault();await fetch("/notes",{method:"POST",body:n.value+". "});n.value="";show()};
document.getElementById("b").onclick=()=>{sendReminder()};
try{say("parent "+parent.document.title)}catch{say("no parent")}
fetch(document.referrer||"http://127.0.0.1:"+location.port+"/api/me").then(()=>say("THE CHAT")).catch(()=>say("no chat"));
fetch("https://example.com/").then(()=>say("NETWORK")).catch(()=>say("no network"));
const i=new Image();i.onload=()=>say("PICTURE");i.onerror=()=>say("no picture");i.src="https://example.com/x.png";
</script>`

// chatDemoCoder builds what is asked for, in seconds.
func chatDemoCoder(w *chatAppsWorld) {
	for n := 1; ; n++ {
		for w.coder.count() < n {
			time.Sleep(50 * time.Millisecond)
		}
		run := w.coder.run(n)
		time.Sleep(1500 * time.Millisecond)
		if !w.coder.running(run.box) {
			continue
		}
		w.coder.commit(run, fmt.Sprintf(chatDemoPage, n), fmt.Sprintf("Part %d", n))
		time.Sleep(1500 * time.Millisecond)
		w.coder.ends(run, "", map[string]any{"status": "completed", "summary": fmt.Sprintf("Part %d keeps your loans.", n), "tests": "pass", "follow_ups": []string{"Show the late ones in red"},
			"sites": map[bool]any{true: []any{map[string]any{"site": "post.example", "why": "to remind people"}}}[n == 3]})
	}
}

// talkDemoUse has the voice of the demo use a tool: POST /voice?tool=open with
// its arguments. The answer is what the tool gave. /voice?hears=Yes is something
// that the person says.
type talkDemoUse struct {
	name, args string
	came       chan string
}

var talkDemoUses = make(chan talkDemoUse)

func talkDemoRoute(w http.ResponseWriter, r *http.Request) {
	args, _ := io.ReadAll(r.Body)
	use := talkDemoUse{r.URL.Query().Get("tool"), string(args), make(chan string, 1)}
	if hears := r.URL.Query().Get("hears"); hears != "" {
		use.args = hears
	}
	select {
	case talkDemoUses <- use:
		fmt.Fprint(w, <-use.came)
	case <-time.After(5 * time.Second):
		http.Error(w, "nobody talks", http.StatusConflict)
	}
}

// talkDemoConn is its connection, which writes one thing at a time.
type talkDemoConn struct {
	*websocket.Conn
	mu sync.Mutex
}

func (c *talkDemoConn) WriteJSON(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Conn.WriteJSON(v)
}

// talkDemoVoice is a live model that hears one sentence when somebody
// speaks, passes it on, and hums what it is told.
func talkDemoVoice(w http.ResponseWriter, r *http.Request) {
	up := websocket.Upgrader{}
	line, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer line.Close()
	conn := &talkDemoConn{Conn: line}
	var asked sync.Map
	gone := make(chan struct{})
	defer close(gone)
	go func() {
		for n := 0; ; n++ {
			select {
			case use := <-talkDemoUses:
				if use.name == "" {
					conn.WriteJSON(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": use.args})
					use.came <- "heard"
					continue
				}
				id := fmt.Sprintf("use%d", n)
				asked.Store(id, use.came)
				conn.WriteJSON(map[string]any{"type": "response.function_call_arguments.done", "name": use.name, "call_id": id, "arguments": use.args})
			case <-gone:
				return
			}
		}
	}()
	say := func(text string) {
		sound := make([]byte, talkVoiceRate*2)
		for i := 0; i < len(sound); i += 2 {
			v := int16(1500 * math.Sin(float64(i)/2*2*math.Pi*220/talkVoiceRate))
			sound[i], sound[i+1] = byte(v), byte(v>>8)
		}
		conn.WriteJSON(map[string]any{"type": "response.created"})
		conn.WriteJSON(map[string]any{"type": "response.output_audio_transcript.delta", "delta": text})
		conn.WriteJSON(map[string]any{"type": "response.output_audio.delta", "delta": base64.StdEncoding.EncodeToString(sound)})
		conn.WriteJSON(map[string]any{"type": "response.done", "response": map[string]any{"status": "completed", "usage": map[string]any{"input_tokens": 900}}})
		conn.WriteJSON(map[string]any{"type": "openrouter.session.cost", "cost_dollars": 0.02})
	}
	ear, loud, passed, pictures := &talk{floor: 0.003}, 0, false, 0
	for {
		var event struct {
			Type, Audio, Video string
			Item               struct {
				Type, Output string
				CallID       string `json:"call_id"`
				Content      []struct{ Text string }
			}
		}
		if conn.ReadJSON(&event) != nil {
			return
		}
		switch event.Type {
		case "input_video_buffer.append":
			pictures++
		case "input_audio_buffer.append":
			sound, _ := base64.StdEncoding.DecodeString(event.Audio)
			if ear.speaking(sound) {
				loud++
			}
			if loud == 20 && !passed {
				passed = true
				conn.WriteJSON(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": "Tell me about heat pumps, slowly"})
				conn.WriteJSON(map[string]any{"type": "response.function_call_arguments.done", "name": "tell", "call_id": "c1", "arguments": `{"text":"Tell me about heat pumps, slowly","picture":true}`})
			}
		case "conversation.item.create":
			if came, waits := asked.LoadAndDelete(event.Item.CallID); waits {
				came.(chan string) <- event.Item.Output
			} else if event.Item.Type == "function_call_output" {
				say(fmt.Sprintf("It said %s I saw %d pictures.", event.Item.Output, min(pictures, 1)))
			} else if len(event.Item.Content) > 0 {
				say("News: " + clipRunes(event.Item.Content[0].Text, 480))
			}
		}
	}
}

// TestChatDemo is a chat to look at, and what helper/chat/test/browser.mjs
// tests: HI_CHAT_DEMO=<port> go test -run TestChatDemo -timeout 0 . It
// has invented people and an invented model.
func TestChatDemo(t *testing.T) {
	port := os.Getenv("HI_CHAT_DEMO")
	if port == "" {
		t.Skip("HI_CHAT_DEMO isn't set")
	}
	chatRealPodman(t)
	w := newChatPromoteWorld(t)
	w.starts = func(name string) error { time.Sleep(4 * time.Second); return chatPromoteAnswers(name) }
	w.answers(chatDemoReply)
	go chatDemoCoder(w.chatAppsWorld)
	chatFetchFile = func(context.Context, string) (chatWebFile, error) {
		dot, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
		return chatWebFile{Name: "red.png", Kind: "image/png", Data: dot}, err
	}
	w.set(func(c *chatConfig) {
		c.Rules = []chatRule{{Name: "Project names", Words: []string{"Bluebird"}}}
	})
	t.Setenv("HI_ORG_DIR", t.TempDir())
	all := talkWhoAll
	if _, err := talkDo(talkChange{Who: &all}, "Olga"); err != nil {
		t.Fatal(err)
	}
	// HI_TALK_UPSTREAM is a real live model, behind something that adds the
	// key.
	if appOpenRouterUpstream = os.Getenv("HI_TALK_UPSTREAM"); appOpenRouterUpstream == "" {
		appOpenRouterUpstream = httptest.NewServer(http.HandlerFunc(talkDemoVoice)).URL
	}
	http.HandleFunc("/ticket", func(rw http.ResponseWriter, r *http.Request) {
		ticket, err := chatNewTicket(firstNonEmpty(r.URL.Query().Get("who"), "U0ANNA0001"))
		if err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(rw, "%s/#ticket=%s", w.page.URL, ticket)
	})
	http.HandleFunc("/voice", talkDemoRoute)
	// What the model was asked, and what the server keeps.
	http.HandleFunc("/asked", func(rw http.ResponseWriter, r *http.Request) { fmt.Fprint(rw, w.models.all()) })
	http.HandleFunc("/coder", func(rw http.ResponseWriter, r *http.Request) {
		run := w.coder.run(w.coder.count())
		if at := slices.Index(run.args, "--files"); at > 0 {
			files, _ := os.ReadDir(run.args[at+1])
			for _, file := range files {
				fmt.Fprintln(rw, "== "+file.Name())
				if chatSeenFile.MatchString(file.Name()) {
					fmt.Fprintln(rw, chatTestRead(filepath.Join(run.args[at+1], file.Name())))
				}
			}
		}
		fmt.Fprintln(rw, "== task\n"+run.task)
	})
	// An app calls a model: /ai?app=Tool answers&cost=1.5.
	http.HandleFunc("/ai", func(rw http.ResponseWriter, r *http.Request) {
		for _, app := range chatAppsOf("") {
			if app.Name == r.URL.Query().Get("app") {
				status, body := w.calls(app.ID, "POST", "/embeddings", `{"model":"google/gemini-embedding-001","input":"`+r.URL.Query().Get("cost")+`"}`)
				fmt.Fprint(rw, status, " ", body)
				return
			}
		}
	})
	http.HandleFunc("/jobs", func(rw http.ResponseWriter, r *http.Request) { w.s.startJobs(t.Context(), time.Now().Add(time.Second)) })
	fmt.Println("the demo is at http://127.0.0.1:" + port + "/ticket")
	t.Fatal(http.ListenAndServe("127.0.0.1:"+port, nil))
}
