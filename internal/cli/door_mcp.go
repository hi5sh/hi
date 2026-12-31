package cli

// MCP over HTTP, as a server: one address, a POST for each request, an
// answer in JSON, and nothing kept between them. Since the version of
// 2026-07-28 there is no first handshake and no session; programs that are
// older begin with initialize. Both are answered here.
// https://modelcontextprotocol.io/specification/2026-07-28

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
)

const (
	mcpVersion  = "2026-07-28"
	mcpBodyMost = 1 << 20

	mcpUnread       = -32700
	mcpNoMethod     = -32601
	mcpWrong        = -32602
	mcpNotLetIn     = -32001
	mcpHeader       = -32020
	mcpOtherVersion = -32022
)

// mcpOlder are the versions that begin with initialize, the newest first.
var mcpOlder = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// mcpServer is what one program gets.
type mcpServer struct {
	name  string
	about string // for its model
	tools []pageTool
}

func mcpError(w http.ResponseWriter, status int, id json.RawMessage, code int, message string, data any) {
	failure := map[string]any{"code": code, "message": message}
	if data != nil {
		failure["data"] = data
	}
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	replyJSON(w, status, map[string]any{"jsonrpc": "2.0", "id": id, "error": failure})
}

// doorServe answers a program: who has a key gets the server that serve gives
// for it.
func doorServe(w http.ResponseWriter, r *http.Request, same func(*http.Request) bool, book doorBook, desk *doorDesk, serve func(doorKey) (mcpServer, error)) {
	w.Header().Set("Cache-Control", "no-store")
	// A browser says where a request comes from. No other page may use a key
	// that somebody put in a program.
	if r.Header.Get("Origin") != "" && !same(r) {
		mcpError(w, http.StatusForbidden, nil, mcpNotLetIn, "this address isn't for web pages", nil)
		return
	}
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	key, ok := book.find(strings.TrimSpace(token))
	err := errors.New("this key doesn't exist, or has ended. The person makes one on the page, under Connect a program")
	var server mcpServer
	if ok {
		server, err = serve(key)
	}
	if err != nil {
		w.Header().Set("WWW-Authenticate", "Bearer")
		mcpError(w, http.StatusUnauthorized, nil, mcpNotLetIn, err.Error(), nil)
		return
	}
	if r.Method != http.MethodPost { // no stream, and no session to end
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "a program sends a POST here", http.StatusMethodNotAllowed)
		return
	}
	if err := desk.comes(key.ID); err != nil {
		w.Header().Set("Retry-After", "60")
		mcpError(w, http.StatusTooManyRequests, nil, mcpNotLetIn, err.Error(), nil)
		return
	}
	book.used(key)
	server.serve(w, r)
}

// mcpDecoded is a header's value, which is in base64 when it has other than
// plain letters.
func mcpDecoded(value string) string {
	if coded, ok := strings.CutPrefix(value, "=?base64?"); ok {
		if data, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(coded, "?=")); err == nil {
			return string(data)
		}
	}
	return value
}

func (s mcpServer) serve(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcpBodyMost))
	var ask appMCPMessage
	if err != nil || json.Unmarshal(data, &ask) != nil || ask.JSONRPC != "2.0" {
		mcpError(w, http.StatusBadRequest, nil, mcpUnread, "send one JSON-RPC message, of at most 1 MiB", nil)
		return
	}
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
		Version   string          `json:"protocolVersion"`
		Meta      struct {
			Version string          `json:"io.modelcontextprotocol/protocolVersion"`
			Can     json.RawMessage `json:"io.modelcontextprotocol/clientCapabilities"`
			Picture string          `json:"sh.hi5/picture"` // doorPictureMeta
		} `json:"_meta"`
	}
	if len(ask.Params) > 0 && json.Unmarshal(ask.Params, &params) != nil {
		mcpError(w, http.StatusBadRequest, ask.ID, mcpWrong, "the params can't be read", nil)
		return
	}
	said := r.Header.Get("MCP-Protocol-Version")
	now := params.Meta.Version != "" || said == mcpVersion
	no := func(code int, message string, data any) {
		mcpError(w, http.StatusBadRequest, ask.ID, code, message, data)
	}
	switch {
	case now && said != params.Meta.Version:
		no(mcpHeader, "the header MCP-Protocol-Version and the version in _meta aren't the same", nil)
		return
	case now && said != mcpVersion, !now && said != "" && !slices.Contains(mcpOlder, said):
		no(mcpOtherVersion, "this version of MCP isn't spoken here", map[string]any{"supported": append([]string{mcpVersion}, mcpOlder...), "requested": said})
		return
	case now && mcpDecoded(r.Header.Get("Mcp-Method")) != ask.Method:
		no(mcpHeader, "the header Mcp-Method isn't the message's method", nil)
		return
	case now && ask.Method == "tools/call" && mcpDecoded(r.Header.Get("Mcp-Name")) != params.Name:
		no(mcpHeader, "the header Mcp-Name isn't the tool's name", nil)
		return
	case now && len(ask.ID) > 0 && len(params.Meta.Can) == 0:
		no(mcpWrong, "_meta has no clientCapabilities", nil)
		return
	}
	if len(ask.ID) == 0 || ask.Method == "" { // it only tells something
		w.WriteHeader(http.StatusAccepted)
		return
	}
	reply := func(result map[string]any) {
		if now {
			result["resultType"] = "complete"
		}
		replyJSON(w, http.StatusOK, map[string]any{"jsonrpc": "2.0", "id": ask.ID, "result": result})
	}
	// The tools are the key's own, and change with hi.
	kept := func(result map[string]any) map[string]any {
		if now {
			result["ttlMs"], result["cacheScope"] = 60_000, "private"
		}
		return result
	}
	info, can := map[string]any{"name": s.name, "version": version}, map[string]any{"tools": map[string]any{}}
	switch {
	case ask.Method == "initialize" && !now:
		speaks := mcpOlder[0]
		if slices.Contains(mcpOlder, params.Version) {
			speaks = params.Version
		}
		reply(map[string]any{"protocolVersion": speaks, "capabilities": can, "serverInfo": info, "instructions": s.about})
	case ask.Method == "server/discover" && now:
		reply(kept(map[string]any{"supportedVersions": append([]string{mcpVersion}, mcpOlder...), "capabilities": can, "instructions": s.about,
			"_meta": map[string]any{"io.modelcontextprotocol/serverInfo": info}}))
	case ask.Method == "ping" && !now:
		reply(map[string]any{})
	case ask.Method == "tools/list":
		list := []map[string]any{}
		for _, tool := range s.tools {
			// None destroys anything: that takes the person's press.
			one := map[string]any{"name": tool.Name, "description": tool.About, "inputSchema": tool.Args,
				"annotations": map[string]any{"readOnlyHint": tool.Name == "look" || tool.Name == "news", "destructiveHint": false, "openWorldHint": false}}
			if tool.Picture {
				one["_meta"] = map[string]any{doorPictureMeta: map[string]any{"mimeTypes": []string{"image/jpeg", "image/png"}, "maxBytes": doorPictureMost}}
			}
			list = append(list, one)
		}
		reply(kept(map[string]any{"tools": list}))
	case ask.Method == "tools/call":
		i := slices.IndexFunc(s.tools, func(tool pageTool) bool { return tool.Name == params.Name })
		if i < 0 {
			mcpError(w, http.StatusOK, ask.ID, mcpWrong, fmt.Sprintf("there is no tool %q for this key", clipRunes(params.Name, 40)), nil)
			return
		}
		if len(params.Arguments) == 0 || string(params.Arguments) == "null" {
			params.Arguments = json.RawMessage("{}")
		}
		ctx, cancel := context.WithTimeout(r.Context(), doorCallLasts)
		defer cancel()
		text, err := "", error(nil)
		if params.Meta.Picture != "" {
			ctx, err = doorWithPicture(ctx, s.tools[i], params.Meta.Picture)
		}
		if err == nil {
			text, err = s.tools[i].Do(ctx, params.Arguments)
		}
		if err != nil {
			text = err.Error()
		}
		reply(map[string]any{"content": []map[string]any{{"type": "text", "text": firstNonEmpty(text, "Done.")}}, "isError": err != nil})
	default:
		status := http.StatusOK
		if now {
			status = http.StatusNotFound
		}
		mcpError(w, status, ask.ID, mcpNoMethod, fmt.Sprintf("there is no method %q here, only tools", clipRunes(ask.Method, 60)), nil)
	}
}
