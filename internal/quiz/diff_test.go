package quiz

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkingDiffIncludesUncommittedChange(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_AUTHOR_NAME", "shipquiz")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@shipquiz.test")
	t.Setenv("GIT_COMMITTER_NAME", "shipquiz")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@shipquiz.test")
	git(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "a.txt")
	git(t, dir, "commit", "-m", "init")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	diff, err := WorkingDiff()
	if err != nil {
		t.Fatal(err)
	}
	if diff.Empty() {
		t.Fatal("expected a diff")
	}
	if len(diff.Files) != 1 || diff.Files[0] != "a.txt" {
		t.Fatalf("files = %#v", diff.Files)
	}
	if SubstantiveLines(diff.Text) < 1 {
		t.Fatalf("diff = %s", diff.Text)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestWorkingDiffShowsTheWholeChangedFunction(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_AUTHOR_NAME", "shipquiz")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@shipquiz.test")
	t.Setenv("GIT_COMMITTER_NAME", "shipquiz")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@shipquiz.test")
	git(t, dir, "init", "-b", "main")
	before := "package a\n\nfunc Gate(user string) bool {\n\tif user == \"\" {\n\t\treturn false\n\t}\n\tlog(user)\n\taudit(user)\n\tcount(user)\n\ttrace(user)\n\treturn allowed(user)\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "a.go")
	git(t, dir, "commit", "-m", "init")
	after := strings.Replace(before, "return allowed(user)", "return allowed(user) && !banned(user)", 1)
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(after), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	diff, err := WorkingDiff()
	if err != nil {
		t.Fatal(err)
	}
	// The empty-user guard is more than three lines above the change, so only
	// function context brings it in.
	if !strings.Contains(diff.Text, `if user == ""`) {
		t.Fatalf("diff is missing the rest of the function:\n%s", diff.Text)
	}
	if SubstantiveLines(diff.Text) != 2 {
		t.Fatalf("context lines counted as changes: %d", SubstantiveLines(diff.Text))
	}
}

func TestDiffTextFallsBackWhenFunctionContextIsTooBig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_AUTHOR_NAME", "shipquiz")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@shipquiz.test")
	t.Setenv("GIT_COMMITTER_NAME", "shipquiz")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@shipquiz.test")
	git(t, dir, "init", "-b", "main")
	body := "func Big() {\n" + strings.Repeat("\tstep()\n", maxDiffBytes/7) + "\tdone()\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "big.go"), []byte("package a\n\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "big.go")
	git(t, dir, "commit", "-m", "init")
	changed := strings.Replace(body, "\tdone()\n", "\tfinish()\n", 1)
	if err := os.WriteFile(filepath.Join(dir, "big.go"), []byte("package a\n\n"+changed), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	diff, err := WorkingDiff()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diff.Text, "[diff truncated]") || !strings.Contains(diff.Text, "+\tfinish()") {
		t.Fatalf("lost the change to context (%d bytes)", len(diff.Text))
	}
}
