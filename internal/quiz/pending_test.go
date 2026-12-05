package quiz

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHeldPushMatchesTheHookDiffAndClearsWhenTheBranchMoves(t *testing.T) {
	t.Setenv("SHIPQUIZ_CACHE_DIR", t.TempDir())
	dir := newRepo(t)
	base := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	writeFile(t, dir, "a.txt", "one\ntwo\n")
	git(t, dir, "commit", "-am", "two")
	head := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	t.Chdir(dir)

	refs := []Ref{{LocalRef: "refs/heads/main", LocalSHA: head, RemoteRef: "refs/heads/main", RemoteSHA: base}}
	if err := SaveHeldPush(dir, refs); err != nil {
		t.Fatal(err)
	}
	got, ok := HeldPush(dir)
	if !ok || len(got) != 1 || got[0].LocalSHA != head {
		t.Fatalf("held = %#v, %v", got, ok)
	}
	// The manual quiz rebuilds the same diff the hook saw, so the pass lands
	// under the key the next push looks up.
	fromHook, err := PushDiff(refs)
	if err != nil {
		t.Fatal(err)
	}
	fromHeld, err := PushDiff(got)
	if err != nil {
		t.Fatal(err)
	}
	if Key(fromHook.Base, fromHook.Head, fromHook.Text, "m", "s") != Key(fromHeld.Base, fromHeld.Head, fromHeld.Text, "m", "s") {
		t.Fatal("held push and hook push have different cache keys")
	}

	writeFile(t, dir, "a.txt", "one\ntwo\nthree\n")
	git(t, dir, "commit", "-am", "three")
	if _, ok := HeldPush(dir); ok {
		t.Fatal("a held push should be dropped once its branch moves")
	}
	if _, ok := HeldPush(dir); ok {
		t.Fatal("dropped record came back")
	}
}

func TestClearHeldPush(t *testing.T) {
	t.Setenv("SHIPQUIZ_CACHE_DIR", t.TempDir())
	dir := newRepo(t)
	head := strings.TrimSpace(gitOut(t, dir, "rev-parse", "HEAD"))
	t.Chdir(dir)
	if err := SaveHeldPush(dir, []Ref{{LocalRef: "refs/heads/main", LocalSHA: head, RemoteSHA: strings.Repeat("0", 40)}}); err != nil {
		t.Fatal(err)
	}
	ClearHeldPush(dir)
	if _, ok := HeldPush(dir); ok {
		t.Fatal("held push survived ClearHeldPush")
	}
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_AUTHOR_NAME", "shipquiz")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@shipquiz.test")
	t.Setenv("GIT_COMMITTER_NAME", "shipquiz")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@shipquiz.test")
	git(t, dir, "init", "-b", "main")
	writeFile(t, dir, "a.txt", "one\n")
	git(t, dir, "add", "a.txt")
	git(t, dir, "commit", "-m", "init")
	return dir
}

func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}
