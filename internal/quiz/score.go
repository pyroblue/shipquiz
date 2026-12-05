package quiz

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

// Question is one item shown to the developer.
type Question struct {
	ID            string   `json:"id"`
	Question      string   `json:"question"`
	WhyItMatters  string   `json:"why_it_matters,omitempty"`
	Reference     string   `json:"reference,omitempty"`
	Choices       []string `json:"choices,omitempty"`
	CorrectChoice int      `json:"correct_choice,omitempty"`
	Explanation   string   `json:"explanation,omitempty"`
	// ChoiceNotes lines up with Choices. Each wrong choice gets one sentence on
	// why it is tempting and what actually happens. The correct choice's note is empty.
	ChoiceNotes []string `json:"choice_notes,omitempty"`
}

// NoteFor returns the note for a 1-based choice, or "" when there is none.
func (q Question) NoteFor(choice int) string {
	if choice < 1 || choice > len(q.ChoiceNotes) {
		return ""
	}
	return q.ChoiceNotes[choice-1]
}

// Generated is the model’s quiz for a diff.
type Generated struct {
	Size      string     `json:"size"`
	Summary   string     `json:"summary"`
	Questions []Question `json:"questions"`
}

// Answer is the developer’s reply to one question.
type Answer struct {
	ID     string `json:"id"`
	Text   string `json:"text,omitempty"`
	Choice int    `json:"choice,omitempty"`
}

// PerQuestion is the grade for one answer.
type PerQuestion struct {
	ID      string `json:"id"`
	Score   int    `json:"score"`
	Comment string `json:"comment"`
}

// Evaluation is the graded quiz after the local pass rule is applied.
type Evaluation struct {
	Overall     string        `json:"overall"`
	Score       float64       `json:"score"`
	Feedback    string        `json:"feedback"`
	PerQuestion []PerQuestion `json:"per_question"`
}

// Passed reports whether the quiz cleared the bar.
func (e Evaluation) Passed() bool {
	return e.Overall == "pass"
}

// Right counts the questions that got full credit.
func (e Evaluation) Right() int {
	n := 0
	for _, item := range e.PerQuestion {
		if item.Score >= 2 {
			n++
		}
	}
	return n
}

// Tally reads like "2 of 3", plus a gentle note when some are left to revisit.
func (e Evaluation) Tally() string {
	total := len(e.PerQuestion)
	right := e.Right()
	tally := fmt.Sprintf("%d of %d", right, total)
	switch total - right {
	case 0:
		return tally
	case 1:
		return tally + " · one to revisit"
	default:
		return tally + fmt.Sprintf(" · %d to revisit", total-right)
	}
}

// SizeLabel is the friendly name shown for the model's size bucket.
func SizeLabel(size string) string {
	switch strings.ToLower(strings.TrimSpace(size)) {
	case "trivial", "tiny":
		return "Quick one"
	case "small":
		return "Small change"
	case "medium":
		return "Medium change"
	case "large":
		return "Big change"
	default:
		return "This change"
	}
}

// CountLabel reads like "1 question" or "3 questions".
func CountLabel(n int) string {
	if n == 1 {
		return "1 question"
	}
	return fmt.Sprintf("%d questions", n)
}

// Enforce applies the v1 pass rule: average >= passing and no zero scores.
// The model’s overall field is replaced by this result.
func Enforce(ev Evaluation, questions []Question, passing float64) Evaluation {
	byID := map[string]PerQuestion{}
	for _, item := range ev.PerQuestion {
		item.Score = clampScore(item.Score)
		byID[item.ID] = item
	}
	ev.PerQuestion = ev.PerQuestion[:0]
	sum := 0
	hasZero := false
	for i, q := range questions {
		item, ok := byID[q.ID]
		if !ok {
			item = PerQuestion{ID: q.ID, Score: 0, Comment: "No score returned for this answer."}
		}
		if item.Score == 0 {
			hasZero = true
		}
		sum += item.Score
		ev.PerQuestion = append(ev.PerQuestion, item)
		_ = i
	}
	if len(questions) == 0 {
		ev.Score = 0
		ev.Overall = "fail"
		return ev
	}
	ev.Score = float64(sum) / float64(len(questions))
	if ev.Score+1e-9 >= passing && !hasZero {
		ev.Overall = "pass"
	} else {
		ev.Overall = "fail"
	}
	return ev
}

// GradeChoices scores selected choices locally against the generated answer key.
func GradeChoices(questions []Question, answers []Answer) Evaluation {
	byID := make(map[string]Answer, len(answers))
	for _, answer := range answers {
		byID[answer.ID] = answer
	}
	ev := Evaluation{
		Overall:  "pass",
		Feedback: "You and this change are on the same page.",
	}
	for _, question := range questions {
		answer := byID[question.ID]
		item := PerQuestion{ID: question.ID}
		if answer.Choice == question.CorrectChoice && question.CorrectChoice > 0 {
			item.Score = 2
			item.Comment = "Got it."
		} else {
			item.Score = 0
			item.Comment = question.Explanation
			if item.Comment == "" {
				item.Comment = "Worth another look at what this part of the change does."
			}
			ev.Overall = "fail"
		}
		ev.PerQuestion = append(ev.PerQuestion, item)
	}
	if ev.Overall == "fail" {
		ev.Feedback = "Have a look at the notes, then pick what's next."
	}
	return Enforce(ev, questions, 2)
}

// MultipleChoiceReady reports whether every question has a usable answer key.
func MultipleChoiceReady(g Generated) bool {
	return len(g.Questions) > 0 && ChoiceIssue(g) == ""
}

// ChoiceIssue explains why a parsed quiz cannot be offered as multiple choice.
func ChoiceIssue(g Generated) string {
	var lines []string
	for _, question := range g.Questions {
		id := strings.TrimSpace(question.ID)
		if id == "" {
			id = "question"
		}
		if len(question.Choices) != 3 {
			lines = append(lines, fmt.Sprintf("%s: expected 3 choices, got %d", id, len(question.Choices)))
		}
		if question.CorrectChoice < 1 || question.CorrectChoice > 3 {
			lines = append(lines, fmt.Sprintf("%s: correct_choice must be 1, 2, or 3 (got %d)", id, question.CorrectChoice))
		}
		for i, choice := range question.Choices {
			if strings.TrimSpace(choice) == "" {
				lines = append(lines, fmt.Sprintf("%s: choice %d is empty", id, i+1))
			}
		}
	}
	return strings.Join(lines, "\n")
}

// RotateChoices distributes correct answers across positions without changing the key.
func RotateChoices(g *Generated) {
	for i := range g.Questions {
		question := &g.Questions[i]
		if len(question.Choices) != 3 || question.CorrectChoice < 1 || question.CorrectChoice > 3 {
			continue
		}
		sum := sha256.Sum256([]byte(question.Question))
		offset := int(sum[0]) % len(question.Choices)
		if offset == 0 {
			continue
		}
		choices := append([]string(nil), question.Choices...)
		for j, choice := range choices {
			question.Choices[(j+offset)%len(choices)] = choice
		}
		if len(question.ChoiceNotes) == len(choices) {
			notes := append([]string(nil), question.ChoiceNotes...)
			for j, note := range notes {
				question.ChoiceNotes[(j+offset)%len(notes)] = note
			}
		}
		question.CorrectChoice = (question.CorrectChoice-1+offset)%len(choices) + 1
	}
}

func clampScore(n int) int {
	if n < 0 {
		return 0
	}
	if n > 2 {
		return 2
	}
	return n
}

// Normalize fills missing ids and trims the question list to [minQ, maxQ].
func Normalize(g Generated, minQ, maxQ int) Generated {
	if maxQ > 5 {
		maxQ = 5
	}
	if maxQ < 1 {
		maxQ = 1
	}
	if minQ < 1 {
		minQ = 1
	}
	if minQ > maxQ {
		minQ = maxQ
	}
	var questions []Question
	for _, q := range g.Questions {
		q.Question = strings.TrimSpace(q.Question)
		q.WhyItMatters = strings.TrimSpace(q.WhyItMatters)
		q.Reference = strings.TrimSpace(q.Reference)
		q.Explanation = strings.TrimSpace(q.Explanation)
		for i := range q.Choices {
			q.Choices[i] = strings.TrimSpace(q.Choices[i])
		}
		// Notes are optional. A list that doesn't line up with the choices
		// would attach a note to the wrong answer, so drop it.
		if len(q.ChoiceNotes) != len(q.Choices) {
			q.ChoiceNotes = nil
		}
		for i := range q.ChoiceNotes {
			q.ChoiceNotes[i] = strings.TrimSpace(q.ChoiceNotes[i])
		}
		if q.Question == "" {
			continue
		}
		questions = append(questions, q)
	}
	if len(questions) > maxQ {
		questions = questions[:maxQ]
	}
	for i := range questions {
		if strings.TrimSpace(questions[i].ID) == "" {
			questions[i].ID = "q" + itoa(i+1)
		}
	}
	g.Questions = questions
	g.Size = strings.TrimSpace(g.Size)
	g.Summary = strings.TrimSpace(g.Summary)
	FixChoiceNumbers(&g)
	return g
}

// FixChoiceNumbers converts 0-based correct_choice values to 1-based.
func FixChoiceNumbers(g *Generated) {
	if !zeroBasedChoices(*g) {
		return
	}
	for i := range g.Questions {
		choice := g.Questions[i].CorrectChoice
		if len(g.Questions[i].Choices) == 3 && choice >= 0 && choice <= 2 {
			g.Questions[i].CorrectChoice = choice + 1
		}
	}
}

// zeroBasedChoices is true when every keyed question uses indexes 0–2 and at least one is 0.
func zeroBasedChoices(g Generated) bool {
	sawZero := false
	for _, question := range g.Questions {
		if len(question.Choices) != 3 {
			continue
		}
		if question.CorrectChoice < 0 || question.CorrectChoice > 2 {
			return false
		}
		if question.CorrectChoice == 0 {
			sawZero = true
		}
	}
	return sawZero
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [4]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
