package quiz

import (
	"encoding/json"
	"fmt"
	"strings"
)

// questionCraft is how a single question and its choices are written.
const questionCraft = `Scope gate:
- A question must be answerable from this diff alone.
- Ask about the behavior, boundary, guarantee, or trade-off that this change introduces or alters.
- Do not ask about unchanged architecture, neighboring systems, or history the diff does not touch.
- If a candidate is about the application rather than this change, omit it.

Voice:
- Address the author as "you" and the code as "this change".
- Prefer a small, concrete scenario over an abstract question. For example,
  "Say someone pushes a brand-new branch. What does the hook do now?" beats
  "What is the behavior of baseForNewBranch?"
- Ask what happens, what changes for someone, or what this protects against.
- Never use NOT/EXCEPT questions, double negatives, or "which is correct".
- Never require recalling an exact name, number, or string from the diff.

Clarity gate:
- Name the subject in plain language and ask one thing.
- Keep each question to one or two short sentences, roughly 30 words or fewer.
- Avoid “why X but Y?” constructions.
- Avoid line-level trivia and syntax.
- Reject questions that only quote the diff without asking what the change does.
- Reject questions about quiz mechanics unless they define important user behavior.

Choices:
- Give exactly three short, mutually exclusive choices.
- One choice is correct. The other two are what a smart person might conclude
  after a quick read: reasonable and close to right. Never a trick, a
  technicality, or a silly option.
- correct_choice is 1-based: 1, 2, or 3. Never use 0.
- Avoid “all of the above” and “none of the above”.
- Keep choices similar in length and vary the position of the correct choice.
- explanation is one friendly sentence on what the change actually does.
- choice_notes has one entry per choice, in the same order. For each wrong
  choice, write one sentence that starts from why it's tempting, then says
  what actually happens. Use "" for the correct choice.
`

const generationSystem = "You output only JSON. No markdown fences, no preamble."

// teammateVoice opens every prompt that writes questions.
const teammateVoice = `You're a teammate looking over this change with its author before it ships.
You want them to ship. The questions are a quick check that the two of you see
the change the same way, not a test to catch them out. Write the way a kind
senior engineer talks at someone's desk: plain, direct, warm, no jargon for its
own sake.

Every question must be about something this diff adds, removes, or changes. Do not ask about the rest of the application.

The diff includes the whole function around each change. Lines that start with
a space are unchanged context: use them to understand callers and effects, but
ask about what the + and - lines change.
`

const generationTemplate = teammateVoice + `
First classify the change:
- Trivial: mechanical, tests/docs/config/formatting, or < ~15 substantive lines
- Tiny: small localized, low architectural impact
- Small: single-component logic
- Medium: multiple components or new abstractions
- Large: new subsystem, redesign, or cross-cutting

Question limits:
- Trivial → 1
- Tiny → up to 2
- Small → up to 3
- Medium → usually up to 3; 4 only for four distinct decisions
- Large → usually up to 3; 4 or 5 only for that many distinct decisions

These are maximums, not targets. Ask one question per distinct change in the diff.
Return fewer questions when the diff changes fewer things.
Diff size alone never justifies more questions.

Select questions:
1. Privately list what this diff adds, removes, or changes.
2. Rank those changes by user impact, security, reliability, and how hard they are to get wrong.
3. Group related edits into one change.
4. Discard anything the diff does not change. Do not output this analysis.

` + questionCraft + `
Summary:
- One friendly sentence naming where this change is: the files, functions, or
  features it touches.
- Say where, never what it now does. No behavior, values, limits, or outcomes:
  the developer reads this before answering, so anything a question asks about
  must not appear here. "Touches the retry loop in client.go" is right;
  "makes retries inclusive of the cap" gives an answer away.

Rules:
- Produce between %d and %d questions. Never exceed %d. Never return zero questions.
- Question style: %s.
- If the style is failure-modes, ask about a failure this change introduces or closes.
- If the style is data-flow, ask about a value this change moves across a boundary in the diff.
- If the style is default, follow the rules above as written.
- Output only JSON:

{
  "size": "trivial|tiny|small|medium|large",
  "summary": "one sentence",
  "questions": [
    {
      "id": "q1",
      "question": "...",
      "choices": ["...", "...", "..."],
      "correct_choice": 2,
      "explanation": "...",
      "choice_notes": ["...", "", "..."]
    }
  ]
}

Diff:
%s

Context:
%s
`

// GenerationPrompt builds the question-generation messages.
func GenerationPrompt(diff Diff, style string, minQ, maxQ int) (system, user string) {
	if style == "" {
		style = "default"
	}
	context := fmt.Sprintf("Changed files (%d):\n%s\n\nSubstantive added/removed lines: %d\n\n%s",
		len(diff.Files),
		strings.Join(diff.Files, "\n"),
		SubstantiveLines(diff.Text),
		strings.TrimSpace(diff.Stat),
	)
	user = fmt.Sprintf(generationTemplate, minQ, maxQ, maxQ, style, diff.Text, context)
	return generationSystem, user
}

const verifySystem = "You output only JSON. No markdown fences, no preamble."

const verifyTemplate = `Answer each multiple-choice question about this diff, using only the diff.

Each question's choices are numbered "1", "2", and "3". Pick the one choice the
diff clearly supports. Give its number in "choice" and copy its text exactly
into "picked". Use 0 and an empty "picked" when no choice is clearly right, or
when more than one could be right. Don't guess.

Output only JSON:

{
  "answers": [
    {"id": "q1", "why": "one short clause", "choice": 2, "picked": "the exact text of choice 2"}
  ]
}

Questions:
%s

Diff:
%s
`

// verifyQuestion is a question with its answer key removed. Choices are keyed
// "1"–"3": a bare JSON list left the model guessing whether to count from 0.
type verifyQuestion struct {
	ID       string            `json:"id"`
	Question string            `json:"question"`
	Choices  map[string]string `json:"choices"`
}

// VerifyPrompt asks the model to answer the questions blind, without the key.
func VerifyPrompt(diff Diff, questions []Question) (system, user string) {
	blind := make([]verifyQuestion, 0, len(questions))
	for _, q := range questions {
		choices := make(map[string]string, len(q.Choices))
		for i, choice := range q.Choices {
			choices[itoa(i+1)] = choice
		}
		blind = append(blind, verifyQuestion{ID: q.ID, Question: q.Question, Choices: choices})
	}
	q, _ := json.MarshalIndent(blind, "", "  ")
	return verifySystem, fmt.Sprintf(verifyTemplate, string(q), diff.Text)
}

const followUpTemplate = teammateVoice + `
The author missed the questions below. Write one fresh question for each, about
the same idea, so they get another go after reading the explanation.

- Use the same id as the question it follows up on.
- Use a different scenario and different choices. Don't reuse the original
  question's wording or its choices, and don't make the answer guessable from
  the explanation they just read. Test the idea, not their memory of the answer.

` + questionCraft + `
Output only JSON:

{
  "questions": [
    {
      "id": "q2",
      "question": "...",
      "choices": ["...", "...", "..."],
      "correct_choice": 1,
      "explanation": "...",
      "choice_notes": ["", "...", "..."]
    }
  ]
}

Missed questions:
%s

Diff:
%s
`

// FollowUpPrompt asks for one fresh question per missed question.
func FollowUpPrompt(diff Diff, missed []Question) (system, user string) {
	m, _ := json.MarshalIndent(missed, "", "  ")
	return generationSystem, fmt.Sprintf(followUpTemplate, string(m), diff.Text)
}
