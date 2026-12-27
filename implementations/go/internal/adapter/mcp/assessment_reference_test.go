package mcp

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v3"
)

const repositoryRoot = "../../../../../"

func repositoryText(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(repositoryRoot + name) // #nosec G304 -- A fixed document of this checkout.
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func toolText(t *testing.T, tool, content string) string {
	t.Helper()
	s, err := New(Options{Release: recordedRelease})
	if err != nil {
		t.Fatal(err)
	}
	arguments, err := json.Marshal(map[string]string{"sdl_content": content})
	if err != nil {
		t.Fatal(err)
	}
	result := s.Call(t.Context(), tool, arguments)
	if result.IsError {
		t.Fatal(result.Text)
	}
	return result.Text
}

func yamlMapping(t *testing.T, text string) map[string]any {
	t.Helper()
	var document map[string]any
	if err := yaml.Unmarshal([]byte(text), &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func TestAssessmentReferenceMatchesAValidScenario(t *testing.T) {
	extract := regexp.MustCompile("(?s)```yaml\n(.*?)```").FindStringSubmatch(repositoryText(t, "docs/explain/reference/assessment-semantics.md"))
	if extract == nil {
		t.Fatal("the reference has no YAML extract")
	}
	example := repositoryText(t, "examples/scenarios/reconciliation-demo-v2.sdl.yaml")
	if got := toolText(t, "sdl_validate", example); !strings.HasPrefix(got, "VALID ") {
		t.Fatalf("sdl_validate = %.80q, want a valid scenario", got)
	}
	source := yamlMapping(t, example)
	want := map[string]any{"assertions": source["assertions"], "workflows": source["workflows"], "objectives": source["objectives"]}
	if diff := cmp.Diff(want, yamlMapping(t, extract[1])); diff != "" {
		t.Errorf("documented extract (-scenario +reference):\n%s", diff)
	}
}

func TestRejectedConditionFieldsHaveTheDocumentedLocation(t *testing.T) {
	reference := repositoryText(t, "docs/explain/reference/assessment-semantics.md")
	example := repositoryText(t, "examples/scenarios/reconciliation-demo-v2.sdl.yaml")
	for _, test := range []struct{ owner, path string }{
		{"objectives:", "/objectives/initial/success"},
		{"when:", "/workflows/flow/steps/branch/when"},
	} {
		before, after, _ := strings.Cut(example, test.owner)
		got := toolText(t, "sdl_diagnostics", before+test.owner+strings.Replace(after, "assertions:", "conditions:", 1))
		var result struct {
			Diagnostics []struct {
				Code string `json:"code"`
				Path string `json:"path"`
			} `json:"diagnostics"`
		}
		if err := json.Unmarshal([]byte(got), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Diagnostics) != 1 || result.Diagnostics[0].Path != test.path {
			t.Fatalf("sdl_diagnostics = %+v, want one at %s", result.Diagnostics, test.path)
		}
		if row := "`" + test.path + "` | `" + result.Diagnostics[0].Code + "` |"; !strings.Contains(reference, row) {
			t.Errorf("the reference has no row that ends with %q", row)
		}
	}
}
