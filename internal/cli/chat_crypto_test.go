package cli

import (
	"bytes"
	"compress/gzip"
	"crypto/ecdh"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	hi "github.com/hi5sh/hi"
)

const chatVectorsPath = "../../helper/chat/test/vectors.json"

// chatVectors are known answers that the page's test reads too, so the
// server, the terminal and the browser never drift apart. HI_CHAT_VECTORS=1
// writes them anew, for a new version of the shapes only: with other
// answers nobody opens the chats they have.
type chatVectors struct {
	PIN      string  `json:"pin"`
	Salt     []byte  `json:"salt"`
	KDF      chatKDF `json:"kdf"`
	Auth     []byte  `json:"auth"`
	Wrap     []byte  `json:"wrap"`
	Part     []byte  `json:"part"`
	Lock     []byte  `json:"lock"`
	Entropy  []byte  `json:"entropy"`
	Words    string  `json:"words"`
	RecAuth  []byte  `json:"recovery_auth"`
	RecLock  []byte  `json:"recovery_lock"`
	Person   string  `json:"person"`
	Kind     string  `json:"kind"`
	ID       string  `json:"id"`
	Plain    string  `json:"plain"`
	Box      []byte  `json:"box"`
	Public   []byte  `json:"public"`
	Private  []byte  `json:"private"` // PKCS #8
	Sealed   []byte  `json:"sealed"`
	OldWords string  `json:"old_words"` // BIP39's own: all zeros
}

func makeChatVectors(t *testing.T) chatVectors {
	fill := func(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }
	v := chatVectors{PIN: "482913", Salt: fill(7)[:16], KDF: chatKDF{Memory: 19 << 10, Passes: 2, Threads: 1}, Part: fill(9), Entropy: fill(0x5a),
		Person: "0123456789abcdef0123456789abcdef", Kind: "chat", ID: "fedcba9876543210fedcba9876543210", Plain: "Hello, åäö ✓"}
	v.Auth, v.Wrap = chatStretchPIN(v.PIN, v.Salt, v.KDF)
	v.Lock = chatPINLock(v.Wrap, v.Part)
	v.Words = vaultRecoveryEncode(v.Entropy)
	v.OldWords = vaultRecoveryEncode(make([]byte, 32))
	v.RecAuth, v.RecLock = chatRecoveryKeys(v.Entropy)
	about := chatAbout(v.Person, v.Kind, v.ID)
	v.Box, _ = chatLock(v.Lock, []byte(v.Plain), about)
	private, err := ecdh.P256().NewPrivateKey(fill(0x11))
	if err != nil {
		t.Fatal(err)
	}
	v.Public = private.PublicKey().Bytes()
	v.Private, _ = x509.MarshalPKCS8PrivateKey(private)
	v.Sealed, _ = chatSealTo(v.Public, []byte(v.Plain), about)
	return v
}

func TestChatVectors(t *testing.T) {
	if os.Getenv("HI_CHAT_VECTORS") != "" {
		data, _ := json.MarshalIndent(makeChatVectors(t), "", "  ")
		if err := os.WriteFile(chatVectorsPath, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.FromSlash(chatVectorsPath))
	if err != nil {
		t.Fatal(err)
	}
	var v chatVectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	same := func(what string, got, want []byte) {
		t.Helper()
		if len(want) == 0 || !bytes.Equal(got, want) {
			t.Errorf("%s: %s, not %s", what, base64.StdEncoding.EncodeToString(got), base64.StdEncoding.EncodeToString(want))
		}
	}
	made := makeChatVectors(t)
	same("auth", made.Auth, v.Auth)
	same("wrap", made.Wrap, v.Wrap)
	same("lock", made.Lock, v.Lock)
	same("the recovery's auth", made.RecAuth, v.RecAuth)
	same("the recovery's lock", made.RecLock, v.RecLock)
	same("the words", []byte(made.Words), []byte(v.Words))
	if want := strings.Repeat("abandon ", 23) + "art"; v.OldWords != want {
		t.Errorf("BIP39's own: %q", v.OldWords)
	}
	about := chatAbout(v.Person, v.Kind, v.ID)
	plain, err := chatOpen(v.Lock, v.Box, about)
	if err != nil || string(plain) != v.Plain {
		t.Errorf("the box: %q %v", plain, err)
	}
	private, _ := ecdh.P256().NewPrivateKey(bytes.Repeat([]byte{0x11}, 32))
	if plain, err := chatOpenSealed(private, v.Sealed, about); err != nil || string(plain) != v.Plain {
		t.Errorf("the sealed box: %q %v", plain, err)
	}
	// Each part of a box counts, and so does what it says it is.
	for i := range v.Box {
		bad := bytes.Clone(v.Box)
		bad[i] ^= 1
		if _, err := chatOpen(v.Lock, bad, about); err == nil {
			t.Errorf("byte %d of a box can change", i)
		}
	}
	for i := range v.Sealed {
		bad := bytes.Clone(v.Sealed)
		bad[i] ^= 1
		if _, err := chatOpenSealed(private, bad, about); err == nil {
			t.Errorf("byte %d of a sealed box can change", i)
		}
	}
	for _, other := range [][]byte{chatAbout("x", v.Kind, v.ID), chatAbout(v.Person, "file", v.ID), chatAbout(v.Person, v.Kind, "x")} {
		if _, err := chatOpen(v.Lock, v.Box, other); err == nil {
			t.Error("a box opens in another's place")
		}
	}
}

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
	ours, _ := os.ReadFile("vault_words.txt")
	theirs, _ := os.ReadFile(filepath.Join(folder, "src", "words.txt"))
	if !bytes.Equal(ours, theirs) {
		t.Error("the page has other recovery words than hi")
	}
}
