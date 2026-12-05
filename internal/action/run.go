package action

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/shipquiz/shipquiz/internal/config"
	"github.com/shipquiz/shipquiz/internal/gitx"
	"github.com/shipquiz/shipquiz/internal/llm"
	"github.com/shipquiz/shipquiz/internal/quiz"
)

type ghEvent struct {
	Action string `json:"action"`
	// Sender did the thing that fired the event, such as ticking a box.
	Sender struct {
		Login string `json:"login"`
	} `json:"sender"`
	PullRequest *struct {
		Number int `json:"number"`
		Base   struct {
			SHA string `json:"sha"`
		} `json:"base"`
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	} `json:"pull_request"`
	Issue *struct {
		Number int `json:"number"`
		// User opened the issue. On a pull request, that's the author.
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		PullRequest *struct {
			URL string `json:"url"`
		} `json:"pull_request"`
	} `json:"issue"`
	Comment *struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
		User struct {
			Login string `json:"login"`
		} `json:"user"`
	} `json:"comment"`
}

// Run executes the GitHub Action entrypoint. It returns a process exit code.
//
// The quiz is one comment that shipquiz rewrites in place. A pull request
// writes it. The author ticks a box (an "edited" comment event) or, on a fork
// where boxes can't be ticked, replies with numbers (a "created" event).
func Run(ctx context.Context) int {
	eventName := os.Getenv("GITHUB_EVENT_NAME")
	eventPath := os.Getenv("GITHUB_EVENT_PATH")
	token := os.Getenv("GITHUB_TOKEN")
	repo := os.Getenv("GITHUB_REPOSITORY")
	if eventPath == "" || token == "" || repo == "" {
		fmt.Fprintln(os.Stderr, "shipquiz: action-run needs GITHUB_EVENT_PATH, GITHUB_TOKEN, and GITHUB_REPOSITORY")
		return 1
	}
	data, err := os.ReadFile(eventPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: read event: %v\n", err)
		return 1
	}
	var event ghEvent
	if err := json.Unmarshal(data, &event); err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: parse event: %v\n", err)
		return 1
	}
	apiKey := strings.TrimSpace(os.Getenv("SHIPQUIZ_LLM_API_KEY"))
	if apiKey == "" {
		warnMissingKey()
		return 0
	}
	gh := &GitHub{Token: token, Repo: repo, API: os.Getenv("GITHUB_API_URL")}

	switch eventName {
	case "pull_request":
		if event.PullRequest == nil {
			fmt.Fprintln(os.Stderr, "shipquiz: pull_request payload is missing")
			return 1
		}
		s, ok := newSession(ctx, gh, repo, apiKey, event.PullRequest.Number, event.PullRequest.Base.SHA)
		if !ok {
			return 1
		}
		return s.postQuiz(event.PullRequest.Base.SHA, event.PullRequest.Head.SHA)
	case "issue_comment":
		if event.Issue == nil || event.Issue.PullRequest == nil || event.Comment == nil {
			fmt.Fprintln(os.Stderr, "shipquiz: this comment is not on a pull request")
			return 1
		}
		author := event.Issue.User.Login
		switch event.Action {
		case "edited":
			if event.Comment.User.Login != quizBot || !strings.Contains(event.Comment.Body, commentTag) {
				fmt.Println("shipquiz: an edit to someone else's comment; nothing to do")
				return 0
			}
			if !sameLogin(event.Sender.Login, author) {
				fmt.Printf("shipquiz: only the pull request author answers the quiz; ignoring a tick from %s\n", event.Sender.Login)
				return 0
			}
		case "created", "":
			if strings.Contains(event.Comment.Body, "<!-- shipquiz") {
				fmt.Fprintln(os.Stderr, "shipquiz: ignoring our own comment")
				return 0
			}
			if !sameLogin(event.Comment.User.Login, author) {
				fmt.Printf("shipquiz: only the pull request author answers the quiz; ignoring a comment from %s\n", event.Comment.User.Login)
				return 0
			}
		default:
			return 0
		}
		pr, err := gh.GetPull(ctx, event.Issue.Number)
		if err != nil {
			fmt.Fprintf(os.Stderr, "shipquiz: pull request: %v\n", err)
			return 1
		}
		s, ok := newSession(ctx, gh, repo, apiKey, event.Issue.Number, pr.Base.SHA)
		if !ok {
			return 1
		}
		if event.Action == "edited" {
			return s.onTick(event.Comment.ID, event.Comment.Body, pr)
		}
		return s.onReply(event.Comment.Body, pr)
	default:
		fmt.Fprintf(os.Stderr, "shipquiz: unsupported event %q\n", eventName)
		return 1
	}
}

// session is one run's view of a pull request's quiz.
type session struct {
	ctx    context.Context
	gh     *GitHub
	cfg    config.Config
	client llm.Client
	apiKey string
	repo   string
	pr     int
}

func newSession(ctx context.Context, gh *GitHub, repo, apiKey string, pr int, base string) (*session, bool) {
	cfg, client, ok := prepare(base, apiKey)
	if !ok {
		return nil, false
	}
	return &session{ctx: ctx, gh: gh, cfg: cfg, client: client, apiKey: apiKey, repo: repo, pr: pr}, true
}

// postQuiz writes a quiz for the pull request's current diff. A push to the
// pull request replaces the quiz in the same comment.
func (s *session) postQuiz(base, head string) int {
	commentID, _, err := s.findComment()
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: list comments: %v\n", err)
		return 1
	}
	diff, err := ensureDiff(s.pr, base, head)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: diff: %v\n", err)
		return 1
	}
	if diff.Empty() || quiz.ShouldSkip(diff.Files, s.cfg.SkipPaths) {
		if _, err := s.gh.CreateCheck(s.ctx, head, Check{Conclusion: "success", Title: "Nothing to quiz", Summary: "The diff is empty or only matches skip paths."}); err != nil {
			fmt.Fprintf(os.Stderr, "shipquiz: check: %v\n", err)
			return 1
		}
		if commentID != 0 {
			_ = s.writeComment(commentID, renderNothingToQuiz())
		}
		fmt.Println("shipquiz: skipped this diff")
		return 0
	}
	genCtx, cancel := quiz.WithTimeout(s.ctx, s.cfg.Quiz.TimeoutSeconds)
	defer cancel()
	generated, err := quiz.Generate(genCtx, s.client, s.cfg.Model, diff, s.cfg.QuestionStyle, s.cfg.Quiz.MinQuestions, s.cfg.Quiz.MaxQuestions)
	if errors.Is(err, quiz.ErrNoConfidentQuiz) {
		// Not the author's fault. Don't block the merge on a quiz we don't trust.
		if _, err := s.gh.CreateCheck(s.ctx, head, Check{Conclusion: "neutral", Title: "No quiz this time", Summary: "ShipQuiz couldn't write questions it was confident about for this change."}); err != nil {
			fmt.Fprintf(os.Stderr, "shipquiz: check: %v\n", err)
			return 1
		}
		if err := s.writeComment(commentID, renderNoQuiz()); err != nil {
			fmt.Fprintf(os.Stderr, "shipquiz: comment: %v\n", err)
			return 1
		}
		fmt.Println("shipquiz: no confident questions for this diff")
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: generate: %v\n", err)
		_, _ = s.gh.CreateCheck(s.ctx, head, Check{Conclusion: "failure", Title: "Could not generate the quiz", Summary: err.Error()})
		return 1
	}
	// Ids end up in the comment's box markers, so keep them simple.
	asking := make([]string, len(generated.Questions))
	for i := range generated.Questions {
		generated.Questions[i].ID = fmt.Sprintf("q%d", i+1)
		asking[i] = generated.Questions[i].ID
	}
	m := Marker{V: 2, PR: s.pr, HeadSHA: head, BaseSHA: base, State: stateAsking, Quiz: generated, Asking: asking}
	if code := s.ask(commentID, &m, "A quick check before this ships"); code != 0 {
		return code
	}
	fmt.Printf("shipquiz: posted %s on pull request #%d\n", quiz.CountLabel(len(asking)), s.pr)
	return 0
}

// ask starts a new round of boxes: a fresh round id on the check run, then
// the comment. Older copies of the comment stop being answerable.
func (s *session) ask(commentID int64, m *Marker, title string) int {
	m.State = stateAsking
	m.Round = newRound()
	check := Check{
		Conclusion: "action_required",
		Title:      title,
		Summary:    "Answer in the pull request conversation: tick one answer per question, then lock it in.",
	}
	if err := s.setCheck(m, check); err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: check: %v\n", err)
		return 1
	}
	blob, err := sealMarker(s.apiKey, s.repo, *m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
		return 1
	}
	if err := s.writeComment(commentID, renderAsking(blob, *m, nil, "")); err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: comment: %v\n", err)
		return 1
	}
	return 0
}

// onTick handles a box ticked in the quiz comment.
func (s *session) onTick(commentID int64, body string, pr pull) int {
	m, ok := s.openCurrent(body)
	if !ok {
		return s.startOver(pr)
	}
	t := readTicks(body)
	switch {
	case m.State == stateAsking && t.Submit:
		return s.grade(commentID, m, t.Picks)
	case m.State == stateMissed && t.Retry:
		return s.followUp(commentID, m)
	}
	fmt.Println("shipquiz: nothing to do until the last box is ticked")
	return 0
}

// onReply handles a fork-friendly reply: numbers in order, or "retry".
func (s *session) onReply(reply string, pr pull) int {
	commentID, body, err := s.findComment()
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: list comments: %v\n", err)
		return 1
	}
	if commentID == 0 {
		fmt.Println("shipquiz: no quiz on this pull request")
		return 0
	}
	if _, has := markerBlob(body); !has {
		fmt.Println("shipquiz: no quiz to answer on this pull request")
		return 0
	}
	m, ok := s.openCurrent(body)
	if !ok {
		return s.startOver(pr)
	}
	switch m.State {
	case stateAsking:
		picks, ok := parseNumberReply(reply, m.asking())
		if !ok {
			fmt.Println("shipquiz: comment does not answer the quiz")
			return 0
		}
		return s.grade(commentID, m, picks)
	case stateMissed:
		if isRetryReply(reply) {
			return s.followUp(commentID, m)
		}
	}
	fmt.Println("shipquiz: comment does not answer the quiz")
	return 0
}

// grade scores the round once every question has exactly one pick.
func (s *session) grade(commentID int64, m Marker, picks map[string][]int) int {
	asking := m.asking()
	if problem := pickProblem(asking, picks); problem != "" {
		// Same round: the ticks stay, the last box clears, and a note explains.
		blob, err := sealMarker(s.apiKey, s.repo, m)
		if err != nil {
			fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
			return 1
		}
		if err := s.writeComment(commentID, renderAsking(blob, m, picks, problem)); err != nil {
			fmt.Fprintf(os.Stderr, "shipquiz: comment: %v\n", err)
			return 1
		}
		fmt.Printf("shipquiz: %s\n", problem)
		return 0
	}
	m.Answers = mergeAnswers(m.Answers, answersFromPicks(asking, picks))
	ev := quiz.GradeChoices(m.Quiz.Questions, m.Answers)
	m.Round = newRound()
	check := Check{Text: truncateText(reviewText(m.Quiz.Questions, m.Answers))}
	if ev.Passed() {
		m.State = statePassed
		check.Conclusion, check.Title, check.Summary = "success", "Cleared to ship", ev.Tally()+". "+ev.Feedback
	} else {
		m.State = stateMissed
		check.Conclusion, check.Title = "action_required", "Not quite yet"
		check.Summary = ev.Tally() + ". Have a look at the notes below, then try fresh questions in the pull request."
	}
	if err := s.setCheck(&m, check); err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: check: %v\n", err)
		return 1
	}
	blob, err := sealMarker(s.apiKey, s.repo, m)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
		return 1
	}
	body := renderPassed(blob, m, ev)
	if !ev.Passed() {
		body = renderMissed(blob, m, ev, "")
	}
	if err := s.writeComment(commentID, body); err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: comment: %v\n", err)
		return 1
	}
	fmt.Printf("shipquiz: %s (%s)\n", m.State, ev.Tally())
	// The check carries the result. A miss isn't a broken build.
	return 0
}

// followUp swaps each missed question for a fresh one on the same idea.
func (s *session) followUp(commentID int64, m Marker) int {
	ev := quiz.GradeChoices(m.Quiz.Questions, m.Answers)
	var missed []quiz.Question
	right := map[string]bool{}
	for _, item := range ev.PerQuestion {
		right[item.ID] = item.Score >= 2
	}
	for _, q := range m.Quiz.Questions {
		if !right[q.ID] {
			missed = append(missed, q)
		}
	}
	retryLater := func(note string) int {
		blob, err := sealMarker(s.apiKey, s.repo, m)
		if err != nil {
			fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
			return 1
		}
		if err := s.writeComment(commentID, renderMissed(blob, m, ev, note)); err != nil {
			fmt.Fprintf(os.Stderr, "shipquiz: comment: %v\n", err)
			return 1
		}
		return 0
	}
	diff, err := ensureDiff(s.pr, m.BaseSHA, m.HeadSHA)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: diff: %v\n", err)
		return retryLater("Couldn't read this change just now. Tick the box to try again.")
	}
	genCtx, cancel := quiz.WithTimeout(s.ctx, s.cfg.Quiz.TimeoutSeconds)
	defer cancel()
	fresh, err := quiz.FollowUp(genCtx, s.client, s.cfg.Model, diff, missed)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: fresh questions: %v\n", err)
		return retryLater("Couldn't write fresh questions just now. Tick the box to try again.")
	}
	byID := make(map[string]quiz.Question, len(fresh))
	for _, q := range fresh {
		byID[q.ID] = q
	}
	for i, q := range m.Quiz.Questions {
		if f, ok := byID[q.ID]; ok {
			m.Quiz.Questions[i] = f
		}
	}
	m.Asking = m.Asking[:0]
	for _, q := range fresh {
		m.Asking = append(m.Asking, q.ID)
	}
	m.FollowUp = true
	if code := s.ask(commentID, &m, "Fresh questions on what you missed"); code != 0 {
		return code
	}
	fmt.Printf("shipquiz: posted %s on what was missed\n", quiz.CountLabel(len(fresh)))
	return 0
}

// openCurrent opens the comment's marker and checks it is the current round.
// Anything else (a hand-edited marker, or an older copy pasted back from the
// comment's edit history) is not answerable.
func (s *session) openCurrent(body string) (Marker, bool) {
	blob, ok := markerBlob(body)
	if !ok {
		return Marker{}, false
	}
	m, err := openMarker(s.apiKey, s.repo, s.pr, blob)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
		return Marker{}, false
	}
	run, err := s.gh.GetCheck(s.ctx, m.CheckRunID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: check: %v\n", err)
		return Marker{}, false
	}
	if run.ExternalID != m.Round {
		fmt.Fprintln(os.Stderr, "shipquiz: this copy of the quiz is out of date")
		return Marker{}, false
	}
	return m, true
}

// startOver replaces a quiz that can't be answered with a fresh one.
func (s *session) startOver(pr pull) int {
	fmt.Println("shipquiz: writing a fresh quiz")
	return s.postQuiz(pr.Base.SHA, pr.Head.SHA)
}

func (s *session) setCheck(m *Marker, check Check) error {
	check.Round = m.Round
	if m.CheckRunID == 0 {
		run, err := s.gh.CreateCheck(s.ctx, m.HeadSHA, check)
		if err != nil {
			return err
		}
		m.CheckRunID, m.CheckURL = run.ID, run.HTMLURL
		return nil
	}
	return s.gh.UpdateCheck(s.ctx, m.CheckRunID, m.HeadSHA, check)
}

// writeComment edits shipquiz's comment, or posts one when there isn't one yet.
func (s *session) writeComment(id int64, body string) error {
	if id != 0 {
		return s.gh.UpdateComment(s.ctx, id, body)
	}
	return s.gh.PostComment(s.ctx, s.pr, body)
}

// findComment returns shipquiz's comment on this pull request, if any.
func (s *session) findComment() (int64, string, error) {
	comments, err := s.gh.ListComments(s.ctx, s.pr)
	if err != nil {
		return 0, "", err
	}
	c, ok := ourComment(comments)
	if !ok {
		return 0, "", nil
	}
	return c.ID, c.Body, nil
}

// quizBot posts the quiz with the workflow's GITHUB_TOKEN. Only its comments
// carry a quiz shipquiz will grade; anyone else could post a fake marker.
const quizBot = "github-actions[bot]"

// ourComment returns the newest comment the workflow wrote. Anyone else's
// comment is ignored, even if it copies the tag, so nobody can swap in an
// easier quiz.
func ourComment(comments []comment) (comment, bool) {
	var found comment
	ok := false
	for _, c := range comments {
		if c.User.Login == quizBot && strings.Contains(c.Body, commentTag) {
			found, ok = c, true
		}
	}
	return found, ok
}

// truncateText keeps the check page under GitHub's 65,535-character limit.
func truncateText(text string) string {
	const limit = 60000
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "\n\n…"
}

// warnMissingKey tells the log the quiz was skipped. The job stays green.
func warnMissingKey() {
	const message = "shipquiz: warning: SHIPQUIZ_LLM_API_KEY is not set, so this quiz was skipped"
	fmt.Fprintln(os.Stderr, message)
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		fmt.Println("::warning::" + message)
	}
}

// prepare loads the trusted config and builds the model client.
func prepare(base, apiKey string) (config.Config, llm.Client, bool) {
	cfg, err := configForAction(base)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
		return cfg, nil, false
	}
	client, err := llm.New(cfg.Provider, cfg.BaseURL, apiKey)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
		return cfg, nil, false
	}
	return cfg, client, true
}

// configForAction reads .shipquiz.toml from the pull request's base commit,
// never from the checked-out head. The head is the pull request's own code: a
// fork could otherwise point base_url at its own server and receive the API
// key, or set skip_paths to skip its own quiz.
func configForAction(base string) (config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, err
	}
	data, err := repoConfigAt(base)
	if err != nil {
		return cfg, err
	}
	if data != nil {
		if err := config.ApplyRepoFile(&cfg, data); err != nil {
			return cfg, fmt.Errorf("read .shipquiz.toml at %s: %w", base, err)
		}
	}
	// base_url decides where the API key is sent. Only the repository secret sets it.
	cfg.BaseURL = ""
	cfg = applyActionEnv(cfg)
	logActionConfig(cfg)
	return cfg, nil
}

// repoConfigAt returns .shipquiz.toml as of commit, or nil when it has none.
func repoConfigAt(commit string) ([]byte, error) {
	commit = strings.TrimSpace(commit)
	if commit == "" {
		return nil, fmt.Errorf("no base commit to read .shipquiz.toml from")
	}
	if _, err := gitx.Output("cat-file", "-e", commit+"^{commit}"); err != nil {
		if _, err := gitx.Output("fetch", "--no-tags", "origin", commit); err != nil {
			return nil, fmt.Errorf("fetch base commit: %w", err)
		}
	}
	if _, err := gitx.Output("cat-file", "-e", commit+":.shipquiz.toml"); err != nil {
		return nil, nil
	}
	out, err := gitx.Output("show", commit+":.shipquiz.toml")
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}

// sameLogin compares GitHub logins, which are case-insensitive.
func sameLogin(a, b string) bool {
	return a != "" && strings.EqualFold(a, b)
}

// applyActionEnv overlays Action env vars on the loaded config.
func applyActionEnv(cfg config.Config) config.Config {
	if provider := strings.TrimSpace(os.Getenv("SHIPQUIZ_PROVIDER")); provider != "" {
		cfg.Provider = provider
	} else {
		fmt.Fprintf(os.Stderr, "shipquiz: SHIPQUIZ_PROVIDER is not set; using %s\n", cfg.Provider)
	}
	if model := strings.TrimSpace(os.Getenv("SHIPQUIZ_MODEL")); model != "" {
		cfg.Model = model
	} else {
		fmt.Fprintf(os.Stderr, "shipquiz: SHIPQUIZ_MODEL is not set; using %s\n", cfg.Model)
	}
	if base := strings.TrimSpace(os.Getenv("SHIPQUIZ_BASE_URL")); base != "" {
		cfg.BaseURL = base
	} else if cfg.BaseURL != "" {
		fmt.Fprintf(os.Stderr, "shipquiz: SHIPQUIZ_BASE_URL is not set; using %s\n", cfg.BaseURL)
	} else {
		fmt.Fprintln(os.Stderr, "shipquiz: SHIPQUIZ_BASE_URL is not set; using the provider default")
	}
	return cfg
}

// logActionConfig prints the provider settings the Action will call.
func logActionConfig(cfg config.Config) {
	if cfg.BaseURL != "" {
		fmt.Fprintf(os.Stderr, "shipquiz: using provider=%s model=%s base_url=%s\n", cfg.Provider, cfg.Model, cfg.BaseURL)
		return
	}
	fmt.Fprintf(os.Stderr, "shipquiz: using provider=%s model=%s\n", cfg.Provider, cfg.Model)
}

func ensureDiff(number int, base, head string) (quiz.Diff, error) {
	if diff, err := quiz.RangeDiff(base, head); err == nil {
		return diff, nil
	}
	if _, err := gitx.Output("fetch", "--no-tags", "origin", fmt.Sprintf("+pull/%d/head:refs/shipquiz/pr", number)); err != nil {
		return quiz.Diff{}, err
	}
	if _, err := gitx.Output("cat-file", "-e", base+"^{commit}"); err != nil {
		_, _ = gitx.Output("fetch", "--no-tags", "origin", base)
	}
	target := head
	if _, err := gitx.Output("cat-file", "-e", head+"^{commit}"); err != nil {
		target = "refs/shipquiz/pr"
	}
	return quiz.RangeDiff(base, target)
}
