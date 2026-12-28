package verification

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v3"
)

const (
	queueRef          = "refs/heads/gh-readonly-queue/dev/pr-2026-0123456789012345678901234567890123456789"
	resolveQueuedStep = "Resolve the queued pull request"
)

type gatedStep struct {
	Name string `yaml:"name"`
	If   string `yaml:"if"`
	Run  string `yaml:"run"`
}

type gatedJob struct {
	Steps []gatedStep `yaml:"steps"`
}

type gatedWorkflow struct {
	On   map[string]any      `yaml:"on"`
	Jobs map[string]gatedJob `yaml:"jobs"`
}

func readGatedWorkflow(t *testing.T, path string) gatedWorkflow {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- A workflow of this checkout.
	if err != nil {
		t.Fatal(err)
	}
	var workflow gatedWorkflow
	if err = yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	return workflow
}

func namedStep(t *testing.T, workflow, name string) gatedStep {
	t.Helper()
	for _, job := range readGatedWorkflow(t, "../../../../../.github/workflows/"+workflow).Jobs {
		for _, step := range job.Steps {
			if step.Name == name {
				return step
			}
		}
	}
	t.Fatalf("%s has no step %q", workflow, name)
	return gatedStep{}
}

// runWorkflowStep runs one repository-owned step with a local pull request reader.
func runWorkflowStep(t *testing.T, step gatedStep, pull string, environment ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "pull.json", pull)
	write(t, dir, "bin/gh", `#!/bin/bash
filter=.
while [ "$#" -gt 0 ]; do if [ "$1" = "--jq" ]; then filter="$2"; shift; fi; shift; done
exec jq -r "$filter" "${RUNNER_TEMP}/pull.json"
`)
	if err := os.Chmod(filepath.Join(dir, "bin/gh"), 0o700); err != nil { // #nosec G302 -- The test runs this private stub.
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", "-c", step.Run) // #nosec G204 G702 -- Execute the repository-owned step without credentials.
	cmd.Env = append(commandEnvironment(), "RUNNER_TEMP="+dir, "GITHUB_OUTPUT="+filepath.Join(dir, "output"), "GITHUB_REPOSITORY=OpenRAE/sdl",
		"PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, environment...)
	_, err := cmd.CombinedOutput()
	return dir, err
}

func TestQueuedPullRequestResolverFailsClosed(t *testing.T) {
	step := namedStep(t, "ci.yml", resolveQueuedStep)
	for name, tc := range map[string]struct {
		ref, base string
		resolves  bool
	}{
		"queue":          {queueRef, "dev", true},
		"feature branch": {"refs/heads/2026-feature", "dev", false},
		"other base":     {queueRef, "main", false},
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := runWorkflowStep(t, step, `{"base":{"ref":"`+tc.base+`"},"head":{"ref":"2026-queue"}}`, "QUEUE_REF="+tc.ref)
			if (err == nil) != tc.resolves {
				t.Fatalf("resolver = %v, want success %t", err, tc.resolves)
			}
			if !tc.resolves {
				return
			}
			output, err := os.ReadFile(filepath.Join(dir, "output")) // #nosec G304 -- A file of this test.
			if err != nil || string(output) != "number=2026\nhead-ref=2026-queue\n" {
				t.Errorf("resolver output = %q, %v", output, err)
			}
		})
	}
}

func TestPullRequestGuardsReadTheQueuedPullRequest(t *testing.T) {
	for _, workflow := range []string{"pr-title-lint.yml", "pr-body-policy.yml"} {
		step := namedStep(t, workflow, resolveQueuedStep)
		if step.If != "github.event_name == 'merge_group'" {
			t.Errorf("%s resolves on %q", workflow, step.If)
		}
		for _, base := range []string{"dev", "main"} {
			t.Run(workflow+" "+base, func(t *testing.T) {
				pull := `{"number":2026,"title":"fix: x","body":"b","base":{"ref":"` + base + `"}}`
				dir, err := runWorkflowStep(t, step, pull, "QUEUE_REF="+queueRef)
				if (err == nil) != (base == "dev") {
					t.Fatalf("resolver = %v for base %s", err, base)
				}
				if err != nil {
					return
				}
				checkResolvedEvent(t, dir, pull)
			})
		}
	}
}

func checkResolvedEvent(t *testing.T, dir, pull string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "pull-request-event.json")) // #nosec G304 -- A file of this test.
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err = json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal([]byte(`{"repository":{"full_name":"OpenRAE/sdl"},"pull_request":`+pull+`}`), &want); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

func TestSonarAnalyzesTheQueuedPullRequest(t *testing.T) {
	step := namedStep(t, "canonical-verification.yml", "Resolve the analysis target")
	for name, tc := range map[string]struct{ event, number, branch, want string }{
		"pull request":  {"pull_request", "", "", "args=\n"},
		"merge group":   {"merge_group", "2026", "2026-queue", "args=-Dsonar.pullrequest.key=2026 -Dsonar.pullrequest.branch=2026-queue -Dsonar.pullrequest.base=dev\n"},
		"no number":     {"merge_group", "", "2026-queue", ""},
		"no branch":     {"merge_group", "2026", "", ""},
		"unsafe branch": {"merge_group", "2026", "a b", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := runWorkflowStep(t, step, "{}", "EVENT_NAME="+tc.event, "PULL_REQUEST="+tc.number, "PULL_REQUEST_BRANCH="+tc.branch)
			if (err == nil) != (tc.want != "") {
				t.Fatalf("target = %v, want output %q", err, tc.want)
			}
			if err != nil {
				return
			}
			output, err := os.ReadFile(filepath.Join(dir, "output")) // #nosec G304 -- A file of this test.
			if err != nil || string(output) != tc.want {
				t.Errorf("target output = %q, %v, want %q", output, err, tc.want)
			}
		})
	}
}

func TestSonarStatusRequiresASuccessfulGate(t *testing.T) {
	step := namedStep(t, "ci.yml", "Preserve the required SonarCloud quality-gate status")
	for _, tc := range []struct {
		required, outcome string
		passes            bool
	}{
		{"true", "success", true},
		{"true", "failure", false},
		{"true", "", false},
		{"false", "", true},
		{"false", "failure", false},
	} {
		t.Run(tc.required+" "+tc.outcome, func(t *testing.T) {
			if _, err := runWorkflowStep(t, step, "{}", "SONAR_REQUIRED="+tc.required, "SONAR_OUTCOME="+tc.outcome); (err == nil) != tc.passes {
				t.Errorf("status = %v, want success %t", err, tc.passes)
			}
		})
	}
}

var mutationCommand = regexp.MustCompile(`\b(?:gremlins\s+unleash|goverify\s+mutation)\b`)

// mutationPolicy allows mutation tests only in a workflow that a person starts.
func mutationPolicy(workflow gatedWorkflow) error {
	for name, job := range workflow.Jobs {
		if !slices.ContainsFunc(job.Steps, func(step gatedStep) bool { return mutationCommand.MatchString(step.Run) }) {
			continue
		}
		if _, manual := workflow.On["workflow_dispatch"]; !manual || len(workflow.On) != 1 {
			return fmt.Errorf("job %s can start without a person: %v", name, workflow.On)
		}
	}
	return nil
}

func TestMutationTestsStartOnlyByHand(t *testing.T) {
	paths, err := filepath.Glob("../../../../../.github/workflows/*.y*ml")
	if err != nil || len(paths) == 0 {
		t.Fatalf("workflows = %v, %v", paths, err)
	}
	found := false
	for _, path := range paths {
		workflow := readGatedWorkflow(t, path)
		if err := mutationPolicy(workflow); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		for _, job := range workflow.Jobs {
			found = found || slices.ContainsFunc(job.Steps, func(step gatedStep) bool { return mutationCommand.MatchString(step.Run) })
		}
	}
	if !found {
		t.Error("no workflow runs the mutation tests")
	}
}

func TestMutationPolicyRejectsEachAutomaticTrigger(t *testing.T) {
	jobs := map[string]gatedJob{"mutation": {Steps: []gatedStep{{Run: "goverify mutation"}}}}
	if err := mutationPolicy(gatedWorkflow{On: map[string]any{"workflow_dispatch": nil}, Jobs: jobs}); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"push", "pull_request", "merge_group", "schedule", "workflow_call", "workflow_run", "repository_dispatch"} {
		if mutationPolicy(gatedWorkflow{On: map[string]any{event: nil}, Jobs: jobs}) == nil {
			t.Errorf("the policy admits %s", event)
		}
		if mutationPolicy(gatedWorkflow{On: map[string]any{"workflow_dispatch": nil, event: nil}, Jobs: jobs}) == nil {
			t.Errorf("the policy admits %s with a manual start", event)
		}
	}
}
