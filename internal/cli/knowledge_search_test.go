package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestKnowledgeWords(t *testing.T) {
	words := knowledgeWords("Bracket PX-2210 uses M8x20 screws; px-2210 again. Värme 3.5")
	for word, n := range map[string]int{"px-2210": 2, "px": 2, "2210": 2, "m8x20": 1, "bracket": 1, "värme": 1, "3.5": 1, "3": 1} {
		if words[word] != n {
			t.Errorf("%s: %d, not %d (%v)", word, words[word], n, words)
		}
	}
}

// knowledgeSearchSetup is the orders app with two collections of text
// documents, and Slack messages in #prod-lamp.
func knowledgeSearchSetup(t *testing.T) *fakeHindsight {
	t.Helper()
	fake := setupIngestMemory(t)
	fakeKnowledgeReader(t)
	for _, doc := range []struct{ collection, name, text string }{
		{"lamp-tests", "bracket.md", "# Bracket\n\nThe PX-2210 bracket holds the lamp. It uses M8x20 screws.\n"},
		{"lamp-tests", "light.md", "# Light output\n\nAt 50 percent the lamp gives 410 lm.\n"},
		{"specs", "housing.md", "# Housing\n\nThe housing is opal PMMA. See PX-2210 for the bracket.\n"},
	} {
		if status, answer := knowledgeUpload(t, knowledgeFromProduction, doc.collection, doc.name, []byte(doc.text)); status != 200 {
			t.Fatalf("upload %s: %d %v", doc.name, status, answer)
		}
	}
	if err := appKnowledgeWork("orders", time.Now()); err != nil {
		t.Fatal(err)
	}
	dir := slackIngestDir("C0PRODLAMP")
	os.MkdirAll(filepath.Join(dir, "files"), 0o700)
	slackIngestPut(dir, appChannelMessage{TS: "1790000000.000100", Name: "Anna", Text: "The PX-2210 bracket cracked in the drop test"})
	slackIngestPut(dir, appChannelMessage{TS: "1790000100.000100", Thread: "1790000000.000100", Name: "Bo", Text: "We move to the PX-2211, thicker",
		Files: []appChannelFile{{ID: "F0NOTE0001", Name: "drop.txt", Link: "https://demo.slack.com/files/U1/F0NOTE0001/drop.txt"}}})
	fake.take()
	return fake
}

func searchHits(t *testing.T, from string, body string) (int, []knowledgeHit, string) {
	t.Helper()
	b := &appBroker{team: "orders"}
	recorder := httptest.NewRecorder()
	b.slackIngestHandler(from).ServeHTTP(recorder, httptest.NewRequest("POST", appKnowledgePath+"/search", strings.NewReader(body)))
	var answer struct {
		Results []knowledgeHit `json:"results"`
		Error   string         `json:"error"`
	}
	json.Unmarshal(recorder.Body.Bytes(), &answer)
	return recorder.Code, answer.Results, answer.Error
}

func hitWhere(hits []knowledgeHit) []string {
	var where []string
	for _, hit := range hits {
		where = append(where, firstNonEmpty(hit.Source.File, "#"+hit.Source.ChannelName))
	}
	slices.Sort(where)
	return where
}

func TestKnowledgeSearch(t *testing.T) {
	knowledgeSearchSetup(t)
	code, hits, problem := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210"}`)
	if code != 200 || fmt.Sprint(hitWhere(hits)) != "[#prod-lamp bracket.md housing.md]" {
		t.Fatalf("PX-2210: %d %s %v", code, problem, hitWhere(hits))
	}
	for _, hit := range hits {
		switch hit.Source.File {
		case "bracket.md":
			if hit.Source.Collection != "lamp-tests" || hit.Source.Page != 1 || hit.Source.Document == "" || !strings.Contains(hit.Text, "PX-2210 bracket") {
				t.Errorf("bracket: %+v", hit)
			}
		case "":
			// The workspace's address comes from a shared file's link.
			if hit.Source.Link != "https://demo.slack.com/archives/C0PRODLAMP/p1790000000000100" || hit.Source.TS != "1790000000.000100" {
				t.Errorf("slack: %+v", hit)
			}
		}
	}
	// A part number's piece doesn't find the whole one; the whole does.
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"px-2211"}`); len(hits) != 1 ||
		hits[0].Source.Link != "https://demo.slack.com/archives/C0PRODLAMP/p1790000100000100?thread_ts=1790000000.000100&cid=C0PRODLAMP" {
		t.Errorf("a reply: %+v", hits)
	}
	// Every word, in any order, on the same page.
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"screws bracket"}`); fmt.Sprint(hitWhere(hits)) != "[bracket.md]" {
		t.Errorf("two words: %v", hitWhere(hits))
	}
	// A phrase, as written.
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"\"bracket holds\""}`); fmt.Sprint(hitWhere(hits)) != "[bracket.md]" {
		t.Errorf("phrase: %v", hitWhere(hits))
	}
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"\"holds bracket\""}`); len(hits) != 0 {
		t.Errorf("phrase out of order: %v", hitWhere(hits))
	}
	recorder := httptest.NewRecorder()
	(&appBroker{team: "orders"}).slackIngestHandler(knowledgeFromProduction).ServeHTTP(recorder, httptest.NewRequest("POST", appKnowledgePath+"/search", strings.NewReader(`{"query":"nowhere"}`)))
	if recorder.Body.String() != "{\"results\":[]}\n" {
		t.Errorf("nothing found: %s", recorder.Body.String())
	}
	// Filters.
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210","collection":"specs"}`); fmt.Sprint(hitWhere(hits)) != "[housing.md]" {
		t.Errorf("collection: %v", hitWhere(hits))
	}
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210","source":"slack"}`); fmt.Sprint(hitWhere(hits)) != "[#prod-lamp]" {
		t.Errorf("slack: %v", hitWhere(hits))
	}
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210","source":"docs"}`); fmt.Sprint(hitWhere(hits)) != "[bracket.md housing.md]" {
		t.Errorf("docs: %v", hitWhere(hits))
	}
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210","channel":"prod-lamp"}`); fmt.Sprint(hitWhere(hits)) != "[#prod-lamp]" {
		t.Errorf("channel: %v", hitWhere(hits))
	}
	// Documents are dated 2026-11-02, the messages 2026-09.
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210","since":"2026-10-01"}`); fmt.Sprint(hitWhere(hits)) != "[bracket.md housing.md]" {
		t.Errorf("since: %v", hitWhere(hits))
	}
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210","until":"2026-10-01"}`); fmt.Sprint(hitWhere(hits)) != "[#prod-lamp]" {
		t.Errorf("until: %v", hitWhere(hits))
	}
	if code, _, problem := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210","collection":"nope"}`); code != 400 || !strings.Contains(problem, "no collection nope") {
		t.Errorf("unknown collection: %d %s", code, problem)
	}
	if code, _, _ := searchHits(t, knowledgeFromProduction, `{"query":"  "}`); code != 400 {
		t.Error("empty query")
	}

	// A deleted document leaves the index.
	_, docs := knowledgeDocsCall(t, knowledgeFromProduction, "GET", "/documents?q=housing", nil, "")
	id := docs["documents"].([]any)[0].(map[string]any)["id"].(string)
	knowledgeDocsCall(t, knowledgeFromProduction, "DELETE", "/documents/"+id, nil, "")
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210","source":"docs"}`); fmt.Sprint(hitWhere(hits)) != "[bracket.md]" {
		t.Errorf("after delete: %v", hitWhere(hits))
	}

	// The client.
	var out bytes.Buffer
	call := func(method, path string, body, answer any) error {
		data, _ := json.Marshal(body)
		recorder := httptest.NewRecorder()
		(&appBroker{team: "orders"}).slackIngestHandler(knowledgeFromDev).ServeHTTP(recorder, httptest.NewRequest(method, path, bytes.NewReader(data)))
		return json.Unmarshal(recorder.Body.Bytes(), answer)
	}
	if err := appSlackClient("hi dev knowledge", []string{"search", "screws", "--collection", "lamp-tests"}, &out, call); err != nil ||
		!strings.Contains(out.String(), "(lamp-tests: bracket.md, page 1 (document ") {
		t.Fatalf("client: %v %q", err, out.String())
	}
}

func TestKnowledgeAppOnly(t *testing.T) {
	fake := knowledgeSearchSetup(t)
	// Only the app's code makes a collection app_only.
	if code, answer := knowledgeDocsCall(t, knowledgeFromDev, "POST", "/collections", []byte(`{"name":"specs","app_only":true}`), ""); code != 400 {
		t.Fatalf("dev made it app_only: %d %v", code, answer)
	}
	if code, answer := knowledgeDocsCall(t, knowledgeFromProduction, "POST", "/collections", []byte(`{"name":"specs","description":"Supplier specs","app_only":true}`), ""); code != 200 || answer["app_only"] != true {
		t.Fatalf("app_only: %d %v", code, answer)
	}
	names := func(from string) string {
		_, answer := knowledgeDocsCall(t, from, "GET", "/collections", nil, "")
		var got []string
		for _, c := range answer["collections"].([]any) {
			got = append(got, c.(map[string]any)["name"].(string))
		}
		return strings.Join(got, ",")
	}
	if names(knowledgeFromProduction) != "lamp-tests,specs" || names(knowledgeFromPreview) != "lamp-tests,specs" || names(knowledgeFromDev) != "lamp-tests" || names(knowledgeFromLead) != "lamp-tests" {
		t.Fatalf("collections: %s / %s / %s", names(knowledgeFromProduction), names(knowledgeFromDev), names(knowledgeFromLead))
	}
	_, docs := knowledgeDocsCall(t, knowledgeFromProduction, "GET", "/documents?q=housing", nil, "")
	id := docs["documents"].([]any)[0].(map[string]any)["id"].(string)
	if code, _ := knowledgeDocsCall(t, knowledgeFromLead, "GET", "/documents/"+id+"/pages", nil, ""); code != 404 {
		t.Errorf("the lead read an app_only document: %d", code)
	}
	if _, answer := knowledgeDocsCall(t, knowledgeFromDev, "GET", "/documents", nil, ""); len(answer["documents"].([]any)) != 2 {
		t.Errorf("dev documents: %v", answer)
	}
	if code, _ := knowledgeDocsCall(t, knowledgeFromDev, "DELETE", "/documents/"+id, nil, ""); code != 404 {
		t.Errorf("dev deleted an app_only document: %d", code)
	}
	if code, _ := knowledgeDocsCall(t, knowledgeFromDev, "DELETE", "/collections/specs", nil, ""); code != 404 {
		t.Errorf("dev deleted an app_only collection: %d", code)
	}
	if status, answer := knowledgeUpload(t, knowledgeFromDev, "specs", "more.md", []byte("PX-2210 more")); status != 400 || !strings.Contains(fmt.Sprint(answer["error"]), "app_only") {
		t.Errorf("dev added to an app_only collection: %d %v", status, answer)
	}
	if code, answer := knowledgeDocsCall(t, knowledgeFromDev, "POST", "/collections", []byte(`{"name":"specs","description":"mine now"}`), ""); code != 400 {
		t.Errorf("dev changed an app_only collection: %d %v", code, answer)
	}
	if _, hits, _ := searchHits(t, knowledgeFromProduction, `{"query":"PX-2210","source":"docs"}`); fmt.Sprint(hitWhere(hits)) != "[bracket.md housing.md]" {
		t.Errorf("the app's search: %v", hitWhere(hits))
	}
	for _, from := range []string{knowledgeFromDev, knowledgeFromLead} {
		if _, hits, _ := searchHits(t, from, `{"query":"PX-2210","source":"docs"}`); fmt.Sprint(hitWhere(hits)) != "[bracket.md]" {
			t.Errorf("%s search: %v", from, hitWhere(hits))
		}
		if code, _, _ := searchHits(t, from, `{"query":"PX-2210","collection":"specs"}`); code != 400 {
			t.Errorf("%s searched specs", from)
		}
	}
	// Recall from the lead names the collections it may read, not every
	// document.
	fake.take()
	fake.answer["POST /memories/recall"] = `{"results":[]}`
	appSlackSearch(mustLoadApp(t, "orders"), appSlackSearchRequest{Query: "bracket", from: knowledgeFromLead}, false, nil)
	appSlackSearch(mustLoadApp(t, "orders"), appSlackSearchRequest{Query: "bracket", from: knowledgeFromProduction}, false, nil)
	var asked []string
	for _, call := range fake.take() {
		if strings.HasSuffix(call.Path, "/memories/recall") {
			asked = append(asked, fmt.Sprint(call.JSON.(map[string]any)["tags"]))
		}
	}
	if fmt.Sprint(asked) != "[[channel:C0PRODLAMP collection:lamp-tests] [channel:C0PRODLAMP source:docs]]" {
		t.Errorf("recall tags %v", asked)
	}
}

func TestKnowledgeSources(t *testing.T) {
	fake := knowledgeSearchSetup(t)
	// An observation, with the facts it was made from: a page, and a
	// thread.
	fake.answer["POST /memories/recall"] = `{"results":[
		{"text":"The PX-2210 bracket cracked; PX-2211 replaces it","type":"observation","mentioned_at":"2026-11-02T00:00:00Z","source_fact_ids":["f1","f2","f9"]},
		{"text":"At 50 percent the lamp gives 410 lm","mentioned_at":"2026-11-02T00:00:00Z","document_id":"file:x","metadata":{"collection":"lamp-tests","document":"abc","file":"light.md","page":"1"}}],
		"source_facts":{
		"f1":{"id":"f1","text":"bracket page","metadata":{"collection":"lamp-tests","document":"def","file":"bracket.md","page":"1"}},
		"f2":{"id":"f2","text":"thread","metadata":{"channel":"C0PRODLAMP","channel_name":"prod-lamp","thread":"1790000000.000100"}}}}`
	answer, err := appSlackSearch(mustLoadApp(t, "orders"), appSlackSearchRequest{Query: "bracket"}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	hits := answer.(map[string]any)["memories"].([]appSlackMemoryHit)
	if len(hits) != 2 || len(hits[0].Sources) != 2 || hits[0].Sources[0].File != "bracket.md" ||
		hits[0].Sources[1].Link != "https://demo.slack.com/archives/C0PRODLAMP/p1790000000000100" ||
		len(hits[1].Sources) != 1 || hits[1].Sources[0] != (knowledgeSource{File: "light.md", Page: 1, Collection: "lamp-tests", Document: "abc"}) {
		t.Fatalf("sources %+v", hits)
	}
	var recall map[string]any
	for _, call := range fake.take() {
		if strings.HasSuffix(call.Path, "/memories/recall") {
			recall = call.JSON.(map[string]any)
		}
	}
	if fmt.Sprint(recall["include"]) != "map[source_facts:map[]]" {
		t.Errorf("recall asked %v", recall)
	}
	// Since: the window ranks, and hi leaves out what is older.
	if answer, _ := appSlackSearch(mustLoadApp(t, "orders"), appSlackSearchRequest{Query: "bracket", Since: "2026-12-01"}, false, nil); len(answer.(map[string]any)["memories"].([]appSlackMemoryHit)) != 0 {
		t.Errorf("since: %v", answer)
	}
	for _, call := range fake.take() {
		if strings.HasSuffix(call.Path, "/memories/recall") && !strings.Contains(fmt.Sprint(call.JSON), "temporal_window:map[start:2026-1") {
			t.Errorf("no window: %v", call.JSON)
		}
	}

	// Ask: the answer's facts are its sources, once each.
	fake.answer["POST /reflect"] = `{"text":"The PX-2211.","based_on":{"memories":[
		{"text":"a","metadata":{"collection":"lamp-tests","document":"def","file":"bracket.md","page":"1"}},
		{"text":"b","metadata":{"collection":"lamp-tests","document":"def","file":"bracket.md","page":"1"}},
		{"text":"c","type":"observation"}]}}`
	answer, err = appSlackSearch(mustLoadApp(t, "orders"), appSlackSearchRequest{Query: "which bracket?"}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sources := answer.(map[string]any)["sources"].([]knowledgeSource); len(sources) != 1 || sources[0].File != "bracket.md" {
		t.Fatalf("ask sources %+v", answer)
	}
	for _, call := range fake.take() {
		if strings.HasSuffix(call.Path, "/reflect") && fmt.Sprint(call.JSON.(map[string]any)["include"]) != "map[facts:map[]]" {
			t.Errorf("reflect asked %v", call.JSON)
		}
	}
	var out bytes.Buffer
	call := func(method, path string, body, answer any) error {
		data, _ := json.Marshal(body)
		recorder := httptest.NewRecorder()
		(&appBroker{team: "orders"}).slackIngestHandler(knowledgeFromLead).ServeHTTP(recorder, httptest.NewRequest(method, path, bytes.NewReader(data)))
		return json.Unmarshal(recorder.Body.Bytes(), answer)
	}
	if err := appSlackClient("hi app knowledge", []string{"ask", "which", "bracket?"}, &out, call); err != nil ||
		out.String() != "The PX-2211.\n\nFrom:\n- lamp-tests: bracket.md, page 1 (document def)\n" {
		t.Fatalf("hi app knowledge ask: %v %q", err, out.String())
	}
}
