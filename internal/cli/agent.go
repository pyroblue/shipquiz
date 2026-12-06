package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/shipquiz/shipquiz/internal/config"
	"github.com/shipquiz/shipquiz/internal/gitx"
	"github.com/shipquiz/shipquiz/internal/llm"
	"github.com/shipquiz/shipquiz/internal/quiz"
	"github.com/shipquiz/shipquiz/internal/ui"
)

// Agents can't hand the developer a terminal, so the quiz is split in two:
//
//	shipquiz quiz --json      questions only, no answer key
//	shipquiz answer 2,1       grade the developer's picks locally
//
// The agent asks the developer in chat between the two. The answer key stays
// in the local cache and never goes through the agent's conversation.

// agentQuiz is what `shipquiz quiz --json` prints.
type agentQuiz struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	// Title says what's being asked and why, so the developer knows these
	// questions come from ShipQuiz and not from the agent.
	Title        string          `json:"title,omitempty"`
	Size         string          `json:"size,omitempty"`
	Summary      string          `json:"summary,omitempty"`
	Round        string          `json:"round,omitempty"`
	Questions    []agentQuestion `json:"questions,omitempty"`
	AnswerWith   string          `json:"answer_with,omitempty"`
	Instructions string          `json:"instructions,omitempty"`
}

type agentQuestion struct {
	Number   int      `json:"number"`
	ID       string   `json:"id"`
	Question string   `json:"question"`
	Choices  []string `json:"choices"`
	// Header and Prompt are ready to drop into a multiple-choice tool. Header
	// fits a 12-character chip; Prompt names ShipQuiz on every question,
	// since a dialog may show one question at a time.
	Header string `json:"header"`
	Prompt string `json:"prompt"`
}

const agentInstructions = "Tell the developer these are ShipQuiz questions: show the title first. " +
	"Then ask each question with its three numbered choices, exactly as written. " +
	"In a multiple-choice tool, use each question's header and prompt as given, and the choices as the options. " +
	"Ask them to pick 1, 2, or 3 for each, or ? if they're not sure. " +
	"Don't answer for them, hint, or read the code to work it out. " +
	"Then run `shipquiz answer` with their picks in question order, like `shipquiz answer 2,1`."

func runAgentQuiz(out io.Writer, diff quiz.Diff, held, again, retry bool) int {
	root, _ := gitx.Root()
	cfg, err := config.LoadForRepo(root)
	if err != nil {
		return fail(err)
	}
	if diff.Empty() {
		return printAgent(out, agentQuiz{Status: "nothing", Message: "Nothing to quiz. There are no changes to push."})
	}
	if quiz.ShouldSkip(diff.Files, cfg.SkipPaths) {
		return printAgent(out, agentQuiz{Status: "skipped", Message: "No quiz needed. Only lockfiles or skip_paths changed."})
	}

	key := quiz.Key(diff.Base, diff.Head, diff.Text, cfg.Model, cfg.QuestionStyle)
	entry, hit, err := quiz.LoadEntry(key)
	if err != nil {
		return fail(err)
	}
	ready := hit && quiz.MultipleChoiceReady(entry.Generated)
	if hit && entry.Cleared() && !again && !retry {
		return printAgent(out, agentQuiz{Status: "passed", Message: "This change already passed. Push whenever you're ready."})
	}

	if retry {
		if !ready || len(entry.Answers) == 0 {
			return fail(errors.New("there are no answers to retry yet. Run shipquiz quiz --json first"))
		}
		missed := missedQuestions(entry.Generated.Questions, quiz.GradeChoices(entry.Generated.Questions, entry.Answers))
		if len(missed) == 0 {
			return printAgent(out, agentQuiz{Status: "passed", Message: "Nothing was missed. Push whenever you're ready."})
		}
		var followUps []quiz.Question
		err := modelCall(cfg, "writing fresh questions", func(ctx context.Context, client llm.Client) error {
			var err error
			followUps, err = quiz.FollowUp(ctx, client, cfg.Model, diff, missed)
			return err
		})
		if err != nil {
			if errors.Is(err, quiz.ErrNoConfidentQuiz) {
				return fail(errors.New("couldn't write fresh questions I'm confident about. Try again, or start over with shipquiz quiz --json --again"))
			}
			return fail(err)
		}
		entry.Generated.Questions = replaceQuestions(entry.Generated.Questions, followUps)
		entry.Asking = questionIDs(followUps)
		storeQuiz(key, entry)
		return printAgent(out, agentQuestions(entry.Generated, followUps, "fresh"))
	}

	generated := entry.Generated
	if !ready || again {
		var genErr error
		err := modelCall(cfg, "generating questions", func(ctx context.Context, client llm.Client) error {
			generated, genErr = quiz.Generate(ctx, client, cfg.Model, diff, cfg.QuestionStyle, cfg.Quiz.MinQuestions, cfg.Quiz.MaxQuestions)
			return genErr
		})
		switch {
		case errors.Is(err, quiz.ErrNoConfidentQuiz):
			// The push goes ahead, so the hook mustn't hold it again.
			storeQuiz(key, quiz.NoQuizEntry())
			if held {
				quiz.ClearHeldPush(root)
			}
			return printAgent(out, agentQuiz{Status: "skipped", Message: "Couldn't write questions I'm confident about for this change, so no quiz this time. Push whenever you're ready."})
		case errors.Is(err, errNoKey):
			return fail(errors.New("no API key. The developer needs to run shipquiz setup in a terminal"))
		case err != nil:
			return fail(err)
		}
	}
	entry = quiz.Entry{Generated: generated, Asking: questionIDs(generated.Questions)}
	storeQuiz(key, entry)
	return printAgent(out, agentQuestions(generated, generated.Questions, "quiz"))
}

func agentQuestions(generated quiz.Generated, questions []quiz.Question, round string) agentQuiz {
	q := agentQuiz{
		Status:       "asking",
		Round:        round,
		AnswerWith:   "shipquiz answer " + examplePicks(len(questions)),
		Instructions: agentInstructions,
	}
	if round == "quiz" {
		q.Size = quiz.SizeLabel(generated.Size)
		q.Summary = generated.Summary
		q.Title = "🚢 Answer these ShipQuiz questions before this change ships."
		if len(questions) == 1 {
			q.Title = "🚢 Answer this ShipQuiz question before this change ships."
		}
	} else {
		q.Message = "Fresh questions on what was missed. Earlier right answers still count."
		q.Title = "🚢 ShipQuiz: another go at what you missed."
	}
	for i, question := range questions {
		q.Questions = append(q.Questions, agentQuestion{
			Number:   i + 1,
			ID:       question.ID,
			Question: question.Question,
			Choices:  question.Choices,
			Header:   fmt.Sprintf("ShipQuiz %d/%d", i+1, len(questions)),
			Prompt:   agentPrompt(q.Title, question.Question, i+1, len(questions)),
		})
	}
	return q
}

// agentPrompt is the question as a dialog shows it. The first one carries the
// title, then a blank line so it breaks in markdown and plain text alike; the rest still say ShipQuiz, in case they're shown on their own.
func agentPrompt(title, question string, n, total int) string {
	place := fmt.Sprintf("Q%d of %d: ", n, total)
	if total == 1 {
		place = ""
	}
	if n == 1 {
		return title + "\n\n" + place + question
	}
	return "🚢 ShipQuiz " + place + question
}

// examplePicks shows the answer format with placeholders, never real answers.
func examplePicks(n int) string {
	picks := make([]string, n)
	for i := range picks {
		picks[i] = "<pick>"
	}
	return strings.Join(picks, ",")
}

func printAgent(out io.Writer, q agentQuiz) int {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(q); err != nil {
		return fail(err)
	}
	return 0
}

func cmdAnswer(args []string) int {
	if !gitx.Inside() {
		fmt.Fprintln(os.Stderr, "shipquiz: run this inside a git repository")
		return 1
	}
	picks, err := parsePicks(strings.Join(args, " "))
	if err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
		fmt.Fprintln(os.Stderr, "usage: shipquiz answer 2,1,3   (one pick per question, ? if not sure)")
		return 1
	}
	diff, held, err := diffForQuiz()
	if err != nil {
		return fail(err)
	}
	return answerQuiz(os.Stdout, diff, held, picks)
}

func answerQuiz(out io.Writer, diff quiz.Diff, held bool, picks []int) int {
	root, _ := gitx.Root()
	cfg, err := config.LoadForRepo(root)
	if err != nil {
		return fail(err)
	}
	key := quiz.Key(diff.Base, diff.Head, diff.Text, cfg.Model, cfg.QuestionStyle)
	entry, hit, err := quiz.LoadEntry(key)
	if err != nil {
		return fail(err)
	}
	if hit && entry.NoQuiz {
		fmt.Fprintln(out, "There's no quiz for this change. Push whenever you're ready.")
		return 0
	}
	if !hit || !quiz.MultipleChoiceReady(entry.Generated) {
		return fail(errors.New("no quiz is waiting for this change. If the code changed since the questions were asked, run shipquiz quiz --json again"))
	}
	if entry.Passed && len(entry.Asking) == 0 {
		fmt.Fprintln(out, "This change already passed. Push whenever you're ready.")
		return 0
	}
	if len(entry.Asking) == 0 && len(entry.Answers) == 0 {
		return fail(errors.New("no questions are out for this change yet. Run shipquiz quiz --json first"))
	}
	if len(entry.Asking) == 0 {
		return fail(errors.New("these answers are already in. Run shipquiz quiz --json --retry for fresh questions on what was missed"))
	}
	asked := questionsByID(entry.Generated.Questions, entry.Asking)
	if len(picks) != len(asked) {
		return fail(fmt.Errorf("expected %s, got %d", pickCount(len(asked)), len(picks)))
	}
	answers := make([]quiz.Answer, len(asked))
	for i, question := range asked {
		answers[i] = quiz.Answer{ID: question.ID, Choice: picks[i]}
	}
	entry.Answers = mergeAnswers(entry.Answers, answers)
	entry.Asking = nil
	ev := quiz.GradeChoices(entry.Generated.Questions, entry.Answers)
	entry.Passed = ev.Passed()
	entry.Score = ev.Score
	storeQuiz(key, entry)

	if !ev.Passed() {
		ui.PrintReview(out, asked, answers)
	}
	if ev.Passed() {
		if held {
			quiz.ClearHeldPush(root)
		}
		fmt.Fprintln(out, agentPassLine(ev.Tally()))
		fmt.Fprintln(out, "\nPush again whenever you're ready. This change won't be asked again.")
		return 0
	}
	ui.PrintResult(out, ev)
	fmt.Fprintln(out, "\nWhat's next is the developer's call:")
	fmt.Fprintln(out, "  shipquiz quiz --json --retry   fresh questions on what was missed")
	fmt.Fprintln(out, "  shipquiz quiz --json --again   start over with a new quiz")
	fmt.Fprintln(out, "  git push --no-verify           push anyway, only if the developer asks")
	return 1
}

// parsePicks reads "2,1,3", "2 1 3", or "213". 1–3 pick a choice; ? means not sure.
func parsePicks(raw string) ([]int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("no picks given")
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	if len(fields) == 1 && len(fields[0]) > 1 {
		fields = strings.Split(fields[0], "")
	}
	picks := make([]int, 0, len(fields))
	for _, field := range fields {
		switch field {
		case "1", "2", "3":
			picks = append(picks, int(field[0]-'0'))
		case "?":
			picks = append(picks, 0)
		default:
			return nil, fmt.Errorf("%q isn't a pick. Use 1, 2, 3, or ?", field)
		}
	}
	return picks, nil
}

func pickCount(n int) string {
	if n == 1 {
		return "1 pick"
	}
	return fmt.Sprintf("%d picks", n)
}

func questionIDs(questions []quiz.Question) []string {
	ids := make([]string, len(questions))
	for i, q := range questions {
		ids[i] = q.ID
	}
	return ids
}

// questionsByID returns the questions named in ids, in quiz order.
func questionsByID(questions []quiz.Question, ids []string) []quiz.Question {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	var out []quiz.Question
	for _, q := range questions {
		if want[q.ID] {
			out = append(out, q)
		}
	}
	return out
}

// agentPassLine is the headline an agent relays when the developer passes.
func agentPassLine(tally string) string {
	return fmt.Sprintf("🚢 ✅ 🎉  Cleared to ship! %s. You and this change are on the same page.", tally)
}
