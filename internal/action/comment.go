package action

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/shipquiz/shipquiz/internal/quiz"
)

// Comment states. The quiz lives in one comment that is rewritten in place.
const (
	stateAsking = "asking" // boxes on screen, waiting for "lock it in"
	stateMissed = "missed" // older comments only: graded, with a box to try again
	statePassed = "passed" // graded, nothing left to do
)

// Marker is the sealed state hidden in the quiz comment. It holds the full
// quiz, answer key included, so a tick is graded without a model call.
type Marker struct {
	V          int            `json:"v"`
	PR         int            `json:"pr"`
	HeadSHA    string         `json:"head_sha"`
	BaseSHA    string         `json:"base_sha"`
	CheckRunID int64          `json:"check_run_id"`
	CheckURL   string         `json:"check_url,omitempty"`
	Round      string         `json:"round"`
	State      string         `json:"state"`
	Quiz       quiz.Generated `json:"quiz"`
	// Asking lists the question ids with boxes on screen this round.
	Asking []string `json:"asking,omitempty"`
	// Answers holds every graded pick so far. Fresh questions replace the
	// missed ones; the ones already right carry over.
	Answers []quiz.Answer `json:"answers,omitempty"`
	// Missed is true when Asking holds the questions just missed, asked again.
	Missed bool `json:"missed,omitempty"`
	// FollowUp is from older comments, where a miss got fresh questions.
	FollowUp bool `json:"follow_up,omitempty"`
}

const markerPrefix = "<!-- shipquiz:v2 "

// commentTag starts every comment shipquiz writes, so it can find and edit its
// own comment in any state, including the ones without a quiz.
const commentTag = "<!-- shipquiz:comment -->\n"

// Box labels. The workflow's `if` matches their ticked form, so a run only
// starts when there's something to do. retryLabel is only on older comments.
const (
	submitLabel = "**Final answer, lock it in, I'm ready to ship!**"
	retryLabel  = "**Try fresh questions on what I missed**"
)

// Comment headings, one per state. The comment moves between them, so they
// share the name and the casing.
const (
	headingQuiz     = "🚢 ShipQuiz · Quick Check 📋"
	headingFollowUp = "🚢 ShipQuiz · Fresh Questions 🔄"
	headingMissed   = "🚢 ShipQuiz · Not Quite Yet 🙅‍♂️"
	headingPassed   = "🚢 ShipQuiz · Cleared to Ship 🫡 ✅"
	headingNoQuiz   = "🚢 ShipQuiz · No Quiz This Time 🌊"
	headingNothing  = "🚢 ShipQuiz · Nothing to Quiz 🏝️"
)

// What happens after the author locks it in. A run takes about 10 to 30
// seconds to start and finish, and GitHub doesn't always show an edited
// comment without a refresh.
const lockInWait = "⏳ After you lock it in, give it about 30 seconds. This comment will update with your result. If it hasn't changed, refresh the page."

// asking returns the questions on screen this round, in quiz order.
func (m Marker) asking() []quiz.Question {
	want := make(map[string]bool, len(m.Asking))
	for _, id := range m.Asking {
		want[id] = true
	}
	var out []quiz.Question
	for _, q := range m.Quiz.Questions {
		if want[q.ID] {
			out = append(out, q)
		}
	}
	return out
}

// markerBlob finds the sealed marker in a comment body.
func markerBlob(body string) (string, bool) {
	start := strings.Index(body, markerPrefix)
	if start < 0 {
		return "", false
	}
	rest := body[start+len(markerPrefix):]
	end := strings.Index(rest, "-->")
	if end < 0 {
		return "", false
	}
	return strings.TrimSpace(rest[:end]), true
}

// renderAsking draws the boxes for this round. picks pre-ticks boxes, so a
// comment sent back with a note keeps what the author already ticked.
func renderAsking(blob string, m Marker, picks map[string][]int, note string) string {
	asking := m.asking()
	var b strings.Builder
	b.WriteString(commentTag)
	fmt.Fprintf(&b, "%s%s -->\n\n", markerPrefix, blob)
	switch {
	case m.Missed:
		b.WriteString("## " + headingMissed + "\n\n")
	case m.FollowUp:
		b.WriteString("## " + headingFollowUp + "\n\n")
	default:
		b.WriteString("## " + headingQuiz + "\n\n")
	}
	if m.Missed {
		tally := quiz.GradeChoices(m.Quiz.Questions, m.Answers).Tally()
		again := "Here's the one you missed. Have another go."
		if len(asking) > 1 {
			again = fmt.Sprintf("Here are the %d you missed. Have another go.", len(asking))
		}
		fmt.Fprintf(&b, "**%s**. %s %s on the `shipquiz` check if you'd like the explanation first.\n\n", tally, again, checkLink(m, "See what you missed"))
	} else if m.FollowUp {
		fmt.Fprintf(&b, "**On what you missed** · %s\n\nSame ideas, new angles.\n\n", quiz.CountLabel(len(asking)))
	} else {
		fmt.Fprintf(&b, "**%s** · %s\n\n", quiz.SizeLabel(m.Quiz.Size), quiz.CountLabel(len(asking)))
		if summary := clean(m.Quiz.Summary); summary != "" {
			fmt.Fprintf(&b, "%s\n\n", summary)
		}
	}
	if note != "" {
		fmt.Fprintf(&b, "> **Almost.** %s\n\n", note)
	}
	shown := asking
	if m.Missed {
		// The whole quiz, in order: the ones already right are done, with
		// their answer and no boxes, so only the misses are left to tick.
		shown = m.Quiz.Questions
		b.WriteString("Tick one answer for each open question, then tick the last box.\n\n")
	} else {
		b.WriteString("Tick one answer for each question, then tick the last box.\n\n")
	}
	open := make(map[string]bool, len(asking))
	for _, q := range asking {
		open[q.ID] = true
	}
	for i, q := range shown {
		if !open[q.ID] {
			fmt.Fprintf(&b, "### %s ✅\n\n%s\n\n", questionHeading(q.ID, i+1), clean(q.Question))
			if q.CorrectChoice >= 1 && q.CorrectChoice <= len(q.Choices) {
				fmt.Fprintf(&b, "✅ %s\n\n", clean(q.Choices[q.CorrectChoice-1]))
			}
			continue
		}
		mark := ""
		if m.Missed {
			mark = " ❌" // missed last round, asked again
		}
		fmt.Fprintf(&b, "### %s%s\n\n%s\n\n", questionHeading(q.ID, i+1), mark, clean(q.Question))
		for j, choice := range q.Choices {
			box := " "
			if containsInt(picks[q.ID], j+1) {
				box = "x"
			}
			fmt.Fprintf(&b, "- [%s] %s <!-- sq:%s:%d -->\n", box, clean(choice), q.ID, j+1)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "---\n\n- [ ] %s <!-- sq:submit -->\n\n", submitLabel)
	b.WriteString(lockInWait + "\n\n")
	if m.Missed {
		b.WriteString("<sub>Can't tick the boxes? That happens on pull requests from forks. Reply with your picks for the open questions, in order, like `2`.</sub>\n")
	} else {
		b.WriteString("<sub>Can't tick the boxes? That happens on pull requests from forks. Reply with your picks in order instead, like `2, 1`.</sub>\n")
	}
	return b.String()
}

func renderPassed(blob string, m Marker, ev quiz.Evaluation) string {
	var b strings.Builder
	b.WriteString(commentTag)
	fmt.Fprintf(&b, "%s%s -->\n\n", markerPrefix, blob)
	b.WriteString("## " + headingPassed + "\n\n")
	fmt.Fprintf(&b, "**%s** · %s %s.\n", ev.Tally(), ev.Feedback, checkLink(m, "Details on the check"))
	return b.String()
}

func renderNothingToQuiz() string {
	return commentTag + "## " + headingNothing + "\n\nThis change is empty, or it only touches lockfiles or skipped paths. ShipQuiz won't block it, but the author wasn't quizzed.\n"
}

func renderNoQuiz() string {
	return commentTag + "## " + headingNoQuiz + "\n\nNo questions survived validation. ShipQuiz won't block this change, but the author wasn't quizzed.\n"
}

func checkLink(m Marker, text string) string {
	if m.CheckURL == "" {
		return text
	}
	return fmt.Sprintf("[%s](%s)", text, m.CheckURL)
}

// reviewText is the check page: each question, what was picked, and why.
func reviewText(questions []quiz.Question, answers []quiz.Answer) string {
	picked := make(map[string]int, len(answers))
	for _, a := range answers {
		picked[a.ID] = a.Choice
	}
	var b strings.Builder
	for i, q := range questions {
		choice := picked[q.ID]
		heading := questionHeading(q.ID, i+1)
		if choice == q.CorrectChoice && choice > 0 {
			fmt.Fprintf(&b, "### ✓ %s · %s\n\n", heading, clean(q.Question))
			fmt.Fprintf(&b, "**Your pick:** %s\n\n", choiceLine(q, choice))
		} else {
			fmt.Fprintf(&b, "### ✗ %s · %s\n\n", heading, clean(q.Question))
			if choice > 0 && choice <= len(q.Choices) {
				fmt.Fprintf(&b, "**You picked:** %s\n\n", choiceLine(q, choice))
				if note := clean(q.NoteFor(choice)); note != "" {
					fmt.Fprintf(&b, "_%s_\n\n", note)
				}
			}
			fmt.Fprintf(&b, "**Answer:** %s\n\n", choiceLine(q, q.CorrectChoice))
		}
		if explanation := clean(q.Explanation); explanation != "" {
			fmt.Fprintf(&b, "%s\n\n", explanation)
		}
	}
	return strings.TrimSpace(b.String())
}

func choiceLine(q quiz.Question, choice int) string {
	if choice < 1 || choice > len(q.Choices) {
		return "—"
	}
	return fmt.Sprintf("%d · %s", choice, clean(q.Choices[choice-1]))
}

// boxLine matches one of our task-list items: "- [x] text <!-- sq:q1:2 -->".
var boxLine = regexp.MustCompile(`^\s*[-*]\s+\[([ xX])\]\s.*<!--\s*sq:([A-Za-z0-9_-]+)(?::([1-3]))?\s*-->\s*$`)

// ticks reads the boxes in a comment body.
type ticks struct {
	Picks  map[string][]int
	Submit bool
	Retry  bool
}

func readTicks(body string) ticks {
	t := ticks{Picks: map[string][]int{}}
	for _, line := range strings.Split(body, "\n") {
		m := boxLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil || m[1] == " " {
			continue
		}
		switch {
		case m[2] == "submit" && m[3] == "":
			t.Submit = true
		case m[2] == "retry" && m[3] == "":
			t.Retry = true
		case m[3] != "":
			n, _ := strconv.Atoi(m[3])
			t.Picks[m[2]] = append(t.Picks[m[2]], n)
		}
	}
	return t
}

// pickProblem names the first question without exactly one pick, or "".
func pickProblem(questions []quiz.Question, picks map[string][]int) string {
	for i, q := range questions {
		heading := questionHeading(q.ID, i+1)
		switch n := len(picks[q.ID]); {
		case n == 0:
			return fmt.Sprintf("%s still needs a pick. Tick one, then lock it in again.", heading)
		case n > 1:
			return fmt.Sprintf("%s has %d picks. Untick all but one, then lock it in again.", heading, n)
		}
	}
	return ""
}

// answersFromPicks turns one-pick-per-question ticks into answers.
func answersFromPicks(questions []quiz.Question, picks map[string][]int) []quiz.Answer {
	answers := make([]quiz.Answer, 0, len(questions))
	for _, q := range questions {
		choice := 0
		if len(picks[q.ID]) == 1 {
			choice = picks[q.ID][0]
		}
		answers = append(answers, quiz.Answer{ID: q.ID, Choice: choice})
	}
	return answers
}

// parseNumberReply reads a fork-friendly reply like "2, 1, 3", in question order.
func parseNumberReply(reply string, questions []quiz.Question) (map[string][]int, bool) {
	fields := strings.FieldsFunc(strings.TrimSpace(reply), func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
	if len(questions) == 0 || len(fields) != len(questions) {
		return nil, false
	}
	picks := make(map[string][]int, len(questions))
	for i, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil || n < 1 || n > 3 {
			return nil, false
		}
		picks[questions[i].ID] = []int{n}
	}
	return picks, true
}

// isRetryReply accepts "retry" or "try again", with light punctuation.
func isRetryReply(reply string) bool {
	word := strings.Trim(strings.TrimSpace(reply), "`.!")
	return strings.EqualFold(word, "retry") || strings.EqualFold(word, "try again")
}

// mergeAnswers replaces earlier answers by id and keeps the rest.
func mergeAnswers(current, next []quiz.Answer) []quiz.Answer {
	byID := make(map[string]quiz.Answer, len(next))
	for _, a := range next {
		byID[a.ID] = a
	}
	out := make([]quiz.Answer, 0, len(current)+len(next))
	for _, a := range current {
		if n, ok := byID[a.ID]; ok {
			out = append(out, n)
			delete(byID, a.ID)
			continue
		}
		out = append(out, a)
	}
	for _, a := range next {
		if _, ok := byID[a.ID]; ok {
			out = append(out, a)
		}
	}
	return out
}

// clean keeps model text on one line and out of our comment markers.
func clean(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	text = strings.ReplaceAll(text, "<!--", "‹!--")
	return strings.ReplaceAll(text, "-->", "--›")
}

func containsInt(list []int, n int) bool {
	for _, v := range list {
		if v == n {
			return true
		}
	}
	return false
}

// questionHeading turns q1 into Q1 for the comment UI.
func questionHeading(id string, fallback int) string {
	id = strings.TrimSpace(id)
	if len(id) > 1 && (id[0] == 'q' || id[0] == 'Q') {
		return "Q" + id[1:]
	}
	if id != "" {
		return id
	}
	return fmt.Sprintf("Q%d", fallback)
}
