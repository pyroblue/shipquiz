package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/shipquiz/shipquiz/internal/config"
	"github.com/shipquiz/shipquiz/internal/gitx"
	"github.com/shipquiz/shipquiz/internal/keychain"
	"github.com/shipquiz/shipquiz/internal/llm"
	"github.com/shipquiz/shipquiz/internal/quiz"
	"github.com/shipquiz/shipquiz/internal/ui"
)

// quizRun is one quiz in the terminal, from the hook or `shipquiz quiz`.
type quizRun struct {
	diff       quiz.Diff
	hook       bool
	cachedOnly bool
	again      bool
	// refs is the push the hook is checking. It's saved when there's no
	// terminal to ask in, so `shipquiz quiz` can ask about it instead.
	refs []quiz.Ref
	// held is true when diff is a push the hook held earlier.
	held bool
}

func runQuiz(run quizRun) int {
	diff, hook, cachedOnly, again := run.diff, run.hook, run.cachedOnly, run.again
	root, _ := gitx.Root()
	cfg, err := config.LoadForRepo(root)
	if err != nil {
		return fail(err)
	}
	if hook && !cfg.Hooks.PrePush {
		fmt.Fprintln(os.Stderr, "shipquiz: skipped (hooks.pre_push is false)")
		return 0
	}
	if diff.Empty() {
		fmt.Fprintln(os.Stderr, "shipquiz: nothing to quiz")
		return 0
	}
	if quiz.ShouldSkip(diff.Files, cfg.SkipPaths) {
		fmt.Fprintln(os.Stderr, "shipquiz: skipped (lockfiles or skip_paths only)")
		return 0
	}

	con := openConsole()
	defer con.close()

	key := quiz.Key(diff.Base, diff.Head, diff.Text, cfg.Model, cfg.QuestionStyle)
	entry, hit, err := quiz.LoadEntry(key)
	if err != nil {
		return fail(err)
	}
	if hit && entry.Cleared() && !again {
		fmt.Fprintln(os.Stderr, "shipquiz: this diff already passed")
		if hook {
			quiz.ClearHeldPush(root)
		}
		return 0
	}
	// cleared forgets a held push once this quiz lets it through.
	cleared := func() {
		if hook || run.held {
			quiz.ClearHeldPush(root)
		}
	}

	if !con.interactive() {
		if hook {
			return holdPush(root, run.refs)
		}
		fmt.Fprintln(os.Stderr, "shipquiz: there's no terminal here to ask questions in.")
		fmt.Fprintln(os.Stderr, "  Run shipquiz quiz in a terminal, or, from an agent, shipquiz quiz --json and then shipquiz answer.")
		return 1
	}

	var generated quiz.Generated
	if hit && !again && quiz.MultipleChoiceReady(entry.Generated) {
		generated = entry.Generated
		fmt.Fprintln(os.Stderr, "shipquiz: using cached questions")
	} else if cachedOnly {
		fmt.Fprintln(os.Stderr, "shipquiz: no cached quiz for this diff")
		return 1
	} else {
		next, code, ok := generateQuiz(cfg, diff, hook, con, func() {
			// No quiz means the push goes ahead, now and next time.
			storeQuiz(key, quiz.NoQuizEntry())
			cleared()
		})
		if !ok {
			return code
		}
		generated = next
		entry = quiz.Entry{Generated: generated}
		storeQuiz(key, entry)
	}

	ui.PrintIntro(con.out, generated)
	answers, code, ok := readChoices(con, hook, generated.Questions)
	if !ok {
		return code
	}
	// asked is what this round put on screen, so the review covers only that.
	asked := generated.Questions

	for {
		ev := quiz.GradeChoices(generated.Questions, answers)
		entry.Generated = generated
		entry.Passed = ev.Passed()
		entry.Score = ev.Score
		storeQuiz(key, entry)
		if !ev.Passed() {
			ui.PrintReview(con.out, asked, answers)
		}
		ui.PrintResult(con.out, ev)
		if ev.Passed() {
			cleared()
			return 0
		}

	menu:
		for {
			missed := missedQuestions(generated.Questions, ev)
			action, actionErr := ui.ChooseMissAction(con.in, con.file, con.out, len(missed) > 0 && !cachedOnly, !cachedOnly)
			if actionErr != nil {
				if hook || errors.Is(actionErr, io.EOF) {
					fmt.Fprintln(con.out, ui.Muted(con.out, "Holding the push. Run git push again when you're ready."))
					return 1
				}
				return fail(actionErr)
			}
			switch action {
			case ui.MissPush:
				entry.Passed = true
				storeQuiz(key, entry)
				cleared()
				fmt.Fprintln(con.out, ui.Pass(con.out, "Pushing.")+" Thanks for reading through the answers.")
				return 0
			case ui.MissRetry:
				var followUps []quiz.Question
				err := modelCall(cfg, "writing fresh questions", func(ctx context.Context, client llm.Client) error {
					var err error
					followUps, err = quiz.FollowUp(ctx, client, cfg.Model, diff, missed)
					return err
				})
				if err != nil {
					menuFailure(err, cfg)
					continue
				}
				generated.Questions = replaceQuestions(generated.Questions, followUps)
				entry.Generated = generated
				storeQuiz(key, entry)
				ui.PrintFollowUpIntro(con.out, len(followUps))
				retried, code, ok := readChoices(con, hook, followUps)
				if !ok {
					return code
				}
				answers = mergeAnswers(answers, retried)
				asked = followUps
				break menu
			case ui.MissNew:
				var next quiz.Generated
				err := modelCall(cfg, "generating questions", func(ctx context.Context, client llm.Client) error {
					var err error
					next, err = quiz.Generate(ctx, client, cfg.Model, diff, cfg.QuestionStyle, cfg.Quiz.MinQuestions, cfg.Quiz.MaxQuestions)
					return err
				})
				if err != nil {
					menuFailure(err, cfg)
					continue
				}
				generated = next
				entry = quiz.Entry{Generated: generated}
				storeQuiz(key, entry)
				ui.PrintIntro(con.out, generated)
				answers, code, ok = readChoices(con, hook, generated.Questions)
				if !ok {
					return code
				}
				asked = generated.Questions
				break menu
			default:
				fmt.Fprintln(con.out, ui.Muted(con.out, "Holding the push. Run git push again when you're ready."))
				return 1
			}
		}
	}
}

// holdPush stops a push that has no terminal to ask in, like an IDE's git
// button, a GUI client, or an agent. It saves the push so `shipquiz quiz`
// asks about exactly that change; a pass there lets the next push through.
func holdPush(root string, refs []quiz.Ref) int {
	if len(refs) > 0 {
		if err := quiz.SaveHeldPush(root, refs); err != nil {
			fmt.Fprintf(os.Stderr, "shipquiz: cache: %v\n", err)
		}
	}
	fmt.Fprint(os.Stderr, `shipquiz: this push needs a quick quiz, and there's no terminal here to ask it in.
  In a terminal:   run  shipquiz quiz  then push again
  In an agent:     run  shipquiz quiz --json, ask the developer, then  shipquiz answer
  Skip this once:  git push --no-verify
`)
	return 1
}

// generateQuiz writes the first quiz for this diff. ok is false when the caller should return code.
// noQuiz runs when no confident quiz could be written for the change.
func generateQuiz(cfg config.Config, diff quiz.Diff, hook bool, con console, noQuiz func()) (quiz.Generated, int, bool) {
	var generated quiz.Generated
	var genCtx context.Context
	err := modelCall(cfg, "generating questions", func(ctx context.Context, client llm.Client) error {
		genCtx = ctx
		var err error
		generated, err = quiz.Generate(ctx, client, cfg.Model, diff, cfg.QuestionStyle, cfg.Quiz.MinQuestions, cfg.Quiz.MaxQuestions)
		return err
	})
	if err != nil {
		if genCtx == nil {
			genCtx = context.Background()
		}
		if errors.Is(err, quiz.ErrNoConfidentQuiz) {
			noQuiz()
		}
		return quiz.Generated{}, generationFailure(err, genCtx, hook, con, cfg), false
	}
	return generated, 0, true
}

// modelCall runs fn with the user's model client, a spinner, and the configured timeout.
func modelCall(cfg config.Config, label string, fn func(ctx context.Context, client llm.Client) error) error {
	apiKey, err := keychain.Get(cfg.Provider)
	if err != nil {
		return errNoKey
	}
	client, err := llm.New(cfg.Provider, cfg.BaseURL, apiKey)
	if err != nil {
		return err
	}
	ctx, cancel := quiz.WithTimeout(context.Background(), cfg.Quiz.TimeoutSeconds)
	defer cancel()
	stop := ui.Spin(os.Stderr, label)
	err = fn(ctx, client)
	stop()
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) && !errors.Is(err, context.DeadlineExceeded) {
		err = fmt.Errorf("%w: %v", context.DeadlineExceeded, err)
	}
	return err
}

var errNoKey = errors.New("no API key. Run shipquiz setup")

// menuFailure explains a model call that failed after a missed quiz. The
// developer goes back to the menu; a failure here never lets the push through.
func menuFailure(err error, cfg config.Config) {
	switch {
	case errors.Is(err, quiz.ErrNoConfidentQuiz):
		fmt.Fprintln(os.Stderr, "shipquiz: couldn't write fresh questions I'm confident about. Try again, or pick another option.")
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Fprintf(os.Stderr, "shipquiz: timed out after %ds writing questions. Try again, or pick another option.\n", timeoutSeconds(cfg))
	default:
		fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
	}
}

// generationFailure prints a generation error and the exit code for it.
func generationFailure(err error, ctx context.Context, hook bool, con console, cfg config.Config) int {
	if errors.Is(err, errNoKey) {
		fmt.Fprintln(os.Stderr, "shipquiz: no API key. Run shipquiz setup.")
		return 1
	}
	if errors.Is(err, quiz.ErrNoConfidentQuiz) {
		fmt.Fprintln(os.Stderr, "shipquiz: couldn't write questions I'm confident about for this change, so no quiz this time.")
		return 0
	}
	if timedOut(ctx, err) {
		if hook {
			fmt.Fprintln(os.Stderr, "shipquiz: timed out generating questions; allowing this push")
			return 0
		}
		return fail(fmt.Errorf("timed out generating questions after %ds. Raise quiz.timeout_seconds and try again", timeoutSeconds(cfg)))
	}
	if out := modelOutput(err); out != nil && !hook {
		fmt.Fprintf(os.Stderr, "shipquiz: %s\n", out.Error())
		offerCopy(con, out.Error())
		return 1
	}
	return fail(err)
}

// readChoices collects answers. ok is false when the caller should return code.
func readChoices(con console, hook bool, questions []quiz.Question) ([]quiz.Answer, int, bool) {
	answers, err := ui.CollectChoices(con.in, con.file, con.out, questions)
	if err != nil {
		if hook || errors.Is(err, io.EOF) {
			fmt.Fprintln(os.Stderr, "shipquiz: couldn't read your answers, so the push is on hold. SHIPQUIZ_SKIP=1 or --no-verify pushes without the quiz.")
			return nil, 1, false
		}
		return nil, fail(err), false
	}
	return answers, 0, true
}

func storeQuiz(key string, entry quiz.Entry) {
	if err := quiz.StoreEntry(key, entry); err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: cache: %v\n", err)
	}
}

func missedQuestions(questions []quiz.Question, ev quiz.Evaluation) []quiz.Question {
	scores := make(map[string]int, len(ev.PerQuestion))
	for _, item := range ev.PerQuestion {
		scores[item.ID] = item.Score
	}
	missed := make([]quiz.Question, 0, len(questions))
	for _, question := range questions {
		if scores[question.ID] < 2 {
			missed = append(missed, question)
		}
	}
	return missed
}

// replaceQuestions swaps in follow-ups by id, keeping the quiz order.
func replaceQuestions(questions, followUps []quiz.Question) []quiz.Question {
	byID := make(map[string]quiz.Question, len(followUps))
	for _, q := range followUps {
		byID[q.ID] = q
	}
	out := append([]quiz.Question(nil), questions...)
	for i := range out {
		if q, ok := byID[out[i].ID]; ok {
			out[i] = q
		}
	}
	return out
}

func mergeAnswers(current, retried []quiz.Answer) []quiz.Answer {
	replacements := make(map[string]quiz.Answer, len(retried))
	for _, answer := range retried {
		replacements[answer.ID] = answer
	}
	merged := append([]quiz.Answer(nil), current...)
	for i := range merged {
		if answer, ok := replacements[merged[i].ID]; ok {
			merged[i] = answer
			delete(replacements, merged[i].ID)
		}
	}
	for _, answer := range retried {
		if _, ok := replacements[answer.ID]; ok {
			merged = append(merged, answer)
			delete(replacements, answer.ID)
		}
	}
	return merged
}

func timedOut(ctx context.Context, err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
}

func timeoutSeconds(cfg config.Config) int {
	if cfg.Quiz.TimeoutSeconds > 0 {
		return cfg.Quiz.TimeoutSeconds
	}
	return 60
}

func modelOutput(err error) *quiz.ModelOutput {
	var out *quiz.ModelOutput
	if errors.As(err, &out) {
		return out
	}
	return nil
}

// offerCopy waits for c, then copies the model response. Other keys leave it on screen.
func offerCopy(con console, text string) {
	if con.file == nil || !term.IsTerminal(int(con.file.Fd())) {
		return
	}
	fmt.Fprintln(con.out, ui.Muted(con.out, "press c to copy this response"))
	state, err := term.MakeRaw(int(con.file.Fd()))
	if err != nil {
		return
	}
	defer term.Restore(int(con.file.Fd()), state)
	b, err := con.in.ReadByte()
	fmt.Fprint(con.out, "\r\n")
	if err != nil || (b != 'c' && b != 'C') {
		return
	}
	if err := copyText(text); err != nil {
		fmt.Fprintf(os.Stderr, "shipquiz: could not copy: %v\n", err)
		return
	}
	fmt.Fprintln(os.Stderr, "shipquiz: copied")
}

func fail(err error) int {
	fmt.Fprintf(os.Stderr, "shipquiz: %v\n", err)
	return 1
}

func readAll(r io.Reader) string {
	data, err := io.ReadAll(r)
	if err != nil {
		return ""
	}
	return string(data)
}
