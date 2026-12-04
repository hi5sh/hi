package cli

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// Random values, from the system's source. rand.Read gives no error: a
// system with no random source stops the program.

// randomBytes is n random bytes.
func randomBytes(n int) []byte {
	raw := make([]byte, n)
	rand.Read(raw)
	return raw
}

// randomHex is n random bytes as hex, 2n characters.
func randomHex(n int) string { return hex.EncodeToString(randomBytes(n)) }

// randomToken is n random bytes as text for a link, a cookie or a header.
func randomToken(n int) string { return base64.RawURLEncoding.EncodeToString(randomBytes(n)) }

// randomUUID is a random UUID (version 4).
func randomUUID() string {
	b := randomBytes(16)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
