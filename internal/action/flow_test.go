package action

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/shipquiz/shipquiz/internal/quiz"
)

// These tests drive Run the way the workflow does: a real git repo, a fake
// GitHub API, and a fake model, with the author ticking boxes in between.

const (
	rightTimeout = "It warns and lets the push through"
	rightAuthor  = "Only the pull request author"
	rightFresh   = "From the base branch, not the PR"
	wrongAuthor  = "Any reviewer"
)

// fakeModel answers the three prompts shipquiz sends.
// The blind check picks the choices in right.
func fakeModel(t *testing.T, right map[string]bool) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		user := req.Messages[len(req.Messages)-1].Content
		var out any
		switch {
		case strings.Contains(user, "Answer each multiple-choice question about this diff"):
			var qs []blindQ
			_ = json.Unmarshal([]byte(between(user, "Questions:\n", "\n\nDiff:")), &qs)
			type a struct {
				ID     string `json:"id"`
				Choice int    `json:"choice"`
			}
			var answers []a
			for _, q := range qs {
				pick := 0
				for number, c := range q.Choices {
					if right[c] {
						pick = int(number[0] - '0')
					}
				}
				answers = append(answers, a{q.ID, pick})
			}
			out = map[string]any{"answers": answers}
		case strings.Contains(user, "The author missed the questions below"):
			var missed []verifyQ
			_ = json.Unmarshal([]byte(between(user, "Missed questions:\n", "\n\nDiff:")), &missed)
			var qs []map[string]any
			for _, m := range missed {
				qs = append(qs, map[string]any{
					"id": m.ID, "question": "A fork edits .shipquiz.toml in its PR. Where does the Action read config from?",
					"choices":        []string{"From the PR's checked-out files", rightFresh, "From the workflow file only"},
					"correct_choice": 2, "explanation": "The base commit is trusted; the PR head isn't.",
					"choice_notes": []string{"That's what's checked out, but it's the PR's own code.", "", "The workflow sets env, but repo settings still apply."},
				})
			}
			out = map[string]any{"questions": qs}
		default:
			out = map[string]any{
				"size": "small", "summary": "This change touches the hook timeout and who can answer in CI.",
				"questions": []map[string]any{
					{"id": "q1", "question": "Say the model is slow and the timeout passes during a push. What happens?",
						"choices":        []string{"It waits however long it takes", rightTimeout, "It fails the push"},
						"correct_choice": 2, "explanation": "A slow provider shouldn't block you.",
						"choice_notes": []string{"Waiting feels safe, but a hung provider blocks forever.", "", "Failing closed is common, but this fails open."}},
					{"id": "q2", "question": "Someone other than the author replies on the PR. Who can answer now?",
						"choices":        []string{rightAuthor, wrongAuthor, "Anyone with write access"},
						"correct_choice": 1, "explanation": "The Action ignores replies from anyone but the author.",
						"choice_notes": []string{"", "Reviewers feel trusted, but they could pass it for the author.", "Write access isn't the author."}},
				},
			}
		}
		content, _ := json.Marshal(out)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": string(content)}}}})
	}))
}

// blindQ is a question as the blind check sees it: choices keyed "1"–"3".
type blindQ struct {
	ID      string            `json:"id"`
	Choices map[string]string `json:"choices"`
}

type verifyQ struct {
	ID      string   `json:"id"`
	Choices []string `json:"choices"`
}

func between(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	s = s[i+len(start):]
	if j := strings.Index(s, end); j >= 0 {
		return s[:j]
	}
	return s
}

// fakeGitHub keeps comments and check runs for one pull request.
type fakeGitHub struct {
	mu       sync.Mutex
	base     string
	head     string
	comments []comment
	checks   map[int64]*fakeCheck
	nextID   int64
}

type fakeCheck struct {
	HeadSHA    string
	Conclusion string
	Title      string
	Summary    string
	Text       string
	Round      string
}

func (f *fakeGitHub) server(t *testing.T) *httptest.Server {
	commentPath := regexp.MustCompile(`^/repos/o/r/issues/comments/(\d+)$`)
	checkPath := regexp.MustCompile(`^/repos/o/r/check-runs/(\d+)$`)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		var in checkRequest
		_ = json.Unmarshal(raw, &in)
		id := func(re *regexp.Regexp) int64 {
			n, _ := strconv.ParseInt(re.FindStringSubmatch(r.URL.Path)[1], 10, 64)
			return n
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/issues/7/comments":
			_ = json.NewEncoder(w).Encode(f.comments)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/issues/7/comments":
			var body map[string]string
			_ = json.Unmarshal(raw, &body)
			f.nextID++
			c := comment{ID: f.nextID, Body: body["body"]}
			c.User.Login = quizBot
			f.comments = append(f.comments, c)
		case r.Method == http.MethodPatch && commentPath.MatchString(r.URL.Path):
			var body map[string]string
			_ = json.Unmarshal(raw, &body)
			for i := range f.comments {
				if f.comments[i].ID == id(commentPath) {
					f.comments[i].Body = body["body"]
				}
			}
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/pulls/7":
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 7, "base": map[string]string{"sha": f.base}, "head": map[string]string{"sha": f.head}})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/check-runs":
			f.nextID++
			f.checks[f.nextID] = &fakeCheck{in.HeadSHA, in.Conclusion, in.Output.Title, in.Output.Summary, in.Output.Text, in.ExternalID}
			_ = json.NewEncoder(w).Encode(checkRun{ID: f.nextID, HTMLURL: fmt.Sprintf("https://github.test/o/r/runs/%d", f.nextID), ExternalID: in.ExternalID})
		case r.Method == http.MethodPatch && checkPath.MatchString(r.URL.Path):
			f.checks[id(checkPath)] = &fakeCheck{in.HeadSHA, in.Conclusion, in.Output.Title, in.Output.Summary, in.Output.Text, in.ExternalID}
		case r.Method == http.MethodGet && checkPath.MatchString(r.URL.Path):
			c := f.checks[id(checkPath)]
			_ = json.NewEncoder(w).Encode(checkRun{ID: id(checkPath), ExternalID: c.Round})
		default:
			t.Errorf("unexpected GitHub call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func (f *fakeGitHub) quizComment(t *testing.T) comment {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.comments) != 1 {
		t.Fatalf("want exactly one shipquiz comment, have %d", len(f.comments))
	}
	return f.comments[0]
}

func (f *fakeGitHub) latestCheck() *fakeCheck {
	f.mu.Lock()
	defer f.mu.Unlock()
	var newest int64
	for id := range f.checks {
		if id > newest {
			newest = id
		}
	}
	return f.checks[newest]
}

type flow struct {
	t  *testing.T
	gh *fakeGitHub
}

func newFlow(t *testing.T) *flow {
	return newFlowWith(t, "", map[string]bool{rightTimeout: true, rightAuthor: true, rightFresh: true})
}

// newFlowWith sets the base branch's .shipquiz.toml and the blind check's picks.
func newFlowWith(t *testing.T, toml string, right map[string]bool) *flow {
	base := prRepo(t, toml)
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	gh := &fakeGitHub{base: base, head: strings.TrimSpace(string(out)), checks: map[int64]*fakeCheck{}}
	api := gh.server(t)
	t.Cleanup(api.Close)
	model := fakeModel(t, right)
	t.Cleanup(model.Close)
	t.Setenv("GITHUB_API_URL", api.URL)
	t.Setenv("GITHUB_TOKEN", "token")
	t.Setenv("GITHUB_REPOSITORY", "o/r")
	t.Setenv("SHIPQUIZ_LLM_API_KEY", "secret")
	t.Setenv("SHIPQUIZ_PROVIDER", "openai")
	t.Setenv("SHIPQUIZ_MODEL", "fake")
	t.Setenv("SHIPQUIZ_BASE_URL", model.URL)
	return &flow{t: t, gh: gh}
}

func (f *flow) run(name string, event map[string]any) int {
	f.t.Helper()
	raw, _ := json.Marshal(event)
	path := filepath.Join(f.t.TempDir(), "event.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		f.t.Fatal(err)
	}
	f.t.Setenv("GITHUB_EVENT_NAME", name)
	f.t.Setenv("GITHUB_EVENT_PATH", path)
	stdout := captureFile(f.t, &os.Stdout)
	stderr := captureFile(f.t, &os.Stderr)
	code := Run(context.Background())
	stdout.stop()
	stderr.stop()
	return code
}

func (f *flow) open() {
	f.t.Helper()
	if code := f.run("pull_request", map[string]any{"pull_request": map[string]any{
		"number": 7, "base": map[string]string{"sha": f.gh.base}, "head": map[string]string{"sha": f.gh.head},
	}}); code != 0 {
		f.t.Fatalf("pull_request exit = %d", code)
	}
}

// edit sends the event GitHub fires when someone ticks a box in our comment,
// and reports whether shipquiz rewrote the comment. When it didn't, the saved
// comment is the ticked one, as on GitHub.
func (f *flow) edit(sender, body string) (rewritten bool) {
	f.t.Helper()
	c := f.gh.quizComment(f.t)
	if code := f.run("issue_comment", map[string]any{
		"action":  "edited",
		"sender":  map[string]string{"login": sender},
		"issue":   map[string]any{"number": 7, "user": map[string]string{"login": "author"}, "pull_request": map[string]string{"url": "x"}},
		"comment": map[string]any{"id": c.ID, "body": body, "user": map[string]string{"login": quizBot}},
	}); code != 0 {
		f.t.Fatalf("edited exit = %d", code)
	}
	f.gh.mu.Lock()
	defer f.gh.mu.Unlock()
	if f.gh.comments[0].Body == c.Body {
		f.gh.comments[0].Body = body
		return false
	}
	return true
}

func (f *flow) reply(login, text string) {
	f.t.Helper()
	if code := f.run("issue_comment", map[string]any{
		"action":  "created",
		"sender":  map[string]string{"login": login},
		"issue":   map[string]any{"number": 7, "user": map[string]string{"login": "author"}, "pull_request": map[string]string{"url": "x"}},
		"comment": map[string]any{"id": 999, "body": text, "user": map[string]string{"login": login}},
	}); code != 0 {
		f.t.Fatalf("created exit = %d", code)
	}
}

// tick checks the box whose line holds text (a choice, or a box label).
func tick(t *testing.T, body string, texts ...string) string {
	t.Helper()
	lines := strings.Split(body, "\n")
	for _, text := range texts {
		found := false
		for i, line := range lines {
			if strings.HasPrefix(line, "- [ ] ") && strings.Contains(line, text) && strings.Contains(line, "<!-- sq:") {
				lines[i] = "- [x] " + strings.TrimPrefix(line, "- [ ] ")
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("no box for %q in:\n%s", text, body)
		}
	}
	return strings.Join(lines, "\n")
}

func mustContain(t *testing.T, s string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in:\n%s", want, s)
		}
	}
}

func TestTickThroughAMissAndAPass(t *testing.T) {
	f := newFlow(t)
	f.open()

	first := f.gh.quizComment(t).Body
	mustContain(t, first, "## "+headingQuiz, "**Small change** · 2 questions", "- [ ] "+submitLabel, "Reply with your picks in order")
	if strings.Contains(first, "A slow provider shouldn't block you.") || strings.Contains(first, "correct_choice") {
		t.Fatalf("the comment shows the answer key:\n%s", first)
	}
	if c := f.gh.latestCheck(); c.Conclusion != "action_required" || c.Round == "" {
		t.Fatalf("check = %#v", c)
	}

	// Ticking answers alone does nothing; only "lock it in" grades.
	ticked := tick(t, first, rightTimeout)
	if f.edit("author", ticked) {
		t.Fatalf("a tick without lock-in rewrote the comment:\n%s", f.gh.quizComment(t).Body)
	}

	f.edit("author", tick(t, ticked, wrongAuthor, submitLabel))
	missed := f.gh.quizComment(t).Body
	mustContain(t, missed, headingMissed, "**1 of 2 · one to revisit**", "[See what you missed](https://github.test/", "### Q2", "- [ ] "+wrongAuthor, "- [ ] "+submitLabel)
	mustContain(t, missed, "### Q1 ✅", "✅ "+rightTimeout)
	if strings.Contains(missed, "<!-- sq:q1:") || strings.Contains(missed, "- [x]") {
		t.Fatalf("only the missed question should have boxes, unticked:\n%s", missed)
	}
	if strings.Contains(missed, "The Action ignores replies") {
		t.Fatalf("explanations belong on the check page, not the thread:\n%s", missed)
	}
	check := f.gh.latestCheck()
	if check.Conclusion != "action_required" || check.Title != "Not quite yet" {
		t.Fatalf("check = %#v", check)
	}
	mustContain(t, check.Text, "### ✓ Q1", "### ✗ Q2", " · "+wrongAuthor+"\n\n_Reviewers feel trusted", "**Answer:** ", " · "+rightAuthor)
	mustContain(t, check.Text, "**You picked:** ")

	// Missing it again keeps asking it, with no model call in between.
	f.edit("author", tick(t, missed, wrongAuthor, submitLabel))
	again := f.gh.quizComment(t).Body
	mustContain(t, again, headingMissed, "**1 of 2 · one to revisit**", "### Q2")

	f.edit("author", tick(t, again, rightAuthor, submitLabel))
	passed := f.gh.quizComment(t).Body
	mustContain(t, passed, headingPassed, "**2 of 2**", "[Details on the check]")
	if c := f.gh.latestCheck(); c.Conclusion != "success" || c.Title != "Cleared to ship" {
		t.Fatalf("check = %#v", c)
	}
}

// Green means the author passed a quiz, so no quiz must never be green.
func TestNoQuestionsSurvivingIsNeutral(t *testing.T) {
	f := newFlowWith(t, "", map[string]bool{"It fails the push": true, wrongAuthor: true})
	f.open()
	check := f.gh.latestCheck()
	if check.Conclusion != "neutral" || check.Title != "Not quizzed: no questions survived validation" {
		t.Fatalf("check = %+v", check)
	}
	mustContain(t, check.Summary, "The author did not take a quiz.")
	mustContain(t, f.gh.quizComment(t).Body, headingNoQuiz, "the author wasn't quizzed")
}

func TestNothingToQuizIsNeutral(t *testing.T) {
	f := newFlowWith(t, "skip_paths = [\"**\"]\n", nil)
	f.open()
	check := f.gh.latestCheck()
	if check.Conclusion != "neutral" || check.Title != "Not quizzed: nothing to quiz" {
		t.Fatalf("check = %+v", check)
	}
	mustContain(t, check.Summary, "The author did not take a quiz.")
}

func TestTwoPicksGetANoteAndKeepTheTicks(t *testing.T) {
	f := newFlow(t)
	f.open()
	first := f.gh.quizComment(t).Body

	f.edit("author", tick(t, first, rightTimeout, rightAuthor, wrongAuthor, submitLabel))
	got := f.gh.quizComment(t).Body
	mustContain(t, got, "> **Almost.** Q2 has 2 picks.", "- [x] "+rightTimeout, "- [x] "+rightAuthor, "- [ ] "+submitLabel)
	if c := f.gh.latestCheck(); c.Conclusion != "action_required" || c.Title != "A quick check before this ships" {
		t.Fatalf("a bad submit changed the check: %#v", c)
	}

	// The same round is still answerable once it's fixed.
	fixed := strings.Replace(got, "- [x] "+wrongAuthor, "- [ ] "+wrongAuthor, 1)
	f.edit("author", tick(t, fixed, submitLabel))
	mustContain(t, f.gh.quizComment(t).Body, headingPassed)
}

func TestAnOldCopyOfTheQuizCantBeReplayed(t *testing.T) {
	f := newFlow(t)
	f.open()
	first := f.gh.quizComment(t).Body
	f.edit("author", tick(t, first, rightTimeout, wrongAuthor, submitLabel))
	mustContain(t, f.gh.quizComment(t).Body, headingMissed)

	// Paste the first round back from the edit history, now knowing the answers.
	f.edit("author", tick(t, first, rightTimeout, rightAuthor, submitLabel))
	got := f.gh.quizComment(t).Body
	if strings.Contains(got, headingPassed) {
		t.Fatal("a replayed quiz passed")
	}
	mustContain(t, got, "- [ ] "+submitLabel) // a fresh quiz, nothing ticked
	if c := f.gh.latestCheck(); c.Conclusion == "success" {
		t.Fatalf("check = %#v", c)
	}
}

func TestAHandEditedMarkerIsReplaced(t *testing.T) {
	f := newFlow(t)
	f.open()
	first := f.gh.quizComment(t).Body
	blob, _ := markerBlob(first)
	tampered := strings.Replace(first, blob, blob[:len(blob)-4]+"AAAA", 1)
	f.edit("author", tick(t, tampered, rightTimeout, rightAuthor, submitLabel))
	if strings.Contains(f.gh.quizComment(t).Body, headingPassed) {
		t.Fatal("a tampered quiz passed")
	}
}

func TestSomeoneElsesTicksAreIgnored(t *testing.T) {
	f := newFlow(t)
	f.open()
	first := f.gh.quizComment(t).Body
	if f.edit("reviewer", tick(t, first, rightTimeout, rightAuthor, submitLabel)) {
		t.Fatalf("a reviewer's ticks graded the quiz:\n%s", f.gh.quizComment(t).Body)
	}
}

func TestForkAuthorsCanReplyWithNumbers(t *testing.T) {
	f := newFlow(t)
	f.open()
	first := f.gh.quizComment(t).Body
	pick := func(body, text string) int {
		re := regexp.MustCompile(`- \[ \] ` + regexp.QuoteMeta(text) + ` <!-- sq:q\d:(\d) -->`)
		m := re.FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("no choice %q", text)
		}
		n, _ := strconv.Atoi(m[1])
		return n
	}

	f.reply("reviewer", fmt.Sprintf("%d, %d", pick(first, rightTimeout), pick(first, rightAuthor)))
	if f.gh.quizComment(t).Body != first {
		t.Fatal("a reviewer's reply graded the quiz")
	}

	f.reply("author", fmt.Sprintf("%d, %d", pick(first, rightTimeout), pick(first, wrongAuthor)))
	mustContain(t, f.gh.quizComment(t).Body, headingMissed)

	missed := f.gh.quizComment(t).Body
	mustContain(t, missed, "### Q2", "Reply with your picks for the open questions")
	f.reply("author", strconv.Itoa(pick(missed, rightAuthor)))
	mustContain(t, f.gh.quizComment(t).Body, headingPassed)
}

func TestANewPushReplacesTheQuizInPlace(t *testing.T) {
	f := newFlow(t)
	f.open()
	f.open()
	f.gh.quizComment(t) // still exactly one comment
}

// A comment from before this change still shows the "try fresh questions"
// box after a miss. Ticking it now asks the missed question again.
func TestAnOlderMissedCommentAsksTheMissedQuestionAgain(t *testing.T) {
	f := newFlow(t)
	f.open()
	first := f.gh.quizComment(t).Body
	blob, _ := markerBlob(first)
	m, err := openMarker("secret", "o/r", 7, blob)
	if err != nil {
		t.Fatal(err)
	}
	m.State = stateMissed
	m.Answers = nil
	for _, q := range m.Quiz.Questions {
		choice := q.CorrectChoice
		if q.ID == "q2" {
			choice = q.CorrectChoice%3 + 1
		}
		m.Answers = append(m.Answers, quiz.Answer{ID: q.ID, Choice: choice})
	}
	old, err := sealMarker("secret", "o/r", m)
	if err != nil {
		t.Fatal(err)
	}
	body := commentTag + markerPrefix + old + " -->\n\n## " + headingMissed + "\n\n- [x] " + retryLabel + " <!-- sq:retry -->\n"
	f.edit("author", body)
	again := f.gh.quizComment(t).Body
	mustContain(t, again, "## "+headingMissed, "### Q2", "- [ ] "+rightAuthor, "- [ ] "+submitLabel)
	if strings.Contains(again, "<!-- sq:q1:") {
		t.Fatalf("asked a question that was already right:\n%s", again)
	}
}
