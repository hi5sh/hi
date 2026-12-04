package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A download that sends some and then nothing ends, and keeps what it
// has; one the Hub refuses to resume starts again from nothing.
func TestDownloadThatStallsOrIsRefusedGoesOn(t *testing.T) {
	content := bytes.Repeat([]byte("model weights "), 4096)
	sum := sha256.Sum256(content)
	file := hubFile{Path: "m.gguf", Size: int64(len(content)), SHA256: hex.EncodeToString(sum[:])}
	mode := "stall"
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case mode == "stall":
			w.Write(content[:1000])
			w.(http.Flusher).Flush()
			select {
			case <-release:
			case <-r.Context().Done():
			}
		case mode == "refuse" && r.Header.Get("Range") != "":
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		case r.Header.Get("Range") != "":
			t.Errorf("asked for %s after a refusal", r.Header.Get("Range"))
		default:
			w.Write(content)
		}
	}))
	defer server.Close()
	defer close(release)
	saved := downloadStall
	downloadStall = 100 * time.Millisecond
	t.Cleanup(func() { downloadStall = saved })
	partial := filepath.Join(t.TempDir(), "m.gguf.partial")
	var out bytes.Buffer

	started := time.Now()
	done, err := downloadPart(server.URL, "", partial, file, &out)
	if done || err == nil || !strings.Contains(err.Error(), "nothing came") || time.Since(started) > 10*time.Second {
		t.Fatalf("a stall: done %v, %v, after %s", done, err, time.Since(started))
	}
	if info, _ := os.Stat(partial); info == nil || info.Size() != 1000 {
		t.Fatalf("what came before the stall isn't kept: %+v", info)
	}
	mode = "refuse"
	if done, err := downloadPart(server.URL, "", partial, file, &out); done || err == nil {
		t.Fatalf("a refused resume: done %v, %v", done, err)
	}
	if info, _ := os.Stat(partial); info == nil || info.Size() != 0 {
		t.Fatalf("the file doesn't start again: %+v", info)
	}
	if done, err := downloadPart(server.URL, "", partial, file, &out); !done || err != nil {
		t.Fatalf("from its start: done %v, %v", done, err)
	}
}
