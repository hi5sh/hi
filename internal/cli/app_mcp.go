package cli

// The app's MCP server, for the lead (docs/specs/approved/hi_app_agents.md).
// An app may serve MCP at /mcp. The lead's Hermes reaches it through
// hi app mcp production|preview in its box, a bridge from stdio to the
// broker, which passes the messages to the app. The broker, outside the
// lead's box, keeps production to the tools that only read: on the
// preview, which runs on its own copy of production's data, every tool.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	// appMCPPath is where an app serves MCP, Streamable HTTP.
	appMCPPath = "/mcp"
	// appMCPProtocol is the version hi speaks to the app, and offers the
	// lead when it asks for none.
	appMCPProtocol = "2025-06-18"
	// appMCPMaxBody caps a message either way.
	appMCPMaxBody = 8 << 20
)

// appMCPPoll is how often the bridge looks whether the app's tools
// changed (a release, a branch on the preview); tests shorten it.
var appMCPPoll = time.Minute

// An app that is starting answers 503. The bridge asks again every
// appMCPStartRetry, for up to appMCPStartWait, before it answers: Hermes
// waits 60 seconds for a server's first connection, but gives up after
// three quick errors and tries a parked server only every five minutes,
// so a team's restart left its lead without the app's tools that long
// (team demo, 2026-10-30). Tests shorten both.
var (
	appMCPStartWait  = 45 * time.Second
	appMCPStartRetry = 2 * time.Second
)

// appMCPAppStarting says an answer is the app's while it starts: the
// broker passes its 503 on as the error of a tools/list or a call, and in
// the instructions of an initialize.
func appMCPAppStarting(method string, answer *appMCPMessage, err error) bool {
	const starting = " answered 503 "
	switch {
	case err != nil:
		return strings.Contains(err.Error(), starting)
	case answer == nil:
		return false
	case answer.Error != nil:
		return strings.Contains(answer.Error.Message, starting)
	}
	return method == "initialize" && bytes.Contains(answer.Result, []byte(starting))
}

// errAppNoMCP says the app serves no MCP: no /mcp, or no app running.
var errAppNoMCP = errors.New("the app has no MCP server at " + appMCPPath)

// errAppNotUp is the second of these: nothing listens.
var errAppNotUp = fmt.Errorf("%w: it isn't running", errAppNoMCP)

// errAppMCPPage is the first of these, from an app that has a page for every
// address it doesn't know, or a sign-in there.
var errAppMCPPage = fmt.Errorf("%w: a web page answers there", errAppNoMCP)

// appMCPToolsMost is the most that an app's list of tools may weigh.
const appMCPToolsMost = 8 << 20

type appMCPMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *appMCPError    `json:"error,omitempty"`
}

type appMCPError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// appMCPTool is what hi reads of a tool; the lead of a hi app gets the
// rest as the app wrote it.
type appMCPTool struct {
	Name        string         `json:"name"`
	About       string         `json:"description"`
	Schema      map[string]any `json:"inputSchema"`
	Annotations struct {
		ReadOnlyHint bool `json:"readOnlyHint"`
	} `json:"annotations"`
}

// appMCPApps are the app's MCP servers, by the address they are on.
type appMCPApps struct {
	mu sync.Mutex
	of map[string]*appMCPServer
}

// appMCPServer is an app's /mcp as hi speaks to it: a hi app's on one of
// its addresses, or an app's of the chat (chat_apps_hands.go).
type appMCPServer struct {
	name   string       // who hi says it is
	client *http.Client // nil is the ordinary one
	header http.Header  // on every message

	mu      sync.Mutex
	session *appMCPSession
}

type appMCPSession struct {
	id           string // Mcp-Session-Id, when the app keeps sessions
	instructions string
}

func appMCPSlot(slot string) bool { return slot == appSlotProduction || slot == appSlotPreview }

// appMCPURL is the app's /mcp on the address, as it runs now.
func appMCPURL(team, slot string) (string, error) {
	data, err := os.ReadFile(appSlotPortFile(team, slot))
	if err != nil {
		return "", errAppNoMCP
	}
	port, err := parsePort(strings.TrimSpace(string(data)))
	if err != nil {
		return "", errAppNoMCP
	}
	return "http://" + net.JoinHostPort("127.0.0.1", fmt.Sprint(port)) + appMCPPath, nil
}

// appMCPStartTimeout is how long an app has to answer initialize.
var appMCPStartTimeout = 30 * time.Second

// post sends one message to the app and returns its answer: nil for a
// notification. It reads a JSON answer or an event stream's.
func (s *appMCPServer) post(ctx context.Context, address, session string, message appMCPMessage) (*appMCPMessage, string, error) {
	body, _ := json.Marshal(message)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	maps.Copy(request.Header, s.header)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("MCP-Protocol-Version", appMCPProtocol)
	if session != "" {
		request.Header.Set("Mcp-Session-Id", session)
	}
	client := s.client
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	var dial *net.OpError
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return nil, "", fmt.Errorf("the app's %s didn't answer in time", appMCPPath)
	case errors.As(err, &dial) && dial.Op == "dial", errors.Is(err, os.ErrNotExist):
		return nil, "", errAppNotUp
	default:
		// It may have done what it was asked: it isn't asked again.
		return nil, "", fmt.Errorf("the app's %s broke off", appMCPPath)
	}
	defer response.Body.Close()
	session = response.Header.Get("Mcp-Session-Id")
	switch {
	case response.StatusCode == http.StatusAccepted:
		return nil, session, nil
	case response.StatusCode == http.StatusNotFound && request.Header.Get("Mcp-Session-Id") != "":
		return nil, "", errAppMCPSessionGone
	case response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusMethodNotAllowed:
		return nil, "", errAppNoMCP
	case response.StatusCode != http.StatusOK:
		data, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return nil, "", fmt.Errorf("the app's %s answered %s: %s", appMCPPath, response.Status, strings.TrimSpace(string(data)))
	}
	if strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") {
		return nil, "", errAppMCPPage
	}
	reader := io.LimitReader(response.Body, appMCPMaxBody)
	if strings.HasPrefix(response.Header.Get("Content-Type"), "text/event-stream") {
		answer, err := appMCPFromStream(reader, message.ID)
		return answer, session, err
	}
	var answer appMCPMessage
	if err := json.NewDecoder(reader).Decode(&answer); err != nil {
		return nil, "", fmt.Errorf("the app's %s answered no JSON-RPC: %w", appMCPPath, err)
	}
	return &answer, session, nil
}

var errAppMCPSessionGone = errors.New("the app's MCP session ended")

// appMCPFromStream is the answer to id in an event stream; the app's
// notifications on the way are dropped.
func appMCPFromStream(stream io.Reader, id json.RawMessage) (*appMCPMessage, error) {
	scanner := bufio.NewScanner(stream)
	scanner.Buffer(make([]byte, 64<<10), appMCPMaxBody)
	var data strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if rest, ok := strings.CutPrefix(line, "data:"); ok {
			data.WriteString(strings.TrimPrefix(rest, " "))
			continue
		}
		if line != "" || data.Len() == 0 {
			continue
		}
		var message appMCPMessage
		if json.Unmarshal([]byte(data.String()), &message) == nil && message.Method == "" && bytes.Equal(message.ID, id) {
			return &message, nil
		}
		data.Reset()
	}
	if data.Len() > 0 {
		var message appMCPMessage
		if json.Unmarshal([]byte(data.String()), &message) == nil && bytes.Equal(message.ID, id) {
			return &message, nil
		}
	}
	return nil, fmt.Errorf("the app's %s stream ended without an answer", appMCPPath)
}

// ask sends a request to the app, starting its session first, and once
// more when the app has forgotten it.
func (s *appMCPServer) ask(ctx context.Context, address string, message appMCPMessage) (*appMCPMessage, error) {
	for attempt := 0; ; attempt++ {
		session, err := s.begin(ctx, address)
		if err != nil {
			return nil, err
		}
		answer, _, err := s.post(ctx, address, session.id, message)
		if (errors.Is(err, errAppMCPSessionGone) || errors.Is(err, errAppNoMCP)) && attempt == 0 {
			// A release or a restart: a new app, which knows no session.
			s.forget()
			continue
		}
		if err == nil && answer == nil {
			return nil, fmt.Errorf("the app's %s didn't answer %s", appMCPPath, message.Method)
		}
		return answer, err
	}
}

func (s *appMCPServer) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.session = nil
}

// begin is the app's session, started with initialize when there is none.
func (s *appMCPServer) begin(ctx context.Context, address string) (appMCPSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != nil {
		return *s.session, nil
	}
	// The app's first answer, under the lock every call for the app waits
	// on: an app that takes the call and never answers held them all.
	ctx, cancel := context.WithTimeout(ctx, appMCPStartTimeout)
	defer cancel()
	params, _ := json.Marshal(map[string]any{
		"protocolVersion": appMCPProtocol,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": s.name, "version": version},
	})
	answer, id, err := s.post(ctx, address, "", appMCPMessage{JSONRPC: "2.0", ID: json.RawMessage(`0`), Method: "initialize", Params: params})
	if err != nil {
		return appMCPSession{}, err
	}
	if answer == nil || answer.Error != nil {
		// A stateless app may answer tools without it.
		answer = &appMCPMessage{}
	}
	var result struct {
		Instructions string `json:"instructions"`
	}
	json.Unmarshal(answer.Result, &result)
	s.post(ctx, address, id, appMCPMessage{JSONRPC: "2.0", Method: "notifications/initialized"})
	s.session = &appMCPSession{id: id, instructions: result.Instructions}
	return *s.session, nil
}

// tools is every tool the app offers, page by page.
func (s *appMCPServer) tools(ctx context.Context, address string) ([]json.RawMessage, error) {
	var tools []json.RawMessage
	cursor, size := "", 0
	for page := 0; page < 20; page++ {
		params := json.RawMessage(`{}`)
		if cursor != "" {
			params, _ = json.Marshal(map[string]string{"cursor": cursor})
		}
		answer, err := s.ask(ctx, address, appMCPMessage{JSONRPC: "2.0", ID: json.RawMessage(`"hi-tools"`), Method: "tools/list", Params: params})
		if err != nil {
			return nil, err
		}
		if answer.Error != nil {
			return nil, fmt.Errorf("the app's tools/list: %s", clipRunes(answer.Error.Message, 1000))
		}
		var result struct {
			Tools      []json.RawMessage `json:"tools"`
			NextCursor string            `json:"nextCursor"`
		}
		if err := json.Unmarshal(answer.Result, &result); err != nil {
			return nil, fmt.Errorf("the app's tools/list: %w", err)
		}
		if size += len(answer.Result); size > appMCPToolsMost {
			return nil, errors.New("the app's tools/list is too long")
		}
		tools = append(tools, result.Tools...)
		if cursor = result.NextCursor; cursor == "" {
			break
		}
	}
	return tools, nil
}

// slotMCP is the app's MCP server on the address.
func (b *appBroker) slotMCP(slot string) *appMCPServer {
	b.mcp.mu.Lock()
	defer b.mcp.mu.Unlock()
	server := b.mcp.of[slot]
	if server == nil {
		server = &appMCPServer{name: "hi-app-" + b.team}
		if b.mcp.of == nil {
			b.mcp.of = map[string]*appMCPServer{}
		}
		b.mcp.of[slot] = server
	}
	return server
}

// appMCP sends a request to the app on the address, as it runs now.
func (b *appBroker) appMCP(ctx context.Context, slot string, message appMCPMessage) (*appMCPMessage, error) {
	address, err := appMCPURL(b.team, slot)
	if err != nil {
		return nil, err
	}
	return b.slotMCP(slot).ask(ctx, address, message)
}

func (b *appBroker) appMCPTools(ctx context.Context, slot string) ([]json.RawMessage, error) {
	address, err := appMCPURL(b.team, slot)
	if err != nil {
		return nil, err
	}
	return b.slotMCP(slot).tools(ctx, address)
}

// appMCPLeadTools are the tools the lead may use on the address: on
// production, those that only read.
func appMCPLeadTools(slot string, tools []json.RawMessage) []json.RawMessage {
	kept := []json.RawMessage{}
	for _, raw := range tools {
		var tool appMCPTool
		if json.Unmarshal(raw, &tool) != nil || tool.Name == "" {
			continue
		}
		if slot == appSlotProduction && !tool.Annotations.ReadOnlyHint {
			continue
		}
		kept = append(kept, raw)
	}
	return kept
}

// appMCPInstructions is what the lead's Hermes is told of the server.
func appMCPInstructions(team, slot, app string, err error) string {
	where := "production, what everyone uses: only the app's tools that read, never one that changes something"
	if slot == appSlotPreview {
		where = "the preview, on its own copy of production's data: every tool. It may show a branch being tried rather than dev: hi app versions says which"
	}
	if errors.Is(err, errAppMCPPage) {
		return fmt.Sprintf("The %s app on %s. It has no MCP server at %s yet, so it has no tools: a web page answers there, as for an address that the app doesn't know, or its sign-in. The owners add them, and docs/user/mcp.md says what they do.", team, slot, appMCPPath)
	}
	if errors.Is(err, errAppNoMCP) {
		return fmt.Sprintf("The %s app on %s. It has no MCP server at %s yet, so it has no tools: the owners add them, and docs/user/mcp.md says what they do.", team, slot, appMCPPath)
	}
	if err != nil {
		return fmt.Sprintf("The %s app on %s. Its MCP server isn't answering now: %s.", team, slot, err)
	}
	text := fmt.Sprintf("The %s app on %s. The app's own tools, on %s.", team, slot, where)
	if app != "" {
		text += "\n\n" + app
	}
	return text
}

// leadMCP answers one message from the lead's bridge: nil for a
// notification.
func (b *appBroker) leadMCP(ctx context.Context, slot string, message appMCPMessage) *appMCPMessage {
	answer := func(result any) *appMCPMessage {
		data, _ := json.Marshal(result)
		return &appMCPMessage{JSONRPC: "2.0", ID: message.ID, Result: data}
	}
	failure := func(code int, text string) *appMCPMessage {
		return &appMCPMessage{JSONRPC: "2.0", ID: message.ID, Error: &appMCPError{Code: code, Message: text}}
	}
	if len(message.ID) == 0 {
		return nil
	}
	switch message.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(message.Params, &params)
		address, err := appMCPURL(b.team, slot)
		instructions := ""
		if err == nil {
			var session appMCPSession
			session, err = b.slotMCP(slot).begin(ctx, address)
			instructions = session.instructions
		}
		return answer(map[string]any{
			"protocolVersion": firstNonEmpty(params.ProtocolVersion, appMCPProtocol),
			"capabilities":    map[string]any{"tools": map[string]bool{"listChanged": true}},
			"serverInfo":      map[string]string{"name": "app-" + slot, "version": version},
			"instructions":    appMCPInstructions(b.team, slot, instructions, err),
		})
	case "ping":
		return answer(map[string]any{})
	case "tools/list":
		tools, err := b.appMCPTools(ctx, slot)
		// No MCP, or not yet: no tools. The bridge asks every minute and
		// tells Hermes when they come, so the lead's Hermes connects now
		// rather than waiting on an app that may take hours.
		if errors.Is(err, errAppNoMCP) || appMCPAppStarting("", nil, err) {
			return answer(map[string]any{"tools": []any{}})
		}
		if err != nil {
			return failure(-32603, err.Error())
		}
		return answer(map[string]any{"tools": appMCPLeadTools(slot, tools)})
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments,omitempty"`
			Meta      json.RawMessage `json:"_meta,omitempty"`
		}
		if err := json.Unmarshal(message.Params, &params); err != nil {
			return failure(-32602, "tools/call takes a tool's name and its arguments")
		}
		// What goes on is what was checked: Go reads "name" and "NAME"
		// as one, an app may not, so the call is rebuilt from the name hi
		// read, never passed on as it came.
		rebuilt, _ := json.Marshal(params)
		message.Params = rebuilt
		if slot == appSlotProduction {
			tools, err := b.appMCPTools(ctx, slot)
			if err != nil {
				return failure(-32603, err.Error())
			}
			allowed := false
			for _, raw := range appMCPLeadTools(slot, tools) {
				var tool appMCPTool
				json.Unmarshal(raw, &tool)
				allowed = allowed || tool.Name == params.Name
			}
			if !allowed {
				fmt.Fprintf(os.Stderr, "app %s: %s may not be used on production\n", b.team, params.Name)
				return answer(map[string]any{"isError": true, "content": []map[string]string{{"type": "text",
					"text": params.Name + " isn't one of the app's tools that only read, so it can't be used on production. Try it on the preview (app_preview), on its own copy of the data."}}})
			}
		}
		fmt.Fprintf(os.Stderr, "app %s: %s used on %s\n", b.team, params.Name, slot)
		forwarded, err := b.appMCP(ctx, slot, message)
		if err != nil {
			return failure(-32603, err.Error())
		}
		forwarded.ID = message.ID
		return forwarded
	}
	return failure(-32601, "hi passes on only the app's tools, not "+message.Method)
}

// leadMCPRoute is POST /mcp/{slot} on the lead's socket: a JSON-RPC
// message in, its answer out, or null for a notification.
func (b *appBroker) leadMCPRoute(w http.ResponseWriter, r *http.Request) {
	slot := r.PathValue("slot")
	w.Header().Set("Content-Type", "application/json")
	if !appMCPSlot(slot) {
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"error": "the app's MCP is on production or preview, not " + slot})
		return
	}
	var message appMCPMessage
	if err := decodeBody(r, appMCPMaxBody, &message); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(b.leadMCP(r.Context(), slot, message))
}

// ---------------------------------------------------------------------------
// the bridge, in the lead's box

// runAppMCPBridge is hi app mcp <address>: Hermes' MCP server for the
// app on that address, over stdio, one JSON-RPC message a line.
func runAppMCPBridge(args []string, stdin io.Reader, stdout io.Writer, client *http.Client) error {
	if len(args) != 1 || !appMCPSlot(args[0]) {
		return usageError{"usage: hi app mcp production|preview  (the app's MCP server, for the lead's Hermes, over stdio)"}
	}
	slot := args[0]
	post := func(ctx context.Context, message appMCPMessage) (*appMCPMessage, error) {
		body, _ := json.Marshal(message)
		request, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://team/mcp/"+slot, bytes.NewReader(body))
		response, err := client.Do(request)
		if err != nil {
			return nil, fmt.Errorf("the app's broker isn't answering: %w", err)
		}
		defer response.Body.Close()
		var answer *appMCPMessage
		if response.StatusCode != http.StatusOK {
			var failure struct{ Error string }
			json.NewDecoder(response.Body).Decode(&failure)
			return nil, errors.New(firstNonEmpty(failure.Error, response.Status))
		}
		err = json.NewDecoder(io.LimitReader(response.Body, appMCPMaxBody)).Decode(&answer)
		return answer, err
	}
	var writeMu sync.Mutex
	write := func(message *appMCPMessage) {
		data, _ := json.Marshal(message)
		writeMu.Lock()
		defer writeMu.Unlock()
		stdout.Write(append(data, '\n'))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The tools as last listed: when they change, Hermes lists them again.
	var seenMu sync.Mutex
	seen, initialized := "", false
	toolsHash := func(answer *appMCPMessage) string {
		if answer == nil || answer.Error != nil {
			return ""
		}
		return fmt.Sprintf("%x", sha256.Sum256(answer.Result))
	}
	go func() {
		ticker := time.NewTicker(appMCPPoll)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			answer, err := post(ctx, appMCPMessage{JSONRPC: "2.0", ID: json.RawMessage(`"hi-poll"`), Method: "tools/list"})
			hash := toolsHash(answer)
			if err != nil || hash == "" {
				continue
			}
			seenMu.Lock()
			changed := initialized && seen != "" && hash != seen
			seen = hash
			seenMu.Unlock()
			if changed {
				write(&appMCPMessage{JSONRPC: "2.0", Method: "notifications/tools/list_changed"})
			}
		}
	}()
	var wait sync.WaitGroup
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 64<<10), appMCPMaxBody)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var message appMCPMessage
		if err := json.Unmarshal(line, &message); err != nil {
			write(&appMCPMessage{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &appMCPError{Code: -32700, Message: err.Error()}})
			continue
		}
		if message.Method == "notifications/initialized" {
			seenMu.Lock()
			initialized = true
			seenMu.Unlock()
		}
		if len(message.ID) == 0 {
			continue
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			answer, err := post(ctx, message)
			// A call waits a little for an app that is starting, as after a
			// release. initialize and tools/list don't: Hermes gives up on a
			// server that takes a minute to connect, and the tools come
			// later (notifications/tools/list_changed).
			for start := time.Now(); message.Method == "tools/call" && appMCPAppStarting(message.Method, answer, err) && time.Since(start) < appMCPStartWait; {
				select {
				case <-ctx.Done():
					return
				case <-time.After(appMCPStartRetry):
				}
				answer, err = post(ctx, message)
			}
			if err != nil {
				answer = &appMCPMessage{JSONRPC: "2.0", ID: message.ID, Error: &appMCPError{Code: -32603, Message: err.Error()}}
			}
			if answer == nil {
				return
			}
			if message.Method == "tools/list" {
				seenMu.Lock()
				seen = toolsHash(answer)
				seenMu.Unlock()
			}
			write(answer)
		}()
	}
	wait.Wait()
	return scanner.Err()
}
