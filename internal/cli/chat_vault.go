package cli

// How the chat's files are kept (hi_chat.md, Encryption): encrypted, under
// the chat's own key in the server's vault. The vault opens as the hi
// server starts, as for everything else that hi keeps; while it is locked
// the chat waits, as the apps do. A copy of the disk or a backup holds no
// chat in the clear. The running server can read them.

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const chatKeySize = 32

// chatServerSecret is the chat's key in the server's vault.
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

// chatServerKey is the chat's key, read from the vault once.
func chatServerKey() ([]byte, error) {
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
	return key, nil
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

// chatVaultPoll is how often a waiting chat looks whether the vault opened.
var chatVaultPoll = 10 * time.Second

// chatWaitForVault waits while the server's vault is locked, and then the
// chat starts by itself.
func chatWaitForVault(ctx context.Context, logf func(string, ...any)) error {
	return waitForVault(ctx, "the chat", logf, func() error { _, err := chatServerKey(); return err })
}

// waitForVault waits for as long as read says that the vault is locked.
func waitForVault(ctx context.Context, what string, logf func(string, ...any), read func() error) error {
	for said := false; ; {
		err := read()
		var locked vaultLockedError
		if !errors.As(err, &locked) {
			if err == nil && said {
				logf("the server's vault is open; %s starts", what)
			}
			return err
		}
		if !said {
			logf("%s waits: %v", what, locked)
			said = true
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(chatVaultPoll):
		}
	}
}

// chatWriteSealed encrypts data into a file. about says whose and what it
// is, so that one file can't take another's place.
func chatWriteSealed(path, about string, data []byte) error {
	key, err := chatServerKey()
	if err != nil {
		return err
	}
	sealed, err := vaultSeal(key, data, []byte("hi-chat\x00"+about))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, sealed, 0o600)
}

func chatReadSealed(path, about string) ([]byte, error) {
	sealed, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	key, err := chatServerKey()
	if err != nil {
		return nil, err
	}
	data, err := vaultOpenSealed(key, sealed, []byte("hi-chat\x00"+about))
	if err != nil {
		return nil, fmt.Errorf("%s can't be opened with the chat's key: it was changed, or another key wrote it", filepath.Base(path))
	}
	return data, nil
}
