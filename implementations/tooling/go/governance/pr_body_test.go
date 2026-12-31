package governance

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

type prBodyReference struct {
	Name, Body, RawBody, Issues, Text string
	Findings                          []Finding
	Audit                             bool
}

func TestPRBodyReference(t *testing.T) {
	for _, tc := range readReference[[]prBodyReference](t, "pr-body-reference") {
		t.Run(tc.Name, func(t *testing.T) { checkPRBodyReference(t, tc) })
	}
}

// The bodies have the layout of gc_render_pr_body: a summary, an optional list
// of changes, optional test notes, and an issue line that it adds when the
// caller supplies none.
func TestPRBodyRendered(t *testing.T) {
	const summary = "Accept the description that Ground Control renders.\n\n"
	const changes = "- Remove the required sections.\n- Keep the evidence rule.\n\n"
	const requirementBacked = `{"123":{"state":"open","body":"## Requirements\n\n- GOV-918"}}`
	for _, tc := range []struct {
		name, body, issues string
		rules              []string
	}{
		{"tool-output", "The body check accepts the pull request description that Ground Control renders.\n\n- Accept the rendered body shape in the guard.\n\nTargeted go test for ./governance passed.\n\nCloses #2202", `{"2202":"open"}`, nil},
		{"complete", summary + changes + "Targeted `go test ./governance` passed.\n\nCloses #123", `{"123":"open"}`, nil},
		{"crlf", strings.ReplaceAll(summary+changes+"Targeted tests passed.\n\nCloses #123", "\n", "\r\n"), `{"123":"open"}`, nil},
		{"no-changes", summary + "Live check not run: only the parser changed.\n\nCloses #123", `{"123":"open"}`, nil},
		{"notes-with-headings", summary + changes + "## Local checks\n\n- go test passed\n\nCloses #123", `{"123":"open"}`, nil},
		{"requirement-backed", summary + changes + "Targeted tests passed.\n\nRefs #123", requirementBacked, nil},
		{"requirement-backed-closes", summary + changes + "Targeted tests passed.\n\nCloses #123", requirementBacked, []string{"issue-tracking"}},
		{"no-notes", summary + "Closes #123", `{"123":"open"}`, []string{"substantive-verification"}},
		{"changes-without-notes", summary + "- Update tests in `pr_body.go`.\n\nCloses #123", `{"123":"open"}`, []string{"substantive-verification"}},
		{"long-summary-without-notes", summary + "It keeps the other rules.\n\n- Update tests in `pr_body.go`.\n\nCloses #123", `{"123":"open"}`, []string{"substantive-verification"}},
		{"checklist-only-notes", summary + "- [x] Unit tests pass\n\nCloses #123", `{"123":"open"}`, []string{"substantive-verification"}},
		{"placeholder-summary", "TODO\n\nTargeted tests passed.\n\nCloses #123", `{"123":"open"}`, []string{"substantive-summary"}},
		{"closed-issue", summary + "Targeted tests passed.\n\nCloses #123", `{"123":"closed"}`, []string{"issue-tracking"}},
		{"closing-prose", summary + "- Fixes #123 in the guard.\n\nTargeted tests passed.\n\nCloses #123", `{"123":"open"}`, []string{"issue-tracking"}},
		{"no-issue-line", summary + "Targeted tests passed.", `{}`, []string{"issue-tracking"}},
		{"empty", "", `{}`, []string{"substantive-summary", "issue-tracking", "substantive-verification"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := Check(t.Context(), prBodyFixture(t, prBodyEvent(tc.body), tc.issues))
			if err != nil {
				t.Fatal(err)
			}
			var rules []string
			for _, violation := range report.Findings {
				rules = append(rules, violation.RuleID)
			}
			if diff := cmp.Diff(tc.rules, rules); diff != "" {
				t.Errorf("rendered body rules (-want +got):\n%s\n%v", diff, report.Findings)
			}
		})
	}
}

func checkPRBodyReference(t *testing.T, tc prBodyReference) {
	t.Helper()
	var body any = tc.Body
	if tc.RawBody != "" {
		body = json.RawMessage(tc.RawBody)
	}
	request := prBodyFixture(t, prBodyEvent(body), tc.Issues)
	if tc.Audit {
		request.Mode = ClosingAudit
	}
	report, err := Check(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(tc.Findings, report.Findings); diff != "" {
		t.Errorf("body findings (-want +got):\n%s", diff)
	}
	wantExit := 0
	if len(tc.Findings) > 0 {
		wantExit = 1
	}
	if report.ExitCode != wantExit || report.Text != tc.Text {
		t.Errorf("exit=%d want=%d, text=%q want=%q", report.ExitCode, wantExit, report.Text, tc.Text)
	}
}

func prBodyEvent(body any) map[string]any {
	return map[string]any{"repository": map[string]string{"full_name": "OpenRAE/rae"}, "pull_request": map[string]any{"number": 7, "body": body, "user": map[string]string{"login": "contributor"}, "head": map[string]string{"ref": "1799-go-policy-checks"}}}
}

func prBodyFixture(t *testing.T, event map[string]any, issues string) Request {
	t.Helper()
	dir := t.TempDir()
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	testWrite(t, dir, "event.json", data)
	testWrite(t, dir, "issues.json", []byte(issues))
	return Request{Tool: "pr-body", Root: dir, EventPath: filepath.Join(dir, "event.json"), IssuesFile: filepath.Join(dir, "issues.json")}
}
