package cli

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	hi "github.com/hi5sh/hi"
)

// What the browser runs is what is in helper/chat/src: build.mjs writes
// the sum of what it read, and this reads the same.
func TestChatPageIsBuilt(t *testing.T) {
	folder := "../../helper/chat"
	files := []string{"build.mjs", "package-lock.json"}
	sources, err := os.ReadDir(filepath.Join(folder, "src"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range sources {
		files = append(files, "src/"+file.Name())
	}
	files = append(files, "../talk/talk.js")
	sum := sha256.New()
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(sum, "%s\x00%s\x00", name, data)
	}
	built, err := hi.ChatPage.ReadFile("helper/chat/dist/sources.txt")
	if err != nil || strings.TrimSpace(string(built)) != fmt.Sprintf("%x", sum.Sum(nil)) {
		t.Errorf("the page isn't built from these sources: cd helper/chat && npm ci --ignore-scripts && node build.mjs (%v)", err)
	}
	assets, _ := hi.ChatPage.ReadDir("helper/chat/dist/assets")
	for _, file := range assets {
		name, zipped := strings.CutSuffix(file.Name(), ".gz")
		if !zipped {
			continue
		}
		data, _ := hi.ChatPage.ReadFile("helper/chat/dist/assets/" + file.Name())
		whole, _ := hi.ChatPage.ReadFile("helper/chat/dist/assets/" + name)
		var unzipped []byte
		reader, err := gzip.NewReader(bytes.NewReader(data))
		if err == nil {
			unzipped, err = io.ReadAll(reader)
		}
		if err != nil || !bytes.Equal(unzipped, whole) {
			t.Errorf("%s isn't %s, compressed: %v", file.Name(), name, err)
		}
	}
}
