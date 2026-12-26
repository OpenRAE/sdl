package release

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v3"
)

func provenanceStep(t *testing.T, name string) (string, map[string]string) {
	t.Helper()
	data, err := os.ReadFile(name) // #nosec G304 -- A workflow of this checkout.
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Run string            `yaml:"run"`
				Env map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err = yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	for _, step := range workflow.Jobs["attest"].Steps {
		if strings.Contains(step.Run, "provenance.json") {
			return step.Run, step.Env
		}
	}
	t.Fatalf("%s has no provenance step", name)
	return "", nil
}

func writeProvenance(t *testing.T, f *releaseFixture, script string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "bash", "-c", script) // #nosec G204 G702 -- Execute the repository-owned step without credentials.
	cmd.Dir = filepath.Dir(f.dist)
	cmd.Env = append(releaseEnvironment(false), "PATH="+os.Getenv("PATH"), "RUNNER_TEMP="+cmd.Dir,
		"SOURCE_SHA="+f.identity.SourceSHA, "RELEASE_TAG="+f.identity.Tag, "BUILDER_REF="+f.identity.WorkflowRef,
		"GITHUB_SERVER_URL=https://github.com", "GITHUB_REPOSITORY="+f.identity.Repository,
		"GITHUB_WORKFLOW_REF="+f.identity.Repository+"/.github/workflows/release-please.yml@refs/heads/go-cutover",
		"GITHUB_WORKFLOW_SHA="+f.identity.WorkflowSHA, "GITHUB_RUN_ID="+f.identity.RunID, "GITHUB_RUN_ATTEMPT="+f.identity.RunAttempt,
		"GITHUB_EVENT_NAME=push", "GITHUB_REPOSITORY_ID=7", "GITHUB_REPOSITORY_OWNER_ID=8", "RUNNER_ENVIRONMENT=github-hosted")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("provenance step: %v\n%s", err, output)
	}
	data, err := os.ReadFile(filepath.Join(cmd.Dir, "provenance.json")) // #nosec G304 -- A file of this test.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// GitHub refuses a predicate that does not have each parameter of its workflow
// build type: https://actions.github.io/buildtypes/workflow/v1.
func TestProvenanceStepWritesTheGitHubWorkflowBuildType(t *testing.T) {
	for _, name := range []string{".github/workflows/go-release.yml", "implementations/tooling/release/go-release.yml"} {
		t.Run(name, func(t *testing.T) {
			f := nativeFixture(t)
			script, env := provenanceStep(t, filepath.Join("../../../../..", name))
			if env["BUILDER_REF"] != "${{ job.workflow_ref }}" {
				t.Errorf("builder = %q; want the workflow that defines the job", env["BUILDER_REF"])
			}
			var got map[string]any
			data := writeProvenance(t, f, script)
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			repository := "https://github.com/OpenRAE/rae"
			want := map[string]any{
				"buildDefinition": map[string]any{
					"buildType": "https://actions.github.io/buildtypes/workflow/v1",
					"externalParameters": map[string]any{"workflow": map[string]any{
						"ref": "refs/heads/go-cutover", "repository": repository, "path": ".github/workflows/release-please.yml",
					}},
					"internalParameters": map[string]any{
						"github": map[string]any{
							"event_name": "push", "repository_id": "7", "repository_owner_id": "8", "runner_environment": "github-hosted",
						},
					},
					"resolvedDependencies": []any{map[string]any{
						"uri": "git+" + repository + "@refs/heads/go-cutover", "digest": map[string]any{"gitCommit": f.identity.SourceSHA},
					}},
				},
				"runDetails": map[string]any{
					"builder":  map[string]any{"id": repository + "/.github/workflows/go-release.yml@refs/heads/go-cutover"},
					"metadata": map[string]any{"invocationId": repository + "/actions/runs/42/attempts/1"},
				},
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("predicate (-want +got):\n%s", diff)
			}
			checkAdmittedPredicate(t, f, got)
		})
	}
}

func checkAdmittedPredicate(t *testing.T, f *releaseFixture, predicate map[string]any) {
	t.Helper()
	record := f.index.Subjects[0].File
	data, err := json.Marshal([]any{map[string]any{"verificationResult": map[string]any{"statement": map[string]any{
		"predicateType": "https://slsa.dev/provenance/v1", "predicate": predicate,
		"subject": []any{map[string]any{"name": record.Filename, "digest": map[string]string{"sha256": record.SHA256}}},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = verifyStatement(data, f.identity, record); err != nil {
		t.Errorf("admission refused the predicate: %v", err)
	}
	foreign := f.identity
	foreign.WorkflowRef = "OpenRAE/rae/.github/workflows/go-release.yml@refs/heads/other"
	if err = verifyStatement(data, foreign, record); failureCode(err) != runIdentityMismatchCode {
		t.Errorf("predicate of another branch: %v", err)
	}
}
