package action

import (
	"os"
	"strings"
	"testing"
)

func TestWorkflowUsesLLMSecret(t *testing.T) {
	got := Workflow("openai", "gpt-4.1-mini", "https://example.test/v1")
	for _, want := range []string{
		"SHIPQUIZ_LLM_API_KEY",
		"secrets.SHIPQUIZ_PROVIDER || 'openai'",
		"secrets.SHIPQUIZ_MODEL || 'gpt-4.1-mini'",
		`secrets.SHIPQUIZ_BASE_URL || "https://example.test/v1"`,
		"refs/pull/${{ github.event.issue.number }}/head",
		"!contains(github.event.comment.body, '<!-- shipquiz')",
		`::warning::shipquiz: SHIPQUIZ_LLM_API_KEY is not set, so this quiz was skipped`,
		"types: [created, edited]",
		"cancel-in-progress: false",
		"github.event.sender.login == github.event.issue.user.login",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("workflow missing %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "q1:") || strings.Contains(got, "SHIPQUIZ_API_KEY:") {
		t.Fatalf("workflow still has the old reply format or secret name:\n%s", got)
	}
}

func TestCheckedInWorkflowMatchesTemplate(t *testing.T) {
	got, err := os.ReadFile("../../.github/workflows/shipquiz.yml")
	if err != nil {
		t.Fatal(err)
	}
	want := Workflow("anthropic", "claude-sonnet-4-5", "")
	if string(got) != want {
		t.Fatalf("checked-in workflow drifted from the template")
	}
}

// The workflow's filter has to match the box labels the comment draws, or a
// tick would never start a run.
func TestWorkflowFilterMatchesTheBoxLabels(t *testing.T) {
	got := Workflow("", "", "")
	// retryLabel is only on older comments, but their ticks still need a run.
	for _, label := range []string{submitLabel, retryLabel} {
		prefix := "- [x] " + label[:strings.Index(label, " ")]
		if !strings.Contains(got, "'"+prefix) {
			t.Fatalf("workflow does not start a run for %q (looked for %q)", label, prefix)
		}
		if label == submitLabel && !strings.Contains(renderAsking("b", Marker{}, nil, ""), "- [ ] "+label) {
			t.Fatalf("comment does not draw %q", label)
		}
	}
}
