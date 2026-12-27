package cli

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"net/http"
)

// What only a browser does, in Go, for the tests.

// choose sets the first PIN, and gives the recovery key's 32 bytes.
func (c *chatClient) choose(ctx context.Context, me chatMine, pin string) (recovery []byte, err error) {
	var start struct {
		Salt []byte  `json:"salt"`
		Part []byte  `json:"part"`
		KDF  chatKDF `json:"kdf"`
	}
	if err := c.call(ctx, http.MethodPost, "/api/pin/new", map[string]any{}, &start); err != nil {
		return nil, err
	}
	key, recovery := randomBytes(chatKeySize), randomBytes(chatKeySize)
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	// PKCS #8, as browsers export and import it.
	whole, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, err
	}
	auth, wrap := chatStretchPIN(pin, start.Salt, start.KDF)
	recoveryAuth, recoveryLock := chatRecoveryKeys(recovery)
	ask := chatNewPIN{Auth: auth, RecoveryAuth: recoveryAuth, Public: private.PublicKey().Bytes()}
	for _, one := range []struct {
		into        *[]byte
		lock, plain []byte
		what        string
	}{{&ask.Key, chatPINLock(wrap, start.Part), key, "pin"}, {&ask.KeyByRecovery, recoveryLock, key, "recovery"}, {&ask.Private, key, whole, "private"}} {
		if *one.into, err = chatLock(one.lock, one.plain, chatAbout(me.Person, "key", one.what)); err != nil {
			return nil, err
		}
	}
	if err := c.call(ctx, http.MethodPost, "/api/pin", ask, nil); err != nil {
		return nil, err
	}
	c.person, c.key = me.Person, key
	return recovery, nil
}

// chatPrivateKey reads the person's private key, opened.
func chatPrivateKey(whole []byte) (*ecdh.PrivateKey, error) {
	parsed, err := x509.ParsePKCS8PrivateKey(whole)
	if err != nil {
		return nil, err
	}
	switch key := parsed.(type) {
	case *ecdh.PrivateKey:
		return key, nil
	case *ecdsa.PrivateKey:
		return key.ECDH()
	}
	return nil, errChatBox
}

// chatRecoveryKeys are the recovery key's two: what proves it to the
// server, and what locks the chat key.
func chatRecoveryKeys(words []byte) (auth, lock []byte) {
	return chatDerive(words, nil, "hi chat recovery auth v1"), chatDerive(words, nil, "hi chat recovery lock v1")
}

// chatOpenSealed opens it with the private half, on the person's side.
func chatOpenSealed(private *ecdh.PrivateKey, box, about []byte) ([]byte, error) {
	const public = 65
	if len(box) < 1+public+12+16 || box[0] != chatSealedVersion {
		return nil, errChatBox
	}
	once, err := ecdh.P256().NewPublicKey(box[1 : 1+public])
	if err != nil {
		return nil, errChatBox
	}
	shared, err := private.ECDH(once)
	if err != nil {
		return nil, errChatBox
	}
	gcm, err := chatGCM(chatDerive(shared, append(append([]byte{}, box[1:1+public]...), private.PublicKey().Bytes()...), "hi chat sealed v1"))
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, box[1+public:1+public+12], box[1+public+12:], about)
	if err != nil {
		return nil, errChatBox
	}
	return plain, nil
}

// forget has the next question asked of Slack again: the rule changed, or
// a test.
func (d *chatDoor) forget() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seen, d.members = nil, nil
}
