package conformance

import (
	"encoding/json"
	"io/fs"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type shortageBudget struct{ policy, snapshot []byte }

func (b shortageBudget) ResourceBudgetPolicy() []byte { return b.policy }
func (b shortageBudget) RuntimeSnapshot() []byte      { return b.snapshot }
func (b shortageBudget) ResourceBudgetUse() admission.ResourceBudgetUse {
	return admission.ResourceBudgetUse{OperationID: "dispatch-1", ParticipantAddress: "participant.behavior.participant-agent", EpisodeID: "episode-2", Refused: true}
}

func shortageFixture(t *testing.T, name string, target any) {
	t.Helper()
	raw, err := fs.ReadFile(os.DirFS("../processor/testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}

// shortageEvent gives a refused dispatch, its trusted context and its decision.
func shortageEvent(t *testing.T, change ...func(scenario map[string]json.RawMessage, specifications map[string]map[string]any)) (map[string]any, processor.BudgetShortageContext) {
	t.Helper()
	var scenario map[string]json.RawMessage
	var specifications map[string]map[string]any
	shortageFixture(t, "participant-resource-profile.json", &scenario)
	if err := json.Unmarshal(scenario["behavior_specifications"], &specifications); err != nil {
		t.Fatal(err)
	}
	specifications["participant-behavior"]["budget_shortage_policy"] = json.RawMessage(`{"schema_version":"participant-budget-shortage/v1","definitions":{"stop":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","otherwise":"refuse"}},"default":{"name":"stop","revision":1}}`)
	for _, apply := range change {
		apply(scenario, specifications)
	}
	raw, err := json.Marshal(specifications)
	if err != nil {
		t.Fatal(err)
	}
	scenario["behavior_specifications"] = raw
	if raw, err = json.Marshal(scenario); err != nil {
		t.Fatal(err)
	}
	parsed, err := sdl.Parse(raw, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(parsed, nil)
	if err != nil {
		t.Fatal(err)
	}
	var records struct {
		Event            map[string]any
		Policy, Snapshot json.RawMessage
	}
	shortageFixture(t, "budget-shortage-records.json", &records)
	records.Event["shortage"] = map[string]any{
		"schema_version": "participant-budget-shortage/v1", "name": "stop", "revision": 1, "policy_digest": shortageDigest(t, compiled.Model()),
		"candidate_id": "portal_login", "trigger": "on_refusal", "blockers": []string{"tokens"}, "response": "refuse",
	}
	return records.Event, processor.BudgetShortageContext{
		Model: compiled.Model(), Budget: shortageBudget{records.Policy, records.Snapshot}, CandidateID: "portal_login", Trigger: "on_refusal", Blockers: []string{"tokens"},
	}
}

func shortageDigest(t *testing.T, model processor.RuntimeModel) string {
	t.Helper()
	for _, resource := range model.View().ParticipantResources {
		var payload struct {
			Execution struct {
				Policy struct {
					Digest string `json:"policy_digest"`
				} `json:"budget_shortage_policy"`
			} `json:"autonomous_execution"`
		}
		if resource.Kind == "behavior-specification" && json.Unmarshal(resource.Payload.JSON(), &payload) == nil {
			return payload.Execution.Policy.Digest
		}
	}
	t.Fatal("missing compiled policy")
	return ""
}

func TestShortageEventNeedsItsTrustedContext(t *testing.T) {
	const id = "participant-resource-budget-event-v1"
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	if got := ValidationStrength(id); got != StrengthContextRequired {
		t.Errorf("strength = %q", got)
	}
	event, context := shortageEvent(t)
	missing, hidden, failed := context, context, context
	missing.CandidateID = ""
	hidden.Blockers = []string{"images", "tokens"}
	failed.ObservedFailureClass = "resource_exhausted"
	for _, test := range []struct {
		name    string
		context any
		want    []string
	}{
		{"supported", context, []string{}},
		{"no context", nil, []string{CodeSemanticContext}},
		{"other context", context.Budget, []string{CodeSemanticContext}},
		{"missing fact", missing, []string{CodeSemanticContext}},
		{"other blockers", hidden, []string{CodeSemanticInvalid}},
		{"failure that bypasses SEM-211", failed, []string{CodeSemanticInvalid}},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, encodeErr := json.Marshal(event)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			if got := codes(t, checker, id, raw, test.context); !slices.Equal(got, test.want) {
				t.Fatalf("codes = %v want %v", got, test.want)
			}
		})
	}
	event["transition"] = "commit"
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if got := codes(t, checker, id, raw, context); len(got) != 1 || got[0] == CodeSemanticContext {
		t.Errorf("a contradictory event gave %v", got)
	}
}
