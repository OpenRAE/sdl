package release

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const intakeTag = "implementations/go/v0.16.0"

// intakeClient answers the read requests of the intake step. GitHub finds only
// published releases by tag, so the client refuses that request for a draft.
const intakeClient = `#!/bin/bash
case "$*" in
  *"/releases/tags/"*) echo 'Not Found' >&2; exit 1 ;;
  *"/releases?per_page=100"*) cat "${INTAKE_SERVICE}/releases.json" ;;
  *"/git/matching-refs/tags/"*) cat "${INTAKE_SERVICE}/references.json" ;;
  *) exit 1 ;;
esac
`

type intakeRelease struct {
	ID     int      `json:"id"`
	Tag    string   `json:"tag_name"`
	Draft  bool     `json:"draft"`
	Target string   `json:"target_commitish"`
	Assets []string `json:"assets"`
}

func intakeScript(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../../../../.github/workflows/release-please.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				ID  string `yaml:"id"`
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err = yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	for _, step := range workflow.Jobs["resolve-release"].Steps {
		if step.ID == "resolve" {
			return step.Run
		}
	}
	t.Fatal("the intake step is absent")
	return ""
}

func intakeGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) // #nosec G204 -- Fixed arguments in a private test repository.
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestReleaseIntakeBindsOneUntaggedDraft(t *testing.T) {
	repository := t.TempDir()
	intakeGit(t, repository, "init", "-q", "-b", "main")
	intakeGit(t, repository, "config", "user.name", "Release Test")
	intakeGit(t, repository, "config", "user.email", "test@example.invalid")
	intakeGit(t, repository, "commit", "-q", "--allow-empty", "-m", "fix: earlier content")
	base := intakeGit(t, repository, "rev-parse", "HEAD")
	intakeGit(t, repository, "commit", "-q", "--allow-empty", "-m", "chore(main): release implementations/go 0.16.0")
	head := intakeGit(t, repository, "rev-parse", "HEAD")

	python := intakeRelease{ID: 7, Tag: "v0.15.0", Target: "main", Assets: []string{"wheel"}}
	draft := intakeRelease{ID: 42, Tag: intakeTag, Draft: true, Target: head, Assets: []string{}}
	public, moved, filled := draft, draft, draft
	public.Draft = false
	moved.Target = base
	filled.Assets = []string{"unexpected"}
	for name, tc := range map[string]struct {
		pages  [][]intakeRelease
		tagged bool
		bound  bool
	}{
		"draft":         {pages: [][]intakeRelease{{python}, {draft}}, bound: true},
		"absent":        {pages: [][]intakeRelease{{python}}},
		"ambiguous":     {pages: [][]intakeRelease{{draft}, {draft}}},
		"public":        {pages: [][]intakeRelease{{public}}},
		"other commit":  {pages: [][]intakeRelease{{moved}}},
		"with an asset": {pages: [][]intakeRelease{{filled}}},
		"tagged":        {pages: [][]intakeRelease{{draft}}, tagged: true},
	} {
		t.Run(name, func(t *testing.T) {
			output, err := runIntake(t, repository, head, tc.pages, tc.tagged)
			want := ""
			if tc.bound {
				want = "source_sha=" + head + "\nbase_sha=" + base + "\ntag=" + intakeTag + "\nrelease_id=42\n"
			}
			if output != want || (err == nil) != tc.bound {
				t.Errorf("output = %q, error = %v", output, err)
			}
		})
	}
}

func runIntake(t *testing.T, repository, head string, pages [][]intakeRelease, tagged bool) (string, error) {
	t.Helper()
	service := t.TempDir()
	references := [][]map[string]string{{}}
	if tagged {
		references = [][]map[string]string{{{"ref": "refs/tags/" + intakeTag}}}
	}
	for name, value := range map[string]any{"releases.json": pages, "references.json": references} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(service, name), data)
	}
	client := filepath.Join(service, "gh")
	if err := os.WriteFile(client, []byte(intakeClient), 0o700); err != nil { // #nosec G306 -- The private fake client must be executable.
		t.Fatal(err)
	}
	result := filepath.Join(service, "output")
	writeFixture(t, result, nil)
	cmd := exec.CommandContext(t.Context(), "/bin/bash", "-c", intakeScript(t)) // #nosec G204 -- Executes the repository intake script with a private fake client.
	cmd.Dir = repository
	cmd.Env = []string{
		"PATH=" + service + ":/usr/bin:/bin", "INTAKE_SERVICE=" + service, "GITHUB_OUTPUT=" + result,
		"GITHUB_REPOSITORY=OpenRAE/sdl", "RELEASE_TAG=" + intakeTag, "RELEASE_SHA=" + head, "WORKFLOW_SHA=" + head,
	}
	log, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Logf("%s", log)
	}
	output, err := os.ReadFile(result) // #nosec G304 -- Reads the private output of this test.
	if err != nil {
		t.Fatal(err)
	}
	return string(output), runErr
}
