package cli

// The chat's locks (hi_chat.md, Encryption).
//
// Each person has a chat key, 32 random bytes that only their browser (or
// hi chat) sees open. The server keeps it locked twice: under their PIN
// and the server's part together, and under their recovery key.
//
//	PIN ── Argon2id(salt) ─┬─ 32 bytes: "auth", sent to the server
//	                       └─ 32 bytes: "wrap", never sent
//	lock on the chat key = HKDF(wrap ‖ the server's part)
//
// The server keeps a keyed hash of auth, and gives its part for a right
// one only. Its part is locked under a key in the server's vault, so a
// copy of the disk or a backup alone tries no PIN.
//
// The same shapes are in helper/chat/src/crypto.js; chat_crypto_test.go
// and the page's own test read one file of known answers
// (helper/chat/test/vectors.json).

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

const (
	chatKeySize = 32
	// The first byte of a box says how it is made.
	chatBoxVersion    = 1 // AES-256-GCM: version, 12 bytes nonce, box
	chatSealedVersion = 2 // to a public key: version, 65 bytes their key, nonce, box
)

// chatKDF is how a PIN is stretched. The least for a browser that can't
// take 64 MB is 19 MB and 2 passes, OWASP's.
type chatKDF struct {
	Memory  uint32 `json:"m"` // KiB
	Passes  uint32 `json:"t"`
	Threads uint8  `json:"p"`
}

var chatKDFNow = chatKDF{Memory: 64 << 10, Passes: 3, Threads: 1}

func (k chatKDF) check() error {
	if k.Memory < 19<<10 || k.Memory > 1<<20 || k.Passes < 2 || k.Passes > 20 || k.Threads < 1 || k.Threads > 8 {
		return errors.New("the PIN's stretching is out of bounds")
	}
	return nil
}

// chatStretchPIN is auth and wrap, from a PIN.
func chatStretchPIN(pin string, salt []byte, kdf chatKDF) (auth, wrap []byte) {
	out := argon2.IDKey([]byte(pin), salt, kdf.Passes, kdf.Memory, kdf.Threads, 64)
	return out[:32], out[32:]
}

// chatDerive is a key of its own for one use, from another.
func chatDerive(key, salt []byte, info string) []byte {
	out, err := hkdf.Key(sha256.New, key, salt, info, chatKeySize)
	if err != nil {
		panic(err) // the length is fixed, and within HKDF's
	}
	return out
}

// chatPINLock is the key that locks the chat key: neither the PIN nor the
// server's part makes it alone.
func chatPINLock(wrap, part []byte) []byte {
	return chatDerive(append(append([]byte{}, wrap...), part...), nil, "hi chat pin lock v1")
}

// chatAbout binds a box to whose it is and what it is, so one can't be
// put in another's place.
func chatAbout(person, kind, id string) []byte {
	return []byte("hi chat v1\n" + person + "\n" + kind + "\n" + id)
}

func chatGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

var errChatBox = errors.New("this can't be opened: another key locked it, or it was changed")

// chatLock is AES-256-GCM, as browsers have it.
func chatLock(key, plain, about []byte) ([]byte, error) {
	gcm, err := chatGCM(key)
	if err != nil {
		return nil, err
	}
	out := append([]byte{chatBoxVersion}, randomBytes(gcm.NonceSize())...)
	return gcm.Seal(out, out[1:], plain, about), nil
}

func chatOpen(key, box, about []byte) ([]byte, error) {
	gcm, err := chatGCM(key)
	if err != nil {
		return nil, err
	}
	if len(box) < 1+gcm.NonceSize()+gcm.Overhead() || box[0] != chatBoxVersion {
		return nil, errChatBox
	}
	plain, err := gcm.Open(nil, box[1:1+gcm.NonceSize()], box[1+gcm.NonceSize():], about)
	if err != nil {
		return nil, errChatBox
	}
	return plain, nil
}

// chatSealTo locks something with a person's public key (P-256, which
// every browser has): the server can lock an answer they aren't there
// for, and can't open it again.
func chatSealTo(public, plain, about []byte) ([]byte, error) {
	theirs, err := ecdh.P256().NewPublicKey(public)
	if err != nil {
		return nil, fmt.Errorf("their public key: %w", err)
	}
	once, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := once.ECDH(theirs)
	if err != nil {
		return nil, err
	}
	mine := once.PublicKey().Bytes()
	gcm, err := chatGCM(chatDerive(shared, append(append([]byte{}, mine...), public...), "hi chat sealed v1"))
	if err != nil {
		return nil, err
	}
	out := append([]byte{chatSealedVersion}, mine...)
	nonce := randomBytes(gcm.NonceSize())
	out = append(out, nonce...)
	return gcm.Seal(out, nonce, plain, about), nil
}

// ---------------------------------------------------------------------------
// the server's own key

// chatServerSecret is the chat's key in the server's vault. It locks each
// person's server part, the secrets of open sessions, and the jobs that
// run while their person is away. It opens no chat.
func chatServerSecret() secretFile {
	path := ""
	if dir, err := orgDirectory(""); err == nil && chatDir() == filepath.Join(dir, "chat") {
		path = machineServerPath(dir, "hi/server/chat")
	}
	return secretFile{disk: filepath.Join(chatDir(), "key"), path: path, kind: secretRaw, what: "the chat's key"}
}

var chatServerKeys = struct {
	sync.Mutex
	of map[string][]byte // by the chat's folder: tests have many
}{of: map[string][]byte{}}

// chatServerKey is the server's key for one use of its own.
func chatServerKey(use string) ([]byte, error) {
	chatServerKeys.Lock()
	defer chatServerKeys.Unlock()
	key := chatServerKeys.of[chatDir()]
	if key == nil {
		data, err := readSecretFile(chatServerSecret())
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, errors.New("the chat has no key yet: hi server chat on makes it")
			}
			return nil, fmt.Errorf("the chat's key: %w", err)
		}
		key, err = base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
		if err != nil || len(key) != chatKeySize {
			return nil, errors.New("the chat's key in the vault isn't one")
		}
		chatServerKeys.of[chatDir()] = key
	}
	return chatDerive(key, nil, "hi chat server "+use), nil
}

// chatMakeServerKey makes the key the first time, and never again: the
// chats of everyone hang on it.
func chatMakeServerKey() error {
	_, err := readSecretFile(chatServerSecret())
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the chat's key: %w", err)
	}
	return writeSecretFile(chatServerSecret(), []byte(base64.StdEncoding.EncodeToString(randomBytes(chatKeySize))+"\n"), 0o600)
}

// chatServerLock and chatServerOpen keep something only the server reads.
func chatServerLock(use string, plain []byte, about string) ([]byte, error) {
	key, err := chatServerKey(use)
	if err != nil {
		return nil, err
	}
	box, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, box.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return box.Seal(nonce, nonce, plain, []byte(about)), nil
}

func chatServerOpen(use string, sealed []byte, about string) ([]byte, error) {
	key, err := chatServerKey(use)
	if err != nil {
		return nil, err
	}
	box, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) < box.NonceSize()+box.Overhead() {
		return nil, errChatBox
	}
	plain, err := box.Open(nil, sealed[:box.NonceSize()], sealed[box.NonceSize():], []byte(about))
	if err != nil {
		return nil, errChatBox
	}
	return plain, nil
}

// chatVerifier is what the server keeps of a proof (a PIN's auth, a
// recovery key's): a hash under its own key, so a copied disk gives
// nothing to try PINs against.
func chatVerifier(person, what string, auth []byte) ([]byte, error) {
	key, err := chatServerKey("verifier")
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	io.WriteString(mac, person+"\n"+what+"\n")
	mac.Write(auth)
	return mac.Sum(nil), nil
}
