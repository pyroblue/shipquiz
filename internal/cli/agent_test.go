package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shipquiz/shipquiz/internal/config"
	"github.com/shipquiz/shipquiz/internal/gitx"
	"github.com/shipquiz/shipquiz/internal/quiz"
)

func TestParsePicks(t *testing.T) {
	cases := map[string][]int{
		"2,1,3":   {2, 1, 3},
		"2 1 3":   {2, 1, 3},
		"2, ?, 3": {2, 0, 3},
		"213":     {2, 1, 3},
		"1":       {1},
	}
	for raw, want := range cases {
		got, err := parsePicks(raw)
		if err != nil || len(got) != len(want) {
			t.Fatalf("parsePicks(%q) = %v, %v", raw, got, err)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("parsePicks(%q) = %v", raw, got)
			}
		}
	}
	for _, raw := range []string{"", "4", "b", "1,x"} {
		if _, err := parsePicks(raw); err == nil {
			t.Fatalf("parsePicks(%q) should fail", raw)
		}
	}
}

// agentRepo is a repo with one uncommitted change and a cached quiz for it.
func agentRepo(t *testing.T) (quiz.Diff, string) {
	t.Helper()
	t.Setenv("SHIPQUIZ_CACHE_DIR", t.TempDir())
	t.Setenv("SHIPQUIZ_CONFIG_DIR", t.TempDir())
	t.Setenv("GIT_AUTHOR_NAME", "shipquiz")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@shipquiz.test")
	t.Setenv("GIT_COMMITTER_NAME", "shipquiz")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@shipquiz.test")
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "retry.go"), []byte("package retry\n\nconst Max = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")
	if err := os.WriteFile(filepath.Join(dir, "retry.go"), []byte("package retry\n\nconst Max = 5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	diff, held, err := diffForQuiz()
	if err != nil || held {
		t.Fatalf("diff: %v held=%v", err, held)
	}
	cfg, err := config.LoadForRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := quiz.Key(diff.Base, diff.Head, diff.Text, cfg.Model, cfg.QuestionStyle)
	entry := quiz.Entry{Generated: quiz.Generated{
		Size:    "tiny",
		Summary: "Raises the retry limit.",
		Questions: []quiz.Question{
			{ID: "q1", Question: "A call keeps failing. How many tries now?", Choices: []string{"3", "5", "Unlimited"}, CorrectChoice: 2, Explanation: "SECRET-EXPLANATION", ChoiceNotes: []string{"SECRET-NOTE", "", "nope"}},
			{ID: "q2", Question: "What else changes?", Choices: []string{"Nothing else", "The timeout", "The backoff"}, CorrectChoice: 1, Explanation: "Only Max moved."},
		},
	}}
	if err := quiz.StoreEntry(key, entry); err != nil {
		t.Fatal(err)
	}
	return diff, key
}

func TestAgentQuizPrintsQuestionsWithoutTheAnswerKey(t *testing.T) {
	diff, _ := agentRepo(t)
	var out bytes.Buffer
	if code := runAgentQuiz(&out, diff, false, false, false); code != 0 {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	for _, leak := range []string{"correct", "SECRET", "explanation", "choice_notes", "Only Max moved"} {
		if strings.Contains(out.String(), leak) {
			t.Fatalf("agent output leaks %q:\n%s", leak, out.String())
		}
	}
	var got agentQuiz
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "asking" || len(got.Questions) != 2 || len(got.Questions[0].Choices) != 3 || got.Questions[1].Number != 2 {
		t.Fatalf("quiz = %#v", got)
	}
	if got.Title != "🚢 Answer these ShipQuiz questions before this change ships." ||
		got.Questions[0].Header != "ShipQuiz 1/2" || got.Questions[1].Header != "ShipQuiz 2/2" ||
		got.Questions[0].Prompt != got.Title+"\n\nQ1 of 2: A call keeps failing. How many tries now?" ||
		got.Questions[1].Prompt != "🚢 ShipQuiz Q2 of 2: What else changes?" {
		t.Fatalf("framing = %q / %#v", got.Title, got.Questions)
	}
	for _, q := range got.Questions {
		if len(q.Header) > 12 {
			t.Fatalf("header %q is too long for a 12-character chip", q.Header)
		}
	}
	if got.AnswerWith != "shipquiz answer <pick>,<pick>" || !strings.Contains(got.Instructions, "Don't answer for them") {
		t.Fatalf("instructions = %q / %q", got.AnswerWith, got.Instructions)
	}
}

func TestAnswerGradesLocallyAndHoldsTheMenuForTheDeveloper(t *testing.T) {
	diff, key := agentRepo(t)
	var out bytes.Buffer
	runAgentQuiz(&out, diff, false, false, false)

	out.Reset()
	if code := answerQuiz(&out, diff, false, []int{1, 1}); code != 1 {
		t.Fatalf("a miss should exit 1, got %d", code)
	}
	text := out.String()
	for _, want := range []string{"1 of 2", "SECRET-NOTE", "SECRET-EXPLANATION", "--retry", "only if the developer asks"} {
		if !strings.Contains(text, want) {
			t.Fatalf("review missing %q:\n%s", want, text)
		}
	}
	entry, _, _ := quiz.LoadEntry(key)
	if entry.Passed || len(entry.Asking) != 0 || len(entry.Answers) != 2 {
		t.Fatalf("entry = %#v", entry)
	}

	// Answering twice without new questions is refused.
	out.Reset()
	if code := answerQuiz(&out, diff, false, []int{2}); code != 1 {
		t.Fatal("a second answer without --retry should fail")
	}

	// A fresh round on the miss: only q1 is asked, and q2's right answer stands.
	entry.Asking = []string{"q1"}
	if err := quiz.StoreEntry(key, entry); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := answerQuiz(&out, diff, false, []int{1, 2}); code != 1 {
		t.Fatal("two picks for one question should fail")
	}
	out.Reset()
	if code := answerQuiz(&out, diff, false, []int{2}); code != 0 {
		t.Fatalf("pass should exit 0:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "🚢 ✅ 🎉  Cleared to ship! 2 of 2.") {
		t.Fatalf("output = %s", out.String())
	}
	entry, _, _ = quiz.LoadEntry(key)
	if !entry.Passed {
		t.Fatal("pass not cached, so the next push would ask again")
	}

	out.Reset()
	runAgentQuiz(&out, diff, false, false, false)
	if !strings.Contains(out.String(), `"status": "passed"`) {
		t.Fatalf("after a pass = %s", out.String())
	}
}

func TestAnswerWithoutAQuizExplains(t *testing.T) {
	diff, key := agentRepo(t)
	_ = key
	var out bytes.Buffer
	// The cached entry has no Asking yet, so there's nothing to answer.
	if code := answerQuiz(&out, diff, false, []int{1, 1}); code != 1 {
		t.Fatal("expected failure")
	}
	diff.Text += "\n+changed"
	if code := answerQuiz(&out, diff, false, []int{1, 1}); code != 1 {
		t.Fatal("a changed diff should not find the old quiz")
	}
}

func TestManualQuizPrefersTheHeldPush(t *testing.T) {
	_, _ = agentRepo(t)
	dir, _ := gitx.Root()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	base := run("rev-parse", "HEAD")
	run("commit", "-am", "raise retries")
	head := run("rev-parse", "HEAD")
	refs := []quiz.Ref{{LocalRef: "refs/heads/main", LocalSHA: head, RemoteRef: "refs/heads/main", RemoteSHA: base}}

	if code := holdPush(dir, refs); code != 1 {
		t.Fatal("a push with no terminal should be held")
	}
	diff, held, err := diffForQuiz()
	if err != nil || !held {
		t.Fatalf("held=%v err=%v", held, err)
	}
	hookDiff, err := quiz.PushDiff(refs)
	if err != nil {
		t.Fatal(err)
	}
	if diff.Base != hookDiff.Base || diff.Head != hookDiff.Head || diff.Text != hookDiff.Text {
		t.Fatal("manual quiz should ask about exactly the held push")
	}
}

func TestNoQuizIsRememberedSoTheNextPushIsntHeld(t *testing.T) {
	diff, key := agentRepo(t)
	if err := quiz.StoreEntry(key, quiz.NoQuizEntry()); err != nil {
		t.Fatal(err)
	}
	entry, _, _ := quiz.LoadEntry(key)
	if !entry.Cleared() {
		t.Fatal("a no-quiz change should be cleared to push")
	}
	var out bytes.Buffer
	if code := runAgentQuiz(&out, diff, false, false, false); code != 0 || !strings.Contains(out.String(), `"status": "passed"`) {
		t.Fatalf("exit %d: %s", code, out.String())
	}
	out.Reset()
	if code := answerQuiz(&out, diff, false, []int{1}); code != 0 || !strings.Contains(out.String(), "no quiz") {
		t.Fatalf("exit %d: %s", code, out.String())
	}
}
