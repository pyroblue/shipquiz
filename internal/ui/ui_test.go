package ui

import (
	"bufio"
	"bytes"
	"strings"
	"testing"

	"github.com/shipquiz/shipquiz/internal/quiz"
)

func TestWrapKeepsLinesShort(t *testing.T) {
	text := "Which component owns cache invalidation when a write crosses the API boundary in this change?"
	lines := wrap(text, questionWidth)
	if len(lines) < 2 {
		t.Fatalf("expected a wrap, got %#v", lines)
	}
	for _, line := range lines {
		if len(line) > questionWidth {
			t.Fatalf("line %d: %q", len(line), line)
		}
	}
	if strings.Join(lines, " ") != text {
		t.Fatalf("lost words: %#v", lines)
	}
}

func TestQuestionLabelKeepsOriginalNumberOnRetry(t *testing.T) {
	if got := questionLabel("q4", 1); got != "Q4" {
		t.Fatalf("label = %q", got)
	}
}

func TestPrintIntroLabelsSizeAndSummary(t *testing.T) {
	var out bytes.Buffer
	PrintIntro(&out, quiz.Generated{
		Size:      "medium",
		Summary:   "Action logs unset env overlays.",
		Questions: []quiz.Question{{}, {}, {}},
	})
	got := out.String()
	for _, want := range []string{
		"Medium change",
		"3 questions",
		"Action logs unset env overlays.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
}

func TestCollectChoicesHoldsTheAnswerUntilTheEnd(t *testing.T) {
	var out bytes.Buffer
	in := bufio.NewReader(strings.NewReader("2\n"))
	questions := []quiz.Question{{
		ID:            "q1",
		Question:      "Who owns the boundary?",
		Choices:       []string{"The CLI", "The API", "The cache"},
		CorrectChoice: 2,
		Explanation:   "The API owns the boundary.",
	}}
	answers, err := CollectChoices(in, nil, &out, questions)
	if err != nil {
		t.Fatal(err)
	}
	if len(answers) != 1 || answers[0].Choice != 2 || answers[0].Text != "The API" {
		t.Fatalf("answers = %#v", answers)
	}
	for _, leak := range []string{"correct", "Not quite", "The API owns the boundary."} {
		if strings.Contains(out.String(), leak) {
			t.Fatalf("gave feedback before the end (%q):\n%s", leak, out.String())
		}
	}
}

func TestQuestionMarkSkipsAndCountsIncorrect(t *testing.T) {
	var out bytes.Buffer
	in := bufio.NewReader(strings.NewReader("?\n"))
	questions := []quiz.Question{{
		ID:            "q1",
		Question:      "Who owns the boundary?",
		Choices:       []string{"The CLI", "The API", "The cache"},
		CorrectChoice: 2,
		Explanation:   "The API owns the boundary.",
	}}
	answers, err := CollectChoices(in, nil, &out, questions)
	if err != nil {
		t.Fatal(err)
	}
	if answers[0].Choice != 0 {
		t.Fatalf("answers = %#v", answers)
	}
	if strings.Contains(out.String(), "2 · The API") {
		t.Fatalf("showed the answer before the end:\n%s", out.String())
	}
	var review bytes.Buffer
	PrintReview(&review, questions, answers)
	if !strings.Contains(review.String(), "you weren't sure") || !strings.Contains(review.String(), "2 · The API") {
		t.Fatalf("review:\n%s", review.String())
	}
}

func TestChooseMissActionReadsTheMenu(t *testing.T) {
	var out bytes.Buffer
	in := bufio.NewReader(strings.NewReader("1\n"))
	action, err := ChooseMissAction(in, nil, &out, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if action != MissPush {
		t.Fatalf("action = %v", action)
	}
	text := out.String()
	for _, want := range []string{"push anyway", "try fresh questions on what I missed", "start over with a new quiz"} {
		if !strings.Contains(text, want) {
			t.Fatalf("menu missing %q:\n%s", want, text)
		}
	}

	if strings.Contains(text, "restart") {
		t.Fatalf("menu still offers the same questions again:\n%s", text)
	}

	in = bufio.NewReader(strings.NewReader("2\n"))
	action, err = ChooseMissAction(in, nil, &bytes.Buffer{}, false, true)
	if err == nil || action != MissStop {
		t.Fatalf("hidden retry action=%v err=%v", action, err)
	}

	in = bufio.NewReader(strings.NewReader("3\n"))
	action, err = ChooseMissAction(in, nil, &bytes.Buffer{}, true, true)
	if err != nil || action != MissNew {
		t.Fatalf("new quiz action=%v err=%v", action, err)
	}
}

func TestPassingResultCelebratesWithoutAnimatingAPipe(t *testing.T) {
	var out bytes.Buffer
	PrintResult(&out, quiz.Evaluation{Overall: "pass", Score: 2})

	got := out.String()
	if !strings.Contains(got, "PASS") || !strings.Contains(got, "cleared to ship") {
		t.Fatalf("output:\n%s", got)
	}
	if strings.Contains(got, "\033") {
		t.Fatalf("animation leaked into a pipe: %q", got)
	}
}

func TestReviewLinesStayReadable(t *testing.T) {
	var out bytes.Buffer
	questions := []quiz.Question{{
		ID: "q1",
		Question: "Say the model is slow during a pre-push run and the timeout passes. " +
			"What happens to the push now?",
		Choices: []string{
			"It waits for the model however long that takes",
			"It warns and lets the push through",
			"It fails and asks you to retry the push later",
		},
		CorrectChoice: 2,
		Explanation: "The hook treats a timeout as the model's problem, not yours, so it warns " +
			"and lets the push continue instead of blocking on a slow provider.",
		ChoiceNotes: []string{
			"Waiting feels safest, but a hung provider would block every push indefinitely.",
			"",
			"Failing closed is a common default, but this change deliberately fails open on timeouts.",
		},
	}}
	PrintReview(&out, questions, []quiz.Answer{{ID: "q1", Choice: 3}})
	PrintResult(&out, quiz.Evaluation{Overall: "fail", PerQuestion: []quiz.PerQuestion{{ID: "q1"}},
		Feedback: "Have a look at the notes, then pick what's next."})

	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if len([]rune(line)) > questionWidth {
			t.Fatalf("line is %d columns:\n%s", len([]rune(line)), line)
		}
	}
}

func TestReviewStartsFromWhyTheChoiceWasTempting(t *testing.T) {
	var out bytes.Buffer
	questions := []quiz.Question{
		{
			ID:            "q1",
			Question:      "Say a request arrives with an expired session. What happens now?",
			Choices:       []string{"The page renders first", "The handler returns 401", "The query fails"},
			CorrectChoice: 2,
			Explanation:   "The handler checks the session before any route runs.",
			ChoiceNotes:   []string{"It used to render first, but the check now runs before the route.", "", "The database never sees the request."},
		},
		{ID: "q2", Question: "Second?", Choices: []string{"A", "B", "C"}, CorrectChoice: 3, Explanation: "Because C."},
	}
	PrintReview(&out, questions, []quiz.Answer{{ID: "q1", Choice: 1}, {ID: "q2", Choice: 3}})
	got := out.String()
	for _, want := range []string{"you picked", "1 · The page renders first", "It used to render first", "2 · The handler returns 401", "Q2  ✓"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
	for _, leak := range []string{"database never sees", "Because C."} {
		if strings.Contains(got, leak) {
			t.Fatalf("review showed %q:\n%s", leak, got)
		}
	}
}

func TestFailedResultShowsATallyNotAGrade(t *testing.T) {
	var out bytes.Buffer
	PrintResult(&out, quiz.Evaluation{
		Overall:     "fail",
		Score:       1.3,
		PerQuestion: []quiz.PerQuestion{{ID: "q1", Score: 2}, {ID: "q2", Score: 2}, {ID: "q3", Score: 0}},
	})
	got := out.String()
	if !strings.Contains(got, "2 of 3 · one to revisit") {
		t.Fatalf("output:\n%s", got)
	}
	if strings.Contains(got, "/ 2") || strings.Contains(got, "fail") {
		t.Fatalf("still reads like a grade:\n%s", got)
	}
}
