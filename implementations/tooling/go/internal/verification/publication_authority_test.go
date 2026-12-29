package verification

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v3"
)

const onlyMain = "github.ref == 'refs/heads/main'"

type authorityJob struct {
	If          string            `yaml:"if"`
	Needs       any               `yaml:"needs"`
	Permissions map[string]string `yaml:"permissions"`
	Environment any               `yaml:"environment"`
	Steps       []struct {
		If   string         `yaml:"if"`
		Run  string         `yaml:"run"`
		Uses string         `yaml:"uses"`
		With map[string]any `yaml:"with"`
	} `yaml:"steps"`
}

type authorityWorkflow struct {
	On          map[string]any          `yaml:"on"`
	Permissions map[string]string       `yaml:"permissions"`
	Jobs        map[string]authorityJob `yaml:"jobs"`
}

func readAuthorityWorkflow(t *testing.T, name string) (authorityWorkflow, string) {
	t.Helper()
	data, err := os.ReadFile("../../../../../.github/workflows/" + name) // #nosec G304 -- A fixed workflow of this checkout.
	if err != nil {
		t.Fatal(err)
	}
	var workflow authorityWorkflow
	if err = yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	return workflow, string(data)
}

func TestScorecardHoldsOnlyItsPublicationRights(t *testing.T) {
	workflow, source := readAuthorityWorkflow(t, "scorecard.yml")
	if workflow.Permissions == nil || len(workflow.Permissions) != 0 {
		t.Errorf("workflow permissions = %v, want none", workflow.Permissions)
	}
	events := []string{}
	for event := range workflow.On {
		events = append(events, event)
	}
	slices.Sort(events)
	if diff := cmp.Diff([]string{"branch_protection_rule", "push", "schedule"}, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	push, _ := workflow.On["push"].(map[string]any)
	if diff := cmp.Diff([]any{"main"}, push["branches"]); diff != "" {
		t.Errorf("push branches (-want +got):\n%s", diff)
	}
	analysis := workflow.Jobs["analysis"]
	want := map[string]string{"contents": "read", "security-events": "write", "id-token": "write"}
	if diff := cmp.Diff(want, analysis.Permissions); diff != "" || len(workflow.Jobs) != 1 {
		t.Errorf("%d jobs, permissions (-want +got):\n%s", len(workflow.Jobs), diff)
	}
	if strings.Contains(source, "SCORECARD_TOKEN") {
		t.Error("the workflow names a stored credential")
	}
	checkScorecardSteps(t, analysis)
}

func checkScorecardSteps(t *testing.T, analysis authorityJob) {
	t.Helper()
	inputs := map[string]map[string]any{
		"ossf/scorecard-action":             {"results_file": "results.sarif", "results_format": "sarif", "publish_results": "true"},
		"step-security/harden-runner":       {"egress-policy": "audit"},
		"github/codeql-action/upload-sarif": {"sarif_file": "results.sarif"},
	}
	pinned := regexp.MustCompile(`^[^@]+@[0-9a-f]{40}$`)
	for _, step := range analysis.Steps {
		action, _, _ := strings.Cut(step.Uses, "@")
		if !pinned.MatchString(step.Uses) {
			t.Errorf("action %q has no immutable pin", step.Uses)
		}
		if expected, reviewed := inputs[action]; reviewed {
			if diff := cmp.Diff(expected, step.With); diff != "" {
				t.Errorf("%s inputs (-want +got):\n%s", action, diff)
			}
			delete(inputs, action)
		}
	}
	if len(inputs) != 0 {
		t.Errorf("missing steps: %v", inputs)
	}
}

// Only the deployment job on main can publish the documentation. The build job,
// which runs pull request content, has read access only.
func TestDocumentationPublishesOnlyFromMain(t *testing.T) {
	workflow, _ := readAuthorityWorkflow(t, "docs.yml")
	readOnly := map[string]string{"contents": "read"}
	if diff := cmp.Diff(readOnly, workflow.Permissions); diff != "" {
		t.Errorf("workflow permissions (-want +got):\n%s", diff)
	}
	if len(workflow.Jobs) != 3 {
		t.Fatalf("jobs = %d", len(workflow.Jobs))
	}
	build, deploy := workflow.Jobs["build"], workflow.Jobs["deploy"]
	if build.Environment != nil || build.Permissions != nil {
		t.Errorf("the build job can publish: %v %v", build.Environment, build.Permissions)
	}
	checkSiteUpload(t, build)
	want := map[string]string{"pages": "write", "id-token": "write"}
	if diff := cmp.Diff(want, deploy.Permissions); diff != "" || deploy.If != onlyMain || deploy.Needs != "build" {
		t.Errorf("deployment: if %q, needs %v, permissions (-want +got):\n%s", deploy.If, deploy.Needs, diff)
	}
	if len(deploy.Steps) != 1 || !strings.HasPrefix(deploy.Steps[0].Uses, "actions/deploy-pages@") {
		t.Errorf("the deployment job does more than deploy: %v", deploy.Steps)
	}
}

// External hosts can fail at any time. Only a manual run contacts them, so they
// cannot fail a pull request or a publication.
func TestDocumentationChecksExternalLinksOnlyOnManualRuns(t *testing.T) {
	workflow, _ := readAuthorityWorkflow(t, "docs.yml")
	if _, manual := workflow.On["workflow_dispatch"]; !manual {
		t.Error("the workflow has no manual trigger")
	}
	commands := map[string][]string{}
	for name, job := range workflow.Jobs {
		for _, step := range job.Steps {
			if strings.Contains(step.Run, "make -C docs") {
				commands[name] = append(commands[name], step.Run)
			}
		}
	}
	want := map[string][]string{"build": {"make -C docs docs-local"}, "external-links": {"make -C docs docs-links"}}
	if diff := cmp.Diff(want, commands); diff != "" {
		t.Errorf("documentation commands (-want +got):\n%s", diff)
	}
	links := workflow.Jobs["external-links"]
	if links.If != "github.event_name == 'workflow_dispatch'" || links.Permissions != nil || links.Environment != nil {
		t.Errorf("external links: if %q, permissions %v, environment %v", links.If, links.Permissions, links.Environment)
	}
}

func checkSiteUpload(t *testing.T, build authorityJob) {
	t.Helper()
	uploads := 0
	for _, step := range build.Steps {
		if !strings.HasPrefix(step.Uses, "actions/upload-pages-artifact@") {
			continue
		}
		uploads++
		if step.If != onlyMain || step.With["path"] != "docs/_build/html" {
			t.Errorf("site upload: if %q, with %v", step.If, step.With)
		}
	}
	if uploads != 1 {
		t.Errorf("site uploads = %d", uploads)
	}
}

// Exit code 183 cancels a Read the Docs build. A pull request preview is
// cancelled, and a published version builds.
func TestReadTheDocsBuildsOnlyPublishedVersions(t *testing.T) {
	data, err := os.ReadFile("../../../../../.readthedocs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Build struct {
			Jobs struct {
				PostCheckout []string `yaml:"post_checkout"`
			} `yaml:"jobs"`
		} `yaml:"build"`
	}
	if err = yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	for versionType, want := range map[string]int{"external": 183, "branch": 0, "tag": 0} {
		cmd := exec.CommandContext(t.Context(), "bash", "-ec", strings.Join(config.Build.Jobs.PostCheckout, "\n")) // #nosec G204 G702 -- Execute the repository-owned step without credentials.
		cmd.Env = append(commandEnvironment(), "READTHEDOCS_VERSION_TYPE="+versionType, "READTHEDOCS_VERSION=2082")
		code := 0
		if exit := (*exec.ExitError)(nil); errors.As(cmd.Run(), &exit) {
			code = exit.ExitCode()
		}
		if code != want {
			t.Errorf("%s build: exit code %d, want %d", versionType, code, want)
		}
	}
}
