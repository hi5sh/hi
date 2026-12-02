package cli

// The dev box's proxy holds Codex to the models the server's admins let
// the app's developers use (app_devcodexmodels.go): it refuses a call to a
// model of a family they turned off, before ChatGPT or OpenRouter sees
// it, and takes those models out of the list Codex's /model offers. The
// list is a file hi writes, read again for each call, so a change holds
// from the next call without a new box.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
)

// newBoxDevModelsGate wraps the box's ChatGPT handler.
func newBoxDevModelsGate(file string, next http.Handler, log *boxNetworkLog) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		blocked := boxDevCodexBlocked(file)
		if len(blocked) == 0 {
			next.ServeHTTP(w, r)
			return
		}
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/responses") && r.Body != nil:
			body, err := io.ReadAll(io.LimitReader(r.Body, 256<<20))
			r.Body.Close()
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
			var call struct {
				Model string `json:"model"`
			}
			json.Unmarshal(body, &call)
			if family := appCodexFamily(call.Model); family != "" && slices.Contains(blocked, family) {
				log.record("model-refused", call.Model)
				boxRefuseModel(w, call.Model)
				return
			}
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/models"):
			// The list, read whole to take models out: not compressed, and
			// not answered from Codex's cache of an older list.
			r.Header.Del("Accept-Encoding")
			r.Header.Del("If-None-Match")
			record := &boxBufferedAnswer{header: http.Header{}, status: http.StatusOK}
			next.ServeHTTP(record, r)
			body := record.body.Bytes()
			if record.status == http.StatusOK {
				body = boxDropModels(body, blocked)
			}
			for name, values := range record.header {
				w.Header()[name] = values
			}
			w.Header().Del("ETag")
			w.Header().Del("Content-Encoding")
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			w.WriteHeader(record.status)
			w.Write(body)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// boxDevCodexBlocked reads the families the proxy refuses; none without
// the file.
func boxDevCodexBlocked(file string) []string {
	var models appDevProxyModels
	if data, err := os.ReadFile(file); err == nil {
		json.Unmarshal(data, &models)
	}
	return models.CodexBlocked
}

// boxRefuseModel answers a call to a model the admins turned off, in the
// shape OpenAI's errors have, so Codex shows the words.
func boxRefuseModel(w http.ResponseWriter, model string) {
	message := fmt.Sprintf("The server's admins don't let this app's developers use %s. Pick another model with /model, or ask an admin to allow it on the admin page (the app's Agents).", model)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": message, "type": "invalid_request_error", "code": "model_not_allowed"}})
}

// boxDropModels takes the models of blocked families out of ChatGPT's
// list for Codex, {"models": [{"slug": …}, …]}, keeping the rest of it as
// it is; an answer of another shape stays.
func boxDropModels(body []byte, blocked []string) []byte {
	var list map[string]json.RawMessage
	if json.Unmarshal(body, &list) != nil || list["models"] == nil {
		return body
	}
	var models []json.RawMessage
	if json.Unmarshal(list["models"], &models) != nil {
		return body
	}
	kept := []json.RawMessage{}
	for _, model := range models {
		var named struct {
			Slug string `json:"slug"`
		}
		json.Unmarshal(model, &named)
		if family := appCodexFamily(named.Slug); family != "" && slices.Contains(blocked, family) {
			continue
		}
		kept = append(kept, model)
	}
	list["models"], _ = json.Marshal(kept)
	out, err := json.Marshal(list)
	if err != nil {
		return body
	}
	return out
}

// boxBufferedAnswer keeps an answer to change it before it goes on.
type boxBufferedAnswer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *boxBufferedAnswer) Header() http.Header         { return b.header }
func (b *boxBufferedAnswer) Write(p []byte) (int, error) { return b.body.Write(p) }
func (b *boxBufferedAnswer) WriteHeader(status int)      { b.status = status }
