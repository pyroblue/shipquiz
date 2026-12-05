package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shipquiz/shipquiz/internal/llm"
)

// ModelOutput is a generation failure that keeps the model's response.
type ModelOutput struct {
	Reason string
	Raw    string
}

// Error prints the reason and the response the model sent.
func (e *ModelOutput) Error() string {
	body := strings.TrimSpace(e.Raw)
	if body == "" {
		return e.Reason
	}
	return e.Reason + "\n\n" + body
}

// ErrNoConfidentQuiz means every question failed the blind-answer check, twice.
// Callers let the push through rather than block on a quiz shipquiz doesn't trust.
var ErrNoConfidentQuiz = errors.New("couldn't write questions I'm confident about for this change")

// Generate asks the model for questions, then keeps only the ones a blind
// second pass answers the same way. If none survive, it tries once more.
func Generate(ctx context.Context, client llm.Client, model string, diff Diff, style string, minQ, maxQ int) (Generated, error) {
	for attempt := 0; attempt < 2; attempt++ {
		g, err := generateOnce(ctx, client, model, diff, style, minQ, maxQ)
		if err != nil {
			return Generated{}, err
		}
		kept, err := Verify(ctx, client, model, diff, g.Questions)
		if err != nil {
			// The check is a safety net. When it can't run, use the quiz as written.
			return g, nil
		}
		if len(kept) == 0 {
			continue
		}
		g.Questions = renumber(kept)
		if len(g.Questions) == 1 {
			// With one question, any description of the change is a hint.
			g.Summary = ""
		}
		return g, nil
	}
	return Generated{}, ErrNoConfidentQuiz
}

// generateOnce asks for a quiz and repairs an invalid response once.
func generateOnce(ctx context.Context, client llm.Client, model string, diff Diff, style string, minQ, maxQ int) (Generated, error) {
	system, user := GenerationPrompt(diff, style, minQ, maxQ)
	// Each question carries a note per wrong choice, so leave room for them.
	max := 1300
	if SubstantiveLines(diff.Text) > 80 {
		max = 2200
	}
	raw, err := client.Complete(ctx, llm.Request{
		Model:      model,
		System:     system,
		User:       user,
		MaxTokens:  max,
		JSONObject: true,
	})
	if err != nil {
		return Generated{}, err
	}
	g, err := acceptGenerated(raw, minQ, maxQ)
	if err == nil {
		return g, nil
	}
	var out *ModelOutput
	if !errors.As(err, &out) {
		return Generated{}, err
	}
	repaired, retryErr := client.Complete(ctx, llm.Request{
		Model:      model,
		System:     generationSystem,
		User:       repairQuizPrompt(out),
		MaxTokens:  max,
		JSONObject: true,
	})
	if retryErr != nil {
		return Generated{}, out
	}
	return acceptGenerated(repaired, minQ, maxQ)
}

// Verify answers each question without its key and keeps the ones where the
// blind answer matches. A mismatch means the key is wrong or the question is
// ambiguous; either way, it shouldn't stand between someone and a push.
func Verify(ctx context.Context, client llm.Client, model string, diff Diff, questions []Question) ([]Question, error) {
	system, user := VerifyPrompt(diff, questions)
	raw, err := client.Complete(ctx, llm.Request{
		Model:      model,
		System:     system,
		User:       user,
		MaxTokens:  120 + 80*len(questions),
		JSONObject: true,
	})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Answers []struct {
			ID     string `json:"id"`
			Choice int    `json:"choice"`
			Picked string `json:"picked"`
		} `json:"answers"`
	}
	if err := json.Unmarshal([]byte(extractJSON(raw)), &parsed); err != nil {
		return nil, fmt.Errorf("could not parse check JSON: %w", err)
	}
	type pick struct {
		choice int
		text   string
	}
	blind := make(map[string]pick, len(parsed.Answers))
	for _, a := range parsed.Answers {
		blind[strings.ToLower(strings.TrimSpace(a.ID))] = pick{a.Choice, a.Picked}
	}
	var kept []Question
	for _, q := range questions {
		if p, ok := blind[strings.ToLower(q.ID)]; ok && blindChoice(q, p.choice, p.text) == q.CorrectChoice {
			kept = append(kept, q)
		}
	}
	return kept, nil
}

// blindChoice is the 1-based choice the check picked. The copied text wins
// over the number, since models miscount list positions far more often than
// they miscopy a sentence.
func blindChoice(q Question, number int, picked string) int {
	picked = strings.ToLower(strings.TrimSpace(picked))
	if picked != "" {
		for i, choice := range q.Choices {
			if strings.ToLower(strings.TrimSpace(choice)) == picked {
				return i + 1
			}
		}
	}
	return number
}

// FollowUp writes one fresh, checked question for each missed question, with
// the same id. It tries twice, and fails unless every missed question is covered.
func FollowUp(ctx context.Context, client llm.Client, model string, diff Diff, missed []Question) ([]Question, error) {
	if len(missed) == 0 {
		return nil, nil
	}
	system, user := FollowUpPrompt(diff, missed)
	var lastErr error = ErrNoConfidentQuiz
	for attempt := 0; attempt < 2; attempt++ {
		raw, err := client.Complete(ctx, llm.Request{
			Model:      model,
			System:     system,
			User:       user,
			MaxTokens:  300 + 350*len(missed),
			JSONObject: true,
		})
		if err != nil {
			return nil, err
		}
		g, err := acceptGenerated(raw, 1, len(missed))
		if err != nil {
			lastErr = err
			continue
		}
		matched := matchFollowUps(missed, g.Questions)
		if len(matched) != len(missed) {
			lastErr = ErrNoConfidentQuiz
			continue
		}
		kept, err := Verify(ctx, client, model, diff, matched)
		if err != nil {
			return matched, nil
		}
		if len(kept) == len(missed) {
			return kept, nil
		}
		lastErr = ErrNoConfidentQuiz
	}
	return nil, lastErr
}

// matchFollowUps returns one follow-up per missed question, in the same order.
func matchFollowUps(missed, followUps []Question) []Question {
	byID := make(map[string]Question, len(followUps))
	for _, q := range followUps {
		id := strings.ToLower(strings.TrimSpace(q.ID))
		if _, seen := byID[id]; !seen {
			byID[id] = q
		}
	}
	var out []Question
	for _, m := range missed {
		if q, ok := byID[strings.ToLower(m.ID)]; ok {
			q.ID = m.ID
			out = append(out, q)
		}
	}
	return out
}

// renumber gives questions ids q1..qn so a dropped question leaves no gap.
func renumber(questions []Question) []Question {
	for i := range questions {
		questions[i].ID = "q" + itoa(i+1)
	}
	return questions
}

// acceptGenerated parses, normalizes, and validates a quiz response.
func acceptGenerated(raw string, minQ, maxQ int) (Generated, error) {
	g, err := ParseGenerated(raw)
	if err != nil {
		return Generated{}, &ModelOutput{Reason: err.Error(), Raw: raw}
	}
	g = Normalize(g, minQ, maxQ)
	if len(g.Questions) == 0 {
		return Generated{}, &ModelOutput{Reason: "the model returned no questions", Raw: raw}
	}
	if issue := ChoiceIssue(g); issue != "" {
		return Generated{}, &ModelOutput{
			Reason: "the model returned an invalid multiple-choice quiz\n" + issue,
			Raw:    raw,
		}
	}
	RotateChoices(&g)
	return g, nil
}

// repairQuizPrompt asks the model to fix an invalid quiz response.
func repairQuizPrompt(out *ModelOutput) string {
	return fmt.Sprintf(`The quiz JSON was invalid:
%s

Return corrected JSON only. Each question needs exactly three choices.
correct_choice must be 1, 2, or 3 (1-based). Never use 0.

Invalid response:
%s
`, out.Reason, strings.TrimSpace(out.Raw))
}

// WithTimeout returns a context limited to seconds, or 60 when seconds is unset.
func WithTimeout(parent context.Context, seconds int) (context.Context, context.CancelFunc) {
	if seconds <= 0 {
		seconds = 60
	}
	return context.WithTimeout(parent, time.Duration(seconds)*time.Second)
}
