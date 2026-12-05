package quiz

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shipquiz/shipquiz/internal/gitx"
)

// A held push is the push the hook stopped because it had no terminal to ask
// in (an IDE's git button, a GUI client, an agent). It is saved so that
// `shipquiz quiz` asks about exactly that push. Its pass lands under the same
// cache key the hook uses, so the next push goes straight through.

// pendingMaxAge keeps an old held push from taking over a later manual quiz.
const pendingMaxAge = 24 * time.Hour

type pendingPush struct {
	Refs []Ref     `json:"refs"`
	At   time.Time `json:"at"`
}

// SaveHeldPush records the refs of a push the hook couldn't quiz.
func SaveHeldPush(root string, refs []Ref) error {
	path, err := pendingPath(root)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(pendingPush{Refs: refs, At: time.Now().UTC()})
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

// HeldPush returns the refs of a held push that still matches the repo: every
// local branch in it must still point where it did when the push was held.
// A stale or moved record is removed.
func HeldPush(root string) ([]Ref, bool) {
	path, err := pendingPath(root)
	if err != nil {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var held pendingPush
	if json.Unmarshal(data, &held) != nil || len(held.Refs) == 0 || time.Since(held.At) > pendingMaxAge {
		_ = os.Remove(path)
		return nil, false
	}
	for _, ref := range held.Refs {
		if IsZeroSHA(ref.LocalSHA) {
			continue
		}
		out, err := gitx.Output("rev-parse", "--verify", "--quiet", ref.LocalRef)
		if err != nil || strings.TrimSpace(out) != ref.LocalSHA {
			_ = os.Remove(path)
			return nil, false
		}
	}
	return held.Refs, true
}

// ClearHeldPush forgets the held push, after it passes or is pushed.
func ClearHeldPush(root string) {
	if path, err := pendingPath(root); err == nil {
		_ = os.Remove(path)
	}
}

func pendingPath(root string) (string, error) {
	dir, err := cacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(dir, "held-push-"+hex.EncodeToString(sum[:8])+".json"), nil
}
