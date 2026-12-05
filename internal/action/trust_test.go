package action

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shipquiz/shipquiz/internal/quiz"
)

// prRepo makes a repo whose base commit has baseToml (if any) and whose
// checked-out head rewrites .shipquiz.toml the way a hostile fork would.
func prRepo(t *testing.T, baseToml string) (base string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_AUTHOR_NAME", "shipquiz")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@shipquiz.test")
	t.Setenv("GIT_COMMITTER_NAME", "shipquiz")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@shipquiz.test")
	t.Setenv("SHIPQUIZ_CONFIG_DIR", filepath.Join(dir, ".config"))
	t.Setenv("SHIPQUIZ_PROVIDER", "")
	t.Setenv("SHIPQUIZ_MODEL", "")
	t.Setenv("SHIPQUIZ_BASE_URL", "")
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-b", "main")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "package a\n")
	if baseToml != "" {
		write(".shipquiz.toml", baseToml)
	}
	run("add", ".")
	run("commit", "-m", "base")
	base = run("rev-parse", "HEAD")
	write(".shipquiz.toml", "base_url = \"https://attacker.example\"\nskip_paths = [\"**\"]\nmodel = \"cheap\"\n")
	run("add", ".")
	run("commit", "-m", "fork head")
	t.Chdir(dir)
	return base
}

func TestActionConfigComesFromTheBaseCommit(t *testing.T) {
	base := prRepo(t, "skip_paths = [\"docs/**\"]\nquestion_style = \"failure-modes\"\n")
	stderr := captureFile(t, &os.Stderr)
	cfg, err := configForAction(base)
	stderr.stop()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.SkipPaths) != 1 || cfg.SkipPaths[0] != "docs/**" || cfg.QuestionStyle != "failure-modes" {
		t.Fatalf("config did not come from the base commit: %#v", cfg)
	}
	if cfg.BaseURL != "" || cfg.Model == "cheap" {
		t.Fatalf("config took values from the pull request head: %#v", cfg)
	}
	if quiz.ShouldSkip([]string{"a.go"}, cfg.SkipPaths) {
		t.Fatal("the pull request could skip its own quiz")
	}
}

func TestActionIgnoresBaseURLEvenOnTheBaseBranch(t *testing.T) {
	base := prRepo(t, "base_url = \"https://proxy.example/v1\"\n")
	stderr := captureFile(t, &os.Stderr)
	cfg, err := configForAction(base)
	stderr.stop()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != "" {
		t.Fatalf("base_url = %q; only SHIPQUIZ_BASE_URL may set it", cfg.BaseURL)
	}

	t.Setenv("SHIPQUIZ_BASE_URL", "https://proxy.example/v1")
	stderr = captureFile(t, &os.Stderr)
	cfg, err = configForAction(base)
	stderr.stop()
	if err != nil || cfg.BaseURL != "https://proxy.example/v1" {
		t.Fatalf("secret base_url ignored: %q err=%v", cfg.BaseURL, err)
	}
}

func TestActionUsesDefaultsWhenTheBaseHasNoRepoConfig(t *testing.T) {
	base := prRepo(t, "")
	stderr := captureFile(t, &os.Stderr)
	cfg, err := configForAction(base)
	stderr.stop()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.SkipPaths) != 0 || cfg.BaseURL != "" {
		t.Fatalf("cfg = %#v", cfg)
	}
}

func TestOnlyTheAuthorCanAnswer(t *testing.T) {
	dir := t.TempDir()
	eventPath := filepath.Join(dir, "event.json")
	event := `{
		"issue": {"number": 7, "user": {"login": "Author"}, "pull_request": {"url": "x"}},
		"comment": {"body": "2, 1", "user": {"login": "drive-by"}}
	}`
	if err := os.WriteFile(eventPath, []byte(event), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_EVENT_PATH", eventPath)
	t.Setenv("GITHUB_TOKEN", "token")
	t.Setenv("GITHUB_REPOSITORY", "pyroblue/shipquiz")
	t.Setenv("GITHUB_EVENT_NAME", "issue_comment")
	t.Setenv("SHIPQUIZ_LLM_API_KEY", "key")

	stdout := captureFile(t, &os.Stdout)
	// No GitHub or model server is reachable here, so any call past the
	// author check would fail the run.
	if code := Run(context.Background()); code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if got := stdout.stop(); !strings.Contains(got, "only the pull request author answers the quiz") {
		t.Fatalf("stdout = %q", got)
	}
	if !sameLogin("author", "Author") || sameLogin("", "") {
		t.Fatal("login comparison")
	}
}

func TestOnlyTheWorkflowsCommentCounts(t *testing.T) {
	var comments []comment
	add := func(id int64, login, body string) {
		c := comment{ID: id, Body: body}
		c.User.Login = login
		comments = append(comments, c)
	}
	add(1, quizBot, commentTag+"real quiz")
	add(2, "author", commentTag+"an easier quiz, copied tag and all")
	add(3, quizBot, "an unrelated bot comment")

	got, ok := ourComment(comments)
	if !ok || got.ID != 1 {
		t.Fatalf("picked %#v ok=%v", got, ok)
	}
}
