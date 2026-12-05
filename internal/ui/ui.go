// Package ui prints the terminal quiz and reads answers from the developer.
package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/shipquiz/shipquiz/internal/quiz"
)

// PrintIntro shows the size, how many questions are coming, and the summary.
func PrintIntro(out io.Writer, generated quiz.Generated) {
	fmt.Fprintf(out, "\n%s  %s\n",
		Stamp(out, quiz.SizeLabel(generated.Size)),
		Muted(out, "· "+quiz.CountLabel(len(generated.Questions))),
	)
	writeWrapped(out, "", 0, generated.Summary)
}

// questionWidth is the longest quiz output line should run, in columns.
const questionWidth = 72

// CollectChoices reads one numbered choice per question. It says nothing about
// right or wrong until the end, so one answer can't give away the next.
func CollectChoices(in *bufio.Reader, tty *os.File, out io.Writer, questions []quiz.Question) ([]quiz.Answer, error) {
	answers := make([]quiz.Answer, 0, len(questions))
	for i, question := range questions {
		writeQuestion(out, questionLabel(question.ID, i+1), question.Question)
		for choice, text := range question.Choices {
			label := fmt.Sprintf("   %d  ", choice+1)
			writeWrapped(out, Mark(out, label), len(label), text)
		}
		fmt.Fprintln(out, Muted(out, "   press 1, 2, or 3 · ? if you're not sure"))
		choice, err := readChoice(in, tty, out)
		if err != nil {
			return nil, err
		}
		text := ""
		if choice > 0 && choice <= len(question.Choices) {
			text = question.Choices[choice-1]
		}
		answers = append(answers, quiz.Answer{ID: question.ID, Text: text, Choice: choice})
	}
	return answers, nil
}

func readChoice(in *bufio.Reader, tty *os.File, out io.Writer) (int, error) {
	fmt.Fprint(out, "   "+Stamp(out, ">")+" ")
	if tty != nil && term.IsTerminal(int(tty.Fd())) {
		state, err := term.MakeRaw(int(tty.Fd()))
		if err == nil {
			defer term.Restore(int(tty.Fd()), state)
			for {
				b, readErr := in.ReadByte()
				switch b {
				case '1', '2', '3':
					fmt.Fprintf(out, "%c\r\n", b)
					return int(b - '0'), nil
				case '?':
					fmt.Fprint(out, "?\r\n")
					return 0, nil
				case 3:
					fmt.Fprint(out, "\r\n")
					return 0, errors.New("quiz cancelled")
				case 4:
					fmt.Fprint(out, "\r\n")
					return 0, io.EOF
				}
				if readErr != nil {
					fmt.Fprint(out, "\r\n")
					return 0, readErr
				}
			}
		}
	}
	line, err := in.ReadString('\n')
	choice := strings.TrimSpace(line)
	if choice == "?" {
		return 0, err
	}
	if len(choice) == 1 && choice[0] >= '1' && choice[0] <= '3' {
		return int(choice[0] - '0'), err
	}
	if err != nil {
		return 0, err
	}
	return 0, errors.New("choose 1, 2, or 3")
}

// PrintFollowUpIntro introduces fresh questions on what was missed.
func PrintFollowUpIntro(out io.Writer, count int) {
	label := "A fresh question on what you missed."
	if count > 1 {
		label = "Fresh questions on what you missed."
	}
	fmt.Fprintf(out, "\n%s\n", Stamp(out, label))
	fmt.Fprintln(out, Muted(out, "Same ideas, new angles."))
}

// PrintReview walks through the quiz once every answer is in. Right answers
// get a check. A miss starts from why the chosen answer was tempting, then
// names the right one and explains it.
func PrintReview(out io.Writer, questions []quiz.Question, answers []quiz.Answer) {
	picked := make(map[string]int, len(answers))
	for _, answer := range answers {
		picked[answer.ID] = answer.Choice
	}
	for i, question := range questions {
		label := questionLabel(question.ID, i+1)
		choice := picked[question.ID]
		fmt.Fprintln(out)
		if choice == question.CorrectChoice && choice > 0 {
			fmt.Fprintln(out, Mark(out, label)+"  "+Pass(out, "✓")+"  "+Muted(out, "got it"))
			continue
		}
		writeWrapped(out, Mark(out, label)+"  "+Fail(out, "✗")+"  ", len(label)+5, question.Question)
		indent := strings.Repeat(" ", len(label)+5)
		if choice > 0 && choice <= len(question.Choices) {
			writeWrapped(out, indent+Muted(out, "you picked  "), len(indent)+12,
				fmt.Sprintf("%d · %s", choice, question.Choices[choice-1]))
			if note := question.NoteFor(choice); note != "" {
				writeWrapped(out, indent, len(indent), note)
			}
		} else {
			fmt.Fprintln(out, indent+Muted(out, "you weren't sure"))
		}
		if question.CorrectChoice > 0 && question.CorrectChoice <= len(question.Choices) {
			writeWrapped(out, indent+Mark(out, "answer  "), len(indent)+8,
				fmt.Sprintf("%d · %s", question.CorrectChoice, question.Choices[question.CorrectChoice-1]))
		}
		if question.Explanation != "" {
			for _, line := range wrap(question.Explanation, questionWidth-len(indent)) {
				fmt.Fprintln(out, indent+Muted(out, line))
			}
		}
	}
}

func questionLabel(id string, fallback int) string {
	id = strings.TrimSpace(id)
	if len(id) > 1 && (id[0] == 'q' || id[0] == 'Q') {
		return "Q" + id[1:]
	}
	return fmt.Sprintf("Q%d", fallback)
}

func writeQuestion(out io.Writer, label, question string) {
	fmt.Fprintln(out)
	writeWrapped(out, Mark(out, label)+"  ", len(label)+2, question)
}

func writeWrapped(out io.Writer, prefix string, prefixWidth int, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	lines := wrap(text, questionWidth-prefixWidth)
	for i, line := range lines {
		if i == 0 {
			fmt.Fprintln(out, prefix+line)
			continue
		}
		fmt.Fprintln(out, strings.Repeat(" ", prefixWidth)+line)
	}
}

func wrap(text string, width int) []string {
	if width < 24 {
		width = 24
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	var cur string
	for _, word := range words {
		if cur == "" {
			cur = word
			continue
		}
		if len(cur)+1+len(word) > width {
			lines = append(lines, cur)
			cur = word
			continue
		}
		cur += " " + word
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// MissAction is the developer's choice after a failed quiz.
type MissAction int

const (
	// MissStop blocks the push. The developer cancelled the menu.
	MissStop MissAction = iota
	// MissPush allows the push after the developer has read the answers.
	MissPush
	// MissRetry asks fresh questions about the ideas they missed.
	MissRetry
	// MissNew generates a new quiz for the same diff.
	MissNew
)

// ChooseMissAction reads the next step after a failed quiz.
// allowRetry is set when a question was missed and a model call is available.
// allowNew is set when a model call is available.
func ChooseMissAction(in *bufio.Reader, tty *os.File, out io.Writer, allowRetry, allowNew bool) (MissAction, error) {
	fmt.Fprintln(out)
	fmt.Fprintln(out, Stamp(out, "What next?"))
	fmt.Fprintln(out, "   "+Mark(out, "1")+"  push anyway")
	if allowRetry {
		fmt.Fprintln(out, "   "+Mark(out, "2")+"  try fresh questions on what I missed")
	}
	if allowNew {
		fmt.Fprintln(out, "   "+Mark(out, "3")+"  start over with a new quiz")
	}
	fmt.Fprint(out, "   "+Stamp(out, ">")+" ")
	action, err := readMissAction(in, tty, out, allowRetry, allowNew)
	return action, err
}

func readMissAction(in *bufio.Reader, tty *os.File, out io.Writer, allowRetry, allowNew bool) (MissAction, error) {
	if tty != nil && term.IsTerminal(int(tty.Fd())) {
		state, err := term.MakeRaw(int(tty.Fd()))
		if err == nil {
			defer term.Restore(int(tty.Fd()), state)
			for {
				b, readErr := in.ReadByte()
				if action, ok := missActionFromKey(b, allowRetry, allowNew); ok {
					fmt.Fprintf(out, "%c\r\n", b)
					return action, nil
				}
				switch b {
				case 3:
					fmt.Fprint(out, "\r\n")
					return MissStop, errors.New("quiz cancelled")
				case 4:
					fmt.Fprint(out, "\r\n")
					return MissStop, io.EOF
				}
				if readErr != nil {
					fmt.Fprint(out, "\r\n")
					return MissStop, readErr
				}
			}
		}
	}
	line, err := in.ReadString('\n')
	choice := strings.TrimSpace(line)
	if choice != "" {
		if action, ok := missActionFromKey(choice[0], allowRetry, allowNew); ok {
			return action, err
		}
	}
	if err != nil {
		return MissStop, err
	}
	return MissStop, errors.New("choose one of the numbers shown")
}

func missActionFromKey(b byte, allowRetry, allowNew bool) (MissAction, bool) {
	switch b {
	case '1':
		return MissPush, true
	case '2':
		if allowRetry {
			return MissRetry, true
		}
	case '3':
		if allowNew {
			return MissNew, true
		}
	}
	return MissStop, false
}

// PrintResult shows the tally and a line of feedback. PrintReview covers each question.
func PrintResult(out io.Writer, ev quiz.Evaluation) {
	if ev.Passed() {
		celebratePass(out)
		fmt.Fprintf(out, "\n%s  %s  %s\n",
			Pass(out, "⚓  PASS"),
			Pass(out, "cleared to ship! 🎉"),
			ev.Tally(),
		)
	} else {
		fmt.Fprintf(out, "\n%s\n", Stamp(out, ev.Tally()))
	}
	writeWrapped(out, "", 0, ev.Feedback)
}
