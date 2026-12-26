package verification

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// regressionBase runs the workflow step that selects the replay base.
func (r signOffRepository) regressionBase(base, cutover string) (string, error) {
	r.t.Helper()
	output := filepath.Join(r.t.TempDir(), "output")
	step := namedStep(r.t, "canonical-verification.yml", "Select the regression base")
	cmd := exec.CommandContext(r.t.Context(), "bash", "-c", step.Run) // #nosec G204 G702 -- Execute the repository-owned step without credentials.
	cmd.Dir = r.dir
	cmd.Env = append(commandEnvironment(), "GITHUB_OUTPUT="+output, "EXPECTED_SHA="+r.git("rev-parse", "HEAD"),
		"REQUESTED_BASE="+base, "CUTOVER_REVISION="+cutover)
	if _, err := cmd.CombinedOutput(); err != nil {
		return "", err
	}
	data, err := os.ReadFile(output) // #nosec G304 -- A file of this test.
	return strings.TrimSpace(string(data)), err
}

// A base from before the Go cutover has no verifier and no Go package to replay.
func TestRegressionReplaySelectsABaseWithAVerifier(t *testing.T) {
	r := newSignOffRepository(t)
	before := r.git("rev-parse", "HEAD")
	write(t, r.dir, "implementations/tooling/go/cmd/regressiontest/main.go", "package main\n")
	r.git("add", ".")
	cutover := r.commit(signedMessage)
	later := r.commit(signedMessage)
	r.commit(signedMessage)
	for name, tc := range map[string]struct{ base, want string }{
		"with a verifier":    {later, later},
		"before the cutover": {before, cutover},
		"no base":            {"", later},
		"new branch":         {strings.Repeat("0", 40), later},
	} {
		if got, err := r.regressionBase(tc.base, cutover); err != nil || got != "revision="+tc.want {
			t.Errorf("%s: base = %q, %v; want %s", name, got, err, tc.want)
		}
	}
	if got, err := r.regressionBase("dev", cutover); err == nil {
		t.Errorf("a branch name gave base %q", got)
	}
	r.git("switch", "-q", "--orphan", "other")
	r.commit(signedMessage)
	unrelated := r.git("rev-parse", "HEAD")
	r.git("switch", "-q", "work")
	if got, err := r.regressionBase(before, unrelated); err == nil {
		t.Errorf("a cutover revision outside the candidate history gave base %q", got)
	}
}
