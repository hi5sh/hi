package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The server keeps one NetBird setup key for its apps: set, checked,
// never shown, read back by the machine's apps, and removed.
func TestServerNetBirdKey(t *testing.T) {
	ts := newTestServer(t)
	handler := ts.server.adminHandler()
	call := func(method, path, body string) (int, map[string]any) {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(method, path, strings.NewReader(body)))
		var answer map[string]any
		json.Unmarshal(recorder.Body.Bytes(), &answer)
		return recorder.Code, answer
	}
	if code, answer := call(http.MethodGet, "/admin/netbird", ""); code != http.StatusOK || answer["set"] != false {
		t.Fatalf("before: %d %v", code, answer)
	}
	if code, _ := call(http.MethodPost, "/admin/netbird", `{"as":"olga","key":"not a key"}`); code != http.StatusBadRequest {
		t.Fatalf("a bad key: %d", code)
	}
	key := "A1B2C3D4-E5F6-4A7B-8C9D-0E1F2A3B4C5D"
	if code, answer := call(http.MethodPost, "/admin/netbird", `{"as":"olga","key":"`+key+`"}`); code != http.StatusOK || strings.Contains(fmtAny(answer), key) {
		t.Fatalf("set: %d %v", code, answer)
	}
	if code, answer := call(http.MethodGet, "/admin/netbird", ""); code != http.StatusOK || answer["set"] != true {
		t.Fatalf("after: %d %v", code, answer)
	}
	// The machine's apps read it from the server's keys; the providers
	// don't take it for one of theirs.
	previous := adminOrgDir
	adminOrgDir = func() string { return ts.dir }
	t.Cleanup(func() { adminOrgDir = previous })
	saved := serverNetBirdKeyOf
	t.Cleanup(func() { serverNetBirdKeyOf = saved })
	if got, err := saved(); err != nil || got != key {
		t.Fatalf("read back: %q %v", got, err)
	}
	if _, provider := ts.server.providers[serverNetBirdKeyName]; provider {
		t.Fatal("a provider named netbird")
	}
	if code, _ := call(http.MethodDelete, "/admin/netbird?as=olga", ""); code != http.StatusOK {
		t.Fatal("remove", code)
	}
	if _, err := saved(); err == nil {
		t.Fatal("read back after it was removed")
	}
}

// A new app on the admin page joins with the server's key by default,
// with another key, or later; the answers file says which, never the
// server's key itself.
func TestAdminNewAppNetBirdFromTheServer(t *testing.T) {
	a, olga := newAppTest(t)
	key := "A1B2C3D4-E5F6-4A7B-8C9D-0E1F2A3B4C5D"
	serverNetBirdKeyOf = func() (string, error) { return key, nil }
	var view adminDraftView
	if code := a.post(t, olga, "/api/new", map[string]any{"action": "start", "name": "orders"}, &view); code != http.StatusOK {
		t.Fatalf("start: %d", code)
	}
	if view.NetBirdFrom != appNetBirdFromServer || !view.Machine.NetBird {
		t.Fatalf("the default: %+v", view)
	}
	step := func(answers map[string]any) (int, map[string]any) {
		answers["action"], answers["name"], answers["step"] = "step", "orders", "network"
		answers["addresses"] = "netbird"
		var out map[string]any
		return a.post(t, olga, "/api/new", answers, &out), out
	}
	if code, out := step(map[string]any{"netbird_from": "own", "netbird_key": "short"}); code == http.StatusOK {
		t.Fatalf("a bad key of its own: %v", out)
	}
	if code, out := step(map[string]any{"netbird_from": "own", "netbird_key": "B1B2C3D4-E5F6-4A7B-8C9D-0E1F2A3B4C5D"}); code != http.StatusOK {
		t.Fatalf("a key of its own: %v", out)
	}
	if draft, _ := loadAdminDraft("orders"); draft.Answers.NetBirdKey != "B1B2C3D4-E5F6-4A7B-8C9D-0E1F2A3B4C5D" || draft.Answers.NetBirdFrom != "" {
		t.Fatalf("own: %+v", draft.Answers)
	}
	if code, out := step(map[string]any{"netbird_from": "server"}); code != http.StatusOK {
		t.Fatalf("the server's: %v", out)
	}
	draft, _ := loadAdminDraft("orders")
	if draft.Answers.NetBirdKey != "" || draft.Answers.NetBirdFrom != appNetBirdFromServer {
		t.Fatalf("server: %+v", draft.Answers)
	}
	data, _ := json.Marshal(draft.Answers)
	if strings.Contains(string(data), key) || !strings.Contains(string(data), `"netbird_from":"server"`) {
		t.Fatalf("the answers: %s", data)
	}
	if code, _ := step(map[string]any{"netbird_from": "later"}); code != http.StatusOK {
		t.Fatal("later")
	}
	if draft, _ := loadAdminDraft("orders"); draft.Answers.NetBirdKey != "" || draft.Answers.NetBirdFrom != "" {
		t.Fatalf("later: %+v", draft.Answers)
	}
	// Without the server's key, picking it says why.
	serverNetBirdKeyOf = func() (string, error) { return "", errors.New("the server keeps no NetBird setup key for apps") }
	if code, out := step(map[string]any{"netbird_from": "server"}); code == http.StatusOK || !strings.Contains(out["error"].(string), "keeps no NetBird") {
		t.Fatalf("no server key: %d %v", code, out)
	}
}

func fmtAny(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}
