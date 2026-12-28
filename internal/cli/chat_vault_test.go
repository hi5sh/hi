package cli

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// One file can't take another's place, and a changed one isn't read: what
// is wrong takes only itself out of a list, and can be deleted.
func TestChatFilesAreBound(t *testing.T) {
	w := newChatWorld(t)
	ctx := context.Background()
	anna, bob := w.login("U0ANNA0001"), w.login("U0BOB00001")
	for _, id := range []string{"chat0000001", "chat0000002"} {
		if _, err := anna.save(ctx, "meta", id, "", chatMeta{Title: "Anna's " + id}); err != nil {
			t.Fatal(err)
		}
	}
	good, err := os.ReadFile(chatItemPath(anna.person, "meta", "chat0000001"))
	if err != nil {
		t.Fatal(err)
	}
	place := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, one := range [][3]string{{anna.person, "meta", "chat0000002"}, {anna.person, "chat", "chat0000001"}, {bob.person, "meta", "chat0000001"}} {
		place(chatItemPath(one[0], one[1], one[2]), good)
		if data, err := chatReadItem(one[0], one[1], one[2]); err == nil {
			t.Errorf("%v reads %q", one, data)
		}
	}
	for i := range good {
		bad := bytes.Clone(good)
		bad[i] ^= 1
		place(chatItemPath(anna.person, "meta", "chat0000003"), bad)
		if _, err := chatReadItem(anna.person, "meta", "chat0000003"); err == nil {
			t.Fatalf("byte %d can change", i)
		}
	}
	chats, err := anna.chats(ctx)
	if err != nil || len(chats) != 1 || chats[0].Title != "Anna's chat0000001" {
		t.Errorf("%v %+v", err, chats)
	}
	if !strings.Contains(w.log.String(), "isn't whole") || strings.Contains(w.log.String(), "Anna's") {
		t.Errorf("the log: %s", w.log)
	}
	if err := anna.call(ctx, http.MethodGet, "/api/items/meta/chat0000002", nil, nil); chatStatus(err) != http.StatusInternalServerError {
		t.Error(err)
	}
	if err := anna.call(ctx, http.MethodDelete, "/api/items/meta/chat0000002", map[string]any{}, nil); err != nil {
		t.Error(err)
	}
}

// The chat's key is in the server's vault: while that is locked the chat
// waits, and starts by itself once an admin unlocks it.
func TestChatWaitsForTheVault(t *testing.T) {
	vaultTest(t)
	org, err := orgDirectory("")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HI_CHAT_DIR", filepath.Join(org, "chat"))
	forget := func() {
		chatServerKeys.Lock()
		defer chatServerKeys.Unlock()
		delete(chatServerKeys.of, chatDir())
	}
	t.Cleanup(forget)
	initVault(vaultSlotFile)
	if err := chatMakeServerKey(); err != nil {
		t.Fatal(err)
	}
	want, err := chatServerKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(chatDir(), "key")); err == nil {
		t.Error("the key is in a file beside the chats")
	}
	key, _ := vaultOpenBySlots()
	vaultChangeSlot(key, "add", vaultSlotPassphrase, "correct horse battery", false, "ana")
	vaultChangeSlot(key, "remove", vaultSlotFile, "", true, "ana")
	hold := newVaultHold()
	hold.start(&bytes.Buffer{})
	vaultTestServer(t, hold)
	vaultForget()
	forget()
	saved := chatVaultPoll
	t.Cleanup(func() { chatVaultPoll = saved })
	chatVaultPoll = 10 * time.Millisecond
	log := &lockedBuffer{}
	done := make(chan error, 1)
	go func() { done <- chatWaitForVault(t.Context(), newChatServer(log).logf) }()
	chatEventually(t, "it says that it waits", func() bool { return strings.Contains(log.String(), "the chat waits: the server's vault is locked") })
	if _, err := hold.unlock("correct horse battery", "ana"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the chat still waits")
	}
	if got, err := chatServerKey(); err != nil || !bytes.Equal(got, want) {
		t.Errorf("another key: %v", err)
	}
	if !strings.Contains(log.String(), "vault is open; the chat starts") {
		t.Error(log.String())
	}
}
