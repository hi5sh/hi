package cli

import (
	"crypto/rand"
	_ "embed"
	"errors"
	"strconv"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// The vault's encryption.

func vaultSeal(key, plain, ad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(plain)+aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, plain, ad), nil
}

func vaultOpenSealed(key, sealed, ad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) < aead.NonceSize() {
		return nil, errors.New("too short")
	}
	return aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], ad)
}

func vaultSlotAD(kind string) []byte { return []byte("hi-vault-slot\x00" + kind) }

func vaultVersionAD(path string, version int) []byte {
	return []byte("hi-vault\x00" + path + "\x00" + strconv.Itoa(version))
}

// vaultStretch is Argon2id with the spec's cost: 64 MiB, 3 passes.
func vaultStretch(secret, salt []byte) []byte {
	return argon2.IDKey(secret, salt, 3, vaultArgonMemory, 4, 32)
}

// vaultArgonMemory is Argon2id's memory in KiB; tests use less.
var vaultArgonMemory uint32 = 64 * 1024

func vaultRandom(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}
