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
