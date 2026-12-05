package cli

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/crypto/curve25519"
)

// The recovery key: 24 words, 256 bits and an 8-bit checksum, as BIP39.

func vaultRecoveryEncode(entropy []byte) string {
	sum := sha256.Sum256(entropy)
	bits := append(append([]byte{}, entropy...), sum[0])
	words := make([]string, 0, vaultRecoveryWords)
	for i := range vaultRecoveryWords {
		index := 0
		for b := range 11 {
			bit := i*11 + b
			index = index<<1 | int(bits[bit/8]>>(7-bit%8)&1)
		}
		words = append(words, vaultWords[index])
	}
	return strings.Join(words, " ")
}

// vaultRecoveryNumber is a word's position as the admin page copies it:
// "1." before "crater", or "1.crater" when the space went.
var vaultRecoveryNumber = regexp.MustCompile(`^[0-9]{1,2}[.):]?`)

// vaultRecoveryFields are the words of a recovery key as typed or
// pasted, lower case, without the positions the page copies them with.
func vaultRecoveryFields(text string) []string {
	var words []string
	for _, field := range strings.Fields(strings.ToLower(text)) {
		if word := vaultRecoveryNumber.ReplaceAllString(field, ""); word != "" {
			words = append(words, word)
		}
	}
	return words
}

// vaultRecoveryDecode reads the words back to their 256 bits; a word not
// in the list, or one wrong word, is refused.
func vaultRecoveryDecode(text string) ([]byte, error) {
	words := vaultRecoveryFields(text)
	if len(words) != vaultRecoveryWords {
		return nil, fmt.Errorf("the recovery key is %d words; that was %d", vaultRecoveryWords, len(words))
	}
	bits := make([]byte, 33)
	for i, word := range words {
		index := slices.Index(vaultWords, word)
		if index < 0 {
			return nil, fmt.Errorf("word %d, %q, isn't one of the recovery key's words", i+1, word)
		}
		for b := range 11 {
			if index>>(10-b)&1 == 1 {
				bit := i*11 + b
				bits[bit/8] |= 1 << (7 - bit%8)
			}
		}
	}
	entropy := bits[:32]
	if sum := sha256.Sum256(entropy); sum[0] != bits[32] {
		return nil, errors.New("those words aren't a recovery key: one is mistyped or out of order")
	}
	return entropy, nil
}

// vaultRecoveryBox is the X25519 key pair derived from the recovery key.
func vaultRecoveryBox(entropy, salt []byte) (private, public []byte, err error) {
	private = vaultStretch(append([]byte("hi-vault-box\x00"), entropy...), salt)
	public, err = curve25519.X25519(private, curve25519.Basepoint)
	return private, public, err
}
