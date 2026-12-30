package planning_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

const (
	shortageWait     = `{"schema_version":"participant-budget-shortage/v1","definitions":{"pause":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","otherwise":{"wait":20,"clock":"scenario-clock","then":"refuse"}}},"default":{"name":"pause","revision":1}}`
	shortageTruncate = `{"schema_version":"participant-budget-shortage/v1","definitions":{"end":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","single":{"tokens":{"truncate":"budget","assertion_ref":"participant-observation-recorded"}}}},"default":{"name":"end","revision":1}}`
	shortageEpisode  = `{"profile":"participant-episode-policy/v1","truncation_conditions":{"budget":{"assertion_refs":["participant-observation-recorded"],"evidence_requirement_refs":["objective-truth-evidence"]}}}`
)

func shortageFile(t *testing.T, name string, target any) {
	t.Helper()
	raw, err := fs.ReadFile(os.DirFS("../testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}

// shortageManifest gives the participant capability of the V3 fixture, with or
// without a joint offer for its demands.
func shortageManifest(t *testing.T, offered bool) binding.BackendManifestV2 {
	t.Helper()
	var cases []struct {
		Manifest struct {
			Contracts    []any `json:"supported_contract_versions"`
			Capabilities struct {
				Runtime map[string]any `json:"participant_runtime"`
				Time    any            `json:"time"`
			} `json:"capabilities"`
		} `json:"manifest"`
	}
	shortageFile(t, "autonomous-v3-support.json", &cases)
	source := cases[0].Manifest
	if offered {
		var offer any
		shortageFile(t, "budget-shortage-offer.json", &offer)
		source.Capabilities.Runtime["budget_shortage_policies"] = []any{offer}
	}
	return changeManifest(t, func(record map[string]any) {
		capabilities := requireType[map[string]any](t, record["capabilities"])
		capabilities["participant_runtime"], capabilities["time"] = source.Capabilities.Runtime, source.Capabilities.Time
		// The recorded envelope describes another scenario, so its contract stays out.
		contracts, seen := requireType[[]any](t, record["supported_contract_versions"]), map[any]bool{"realization-envelope-v1": true}
		for _, id := range contracts {
			seen[id] = true
		}
		for _, id := range source.Contracts {
			if !seen[id] {
				contracts = append(contracts, id)
			}
		}
		record["supported_contract_versions"] = contracts
	})
}

func shortageFindings(t *testing.T, policy string, offered bool) []string {
	t.Helper()
	var scenario map[string]any
	shortageFile(t, "participant-resource-profile.json", &scenario)
	specifications := requireType[map[string]any](t, scenario["behavior_specifications"])
	specification := requireType[map[string]any](t, specifications["participant-behavior"])
	specification["budget_shortage_policy"] = json.RawMessage(policy)
	specification["episode_policy"] = json.RawMessage(shortageEpisode)
	raw, err := json.Marshal(scenario)
	if err != nil {
		t.Fatal(err)
	}
	result, err := planning.PlanWithManifest(compile(t, string(raw)), shortageManifest(t, offered), planning.Options{})
	if err != nil {
		t.Fatal(err)
	}
	found := []string{}
	for _, finding := range result.Diagnostics {
		if finding.Code == "participant.autonomous-execution-unsupported" && strings.Contains(finding.Message, "budget shortage") {
			found = append(found, finding.Message)
		}
	}
	return found
}

func TestShortagePlanningMatchesTheCompletePolicy(t *testing.T) {
	if found := shortageFindings(t, shortageWait, true); len(found) != 0 {
		t.Errorf("a supported policy was refused: %v", found)
	}
	if found := shortageFindings(t, shortageWait, false); len(found) != 1 || !strings.HasPrefix(found[0], "no single budget shortage offer") {
		t.Errorf("an unsupported policy gave %v", found)
	}
	if found := shortageFindings(t, shortageTruncate, true); len(found) != 1 || !strings.Contains(found[0], "truncation without defined evidence") {
		t.Errorf("a truncation gave %v", found)
	}
}
