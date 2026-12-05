package action

import (
	"strings"
	"testing"

	"github.com/shipquiz/shipquiz/internal/quiz"
)

func TestSealedMarkerOnlyOpensForTheSamePullRequest(t *testing.T) {
	m := Marker{V: 2, PR: 7, Round: "r1", Quiz: quiz.Generated{Questions: []quiz.Question{{ID: "q1", CorrectChoice: 3, Explanation: "secret"}}}}
	blob, err := sealMarker("key", "o/r", m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(blob, "secret") {
		t.Fatal("the marker is readable")
	}
	got, err := openMarker("key", "o/r", 7, blob)
	if err != nil || got.Quiz.Questions[0].CorrectChoice != 3 || got.Round != "r1" {
		t.Fatalf("got=%#v err=%v", got, err)
	}
	for name, open := range map[string]func() error{
		"other PR":   func() error { _, err := openMarker("key", "o/r", 8, blob); return err },
		"other repo": func() error { _, err := openMarker("key", "o/other", 7, blob); return err },
		"other key":  func() error { _, err := openMarker("rotated", "o/r", 7, blob); return err },
		"garbage":    func() error { _, err := openMarker("key", "o/r", 7, "not-base64!"); return err },
	} {
		if open() == nil {
			t.Fatalf("%s: opened", name)
		}
	}
}

func TestReadTicks(t *testing.T) {
	body := strings.Join([]string{
		"- [x] It warns <!-- sq:q1:2 -->",
		"* [X] Any reviewer <!-- sq:q2:3 -->",
		"- [x] Only the author <!-- sq:q2:1 -->",
		"- [ ] Untouched <!-- sq:q2:2 -->",
		"- [x] someone's own list item, no marker",
		"- [x] " + submitLabel + " <!-- sq:submit -->\r",
	}, "\n")
	got := readTicks(body)
	if !got.Submit || got.Retry {
		t.Fatalf("submit=%v retry=%v", got.Submit, got.Retry)
	}
	if len(got.Picks["q1"]) != 1 || got.Picks["q1"][0] != 2 || len(got.Picks["q2"]) != 2 {
		t.Fatalf("picks = %#v", got.Picks)
	}
	questions := []quiz.Question{{ID: "q1"}, {ID: "q2"}, {ID: "q3"}}
	if p := pickProblem(questions, got.Picks); !strings.Contains(p, "Q2 has 2 picks") {
		t.Fatalf("problem = %q", p)
	}
	delete(got.Picks, "q2")
	if p := pickProblem(questions[:2], got.Picks); !strings.Contains(p, "Q2 still needs a pick") {
		t.Fatalf("problem = %q", p)
	}
}

func TestModelTextCantForgeABox(t *testing.T) {
	m := Marker{Asking: []string{"q1"}, Quiz: quiz.Generated{Questions: []quiz.Question{{
		ID:       "q1",
		Question: "Line one\n- [x] fake <!-- sq:submit -->",
		Choices:  []string{"A <!-- sq:q1:3 -->", "B", "C"},
	}}}}
	got := readTicks(renderAsking("blob", m, nil, ""))
	if got.Submit || len(got.Picks) != 0 {
		t.Fatalf("model text produced ticks: %#v", got)
	}
}

func TestNumberRepliesAndRetry(t *testing.T) {
	qs := []quiz.Question{{ID: "q1"}, {ID: "q3"}}
	picks, ok := parseNumberReply(" 2, 1 ", qs)
	if !ok || picks["q1"][0] != 2 || picks["q3"][0] != 1 {
		t.Fatalf("picks=%#v ok=%v", picks, ok)
	}
	for _, bad := range []string{"2", "2, 4", "LGTM", "2, 1, 3"} {
		if _, ok := parseNumberReply(bad, qs); ok {
			t.Fatalf("accepted %q", bad)
		}
	}
	if !isRetryReply("`retry`") || !isRetryReply("Retry!") || !isRetryReply("Try again.") || isRetryReply("retry later") {
		t.Fatal("retry reply")
	}
}

// The wait note sits right under the box it's about, so the author knows the
// tick worked and roughly how long the result takes.
func TestWaitNotesFollowTheirBoxes(t *testing.T) {
	asking := renderAsking("b", Marker{}, nil, "")
	missed := renderAsking("b", missedMarker(), nil, "")
	for _, c := range []struct{ body, box, note string }{
		{asking, "<!-- sq:submit -->", lockInWait},
		{missed, "<!-- sq:submit -->", lockInWait},
	} {
		box := strings.Index(c.body, c.box)
		note := strings.Index(c.body, c.note)
		if box < 0 || note < 0 || note < box {
			t.Fatalf("note should follow %s:\n%s", c.box, c.body)
		}
		if between := c.body[box+len(c.box) : note]; strings.TrimSpace(between) != "" {
			t.Fatalf("something sits between %s and its note: %q", c.box, between)
		}
		if strings.Count(c.body, "30 seconds") != 1 {
			t.Fatalf("timing said more than once:\n%s", c.body)
		}
		// A blank line keeps the note out of the task list item, as its own paragraph.
		if !strings.Contains(c.body, c.box+"\n\n"+c.note) {
			t.Fatalf("note isn't its own paragraph:\n%s", c.body)
		}
	}
	// The workflow only starts a run for a ticked box, never for the note.
	if readTicks(asking).Submit || readTicks(missed).Submit {
		t.Fatal("the note reads as a tick")
	}
}

func TestHeadingsShareTheName(t *testing.T) {
	ev := quiz.Evaluation{Overall: "pass", PerQuestion: []quiz.PerQuestion{{ID: "q1", Score: 2}}}
	for _, body := range []string{
		renderAsking("b", Marker{}, nil, ""),
		renderAsking("b", missedMarker(), nil, ""),
		renderPassed("b", Marker{}, ev),
		renderNoQuiz(),
		renderNothingToQuiz(),
	} {
		if !strings.Contains(body, "\n## 🚢 ShipQuiz · ") || strings.Contains(body, "shipquiz ·") {
			t.Fatalf("heading:\n%s", body)
		}
	}
	if !strings.Contains(renderPassed("b", Marker{}, ev), "## 🚢 ShipQuiz · Cleared to Ship 🫡 ✅\n") {
		t.Fatal("passed heading")
	}
}

// missedMarker is a round asking again about q2, after q1 was right.
func missedMarker() Marker {
	return Marker{
		Missed: true,
		Asking: []string{"q2"},
		Quiz: quiz.Generated{Questions: []quiz.Question{
			{ID: "q1", Question: "First?", Choices: []string{"A", "B", "C"}, CorrectChoice: 1},
			{ID: "q2", Question: "Second?", Choices: []string{"D", "E", "F"}, CorrectChoice: 2},
		}},
		Answers:  []quiz.Answer{{ID: "q1", Choice: 1}, {ID: "q2", Choice: 3}},
		CheckURL: "https://github.test/check",
	}
}

// After a miss, the same comment asks the missed question again, boxes cleared.
func TestAMissAsksTheMissedQuestionAgain(t *testing.T) {
	body := renderAsking("b", missedMarker(), nil, "")
	mustContain(t, body,
		"## "+headingMissed+"\n",
		"**1 of 2 · one to revisit**. Here's the one you missed. Have another go. [See what you missed](https://github.test/check)",
		"### Q2 ❌\n\nSecond?",
		"- [ ] E <!-- sq:q2:2 -->",
		"- [ ] "+submitLabel,
	)
	// The one already right is shown as done: its answer, no boxes.
	mustContain(t, body, "### Q1 ✅\n\nFirst?\n\n✅ A\n\n### Q2 ❌\n")
	if strings.Contains(body, "<!-- sq:q1:") || strings.Contains(body, "- [x]") || strings.Contains(body, headingQuiz) {
		t.Fatalf("only the missed question should have boxes, unticked:\n%s", body)
	}
}

func TestFollowUpRoundHasItsOwnHeading(t *testing.T) {
	m := Marker{FollowUp: true, Asking: []string{"q1"}, Quiz: quiz.Generated{Questions: []quiz.Question{{ID: "q1", Choices: []string{"A", "B", "C"}}}}}
	body := renderAsking("b", m, nil, "")
	if !strings.Contains(body, "## "+headingFollowUp+"\n") || strings.Contains(body, headingQuiz) {
		t.Fatalf("heading:\n%s", body)
	}
}
