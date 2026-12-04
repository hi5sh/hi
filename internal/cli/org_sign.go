package cli

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Every client request is signed with the device's ed25519 key over the
// method, path, time, a nonce, and the body's hash, so it can't be forged or
// replayed. NetBird's encryption is a second layer, not the only one.

const (
	headerKey       = "Hi-Key"
	headerTime      = "Hi-Time"
	headerNonce     = "Hi-Nonce"
	headerSignature = "Hi-Signature"
)

func signingPayload(method, path, timestamp, nonce string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(strings.Join([]string{method, path, timestamp, nonce, hex.EncodeToString(sum[:])}, "\n"))
}

func keyFingerprint(public ed25519.PublicKey) string {
	sum := sha256.Sum256(public)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

func signRequest(request *http.Request, key ed25519.PrivateKey, body []byte) {
	timestamp := strconv.FormatInt(computeNow().Unix(), 10)
	nonce := randomHex(16)
	signature := ed25519.Sign(key, signingPayload(request.Method, request.URL.RequestURI(), timestamp, nonce, body))
	request.Header.Set(headerKey, base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)))
	request.Header.Set(headerTime, timestamp)
	request.Header.Set(headerNonce, nonce)
	request.Header.Set(headerSignature, base64.StdEncoding.EncodeToString(signature))
}

// verifyRequest checks the signature and returns the key and its body.
func (s *orgServer) verifyRequest(request *http.Request, limit int64) (ed25519.PublicKey, []byte, error) {
	body, err := io.ReadAll(io.LimitReader(request.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(body)) > limit {
		// Said as it is: cut to the limit, it read as a bad signature.
		return nil, nil, fmt.Errorf("the request is larger than the server takes (%d KB)", limit>>10)
	}
	public, err := base64.StdEncoding.DecodeString(request.Header.Get(headerKey))
	if err != nil || len(public) != ed25519.PublicKeySize {
		return nil, nil, errors.New("missing or malformed device key")
	}
	signature, err := base64.StdEncoding.DecodeString(request.Header.Get(headerSignature))
	if err != nil {
		return nil, nil, errors.New("malformed signature")
	}
	timestamp, nonce := request.Header.Get(headerTime), request.Header.Get(headerNonce)
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || nonce == "" || len(nonce) > 64 {
		return nil, nil, errors.New("missing time or nonce")
	}
	now := computeNow()
	if skew := now.Sub(time.Unix(seconds, 0)); skew > serverClockSkew || skew < -serverClockSkew {
		return nil, nil, errors.New("the request time is too far from the server's clock; check this machine's time")
	}
	if !ed25519.Verify(public, signingPayload(request.Method, request.URL.RequestURI(), timestamp, nonce, body), signature) {
		return nil, nil, errors.New("bad signature")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.noncesSwept) > time.Minute || now.Before(s.noncesSwept) {
		for seen, kept := range s.nonces {
			if now.After(kept.expires) {
				delete(s.nonces, seen)
				if kept.stranger {
					s.strangers--
				}
			}
		}
		s.noncesSwept = now
	}
	// By device: two devices may pick the same nonce.
	fingerprint := keyFingerprint(public)
	key := fingerprint + " " + nonce
	if kept, used := s.nonces[key]; used && !now.After(kept.expires) {
		return nil, nil, errors.New("replayed request")
	}
	_, known := s.state.Devices[fingerprint]
	if !known {
		if s.strangers >= serverMaxStrangerNonces {
			return nil, nil, errors.New("the server has too many requests from machines it doesn't know; try again in a few minutes")
		}
		s.strangers++
	}
	s.nonces[key] = serverNonce{expires: now.Add(2 * serverClockSkew), stranger: !known}
	return ed25519.PublicKey(public), body, nil
}

type serverNonce struct {
	expires  time.Time
	stranger bool
}
