package cli

// The chat from this side of the lock: what the page does in the browser,
// in Go, for hi chat in a terminal and for the tests. It has the PIN and
// the chat key; the server it talks to never does.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// chatDocument is a chat as it is kept, locked: every message, with the
// one before it, so that an edited question starts a branch.
type chatDocument struct {
	V        int                     `json:"v"`
	Head     string                  `json:"head,omitempty"` // the last message of the branch that shows
	Messages map[string]*chatMessage `json:"messages"`
	// Removed are texts the person had taken out before they left the org,
	// and Accepted the rules whose warning they saw.
	Removed  []string `json:"removed,omitempty"`
	Accepted []string `json:"accepted,omitempty"`
}

type chatMessage struct {
	ID     string            `json:"id"`
	Parent string            `json:"parent,omitempty"`
	Role   string            `json:"role"`
	At     time.Time         `json:"at"`
	Model  string            `json:"model,omitempty"`
	Parts  []chatMessagePart `json:"parts"`
	Use    *chatEventUse     `json:"use,omitempty"`
}

// chatMessagePart is a piece of a message. The page has more kinds than
// the terminal shows; what is unknown is kept as it is.
type chatMessagePart struct {
	T    string          `json:"t"` // text, think, tool, image, file, error
	Text string          `json:"text,omitempty"`
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name,omitempty"`
	Args json.RawMessage `json:"args,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
	Why  string          `json:"why,omitempty"`
	File string          `json:"file,omitempty"`
	Mime string          `json:"mime,omitempty"`
	Size int64           `json:"size,omitempty"`
	// Done says a tool's use has its result.
	Done bool `json:"done,omitempty"`
	// URL is a picture that isn't kept.
	URL string `json:"url,omitempty"`
}

// chatMeta is what a list of chats needs: its own small box.
type chatMeta struct {
	Title   string    `json:"title"`
	Project string    `json:"project,omitempty"`
	Model   string    `json:"model,omitempty"`
	Made    time.Time `json:"made"`
	Changed time.Time `json:"changed"`
	Pinned  bool      `json:"pinned,omitempty"`
	// Untitled is a chat that still has its first words as its name, Job
	// the job it came from, and Unread one nobody opened since it changed.
	Untitled bool   `json:"untitled,omitempty"`
	Job      string `json:"job,omitempty"`
	Unread   bool   `json:"unread,omitempty"`
}

// branch is the messages from the first to the head.
func (d *chatDocument) branch() []*chatMessage {
	var list []*chatMessage
	seen := map[string]bool{}
	for id := d.Head; id != "" && !seen[id]; {
		seen[id] = true
		message := d.Messages[id]
		if message == nil {
			break
		}
		list = append([]*chatMessage{message}, list...)
		id = message.Parent
	}
	return list
}

func (m *chatMessage) text() string {
	var parts []string
	for _, part := range m.Parts {
		if part.T == "text" {
			parts = append(parts, part.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

// chatForModel is a branch as a model takes it. A tool's use is an
// assistant's message with the calls, and one more for each result.
func chatForModel(branch []*chatMessage) []map[string]any {
	messages := []map[string]any{}
	for _, message := range branch {
		if message.Role == "user" {
			var texts []string
			for _, part := range message.Parts {
				switch part.T {
				case "text":
					texts = append(texts, part.Text)
				case "file":
					texts = append(texts, "<file name=\""+part.Name+"\">\n"+part.Text+"\n</file>")
				case "image":
					texts = append(texts, "[a picture: "+part.Name+"]")
				}
			}
			messages = append(messages, map[string]any{"role": "user", "content": strings.Join(texts, "\n\n")})
			continue
		}
		text, calls, results := "", []map[string]any{}, []map[string]any{}
		flush := func() {
			if text == "" && len(calls) == 0 {
				return
			}
			one := map[string]any{"role": "assistant", "content": text}
			if len(calls) > 0 {
				one["tool_calls"] = calls
			}
			messages = append(append(messages, one), results...)
			text, calls, results = "", []map[string]any{}, []map[string]any{}
		}
		for _, part := range message.Parts {
			switch part.T {
			case "text":
				if len(calls) > 0 {
					flush()
				}
				text += part.Text
			case "tool":
				args := string(part.Args)
				if args == "" || args == "null" {
					args = "{}"
				}
				calls = append(calls, map[string]any{"id": part.ID, "type": "function", "function": map[string]any{"name": part.Name, "arguments": args}})
				results = append(results, map[string]any{"role": "tool", "tool_call_id": part.ID, "content": firstNonEmpty(part.Text, "stopped before it was done")})
			}
		}
		flush()
	}
	return messages
}

// chatPartsOf is an answer's events as the parts of its message.
func chatPartsOf(events []chatEvent) (parts []chatMessagePart, use *chatEventUse) {
	at := map[string]int{}
	for _, event := range chatJoinEvents(events) {
		data, _ := json.Marshal(event.Data)
		if event.Data == nil {
			data = nil
		}
		switch event.T {
		case chatEventText, chatEventThink:
			last := len(parts) - 1
			if last >= 0 && parts[last].T == event.T {
				parts[last].Text += event.D
			} else {
				parts = append(parts, chatMessagePart{T: event.T, Text: event.D})
			}
		case chatEventTool, chatEventResult:
			i, known := at[event.ID]
			if !known || event.ID == "" {
				i = len(parts)
				at[event.ID] = i
				parts = append(parts, chatMessagePart{T: "tool", ID: event.ID, Name: event.Name})
			}
			if len(event.Args) > 0 {
				parts[i].Args = event.Args
			}
			if event.T == chatEventResult {
				parts[i].Text, parts[i].Data, parts[i].Why, parts[i].Done = event.D, data, event.Why, true
			}
		case chatEventError:
			parts = append(parts, chatMessagePart{T: "error", Text: event.D, Why: event.Why, Data: data})
		case chatEventUsed:
			if use == nil {
				use = &chatEventUse{}
			}
			use.In, use.Out, use.USD = use.In+event.Use.In, use.Out+event.Use.Out, use.USD+event.Use.USD
		}
	}
	return parts, use
}

// ---------------------------------------------------------------------------
// the connection

type chatClient struct {
	url   string // without the slash at its end
	token string
	http  *http.Client
	// person and key are there once the PIN opened the chats.
	person string
	key    []byte
}

// chatAnswerError is the server's no.
type chatAnswerError struct {
	status int
	body   map[string]any
}

func (e chatAnswerError) Error() string {
	text, _ := e.body["error"].(string)
	return firstNonEmpty(text, fmt.Sprintf("the chat answered %d", e.status))
}

func (c *chatClient) request(ctx context.Context, method, path string, body io.Reader, kind string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.url+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	if kind != "" {
		request.Header.Set("Content-Type", kind)
	}
	return c.http.Do(request)
}

// answered gives an answer's body, or its error.
func (c *chatClient) answered(response *http.Response, err error) ([]byte, http.Header, error) {
	if err != nil {
		return nil, nil, fmt.Errorf("the chat can't be reached: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 200<<20))
	if err != nil {
		return nil, nil, err
	}
	if response.StatusCode != http.StatusOK {
		failure := chatAnswerError{status: response.StatusCode, body: map[string]any{}}
		json.Unmarshal(data, &failure.body)
		return nil, nil, failure
	}
	return data, response.Header, nil
}

// call sends JSON, and reads JSON.
func (c *chatClient) call(ctx context.Context, method, path string, ask, into any) error {
	var body io.Reader
	kind := ""
	if ask != nil {
		data, err := json.Marshal(ask)
		if err != nil {
			return err
		}
		body, kind = bytes.NewReader(data), "application/json"
	}
	data, _, err := c.answered(c.request(ctx, method, path, body, kind))
	if err != nil || into == nil {
		return err
	}
	return json.Unmarshal(data, into)
}

func (c *chatClient) me(ctx context.Context) (chatMine, error) {
	var me chatMine
	err := c.call(ctx, http.MethodGet, "/api/me", nil, &me)
	if err == nil && !me.SignedIn {
		err = errors.New("this computer isn't signed in to the chat any more")
	}
	return me, err
}

// chatOpened is what the server gives for a right PIN.
type chatOpened struct {
	Part    []byte    `json:"part"`
	Key     []byte    `json:"key"`
	Public  []byte    `json:"public"`
	Private []byte    `json:"private"`
	Secret  []byte    `json:"secret"`
	Until   time.Time `json:"until"`
}

// open opens the chats with the PIN.
func (c *chatClient) open(ctx context.Context, me chatMine, pin string) (chatOpened, error) {
	var opened chatOpened
	if !me.SetUp || me.KDF == nil {
		return opened, errors.New("there is no PIN yet: open the chat in a browser first, and choose one there")
	}
	if err := me.KDF.check(); err != nil {
		return opened, err
	}
	auth, wrap := chatStretchPIN(pin, me.Salt, *me.KDF)
	if err := c.call(ctx, http.MethodPost, "/api/open", map[string]any{"auth": auth}, &opened); err != nil {
		return opened, err
	}
	key, err := chatOpen(chatPINLock(wrap, opened.Part), opened.Key, chatAbout(me.Person, "key", "pin"))
	if err != nil {
		return opened, err
	}
	c.person, c.key = me.Person, key
	return opened, nil
}

// ---------------------------------------------------------------------------
// what is kept

func (c *chatClient) load(ctx context.Context, kind, id string, into any) (rev string, err error) {
	box, header, err := c.answered(c.request(ctx, http.MethodGet, "/api/items/"+kind+"/"+id, nil, ""))
	if err != nil {
		return "", err
	}
	plain, err := chatOpen(c.key, box, chatAbout(c.person, kind, id))
	if err != nil {
		return "", err
	}
	return strings.Trim(header.Get("ETag"), `"`), json.Unmarshal(plain, into)
}

func (c *chatClient) save(ctx context.Context, kind, id, rev string, value any) (string, error) {
	plain, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	box, err := chatLock(c.key, plain, chatAbout(c.person, kind, id))
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, c.url+"/api/items/"+kind+"/"+id, bytes.NewReader(box))
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	if rev != "" {
		request.Header.Set("If-Match", `"`+rev+`"`)
	}
	data, _, err := c.answered(c.http.Do(request))
	if err != nil {
		return "", err
	}
	var saved struct {
		Rev string `json:"rev"`
	}
	return saved.Rev, json.Unmarshal(data, &saved)
}

type chatListed struct {
	ID  string
	Rev string
	chatMeta
}

// chats are the person's chats, the newest first.
func (c *chatClient) chats(ctx context.Context) ([]chatListed, error) {
	var items []chatItem
	if err := c.call(ctx, http.MethodGet, "/api/items/meta", nil, &items); err != nil {
		return nil, err
	}
	list := []chatListed{}
	for _, item := range items {
		one := chatListed{ID: item.ID, Rev: item.Rev}
		plain, err := chatOpen(c.key, item.Data, chatAbout(c.person, "meta", item.ID))
		if err == nil && json.Unmarshal(plain, &one.chatMeta) == nil {
			list = append(list, one)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Changed.After(list[j].Changed) })
	return list, nil
}

// ---------------------------------------------------------------------------
// asking

// ask starts an answer, and tells of each event until its end.
func (c *chatClient) ask(ctx context.Context, ask map[string]any, tell func(chatEvent)) ([]chatEvent, error) {
	if err := c.call(ctx, http.MethodPost, "/api/runs", ask, nil); err != nil {
		return nil, err
	}
	id, _ := ask["run"].(string)
	var events []chatEvent
	for tries := 0; ; {
		response, err := c.request(ctx, http.MethodGet, fmt.Sprintf("/api/runs/%s?from=%d", id, len(events)), nil, "")
		if err == nil && response.StatusCode != http.StatusOK {
			_, _, err = c.answered(response, nil)
			return events, err
		}
		if err == nil {
			lines := bufio.NewScanner(response.Body)
			lines.Buffer(nil, 32<<20)
			for lines.Scan() {
				data, ok := strings.CutPrefix(lines.Text(), "data: ")
				if !ok {
					continue
				}
				var event chatEvent
				if err := json.Unmarshal([]byte(data), &event); err != nil {
					response.Body.Close()
					return events, err
				}
				tries = 0
				events = append(events, event)
				if tell != nil {
					tell(event)
				}
				if event.T == chatEventDone {
					response.Body.Close()
					return events, nil
				}
			}
			response.Body.Close()
		}
		if ctx.Err() != nil {
			return events, ctx.Err()
		}
		if tries++; tries > 5 {
			return events, errors.New("the connection to the chat broke; the answer waits for you there")
		}
		time.Sleep(time.Duration(tries) * 300 * time.Millisecond)
	}
}
