package verification

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

const signedMessage = "fix: x\n\nSigned-off-by: A Person <a@example.com>"

type signOffRepository struct {
	t   *testing.T
	dir string
}

func (r signOffRepository) git(args ...string) string {
	r.t.Helper()
	cmd := exec.CommandContext(r.t.Context(), "git", args...) // #nosec G204 -- The tests supply fixed Git operations for a private repository.
	cmd.Dir = r.dir
	cmd.Env = append(commandEnvironment(), "GIT_CONFIG_GLOBAL="+os.DevNull)
	output, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func (r signOffRepository) commit(message string) string {
	r.t.Helper()
	r.git("commit", "--allow-empty", "-m", message)
	return r.git("rev-parse", "HEAD")
}

// check runs the workflow step and returns its report.
func (r signOffRepository) check() (string, error) {
	r.t.Helper()
	step := namedStep(r.t, "sign-off.yml", "Require a sign-off on each commit")
	cmd := exec.CommandContext(r.t.Context(), "bash", "-c", step.Run) // #nosec G204 G702 -- Execute the repository-owned step without credentials.
	cmd.Dir = r.dir
	cmd.Env = commandEnvironment()
	output, err := cmd.CombinedOutput()
	return string(output), err
}

// newSignOffRepository has an unsigned commit that is already on `dev`.
func newSignOffRepository(t *testing.T) signOffRepository {
	t.Helper()
	r := signOffRepository{t, t.TempDir()}
	r.git("init", "-q", "-b", "work")
	r.git("config", "user.name", "A Person")
	r.git("config", "user.email", "a@example.com")
	r.git("config", "commit.gpgsign", "false")
	r.commit("chore: earlier commit")
	r.git("update-ref", "refs/remotes/origin/dev", "HEAD")
	return r
}

func TestSignOffAcceptsSignedAndIntegratedCommits(t *testing.T) {
	r := newSignOffRepository(t)
	if output, err := r.check(); err != nil {
		t.Fatalf("a commit on dev is not new: %v: %s", err, output)
	}
	r.commit(signedMessage)
	if output, err := r.check(); err != nil {
		t.Fatalf("a signed commit was refused: %v: %s", err, output)
	}
}

func TestSignOffReportsEachUnsignedCommit(t *testing.T) {
	for name, message := range map[string]string{
		"absent":   "fix: x",
		"empty":    "fix: x\n\nSigned-off-by:",
		"no email": "fix: x\n\nSigned-off-by: A Person",
		"in prose": "fix: x\n\nIt has no Signed-off-by: A Person <a@example.com>",
	} {
		t.Run(name, func(t *testing.T) {
			r := newSignOffRepository(t)
			unsigned := r.commit(message)
			signed := r.commit(signedMessage)
			output, err := r.check()
			if err == nil || !strings.Contains(output, unsigned) || strings.Contains(output, signed) {
				t.Fatalf("report = %q, %v; want only the unsigned commit", output, err)
			}
		})
	}
}

func TestSignOffExemptsOnlyTheMergeCommit(t *testing.T) {
	r := newSignOffRepository(t)
	r.git("switch", "-q", "-c", "side")
	r.commit(signedMessage)
	r.git("switch", "-q", "work")
	r.git("merge", "--no-ff", "--no-edit", "side")
	if output, err := r.check(); err != nil {
		t.Fatalf("a merge commit was refused: %v: %s", err, output)
	}
	r.git("switch", "-q", "side")
	unsigned := r.commit("fix: x")
	r.git("switch", "-q", "work")
	r.git("merge", "--no-ff", "--no-edit", "side")
	if output, err := r.check(); err == nil || !strings.Contains(output, unsigned) {
		t.Fatalf("report = %q, %v; want the merged unsigned commit", output, err)
	}
}

func TestSignOffFailsWhenGitFails(t *testing.T) {
	if output, err := (signOffRepository{t, t.TempDir()}).check(); err == nil {
		t.Fatalf("the check passed without a repository: %s", output)
	}
}

func TestSignOffRunsOnEveryPullRequestAndMergeGroup(t *testing.T) {
	triggers := readGatedWorkflow(t, "../../../../../.github/workflows/sign-off.yml").On
	pull, _ := triggers["pull_request"].(map[string]any)
	if pull == nil || pull["branches"] != nil || pull["paths"] != nil || pull["paths-ignore"] != nil {
		t.Errorf("pull_request trigger = %v, want no filter", triggers["pull_request"])
	}
	if triggers["merge_group"] == nil {
		t.Error("the required check does not run on a merge group")
	}
}
