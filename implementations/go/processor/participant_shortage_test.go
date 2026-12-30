package processor_test

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	shortageStop = `{"schema_version":"participant-budget-shortage/v1","definitions":{"stop":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","otherwise":"refuse"}},"default":{"name":"stop","revision":1}}`
	shortageFull = `{"schema_version":"participant-budget-shortage/v1","definitions":{
"spent":{"revision":2,"span":"dispatch","admission":"per_dispatch","trigger":"on_exhaustion","single":{"tokens":"refuse"}},
"pause":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","single":{"tokens":"refuse","images":"refuse"},"sets":[{"blockers":["tokens","images"],"response":{"wait":20,"clock":"scenario-clock","then":"refuse"}}],"otherwise":"refuse"}},
"default":{"name":"spent","revision":2},
"scopes":[{"scope":"/autonomous_execution/action_candidates/portal_login","policy":{"name":"pause","revision":1}}]}`
	shortageTruncate = `{"schema_version":"participant-budget-shortage/v1","definitions":{"end":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","single":{"tokens":{"truncate":"budget","assertion_ref":"participant-observation-recorded"}}}},"default":{"name":"end","revision":1}}`
	shortageEpisode  = `{"profile":"participant-episode-policy/v1","truncation_conditions":{"budget":{"assertion_refs":["participant-observation-recorded"],"evidence_requirement_refs":["objective-truth-evidence"]}}}`
)

func shortageMember(value any, path ...string) map[string]any {
	for _, name := range path {
		object, _ := value.(map[string]any)
		value = object[name]
	}
	object, _ := value.(map[string]any)
	return object
}

// shortageModel compiles the V3 fixture with a policy. An edit can change the
// specification before compilation.
func shortageModel(t *testing.T, policy string, edits ...func(map[string]any)) processor.RuntimeModel { //nolint:ireturn // The processor API returns an opaque model.
	t.Helper()
	return shortageCompile(t, policy, edits...).Model()
}

func shortageCompile(t *testing.T, policy string, edits ...func(map[string]any)) processor.Compilation { //nolint:ireturn // The processor API returns an opaque compilation.
	t.Helper()
	return shortageCompileFailures(t, policy, []any{"resource_exhausted"}, edits...)
}

// shortageCompileFailures adds failure classes to the action contract.
func shortageCompileFailures(t *testing.T, policy string, failures []any, edits ...func(map[string]any)) processor.Compilation { //nolint:ireturn // The processor API returns an opaque compilation.
	t.Helper()
	raw, err := os.ReadFile("testdata/participant-resource-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	decodeShortage(t, string(raw), &document)
	specification := shortageMember(document, "behavior_specifications", "participant-behavior")
	if policy != "" {
		specification["budget_shortage_policy"] = shortageValue(t, policy)
	}
	for _, edit := range edits {
		edit(specification)
	}
	action := shortageMember(document, "action_contracts", "probe-customer-portal-login")
	classes, _ := action["failure_classes"].([]any)
	action["failure_classes"] = append(classes, failures...)
	if raw, err = json.Marshal(document); err != nil {
		t.Fatal(err)
	}
	scenario, err := sdl.Parse(raw, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	return compiled
}

func decodeShortage(t *testing.T, raw string, target any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), target); err != nil {
		t.Fatal(err)
	}
}

func shortageValue(t *testing.T, raw string) any {
	t.Helper()
	var value any
	decodeShortage(t, raw, &value)
	return value
}

func shortagePayload(t *testing.T, model processor.RuntimeModel) map[string]any {
	t.Helper()
	for _, resource := range model.View().ParticipantResources {
		if resource.Kind == "behavior-specification" {
			var payload map[string]any
			decodeShortage(t, string(resource.Payload.JSON()), &payload)
			return shortageMember(payload, "autonomous_execution")
		}
	}
	t.Fatal("missing behavior specification")
	return nil
}

func TestShortageCompileResolvesTheEffectivePolicy(t *testing.T) {
	got := shortageMember(shortagePayload(t, shortageModel(t, shortageFull)), "budget_shortage_policy")
	want := shortageValue(t, `{"schema_version":"participant-budget-shortage/v1","definitions":{
"spent":{"revision":2,"span":"dispatch","admission":"per_dispatch","trigger":"on_exhaustion","single":{"tokens":"refuse"}},
"pause":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","single":{"tokens":"refuse","images":"refuse"},"sets":[{"blockers":["images","tokens"],"response":{"wait":20,"clock":"time.clock.scenario-clock","then":"refuse"}}],"otherwise":"refuse"}},
"selections":[{"candidate_id":"portal_login","governing_scope":"/autonomous_execution/action_candidates/portal_login","name":"pause","revision":1}]}`)
	recorded := got["policy_digest"]
	delete(got, "policy_digest")
	if diff := cmp.Diff(want, any(got)); diff != "" {
		t.Fatalf("compiled policy (-want +got): %s", diff)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := canonjson.Sorted(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if expected := digest.SHA256(canonical); recorded != expected {
		t.Fatalf("policy digest=%v want=%s", recorded, expected)
	}
}

func TestShortageCompileSelectsTheNearestScope(t *testing.T) {
	root := `"scopes":[{"scope":"/autonomous_execution","policy":{"name":"stop","revision":1}}]`
	for name, test := range map[string]struct{ policy, scope, selected string }{
		"default": {shortageStop, "", "stop"},
		"root":    {strings.Replace(shortageStop, `"default":{"name":"stop","revision":1}`, root, 1), "/autonomous_execution", "stop"},
		"nearest": {strings.Replace(shortageFull, `"default":{"name":"spent","revision":2},
"scopes":[`, `"scopes":[{"scope":"/autonomous_execution","policy":{"name":"spent","revision":2}},`, 1), "/autonomous_execution/action_candidates/portal_login", "pause"},
	} {
		t.Run(name, func(t *testing.T) {
			policy := shortageMember(shortagePayload(t, shortageModel(t, test.policy)), "budget_shortage_policy")
			selections, ok := policy["selections"].([]any)
			if !ok || len(selections) != 1 {
				t.Fatalf("selections=%v", policy["selections"])
			}
			if selected := shortageMember(selections[0]); selected["governing_scope"] != test.scope || selected["name"] != test.selected {
				t.Fatalf("selection=%v", selected)
			}
		})
	}
}

func TestShortageCompileIgnoresOrderAndCoversContent(t *testing.T) {
	digestOf := func(policy string) any {
		return shortageMember(shortagePayload(t, shortageModel(t, policy)), "budget_shortage_policy")["policy_digest"]
	}
	original := digestOf(shortageFull)
	if permuted := digestOf(strings.Replace(shortageFull, `["tokens","images"]`, `["images","tokens"]`, 1)); permuted != original {
		t.Error("the blocker order changed the policy digest")
	}
	if changed := digestOf(strings.Replace(shortageFull, `"wait":20`, `"wait":10`, 1)); changed == original {
		t.Error("a changed rule with the same revision kept the policy digest")
	}
}

func TestShortageCompileResolvesTruncation(t *testing.T) {
	model := shortageModel(t, shortageTruncate, func(specification map[string]any) {
		specification["episode_policy"] = shortageValue(t, shortageEpisode)
	})
	single := shortageMember(shortagePayload(t, model), "budget_shortage_policy", "definitions", "end", "single")
	want := map[string]any{"truncate": "budget", "assertion_ref": "evaluation.assertion.participant-observation-recorded"}
	if diff := cmp.Diff(any(want), single["tokens"]); diff != "" {
		t.Fatalf("truncation (-want +got): %s", diff)
	}
}

// A policy changes only its own compiled members.
func TestShortageCompatibilityPreservesOtherContent(t *testing.T) {
	without, with := shortagePayload(t, shortageModel(t, "")), shortagePayload(t, shortageModel(t, shortageFull))
	if _, present := without["budget_shortage_policy"]; present {
		t.Fatal("an omitted policy added a compiled member")
	}
	with = maps.Clone(with)
	delete(with, "budget_shortage_policy")
	if diff := cmp.Diff(without, with); diff != "" {
		t.Fatalf("a policy changed other compiled content: %s", diff)
	}
	if !slices.Contains(slices.Collect(maps.Keys(with)), "resource_demands") {
		t.Fatal("the fixture has no demands")
	}
}
