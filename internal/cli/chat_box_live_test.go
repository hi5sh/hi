package cli

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"testing"
	"time"
)

// chatRealPodman runs boxes with this machine's Podman and its images: the
// tests' own home folder (TestMain) has none.
func chatRealPodman(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	saved := chatBoxEngine
	t.Cleanup(func() { chatBoxEngine = saved })
	chatBoxEngine = func(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
		command := exec.CommandContext(ctx, "podman", append([]string{"--events-backend", "none"}, args...)...)
		command.Env = append(os.Environ(), "HOME="+me.HomeDir, "XDG_RUNTIME_DIR=/run/user/"+me.Uid, "XDG_CONFIG_HOME=", "XDG_DATA_HOME=", "XDG_STATE_HOME=", "XDG_CACHE_HOME=")
		command.Stdin, command.Stdout, command.Stderr = stdin, stdout, stderr
		command.WaitDelay = 5 * time.Second
		return command.Run()
	}
}

// The box itself, with this machine's Podman: HI_CHAT_BOX=1.
func TestChatBoxLive(t *testing.T) {
	if os.Getenv("HI_CHAT_BOX") == "" {
		t.Skip("HI_CHAT_BOX isn't set")
	}
	chatRealPodman(t)
	ctx := context.Background()
	if err := chatMakeImage(ctx); err != nil {
		t.Fatal(err)
	}
	var boxes chatBoxes
	t.Cleanup(func() { boxes.sweep(true) })
	run := func(language, code string) (string, []chatBoxFile) {
		t.Helper()
		text, files, err := boxes.run(ctx, "anna", "chat0000001", language, code)
		if err != nil {
			t.Fatal(err)
		}
		return text, files
	}
	box := boxes.ready("anna", "chat0000001")
	box.held["data.csv"] = []byte("a,b\n1,2\n3,4\n")
	text, files := run("python", "import docx, pptx, pypdf, openpyxl, reportlab, scipy, sympy, PIL, yaml, bs4, lxml; pptx.Presentation().save('/tmp/x.pptx')\nimport pandas as pd, matplotlib.pyplot as p\nprint(pd.read_csv('data.csv').b.sum())\np.plot([1,2]); p.savefig('chart.png')")
	if strings.TrimSpace(text) != "6" || len(files) != 1 || files[0].Name != "chart.png" {
		t.Fatalf("%q %+v", text, files)
	}
	if data, err := box.read(ctx, "chart.png"); err != nil || !strings.HasPrefix(string(data), "\x89PNG") {
		t.Fatal(err, len(data))
	}
	// Nothing of this machine is in there, and no way out.
	text, _ = run("bash", "id -u; ls /home; cat /proc/net/dev | tail -n +3 | cut -d: -f1; curl -m 3 https://example.com; python3 -c \"import urllib.request as u; u.urlopen('https://1.1.1.1', timeout=3)\" 2>&1 | tail -1; touch /usr/x; echo end; (sleep 100 &) ; exit 3")
	for _, want := range []string{"1000", "lo", "Network is unreachable", "Read-only file system", "end", "[it ended with an error]"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %q", want, text)
		}
	}
	// A link in the box leads to the box's own files, not this machine's.
	run("bash", "ln -s /etc/hostname link; echo mine > real")
	if data, err := box.read(ctx, "link"); err == nil && strings.TrimSpace(string(data)) != "box" {
		t.Errorf("%s", data)
	}
	if text, _ = run("bash", "ps aux | grep -c '[s]leep 100'"); !strings.HasPrefix(strings.TrimSpace(text), "0") {
		t.Errorf("a program goes on after its end: %s", text)
	}
	boxes.sweep(true)
	if boxes.get("anna", "chat0000001") != nil {
		t.Error("the box is still there")
	}
}
