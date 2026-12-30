package admission

import (
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const shortageDefinitions = "ParticipantBudgetShortage"

// publishedShortage returns the shortage records of one published schema.
func publishedShortage(t *testing.T, name string) map[string]map[string]any {
	t.Helper()
	raw, err := fs.ReadFile(os.DirFS("../../../../contracts/schemas"), name)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Definitions map[string]map[string]any `json:"$defs"`
	}
	if err = json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	records := map[string]map[string]any{}
	for name, definition := range schema.Definitions {
		if strings.HasPrefix(name, shortageDefinitions) {
			records[name] = definition
		}
	}
	return records
}

func requireClosed(t *testing.T, records map[string]map[string]any) {
	t.Helper()
	for name, definition := range records {
		if definition["type"] == "object" && definition["additionalProperties"] != false {
			t.Errorf("%s is open", name)
		}
	}
}

// Every host of one record publishes the same closed definitions.
func TestShortageSchemasAgree(t *testing.T) {
	for owner, hosts := range map[string][]string{
		"sdl/sdl-authoring-input-v1.json": {
			"sdl/instantiated-scenario-v1.json", "sdl/materialized-scenario-v1.json",
			"sdl/instantiated-scenario-snapshot-v1.json", "sdl/instantiated-scenario-snapshot-v2.json",
			"satisfiability/scenario-satisfiability-evidence-v1.json", "satisfiability/scenario-satisfiability-evidence-v2.json",
		},
		"participant-runtime/participant-resource-budget-event-v1.json": {
			"snapshots/runtime-snapshot-v1.json", "control-plane/trial-outcome-v1.json",
		},
		"backend-manifest/backend-manifest-v2.json": nil,
	} {
		t.Run(owner, func(t *testing.T) {
			want := publishedShortage(t, owner)
			if len(want) == 0 {
				t.Fatal("the owner has no shortage records")
			}
			requireClosed(t, want)
			for _, host := range hosts {
				if diff := cmp.Diff(want, publishedShortage(t, host)); diff != "" {
					t.Errorf("%s (-owner +host):\n%s", host, diff)
				}
			}
		})
	}
}
