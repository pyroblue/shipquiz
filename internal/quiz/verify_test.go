package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/shipquiz/shipquiz/internal/llm"
)

// checkedClient returns quizzes in order and answers the blind check by
// picking the choice text listed in blind for each question. A question with
// no entry in blind gets 0, the way an unsure checker would.
type checkedClient struct {
	quizzes []string
	blind   map[string]string // question text -> the choice the checker picks
	calls   int
	checks  int
	prompts []string
}

func (c *checkedClient) Complete(_ context.Context, req llm.Request) (string, error) {
	c.prompts = append(c.prompts, req.User)
	if isVerify(req) {
		c.checks++
		start := strings.Index(req.User, "Questions:\n") + len("Questions:\n")
		end := strings.Index(req.User, "\n\nDiff:")
		var qs []verifyQuestion
		if err := json.Unmarshal([]byte(req.User[start:end]), &qs); err != nil {
			return "", err
		}
		type answer struct {
			ID     string `json:"id"`
			Choice int    `json:"choice"`
		}
		var out struct {
			Answers []answer `json:"answers"`
		}
		for _, q := range qs {
			pick := 0
			for number, choice := range q.Choices {
				if choice == c.blind[q.Question] {
					pick = int(number[0] - '0')
				}
			}
			out.Answers = append(out.Answers, answer{ID: q.ID, Choice: pick})
		}
		raw, _ := json.Marshal(out)
		return string(raw), nil
	}
	if c.calls >= len(c.quizzes) {
		return "", errors.New("no more quizzes")
	}
	c.calls++
	return c.quizzes[c.calls-1], nil
}

func (c *checkedClient) ListModels(context.Context) ([]string, error) { return nil, nil }

const twoQuestions = `{"size":"small","summary":"s","questions":[
	{"id":"q1","question":"Trusted?","choices":["A","B","C"],"correct_choice":2,"explanation":"B."},
	{"id":"q2","question":"Wrong key?","choices":["X","Y","Z"],"correct_choice":1,"explanation":"X."}]}`

func TestGenerateDropsQuestionsTheBlindCheckDisagreesWith(t *testing.T) {
	client := &checkedClient{
		quizzes: []string{twoQuestions},
		blind:   map[string]string{"Trusted?": "B", "Wrong key?": "Z"},
	}
	got, err := Generate(context.Background(), client, "m", Diff{Text: "+x\n"}, "default", 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Questions) != 1 || got.Questions[0].Question != "Trusted?" || got.Questions[0].ID != "q1" {
		t.Fatalf("questions = %#v", got.Questions)
	}
	if strings.Contains(client.prompts[1], `"correct_choice"`) || strings.Contains(client.prompts[1], "B.") {
		t.Fatalf("the blind check saw the answer key:\n%s", client.prompts[1])
	}
}

func TestGenerateRenumbersAfterDroppingTheFirstQuestion(t *testing.T) {
	client := &checkedClient{
		quizzes: []string{twoQuestions},
		blind:   map[string]string{"Wrong key?": "X"},
	}
	got, err := Generate(context.Background(), client, "m", Diff{Text: "+x\n"}, "default", 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Questions) != 1 || got.Questions[0].ID != "q1" || got.Questions[0].Question != "Wrong key?" {
		t.Fatalf("questions = %#v", got.Questions)
	}
}

func TestGenerateTriesAgainWhenNothingSurvives(t *testing.T) {
	second := `{"size":"small","summary":"s","questions":[
		{"id":"q1","question":"Better?","choices":["A","B","C"],"correct_choice":3,"explanation":"C."}]}`
	client := &checkedClient{
		quizzes: []string{twoQuestions, second},
		blind:   map[string]string{"Better?": "C"},
	}
	got, err := Generate(context.Background(), client, "m", Diff{Text: "+x\n"}, "default", 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if client.calls != 2 || len(got.Questions) != 1 || got.Questions[0].Question != "Better?" {
		t.Fatalf("calls=%d questions=%#v", client.calls, got.Questions)
	}
}

func TestGenerateGivesUpAfterTwoUntrustedQuizzes(t *testing.T) {
	client := &checkedClient{quizzes: []string{twoQuestions, twoQuestions}, blind: map[string]string{}}
	_, err := Generate(context.Background(), client, "m", Diff{Text: "+x\n"}, "default", 1, 5)
	if !errors.Is(err, ErrNoConfidentQuiz) {
		t.Fatalf("err = %v", err)
	}
}

func TestFollowUpKeepsIDsAndChecksEveryQuestion(t *testing.T) {
	missed := []Question{{ID: "q2", Question: "Wrong key?", Choices: []string{"X", "Y", "Z"}, CorrectChoice: 1}}
	fresh := `{"questions":[{"id":"q2","question":"Fresh angle?","choices":["P","Q","R"],"correct_choice":2,"explanation":"Q."}]}`
	client := &checkedClient{quizzes: []string{fresh}, blind: map[string]string{"Fresh angle?": "Q"}}
	got, err := FollowUp(context.Background(), client, "m", Diff{Text: "+x\n"}, missed)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "q2" || got[0].Question != "Fresh angle?" || client.checks != 1 {
		t.Fatalf("got=%#v checks=%d", got, client.checks)
	}
	if !strings.Contains(client.prompts[0], "different scenario and different choices") {
		t.Fatal("follow-up prompt does not ask for a fresh angle")
	}
}

func TestFollowUpFailsWhenAMissedQuestionIsLeftUncovered(t *testing.T) {
	missed := []Question{
		{ID: "q1", Question: "One?", Choices: []string{"A", "B", "C"}, CorrectChoice: 1},
		{ID: "q2", Question: "Two?", Choices: []string{"A", "B", "C"}, CorrectChoice: 1},
	}
	onlyOne := `{"questions":[{"id":"q1","question":"Fresh?","choices":["P","Q","R"],"correct_choice":1,"explanation":"P."}]}`
	client := &checkedClient{quizzes: []string{onlyOne, onlyOne}, blind: map[string]string{"Fresh?": "P"}}
	if _, err := FollowUp(context.Background(), client, "m", Diff{Text: "+x\n"}, missed); !errors.Is(err, ErrNoConfidentQuiz) {
		t.Fatalf("err = %v", err)
	}
}

// A checker that names the right text but miscounts is still trusted.
func TestBlindChoicePrefersTheCopiedText(t *testing.T) {
	q := Question{Choices: []string{"Lets it through", "Waits forever", "Holds the push"}, CorrectChoice: 3}
	if got := blindChoice(q, 1, "holds the push "); got != 3 {
		t.Fatalf("text match = %d", got)
	}
	if got := blindChoice(q, 2, ""); got != 2 {
		t.Fatalf("number fallback = %d", got)
	}
	if got := blindChoice(q, 0, "something else"); got != 0 {
		t.Fatalf("unknown text = %d", got)
	}
}

func TestVerifyPromptNumbersTheChoices(t *testing.T) {
	_, user := VerifyPrompt(Diff{Text: "+x"}, []Question{{ID: "q1", Question: "Q?", Choices: []string{"A", "B", "C"}, CorrectChoice: 2}})
	if !strings.Contains(user, `"1": "A"`) || !strings.Contains(user, `"3": "C"`) || strings.Contains(user, "correct") {
		t.Fatalf("prompt = %s", user)
	}
}

// With one question, any summary of the change is a hint, so there isn't one.
func TestOneQuestionQuizHasNoSummary(t *testing.T) {
	quiz := `{"size":"tiny","summary":"Makes retries include the cap.","questions":[
	{"id":"q1","question":"Retry at the cap?","choices":["A","B","C"],"correct_choice":2,"explanation":"B."}]}`
	client := &checkedClient{quizzes: []string{quiz}, blind: map[string]string{"Retry at the cap?": "B"}}
	got, err := Generate(context.Background(), client, "m", Diff{Text: "+x\n"}, "default", 1, 5)
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary != "" {
		t.Fatalf("summary = %q", got.Summary)
	}
}
