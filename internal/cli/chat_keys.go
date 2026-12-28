package cli

// A person's own keys (hi_chat.md, stage 4): for their programs, at /v1
// of the chat's address, as OpenAI's API. A key ends by itself, has its
// own limit, and counts as its person's use. What goes through it is
// kept nowhere.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	chatKeyPrefix  = "hi_"
	chatKeyDays    = 7 // when nobody says
	chatKeyDaysMax = 30
	chatKeysMine   = 10
	chatKeyMost    = 5.0 // dollars, when nobody says
)

// chatKey is one entry of keys.json: the key itself is only a hash there.
type chatKey struct {
	ID     string `json:"id"`
	Hash   string `json:"hash"`
	Start  string `json:"start"` // its first letters, to know it by
	Person string `json:"person"`
	Name   string `json:"name"`
	// Models are the only ones it may ask; none is all of the person's.
	Models []string  `json:"models,omitempty"`
	Most   float64   `json:"most"`
	Made   time.Time `json:"made"`
	Ends   time.Time `json:"ends"`
	Used   time.Time `json:"used,omitzero"`
	// ToldEnd and ToldMost say its person heard that it ends, and that it
	// is near its limit.
	ToldEnd  bool `json:"told_end,omitempty"`
	ToldMost bool `json:"told_most,omitempty"`
}

type chatKeyFile struct {
	Keys []chatKey `json:"keys"`
}

func chatKeysPath() string { return filepath.Join(chatDir(), "keys.json") }

func loadChatKeys() []chatKey {
	var file chatKeyFile
	readJSONFile(chatKeysPath(), &file)
	now := time.Now()
	return slices.DeleteFunc(file.Keys, func(k chatKey) bool { return now.After(k.Ends) })
}

func changeChatKeys(change func(*chatKeyFile) error) error {
	if err := os.MkdirAll(chatDir(), 0o700); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(chatDir(), ".keys.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	file := chatKeyFile{Keys: loadChatKeys()}
	if err := change(&file); err != nil {
		return err
	}
	return writeJSONFile(chatKeysPath(), file, 0o600)
}

func chatDropKeys(person string) error {
	return changeChatKeys(func(file *chatKeyFile) error {
		file.Keys = slices.DeleteFunc(file.Keys, func(k chatKey) bool { return k.Person == person })
		return nil
	})
}

// chatKeyTotal is what a key spent in its life, which is in two months at
// most.
func chatKeyTotal(key chatKey, now time.Time) float64 {
	total := chatKeySpent(key.ID, now)
	if chatMonth(key.Made) != chatMonth(now) {
		for _, use := range chatUses(key.Made) {
			if use.Key == key.ID {
				total += use.USD
			}
		}
	}
	return total
}

// chatFindKey is the key a program sent, and whose it is.
func (s *chatServer) chatFindKey(r *http.Request) (chatKey, chatPerson, chatConfig, error) {
	config, ok := loadChatConfig()
	if !ok || !config.On {
		return chatKey{}, chatPerson{}, config, errors.New("the chat is off")
	}
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	hash := []byte(mailHash("chat key", strings.TrimSpace(token)))
	for _, key := range loadChatKeys() {
		if subtle.ConstantTimeCompare([]byte(key.Hash), hash) != 1 {
			continue
		}
		person, ok := loadChatPerson(key.Person)
		if !ok || !s.door.may(config, chatKnown{Email: person.Email, Slack: person.slackID(), Name: person.Name}) {
			break
		}
		return key, person, config, nil
	}
	return chatKey{}, chatPerson{}, config, errors.New("this key doesn't exist, or has ended; make one in Chat, under Settings, Keys")
}

// ---------------------------------------------------------------------------
// the page's side

func (s *chatServer) keyRoutes(mux *http.ServeMux) {
	type shown struct {
		ID       string    `json:"id"`
		Start    string    `json:"start,omitempty"`
		Name     string    `json:"name"`
		Models   []string  `json:"models,omitempty"`
		Most     float64   `json:"most,omitempty"`
		USD      float64   `json:"usd"`
		Ends     time.Time `json:"ends"`
		Used     time.Time `json:"used,omitzero"`
		Terminal bool      `json:"terminal,omitempty"`
	}
	mux.HandleFunc("GET /api/keys", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		keys := []shown{}
		for _, key := range loadChatKeys() {
			if key.Person == who.person.ID {
				keys = append(keys, shown{ID: key.ID, Start: key.Start, Name: key.Name, Models: key.Models, Most: key.Most, USD: chatKeyTotal(key, time.Now()), Ends: key.Ends, Used: key.Used})
			}
		}
		var file chatSessionFile
		readJSONFile(chatSessionsPath(), &file)
		for _, session := range file.Sessions {
			if session.Person == who.person.ID && session.Device != "" && time.Now().Before(session.Ends) {
				keys = append(keys, shown{ID: chatSessionID(session), Name: session.Device, Ends: session.Ends, Used: session.Used, Terminal: true})
			}
		}
		replyJSON(w, http.StatusOK, map[string]any{"keys": keys, "url": chatURL(who.config) + "v1", "days": chatKeyDaysMax})
	}))
	mux.HandleFunc("POST /api/keys", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		var ask struct {
			Name   string   `json:"name"`
			Days   int      `json:"days"`
			Most   float64  `json:"most"`
			Models []string `json:"models"`
		}
		if !chatRead(w, r, 64<<10, &ask) {
			return
		}
		secret, _, err := chatMakeKey(r.Context(), who, ask.Name, ask.Days, ask.Most, ask.Models)
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		replyJSON(w, http.StatusOK, map[string]string{"key": secret})
	}))
	mux.HandleFunc("DELETE /api/keys/{id}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		id := r.PathValue("id")
		err := changeChatKeys(func(file *chatKeyFile) error {
			file.Keys = slices.DeleteFunc(file.Keys, func(k chatKey) bool { return k.ID == id && k.Person == who.person.ID })
			return nil
		})
		if err == nil {
			err = changeChatSessions(func(file *chatSessionFile) error {
				file.Sessions = slices.DeleteFunc(file.Sessions, func(s chatSession) bool {
					return s.Person == who.person.ID && s.Device != "" && chatSessionID(s) == id
				})
				return nil
			})
		}
		chatDone(w, err)
	}))
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		key, _, config, err := s.chatFindKey(r)
		if err != nil {
			chatAPIError(w, http.StatusUnauthorized, "invalid_api_key", err)
			return
		}
		models, _ := chatModels(r.Context(), config)
		list := []map[string]any{}
		for _, model := range models {
			if len(key.Models) == 0 || slices.Contains(key.Models, model.ID) {
				list = append(list, map[string]any{"id": model.ID, "object": "model", "created": 0, "owned_by": model.To})
			}
		}
		replyJSON(w, http.StatusOK, map[string]any{"object": "list", "data": list})
	})
	mux.HandleFunc("POST /v1/chat/completions", s.keyAsk)
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		chatAPIError(w, http.StatusNotFound, "not_found", errors.New("only /v1/models and /v1/chat/completions are here"))
	})
}

// chatSessionID names a terminal's session, without its token.
func chatSessionID(session chatSession) string {
	return session.Token[:min(16, len(session.Token))]
}

func chatMakeKey(ctx context.Context, who chatAsker, name string, days int, most float64, models []string) (string, chatKey, error) {
	if name = clipRunes(strings.TrimSpace(name), 60); name == "" {
		return "", chatKey{}, errors.New("say what the key is for")
	}
	if days == 0 {
		days = chatKeyDays
	}
	if most == 0 {
		most = chatKeyMost
	}
	if days < 1 || days > chatKeyDaysMax {
		return "", chatKey{}, fmt.Errorf("a key ends after 1 to %d days", chatKeyDaysMax)
	}
	if most < 0.01 || most > 10_000 {
		return "", chatKey{}, errors.New("a key has a limit in dollars")
	}
	for _, id := range models {
		if _, err := chatFindModel(ctx, who.config, id); err != nil {
			return "", chatKey{}, err
		}
	}
	secret := chatKeyPrefix + randomToken(32)
	now := time.Now().UTC()
	key := chatKey{ID: randomHex(8), Hash: mailHash("chat key", secret), Start: secret[:8], Person: who.person.ID, Name: name, Models: models, Most: most, Made: now, Ends: now.AddDate(0, 0, days)}
	return secret, key, changeChatKeys(func(file *chatKeyFile) error {
		n := 0
		for _, other := range file.Keys {
			if other.Person == key.Person {
				n++
			}
		}
		if n >= chatKeysMine {
			return fmt.Errorf("you have %d keys: end one first", chatKeysMine)
		}
		file.Keys = append(file.Keys, key)
		return nil
	})
}

// tendKeys tells people of a key that ends within a day, or is near its
// limit.
func (s *chatServer) tendKeys(now time.Time) {
	for _, key := range loadChatKeys() {
		spent := chatKeyTotal(key, now)
		ends, near := !key.ToldEnd && key.Ends.Sub(now) < 24*time.Hour, !key.ToldMost && spent >= key.Most*0.8
		// A key made for a day isn't news on that day.
		if ends && key.Ends.Sub(key.Made) <= 25*time.Hour {
			ends = false
		}
		if !ends && !near {
			continue
		}
		changeChatKeys(func(file *chatKeyFile) error {
			for i := range file.Keys {
				if file.Keys[i].ID == key.ID {
					file.Keys[i].ToldEnd = file.Keys[i].ToldEnd || ends
					file.Keys[i].ToldMost = file.Keys[i].ToldMost || near
				}
			}
			return nil
		})
		person, _ := loadChatPerson(key.Person)
		config, _ := loadChatConfig()
		text := fmt.Sprintf("Your key %q in Chat has used %s of its %s.", key.Name, formatDollars(spent), formatDollars(key.Most))
		if ends {
			text = fmt.Sprintf("Your key %q in Chat ends within a day. A program that needs it needs a new one: %s", key.Name, chatURL(config))
		}
		if err := chatTell(person.slackID(), text); err != nil {
			s.logf("telling someone about their key: %v", err)
		}
	}
}

// ---------------------------------------------------------------------------
// the API

// chatAPIError is an error in OpenAI's shape.
func chatAPIError(w http.ResponseWriter, status int, code string, err error) {
	replyJSON(w, status, map[string]any{"error": map[string]any{"message": err.Error(), "type": code, "code": code}})
}

// chatAPIFields are what a program may ask for; the rest is left out,
// such as another provider or a webhook of a supplier.
var chatAPIFields = []string{"messages", "tools", "tool_choice", "parallel_tool_calls", "temperature", "top_p", "max_tokens", "max_completion_tokens", "stop", "seed",
	"response_format", "reasoning_effort", "reasoning", "frequency_penalty", "presence_penalty", "logit_bias", "logprobs", "top_logprobs", "verbosity"}

func (s *chatServer) keyAsk(w http.ResponseWriter, r *http.Request) {
	key, person, config, err := s.chatFindKey(r)
	if err != nil {
		chatAPIError(w, http.StatusUnauthorized, "invalid_api_key", err)
		return
	}
	var ask map[string]any
	if !s.wholeBody(w, r, person.ID, chatAskMost, "the request is too large") {
		return
	}
	if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
		chatAPIError(w, http.StatusBadRequest, "invalid_request_error", errors.New("the request isn't JSON, or is too large"))
		return
	}
	id, _ := ask["model"].(string)
	model, err := chatFindModel(r.Context(), config, id)
	if err != nil {
		chatAPIError(w, http.StatusNotFound, "model_not_found", err)
		return
	}
	if len(key.Models) > 0 && !slices.Contains(key.Models, model.ID) {
		chatAPIError(w, http.StatusForbidden, "model_not_allowed", fmt.Errorf("this key may not use %s", model.ID))
		return
	}
	now := time.Now()
	if !chatPartsAreHere(ask["messages"]) {
		chatAPIError(w, http.StatusBadRequest, "invalid_request_error", errors.New("a picture or a file is in the request itself (data:…), not at an address"))
		return
	}
	if !model.own() {
		// A program has nobody who could look at a warning: what is found
		// stops it, whatever the rule says.
		stops, warns := chatCheckText(config, chatTextsIn([]any{ask["messages"], ask["tools"], ask["response_format"], ask["stop"]}))
		if found := append(stops, warns...); len(stops) > 0 {
			chatNoteMatches(person.ID, chatForKey, found)
			chatAPIError(w, http.StatusUnprocessableEntity, "blocked", fmt.Errorf("the request has %s in it, which may not go to %s", chatFoundWords(stops), model.To))
			return
		} else if len(warns) > 0 {
			chatNoteMatches(person.ID, chatForKey, warns)
		}
	}
	fields := map[string]any{}
	for _, name := range chatAPIFields {
		if value, ok := ask[name]; ok {
			fields[name] = value
		}
	}
	stream, _ := ask["stream"].(bool)
	if now.Sub(key.Used) > time.Minute {
		changeChatKeys(func(file *chatKeyFile) error {
			for i := range file.Keys {
				if file.Keys[i].ID == key.ID {
					file.Keys[i].Used = now.UTC()
				}
			}
			return nil
		})
	}
	ctx, cancel := context.WithTimeout(r.Context(), chatTurnLasts)
	defer cancel()
	messages, _ := ask["messages"].([]any)
	asked := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		if one, ok := message.(map[string]any); ok {
			asked = append(asked, one)
		}
	}
	fields["messages"] = asked
	release, err := chatHold(config, person.ID, &key, model, fields, now)
	if errors.Is(err, errChatBusy) {
		chatAPIError(w, http.StatusTooManyRequests, "rate_limit_exceeded", err)
		return
	} else if err != nil {
		chatAPIError(w, http.StatusPaymentRequired, "insufficient_quota", err)
		return
	}
	call, err := chatSend(ctx, config, model, fields, chatForKey)
	if err != nil {
		release()
		status := http.StatusBadGateway
		var refused chatRefusedError
		if errors.As(err, &refused) && refused.status < 500 && refused.status != http.StatusUnauthorized {
			status = refused.status
		}
		chatAPIError(w, status, "upstream_error", err)
		return
	}
	defer call.Close()
	turn := &chatTurn{s: s, config: config, person: person, model: model, for_: chatForKey, key: key.ID, emit: func(chatEvent) {}}
	step := &chatStep{}
	defer func() { turn.count(step, call.waited, asked, release) }()
	if stream {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		turn.read(&chatPassOn{from: call.body, to: w, control: http.NewResponseController(w)}, step, now)
		return
	}
	whole := &chatWhole{}
	if err := turn.read(io.TeeReader(call.body, whole), step, now); err != nil {
		chatAPIError(w, http.StatusBadGateway, "upstream_error", err)
		return
	}
	replyJSON(w, http.StatusOK, whole.answer(step, model))
}

// chatPassOn hands a stream on as it is read.
type chatPassOn struct {
	from    io.Reader
	to      io.Writer
	control *http.ResponseController
}

func (p *chatPassOn) Read(buffer []byte) (int, error) {
	n, err := p.from.Read(buffer)
	if n > 0 {
		if _, failed := p.to.Write(buffer[:n]); failed != nil {
			return n, failed
		}
		p.control.Flush()
	}
	return n, err
}

// chatWhole keeps a stream, to give it as one answer: every call is
// streamed from the model, so that its wait can't time out.
type chatWhole struct{ bytes.Buffer }

func (h *chatWhole) answer(step *chatStep, model chatModel) map[string]any {
	id, think := "", strings.Builder{}
	lines := bufio.NewScanner(&h.Buffer)
	lines.Buffer(nil, 16<<20)
	for lines.Scan() {
		data, ok := bytes.CutPrefix(bytes.TrimSpace(lines.Bytes()), []byte("data:"))
		if !ok {
			continue
		}
		var chunk chatChunk
		var named struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(data, &named) == nil && named.ID != "" {
			id = named.ID
		}
		if json.Unmarshal(data, &chunk) == nil && len(chunk.Choices) > 0 {
			think.WriteString(firstNonEmpty(chunk.Choices[0].Delta.Reasoning, chunk.Choices[0].Delta.ReasoningContent))
		}
	}
	message := map[string]any{"role": "assistant", "content": step.text.String()}
	if think.Len() > 0 {
		message["reasoning"] = think.String()
	}
	if len(step.calls) > 0 {
		calls := []map[string]any{}
		for i := range step.calls {
			calls = append(calls, map[string]any{"id": step.calls[i].id, "type": "function", "function": map[string]any{"name": step.calls[i].name, "arguments": step.calls[i].args.String()}})
		}
		message["tool_calls"] = calls
		if step.text.Len() == 0 {
			message["content"] = nil
		}
	}
	return map[string]any{"id": firstNonEmpty(id, "chatcmpl-"+randomHex(12)), "object": "chat.completion", "created": time.Now().Unix(), "model": model.ID,
		"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": firstNonEmpty(step.finish, "stop")}},
		"usage":   map[string]any{"prompt_tokens": step.use.In, "completion_tokens": step.use.Out, "total_tokens": step.use.In + step.use.Out, "cost": step.use.USD}}
}

// chatTextsIn are all the texts in a request, but the pictures and files.
func chatTextsIn(value any) (texts []string) {
	switch v := value.(type) {
	case string:
		texts = append(texts, v)
	case []any:
		for _, one := range v {
			texts = append(texts, chatTextsIn(one)...)
		}
	case map[string]any:
		for name, one := range v {
			if text, _ := one.(string); slices.Contains([]string{"url", "file_data", "data"}, name) && (name == "data" || strings.HasPrefix(text, "data:")) {
				continue
			}
			texts = append(texts, name)
			texts = append(texts, chatTextsIn(one)...)
		}
	}
	return texts
}

// chatPartsAreHere says that no part of a message is at an address: one of
// the org's own servers would fetch it, from inside the network.
func chatPartsAreHere(messages any) bool {
	list, _ := messages.([]any)
	for _, message := range list {
		one, _ := message.(map[string]any)
		parts, _ := one["content"].([]any)
		for _, part := range parts {
			part, _ := part.(map[string]any)
			switch part["type"] {
			case "text":
			case "image_url":
				image, _ := part["image_url"].(map[string]any)
				if url, _ := image["url"].(string); !strings.HasPrefix(url, "data:") {
					return false
				}
			case "input_audio": // it has no address in this shape
			case "file":
				file, _ := part["file"].(map[string]any)
				if data, _ := file["file_data"].(string); !strings.HasPrefix(data, "data:") {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}
