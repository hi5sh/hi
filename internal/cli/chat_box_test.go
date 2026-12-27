package cli

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

// chatFakeBox is Podman, with the files of one box in a map.
type chatFakeBox struct {
	mu    sync.Mutex
	calls [][]string
	files map[string]string
	gone  bool
}

func newChatFakeBox(t *testing.T) *chatFakeBox {
	fake := &chatFakeBox{files: map[string]string{}}
	saved := chatBoxEngine
	t.Cleanup(func() { chatBoxEngine = saved })
	chatBoxEngine = func(_ context.Context, stdin io.Reader, stdout, _ io.Writer, args ...string) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		fake.calls = append(fake.calls, slices.Clone(args))
		line := strings.Join(args, " ")
		switch {
		case args[0] == "exec" && fake.gone:
			return errors.New("no such container")
		case strings.Contains(line, " find "):
			for name, data := range fake.files {
				io.WriteString(stdout, name+"\t"+string(rune('0'+len(data)%10))+"\t"+data+"\x00")
			}
		case strings.Contains(line, `cat > "$1"`):
			data, _ := io.ReadAll(stdin)
			fake.files[strings.TrimPrefix(args[len(args)-1], "/work/")] = string(data)
		case strings.Contains(line, " python3 "):
			fake.files["made.txt"] = "made"
			io.WriteString(stdout, "42\n")
		case strings.Contains(line, " cat -- "):
			data, ok := fake.files[strings.TrimPrefix(args[len(args)-1], "/work/")]
			if !ok {
				return errors.New("no such file")
			}
			io.WriteString(stdout, data)
		}
		return nil
	}
	return fake
}

func TestChatBox(t *testing.T) {
	w := newChatWorld(t)
	fake := newChatFakeBox(t)
	c, bob := w.opened("U0ANNA0001"), w.opened("U0BOB00001")
	put := func(c *chatClient, path string) error {
		return c.call(t.Context(), http.MethodPut, path, map[string]any{"a": 1}, nil)
	}
	if err := put(c, "/api/box/chat0000001/files/data/in.csv"); err != nil {
		t.Fatal(err)
	}
	if err := put(c, "/api/box/chat0000001/files/%2E%2E/%2E%2E/etc/passwd"); err == nil {
		t.Error("a file outside the box's folder")
	}
	if len(fake.calls) != 0 {
		t.Error("a box starts before there is code to run")
	}
	text, files, err := w.s.boxes.run(t.Context(), c.person, "chat0000001", "python", "print(42)")
	if err != nil || text != "42\n" || len(files) != 1 || files[0].Name != "made.txt" {
		t.Fatalf("%q %+v %v", text, files, err)
	}
	if fake.files["data/in.csv"] == "" {
		t.Error("the file isn't in the box")
	}
	var list struct {
		Files []string `json:"files"`
	}
	if err := c.call(t.Context(), http.MethodGet, "/api/box/chat0000001", nil, &list); err != nil || len(list.Files) != 2 {
		t.Errorf("%+v %v", list, err)
	}
	// Another person's chat of the same ID is another box.
	if bob.call(t.Context(), http.MethodGet, "/api/box/chat0000001", nil, &list); len(list.Files) != 0 {
		t.Errorf("another person sees them: %+v", list)
	}
	if err := bob.call(t.Context(), http.MethodGet, "/api/box/chat0000001/files/made.txt", nil, nil); chatStatus(err) != http.StatusNotFound {
		t.Errorf("another person has it: %v", err)
	}
	packed := w.s.packFiles(t.Context(), c.person, "chat0000001", []chatEvent{{Data: map[string]any{"files": files}}})
	if got := packed[0].Data.(map[string]any)["files"].([]chatBoxFile)[0]; string(got.Data) != "made" {
		t.Errorf("%+v", got)
	}
	// A box that ended is told of, and the next run has a new one.
	fake.mu.Lock()
	fake.gone = true
	fake.mu.Unlock()
	if _, _, err := w.s.boxes.run(t.Context(), c.person, "chat0000001", "python", "1"); err == nil {
		t.Error("nobody says that the box ended")
	}
	fake.mu.Lock()
	fake.gone = false
	fake.mu.Unlock()
	if _, _, err := w.s.boxes.run(t.Context(), c.person, "chat0000001", "python", "1"); err != nil {
		t.Error(err)
	}
}

// What closes the box in, so that none of it goes by accident.
func TestChatBoxIsClosed(t *testing.T) {
	args := strings.Join(chatBoxArgs("x"), " ")
	for _, want := range []string{"--network none", "--read-only", "--user 1000:1000", "--cap-drop=ALL", "no-new-privileges", "--pids-limit", "--memory 2g"} {
		if !strings.Contains(args, want) {
			t.Errorf("the box has no %s", want)
		}
	}
	for _, not := range []string{"-v ", "--volume", "--mount", "keep-id", "--privileged"} {
		if strings.Contains(args, not) {
			t.Errorf("the box has %s", not)
		}
	}
	for _, bad := range []string{"", "/etc/passwd", "../x", "a/../../x", ".", "a\nb"} {
		if got := chatBoxPath(bad); got != "" {
			t.Errorf("%q is %s", bad, got)
		}
	}
}

func TestChatReadsOfficeFiles(t *testing.T) {
	w := newChatWorld(t)
	c := w.opened("U0ANNA0001")
	var made bytes.Buffer
	z := zip.NewWriter(&made)
	part, _ := z.Create("word/document.xml")
	io.WriteString(part, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>The plan for spring</w:t></w:r></w:p></w:body></w:document>`)
	z.Close()
	if text, err := chatOfficeText("docx", made.Bytes()); err != nil || !strings.Contains(text, "The plan for spring") {
		t.Errorf("%q %v", text, err)
	}
	for _, kind := range []string{"docx", "xlsx", "pptx", "exe"} {
		if _, err := chatOfficeText(kind, []byte("not a zip")); err == nil {
			t.Errorf("a bad %s is read", kind)
		}
	}
	if err := c.call(t.Context(), http.MethodPost, "/api/read?kind=docx", "junk", nil); chatStatus(err) != http.StatusBadRequest {
		t.Error(err)
	}
}

// A page is closed in: its own origin, no address, no other frame.
func TestChatFrame(t *testing.T) {
	w := newChatWorld(t)
	response, err := w.page.Client().Get(w.page.URL + "/frame")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	policy := response.Header.Get("Content-Security-Policy")
	for _, want := range []string{"sandbox allow-scripts;", "default-src 'none'", "connect-src 'none'", "form-action 'none'", "frame-ancestors 'self'"} {
		if !strings.Contains(policy, want) {
			t.Errorf("no %q in %q", want, policy)
		}
	}
	if strings.Contains(policy, "allow-same-origin") || strings.Contains(policy, "http") {
		t.Error(policy)
	}
}
