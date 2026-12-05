package action

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

// The quiz comment is public, but it has to carry the answer key so a tick can
// be graded without asking the model. The marker is sealed with AES-GCM under
// a key derived from SHIPQUIZ_LLM_API_KEY, which every run already has:
//
//   - nobody reading the comment can see the key,
//   - editing the marker by hand breaks it, and
//   - the seal names the repo and pull request, so a marker can't be moved.
//
// Replaying an older sealed marker from the comment's edit history is stopped
// separately, by the round id stored on the check run.

var errSeal = errors.New("the quiz in this comment can't be read")

// sealKey derives the comment key. It never leaves the process.
func sealKey(apiKey string) []byte {
	mac := hmac.New(sha256.New, []byte(apiKey))
	mac.Write([]byte("shipquiz comment seal v1"))
	return mac.Sum(nil)
}

func sealContext(repo string, pr int) []byte {
	return []byte(fmt.Sprintf("%s#%d", repo, pr))
}

func sealMarker(apiKey, repo string, marker Marker) (string, error) {
	plain, err := json.Marshal(marker)
	if err != nil {
		return "", err
	}
	aead, err := newAEAD(apiKey)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := aead.Seal(nonce, nonce, plain, sealContext(repo, marker.PR))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func openMarker(apiKey, repo string, pr int, blob string) (Marker, error) {
	raw, err := base64.RawURLEncoding.DecodeString(blob)
	if err != nil {
		return Marker{}, errSeal
	}
	aead, err := newAEAD(apiKey)
	if err != nil {
		return Marker{}, err
	}
	if len(raw) < aead.NonceSize() {
		return Marker{}, errSeal
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], sealContext(repo, pr))
	if err != nil {
		return Marker{}, errSeal
	}
	var marker Marker
	if err := json.Unmarshal(plain, &marker); err != nil || marker.PR != pr {
		return Marker{}, errSeal
	}
	return marker, nil
}

func newAEAD(apiKey string) (cipher.AEAD, error) {
	block, err := aes.NewCipher(sealKey(apiKey))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// newRound returns a random id for one set of boxes on screen.
func newRound() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
