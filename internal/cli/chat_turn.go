package cli

// A turn: a question goes to a model, the model may use tools, and an
// answer comes back. The page's answers (chat_run.go) and the jobs
// (chat_jobs.go) are both turns. Everything of it is in memory only.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	// chatStepsMost is how many times a model is asked in one turn: each
	// use of tools is one more.
	chatStepsMost = 24
	chatTurnLasts = 30 * time.Minute
)

// chatEvent is one thing that happened in a turn, as the page gets it.
type chatEvent struct {
	T string `json:"t"`
	// D is text: of the answer (text), of its thinking (think), or of an
	// error.
	D string `json:"d,omitempty"`
	// ID, Name and Args are a tool's use; Data is what it brought for the
	// page to show, and D what the model got.
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name,omitempty"`
	Args json.RawMessage `json:"args,omitempty"`
	Data any             `json:"data,omitempty"`
	// Why is an error's kind: down, over, refused, or "".
	Why string `json:"why,omitempty"`
	// Use is what a call cost.
	Use *chatEventUse `json:"use,omitempty"`
}

type chatEventUse struct {
	In  int64   `json:"in"`
	Out int64   `json:"out"`
	USD float64 `json:"usd"`
}

const (
	chatEventText   = "text"
	chatEventThink  = "think"
	chatEventWait   = "wait"   // it waits for its turn at one of the org's models
	chatEventTool   = "tool"   // a tool is used
	chatEventResult = "result" // and this came of it
	chatEventUsed   = "use"
	chatEventError  = "error"
	chatEventDone   = "done"
)

// chatTool is something a model can do in a turn.
type chatTool struct {
	Name  string
	About string
	Args  map[string]any // JSON schema
	// Do does it: what the model gets, and what the page shows beside it.
	Do func(ctx context.Context, args json.RawMessage) (text string, show any, err error)
}

func (t chatTool) schema() map[string]any {
	return map[string]any{"type": "function", "function": map[string]any{"name": t.Name, "description": t.About, "parameters": t.Args}}
}

type chatTurn struct {
	s        *chatServer
	config   chatConfig
	person   chatPerson
	model    chatModel
	system   string
	messages []map[string]any
	tools    []chatTool
	effort   string
	// for_ is what it is counted as, and key the person's key it came
	// with.
	for_, key string
	// chat is where it is answered, "" for a job's and a key's.
	chat string
	emit func(chatEvent)
	// most is the turn's own stop limit in dollars, 0 for none, and spent
	// what it cost so far.
	most, spent float64
	// kept is told of the messages after each step, for a job that goes
	// on after a restart.
	kept func([]map[string]any)
	// steps is how many it may take; 0 is chatStepsMost.
	steps int
	// purse pays for it when it isn't a person of the chat's.
	purse *chatPurse
}

// chatPurse is another payer than a person of the chat's, such as an agency.
type chatPurse struct {
	may  func() error
	note func(chatUse)
}

// chatStep is one answer of the model.
type chatStep struct {
	text    strings.Builder
	calls   []chatToolCall
	details []map[string]any // reasoning_details, which some models want back
	finish  string
	use     modelCall
	first   time.Duration
}

type chatToolCall struct {
	id, name string
	args     strings.Builder
}

// run asks, and goes on while the model uses tools. Its error was not yet
// told of.
func (t *chatTurn) run(ctx context.Context) error {
	steps := t.steps
	if steps == 0 {
		steps = chatStepsMost
	}
	for step := range steps {
		if t.purse != nil {
			if err := t.purse.may(); err != nil {
				return err
			}
		} else if err := chatMayCall(t.config, t.person.ID, t.model.own(), time.Now()); err != nil {
			return err
		}
		if t.most > 0 && t.spent >= t.most {
			return chatOverError{text: fmt.Sprintf("This has used %s, its own limit.", formatDollars(t.spent))}
		}
		answer, err := t.ask(ctx, step == steps-1)
		if err != nil {
			return err
		}
		if len(answer.calls) == 0 {
			t.messages = append(t.messages, map[string]any{"role": "assistant", "content": answer.text.String()})
			if answer.finish == "length" {
				t.emit(chatEvent{T: chatEventText, D: "\n\n*(The answer was cut off at the model's limit. Ask it to go on.)*"})
			}
			return nil
		}
		t.use(ctx, answer)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if t.kept != nil {
			t.kept(t.messages)
		}
	}
	return nil
}

// ask is one call to the model, streamed.
func (t *chatTurn) ask(ctx context.Context, last bool) (*chatStep, error) {
	messages := make([]map[string]any, 0, len(t.messages)+1)
	if t.system != "" {
		messages = append(messages, map[string]any{"role": "system", "content": t.system})
	}
	messages = append(messages, t.messages...)
	fields := map[string]any{"messages": messages}
	if len(t.tools) > 0 && t.model.Tools {
		tools := make([]map[string]any, len(t.tools))
		for i, tool := range t.tools {
			tools[i] = tool.schema()
		}
		fields["tools"] = tools
		if last {
			// The last step answers with what it has.
			fields["tool_choice"] = "none"
		}
	}
	if t.effort != "" {
		if t.model.via == chatViaSupplier {
			fields["reasoning_effort"] = t.effort
		} else {
			fields["reasoning"] = map[string]any{"effort": t.effort}
		}
	}
	start := time.Now()
	if t.model.own() {
		waits := time.AfterFunc(1500*time.Millisecond, func() { t.emit(chatEvent{T: chatEventWait}) })
		defer waits.Stop()
	}
	release, err := func() {}, error(nil)
	if t.purse == nil {
		release, err = chatHold(t.config, t.person.ID, nil, t.model, fields, time.Now())
	}
	if err != nil {
		return nil, err
	}
	call, err := chatSend(ctx, t.config, t.model, fields, t.for_)
	if err != nil {
		release()
		return nil, err
	}
	defer call.Close()
	step := &chatStep{}
	readErr := t.read(call.body, step, start)
	t.count(step, call.waited, messages, release)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if readErr != nil {
		return nil, readErr
	}
	if step.text.Len() == 0 && len(step.calls) == 0 {
		return nil, fmt.Errorf("%s gave an empty answer: try again", t.model.Name)
	}
	return step, nil
}

// chatChunk is a piece of a streamed answer.
type chatChunk struct {
	Error   any `json:"error"`
	Choices []struct {
		Delta struct {
			Content          string           `json:"content"`
			Reasoning        string           `json:"reasoning"`
			ReasoningContent string           `json:"reasoning_content"`
			ReasoningDetails []map[string]any `json:"reasoning_details"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		Finish string `json:"finish_reason"`
	} `json:"choices"`
}

// read takes the stream apart, and tells of each piece as it comes.
func (t *chatTurn) read(body io.Reader, step *chatStep, start time.Time) error {
	lines := bufio.NewReaderSize(body, 64<<10)
	ended := false
	for {
		line, err := lines.ReadBytes('\n')
		if data, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:")); ok {
			data = bytes.TrimSpace(data)
			if string(data) == "[DONE]" {
				return nil
			}
			var object map[string]any
			var chunk chatChunk
			if json.Unmarshal(data, &chunk) == nil && json.Unmarshal(data, &object) == nil {
				modelUsageFrom(object, &step.use)
				if chunk.Error != nil {
					return fmt.Errorf("%s stopped in the middle: %s", chatSupplierWords(t.model), clipRunes(qErrorMessage(data), 300))
				}
				if len(chunk.Choices) > 0 {
					choice := chunk.Choices[0]
					if step.first == 0 && (choice.Delta.Content != "" || choice.Delta.Reasoning != "" || choice.Delta.ReasoningContent != "" || len(choice.Delta.ToolCalls) > 0) {
						step.first = time.Since(start)
					}
					if think := firstNonEmpty(choice.Delta.Reasoning, choice.Delta.ReasoningContent); think != "" {
						t.emit(chatEvent{T: chatEventThink, D: think})
					}
					for _, detail := range choice.Delta.ReasoningDetails {
						step.detail(detail)
					}
					if choice.Delta.Content != "" {
						step.text.WriteString(choice.Delta.Content)
						t.emit(chatEvent{T: chatEventText, D: choice.Delta.Content})
					}
					for _, piece := range choice.Delta.ToolCalls {
						if piece.Index < 0 || piece.Index > 63 {
							continue
						}
						for len(step.calls) <= piece.Index {
							step.calls = append(step.calls, chatToolCall{})
						}
						one := &step.calls[piece.Index]
						one.id = firstNonEmpty(one.id, piece.ID)
						if one.name == "" && piece.Function.Name != "" {
							one.name = piece.Function.Name
							// Long arguments, a whole page, take a while.
							t.emit(chatEvent{T: chatEventTool, ID: one.id, Name: one.name})
						}
						one.args.WriteString(piece.Function.Arguments)
					}
					if choice.Finish != "" {
						step.finish, ended = choice.Finish, true
					}
				}
			}
		}
		if errors.Is(err, io.EOF) && ended {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the connection to %s broke in the middle: try again", chatSupplierWords(t.model))
		}
	}
}

// detail puts a piece of reasoning_details with the piece it goes on
// from: some models refuse a tool's result without them whole.
func (step *chatStep) detail(piece map[string]any) {
	for _, known := range step.details {
		if known["index"] != piece["index"] || known["type"] != piece["type"] {
			continue
		}
		for name, value := range piece {
			added, isText := value.(string)
			before, had := known[name].(string)
			switch {
			case isText && had && (name == "text" || name == "summary" || name == "data"):
				known[name] = before + added
			case value != nil && known[name] == nil, name == "signature" && isText && added != "":
				known[name] = value
			}
		}
		return
	}
	step.details = append(step.details, piece)
}

// count notes what a call cost, also one that was stopped in the middle.
func (t *chatTurn) count(step *chatStep, waited time.Duration, asked []map[string]any, release func()) {
	use := chatUse{Person: t.person.ID, For: t.for_, Model: t.model.ID, In: step.use.In, Out: step.use.Out, USD: step.use.USD,
		Key: t.key, Own: t.model.own(), Wait: waited.Milliseconds(), First: step.first.Milliseconds()}
	if use.In == 0 && use.Out == 0 {
		// It said nothing of what it used: stopped before its end. About
		// four letters are a token.
		data, _ := json.Marshal(asked)
		use.In, use.Out = int64(chatTextSize(asked, len(data))/4), int64(step.text.Len()/4)
		if t.model.via == chatViaOpenRouter && step.use.ID != "" {
			// OpenRouter knows, a little later.
			go func(use chatUse, id string) {
				defer release()
				if in, out, usd, ok := chatGeneration(t.config, id); ok {
					use.In, use.Out, use.USD = in, out, usd
				} else {
					use.USD = float64(use.In)*t.model.in + float64(use.Out)*t.model.out
				}
				t.note(use)
			}(use, step.use.ID)
			return
		}
	}
	defer release()
	if use.USD == 0 && !use.Own {
		use.USD = float64(use.In)*t.model.in + float64(use.Out)*t.model.out
	}
	t.spent += use.USD
	t.note(use)
	t.emit(chatEvent{T: chatEventUsed, Use: &chatEventUse{In: use.In, Out: use.Out, USD: use.USD}})
}

// chatTextSize is how long the messages are without their pictures, which
// aren't counted by their letters.
func chatTextSize(messages []map[string]any, all int) int {
	for _, message := range messages {
		parts, _ := message["content"].([]any)
		for _, part := range parts {
			if one, ok := part.(map[string]any); ok && one["type"] == "image_url" {
				data, _ := json.Marshal(one)
				all -= max(0, len(data)-4000)
			}
		}
	}
	return max(all, 0)
}

func (t *chatTurn) note(use chatUse) {
	if t.purse != nil {
		t.purse.note(use)
		return
	}
	use.Chat = t.chat
	news, err := chatNote(t.config, use, time.Now())
	if err != nil {
		t.s.logf("noting what a call cost: %v", err)
	}
	t.s.tellNews(news)
}

// chatGeneration asks OpenRouter what a call cost that was stopped.
func chatGeneration(config chatConfig, id string) (in, out int64, usd float64, ok bool) {
	key, err := chatOpenRouterKey(config)
	if err != nil {
		return 0, 0, 0, false
	}
	for _, wait := range chatGenerationWaits {
		time.Sleep(wait)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, chatOpenRouterURL()+"/generation?id="+url.QueryEscape(id), nil)
		if err != nil {
			cancel()
			return 0, 0, 0, false
		}
		request.Header.Set("Authorization", "Bearer "+key)
		var got struct {
			Data struct {
				Cost float64 `json:"total_cost"`
				In   int64   `json:"tokens_prompt"`
				Out  int64   `json:"tokens_completion"`
			} `json:"data"`
		}
		response, err := chatHTTP.Do(request)
		if err == nil {
			err = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&got)
			response.Body.Close()
			if err == nil && response.StatusCode == http.StatusOK {
				cancel()
				return got.Data.In, got.Data.Out, got.Data.Cost, true
			}
		}
		cancel()
	}
	return 0, 0, 0, false
}

var chatGenerationWaits = []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second}

// use does what the model asked for, one after the other, and puts the
// results where the next step finds them.
func (t *chatTurn) use(ctx context.Context, step *chatStep) {
	calls := []map[string]any{}
	for i := range step.calls {
		one := &step.calls[i]
		if one.id == "" {
			one.id = "call_" + randomHex(8)
		}
		args := strings.TrimSpace(one.args.String())
		if !json.Valid([]byte(args)) {
			args = "{}"
		}
		calls = append(calls, map[string]any{"id": one.id, "type": "function", "function": map[string]any{"name": one.name, "arguments": args}})
	}
	message := map[string]any{"role": "assistant", "content": step.text.String(), "tool_calls": calls}
	if len(step.details) > 0 && t.model.via == chatViaOpenRouter {
		message["reasoning_details"] = step.details
	}
	t.messages = append(t.messages, message)
	for i := range step.calls {
		one := &step.calls[i]
		args := json.RawMessage(strings.TrimSpace(one.args.String()))
		var text string
		var show any
		var err error
		switch at := slices.IndexFunc(t.tools, func(tool chatTool) bool { return tool.Name == one.name }); {
		case !json.Valid(args):
			args, err = nil, errors.New("the arguments aren't valid JSON, or were cut off")
		case at < 0:
			err = fmt.Errorf("there is no tool %q", one.name)
		case ctx.Err() != nil:
			err = errors.New("stopped")
		default:
			t.emit(chatEvent{T: chatEventTool, ID: one.id, Name: one.name, Args: args})
			text, show, err = t.tools[at].Do(ctx, args)
		}
		if err != nil {
			text = "It didn't work: " + err.Error()
		}
		if !t.model.own() {
			// Nobody saw this text before it goes out: what may not
			// leave is taken out.
			text = chatCleaned(t.config, text)
		}
		event := chatEvent{T: chatEventResult, ID: one.id, Name: one.name, Args: args, D: text, Data: show}
		if err != nil {
			event.Why = "failed"
		}
		t.emit(event)
		t.messages = append(t.messages, map[string]any{"role": "tool", "tool_call_id": one.id, "content": text})
	}
}

// chatErrorEvent is an error as the page shows it: with what the person
// can do about it.
func chatErrorEvent(err error) chatEvent {
	event := chatEvent{T: chatEventError, D: err.Error()}
	var down chatDownError
	var over chatOverError
	var refused chatRefusedError
	switch {
	case errors.As(err, &down):
		event.Why = "down"
		if down.model.Is != "" {
			event.Data = map[string]string{"instead": down.model.Is}
		}
	case errors.As(err, &over):
		event.Why = "over"
	case errors.As(err, &refused):
		event.Why = "refused"
	case errors.Is(err, context.DeadlineExceeded):
		event.D = "This took longer than half an hour, and was stopped."
	}
	return event
}
