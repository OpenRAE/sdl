package processor_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

const budgetStateReference = "participant.autonomous-execution.red.resource-budget-state.tokens"

// Admission accepts a space in a budget identifier.
const spacedBudgetStateReference = "participant.autonomous-execution.red.resource-budget-state.model tokens"

// Admission accepts a policy address that starts with the separator.
const separatorBudgetStateReference = ".resource-budget-state.p.resource-budget-state.tokens"

const budgetViewBoundary = "participant.observation-boundary.red-view"

type budgetViewCase struct {
	// declare names the reference in the scenario, where the rules require it.
	declare func(scenario map[string]any)
	// show names the reference in the terminal observation.
	show func(observed map[string]any)
	// field is the place of the reference in the observation.
	field string
}

func viewList(value any) []any {
	list, _ := value.([]any)
	return list
}

func viewMember(value any, path ...any) map[string]any {
	for _, step := range path {
		switch key := step.(type) {
		case string:
			object, _ := value.(map[string]any)
			value = object[key]
		case int:
			list, _ := value.([]any)
			value = list[key]
		}
	}
	object, _ := value.(map[string]any)
	return object
}

func appendReference(record map[string]any, field, ref string) {
	list, _ := record[field].([]any)
	record[field] = append(slices.Clone(list), ref)
}

// budgetViewCases names the reference in each kind of observation field.
func budgetViewCases(t *testing.T, ref string) map[string]budgetViewCase {
	t.Helper()
	var recorded []any
	fixture := participantTransportFixture(t, participantHistoryReference(t), "alias-attribution-observable-nodes-web")
	if err := json.Unmarshal(fixture.Input, &recorded); err != nil {
		t.Fatal(err)
	}
	edge := func(o map[string]any) {
		attribution := maps.Clone(viewMember(recorded, 2, "attribution_edges", 0))
		attribution["effect_candidate"] = map[string]any{"candidate_kind": "detection", "ref": ref, "description": "budget use"}
		o["attribution_edges"] = []any{attribution}
		appendReference(viewMember(o, "action_result"), "observations", ref)
	}
	// at adds the reference to a list of the observation.
	at := func(field, list string, path ...any) budgetViewCase {
		return budgetViewCase{show: func(o map[string]any) { appendReference(viewMember(o, path...), list, ref) }, field: field}
	}
	declared := func(c budgetViewCase, list string, path ...any) budgetViewCase {
		c.declare = func(s map[string]any) { appendReference(viewMember(s, path...), list, ref) }
		return c
	}
	rule := []any{"outcome_interpretation_rules", "scan-evidence-objective", "source_bindings", 2}
	source := []any{"outcome_interpretations", 0, "source_bindings", 2}
	return map[string]budgetViewCase{
		"visible":     at("details.visible_refs[1]", "visible_refs", "details"),
		"disclosed":   at("details.disclosed_refs[0]", "disclosed_refs", "details"),
		"evidence":    at("details.evidence_refs[1]", "evidence_refs", "details"),
		"observation": at("action_result.observations[1]", "observations", "action_result"),
		"support": declared(at("action_result.preconditions[0].support_refs[1]", "support_refs", "action_result", "preconditions", 0),
			"support_refs", "action_contracts", "scan", "preconditions", 0),
		"target":                  declared(at("action_result.effects[0].target_refs[0]", "target_refs", "action_result", "effects", 0), "target_refs", "action_contracts", "scan", "effects", 0),
		"provenance":              declared(at("outcome_interpretations[0].source_bindings[2].provenance_refs[1]", "provenance_refs", source...), "provenance_refs", rule...),
		"result-diagnostic":       at("action_result.diagnostics[0]", "diagnostics", "action_result"),
		"precondition-diagnostic": at("action_result.preconditions[0].diagnostics[0]", "diagnostics", "action_result", "preconditions", 0),
		"effect-diagnostic":       at("action_result.effects[0].diagnostics[0]", "diagnostics", "action_result", "effects", 0),
		"outcome-diagnostic":      at("outcome_interpretations[0].diagnostics[0]", "diagnostics", "outcome_interpretations", 0),
		"source-diagnostic":       at("outcome_interpretations[0].source_bindings[2].diagnostics[0]", "diagnostics", source...),
		"target-diagnostic":       at("outcome_interpretations[0].target_bindings[0].diagnostics[0]", "diagnostics", "outcome_interpretations", 0, "target_bindings", 0),
		"attribution":             {show: edge, field: "attribution_edges[0].effect_candidate.ref"},
		"source": {
			declare: func(s map[string]any) { viewMember(s, rule...)["ref"] = ref },
			show:    func(o map[string]any) { viewMember(o, source...)["ref"] = ref },
			field:   "outcome_interpretations[0].source_bindings[2].ref",
		},
	}
}

// budgetView gives the scenario, the history and the snapshot entries of a case.
type budgetView struct {
	fixture participantHistoryCase
	history []any
	model   processor.RuntimeModel
	entries map[string]any
}

func newBudgetView(t *testing.T, c budgetViewCase, boundary func(map[string]any)) *budgetView {
	t.Helper()
	vectors := participantHistoryReference(t)
	view := &budgetView{fixture: participantTransportFixture(t, vectors, "alias-provenance-observable-nodes-web"), entries: map[string]any{}}
	var scenario map[string]any
	if json.Unmarshal([]byte(vectors.Sources[view.fixture.Source]), &scenario) != nil || json.Unmarshal(view.fixture.Input, &view.history) != nil {
		t.Fatal("the history fixture is not valid")
	}
	if c.declare != nil {
		c.declare(scenario)
	}
	boundary(viewMember(scenario, "observation_boundaries", "red-view"))
	// The recorded observation shows a service that has no view rule.
	viewMember(view.history, 2, "details")["visible_refs"] = []any{"nodes.web"}
	c.show(viewMember(view.history, 2))
	view.model = toolSupportModel(t, toolSupportSource{Text: string(requireJSON(t, scenario))})
	for _, resource := range view.model.View().ParticipantResources {
		var payload map[string]any
		if err := json.Unmarshal(resource.Payload.JSON(), &payload); err != nil {
			t.Fatal(err)
		}
		view.entries[resource.Address] = map[string]any{"address": resource.Address, "payload": payload}
	}
	return view
}

// compiled returns the history findings with the authority of the scenario.
func (v *budgetView) compiled(t *testing.T) []string {
	t.Helper()
	input, err := participantFragment(t, admission.RealizationValue, requireJSON(t, v.history))
	if err != nil {
		t.Fatal(err)
	}
	findings, err := processor.ParticipantBehaviorHistoryViolations(v.model, v.fixture.Participant, input, participantHistoryEpisodeInput(t, v.fixture.Episodes))
	if err != nil {
		t.Fatal(err)
	}
	return participantFindings(findings)
}

// snapshot returns the history findings with the authority of the entries.
func (v *budgetView) snapshot(t *testing.T) []string {
	t.Helper()
	// A snapshot has no aliases, so the history names the canonical reference.
	if refs := viewList(viewMember(v.history, 2, "details")["visible_refs"]); len(refs) > 0 {
		refs[0] = "provision.node.web"
	}
	findings, err := processor.ParticipantSnapshotHistoryViolations(requireJSON(t, map[string]any{
		"entries": v.entries, "participant_behavior_history": map[string]any{v.fixture.Participant: v.history},
	}))
	if err != nil {
		t.Fatal(err)
	}
	return participantFindings(findings)
}

// authoredView adds a view rule for the reference.
func authoredView(ref, field, disposition string) func(map[string]any) {
	return func(boundary map[string]any) {
		appendReference(boundary, field, ref)
		rules, _ := boundary["view_rules"].([]any)
		boundary["view_rules"] = append(slices.Clone(rules), map[string]any{
			"information_ref": ref, "boundary_class": "observable_resource", "disposition": disposition,
			"visibility_basis": "declared budget view", "disclosure_rule": "the author discloses this budget", "evidence_refs": []any{"evidence.alert"},
		})
	}
}

func budgetRefused(messages []string, field string) bool {
	return slices.Contains(messages, "observation field "+field+" names a resource budget state without a view rule")
}

func TestParticipantBudgetReferenceNeedsViewRule(t *testing.T) {
	t.Parallel()
	for label, ref := range map[string]string{"token": budgetStateReference, "spaced": spacedBudgetStateReference, "separator": separatorBudgetStateReference} {
		for name, c := range budgetViewCases(t, ref) {
			t.Run(label+"/"+name, func(t *testing.T) {
				t.Parallel()
				checkBudgetReference(t, ref, c, name == "evidence")
			})
		}
	}
}

func checkBudgetReference(t *testing.T, ref string, c budgetViewCase, evidence bool) {
	t.Helper()
	rule, hidden := authoredView(ref, "hidden_refs", "disclosed"), authoredView(ref, "hidden_refs", "hidden")
	if evidence {
		rule = authoredView(ref, "evidence_refs", "evidence_only")
	}
	view := newBudgetView(t, c, rule)
	if messages := view.compiled(t); len(messages) > 0 {
		t.Errorf("a view rule does not permit the reference: %v", messages)
	}
	if messages := view.snapshot(t); len(messages) > 0 {
		t.Errorf("the snapshot refuses an authored view rule: %v", messages)
	}
	for label, boundary := range map[string]func(map[string]any){
		"undeclared": func(map[string]any) {},
		"hidden":     hidden,
		"evidence":   func(b map[string]any) { appendReference(b, "evidence_refs", ref) },
		"observable": func(b map[string]any) { appendReference(b, "observable_refs", ref) },
	} {
		view := newBudgetView(t, c, boundary)
		if messages := view.compiled(t); !budgetRefused(messages, c.field) {
			t.Errorf("%s reference without a view rule was accepted: %v", label, messages)
		}
		if messages := view.snapshot(t); !budgetRefused(messages, c.field) {
			t.Errorf("the snapshot shows a %s reference without a view rule: %v", label, messages)
		}
	}
}

// The runtime supplies the snapshot entries, so a missing entry or an added
// relation gives no permission.
func TestParticipantBudgetSnapshotViewNeedsAuthoredRule(t *testing.T) {
	t.Parallel()
	c := budgetViewCases(t, budgetStateReference)["observation"]
	for name, change := range map[string]func(entries, payload map[string]any){
		"missing-boundary": func(entries, _ map[string]any) { delete(entries, budgetViewBoundary) },
		"added-relation": func(_, payload map[string]any) {
			for index := range viewList(payload["view_relation_timeline"]) {
				viewMember(payload["view_relation_timeline"], index, "view_relation")[budgetStateReference] = "disclosed"
			}
		},
		"no-specification": func(_, payload map[string]any) { delete(payload, "spec") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			boundary := authoredView(budgetStateReference, "hidden_refs", "disclosed")
			if name == "added-relation" {
				boundary = func(map[string]any) {}
			}
			view := newBudgetView(t, c, boundary)
			change(view.entries, viewMember(view.entries, budgetViewBoundary, "payload"))
			if messages := view.snapshot(t); !budgetRefused(messages, c.field) {
				t.Errorf("the snapshot shows the reference: %v", messages)
			}
		})
	}
}

// budgetTransition gives an authored transition of the budget reference. The
// attempt of the action is its anchor.
func budgetTransition(from, to, instance string) map[string]any {
	kind := "concealment"
	if to == "disclosed" {
		kind = "disclosure"
	}
	return map[string]any{
		"transition_id": "budget", "transition_kind": kind, "information_ref": budgetStateReference,
		"trigger": "authored action anchor", "effective_from": "episode-step:" + instance + ":attempt", "effective_order": 10, "history_event_type": "action_attempted",
		"action_instance_id": instance, "from_disposition": from, "to_disposition": to, "evidence_refs": []any{"evidence.alert"}, "certainty": "high", "latency_profile": "action boundary", "disclosure_rule": "the author discloses this budget",
	}
}

// newTransitionView gives the reference a view rule and a transition.
func newTransitionView(t *testing.T, c budgetViewCase, from, to, instance string) *budgetView {
	t.Helper()
	return newBudgetView(t, c, func(boundary map[string]any) {
		authoredView(budgetStateReference, "hidden_refs", from)(boundary)
		boundary["view_transitions"] = []any{budgetTransition(from, to, instance)}
	})
}

func TestParticipantBudgetReferenceFollowsViewTransition(t *testing.T) {
	t.Parallel()
	c := budgetViewCases(t, budgetStateReference)["observation"]
	for _, step := range []struct {
		from, to string
		shown    bool
	}{{"hidden", "disclosed", true}, {"disclosed", "concealed", false}} {
		t.Run(step.to, func(t *testing.T) {
			t.Parallel()
			view := newTransitionView(t, c, step.from, step.to, "scan-0001")
			for authority, messages := range map[string][]string{"compiled": view.compiled(t), "snapshot": view.snapshot(t)} {
				if step.shown && len(messages) > 0 || !step.shown && !budgetRefused(messages, c.field) {
					t.Errorf("%s authority gives %v", authority, messages)
				}
			}
		})
	}
}

// The runtime supplies the relation, the transitions and the timeline of a
// snapshot, so they cannot change the view that the specification declares.
func TestParticipantBudgetSnapshotReplaysAuthoredView(t *testing.T) {
	t.Parallel()
	c := budgetViewCases(t, budgetStateReference)["observation"]
	disclose := func(view *budgetView) {
		payload := viewMember(view.entries, budgetViewBoundary, "payload")
		payload["view_transitions"] = []any{}
		timeline := viewList(payload["view_relation_timeline"])[:1]
		viewMember(timeline, 0, "view_relation")[budgetStateReference] = "disclosed"
		payload["view_relation_timeline"] = timeline
	}
	t.Run("omitted-concealment", func(t *testing.T) {
		t.Parallel()
		view := newTransitionView(t, c, "disclosed", "concealed", "scan-0001")
		disclose(view)
		if messages := view.snapshot(t); !budgetRefused(messages, c.field) {
			t.Errorf("the snapshot shows a concealed reference: %v", messages)
		}
	})
	t.Run("unresolved-concealment", func(t *testing.T) {
		t.Parallel()
		view := newTransitionView(t, c, "disclosed", "concealed", "scan-0002")
		disclose(view)
		if messages := view.snapshot(t); !budgetRefused(messages, c.field) {
			t.Errorf("the snapshot hides the missing anchor of a concealment: %v", messages)
		}
	})
	t.Run("later-disclosure", func(t *testing.T) {
		t.Parallel()
		view := newTransitionView(t, c, "hidden", "disclosed", "scan-0002")
		disclose(view)
		later := maps.Clone(viewMember(view.history, 0))
		later["action_instance_id"] = "scan-0002"
		view.history = append(view.history, later)
		for authority, messages := range map[string][]string{"compiled": view.compiled(t), "snapshot": view.snapshot(t)} {
			if !budgetRefused(messages, c.field) {
				t.Errorf("%s authority permits an early reference: %v", authority, messages)
			}
		}
	})
	t.Run("decimal-order", func(t *testing.T) {
		t.Parallel()
		view := newTransitionView(t, c, "disclosed", "concealed", "scan-0001")
		disclose(view)
		viewMember(view.entries, budgetViewBoundary, "payload", "spec", "view_transitions", 0)["effective_order"] = json.Number("10.0")
		if messages := view.snapshot(t); !budgetRefused(messages, c.field) {
			t.Errorf("the snapshot hides a concealment with a decimal order: %v", messages)
		}
	})
	for name, change := range map[string]func(spec map[string]any){
		"conflicting-rules": authoredView(budgetStateReference, "hidden_refs", "disclosed"),
		"incomplete-rule": func(spec map[string]any) {
			spec["view_rules"] = []any{map[string]any{"information_ref": budgetStateReference, "disposition": "disclosed"}}
		},
		"undisclosed-rule": func(spec map[string]any) {
			rules := viewList(spec["view_rules"])
			rule := viewMember(rules, len(rules)-1)
			rule["disposition"] = "disclosed"
			delete(rule, "disclosure_rule")
		},
		"transition-without-rule": func(spec map[string]any) {
			transition := budgetTransition("hidden", "disclosed", "scan-0001")
			delete(transition, "from_disposition")
			spec["view_rules"], spec["view_transitions"] = []any{}, []any{transition}
		},
		"transition-from-other-disposition": func(spec map[string]any) {
			spec["view_transitions"] = []any{budgetTransition("concealed", "disclosed", "scan-0001")}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			view := newBudgetView(t, c, authoredView(budgetStateReference, "hidden_refs", "hidden"))
			change(viewMember(view.entries, budgetViewBoundary, "payload", "spec"))
			if messages := view.snapshot(t); !budgetRefused(messages, c.field) {
				t.Errorf("the snapshot shows a reference with an invalid specification: %v", messages)
			}
		})
	}
}

// An integer has no size limit, and the scan must not change this rule.
func TestParticipantBudgetScanKeepsLargeInteger(t *testing.T) {
	t.Parallel()
	c := budgetViewCase{show: func(o map[string]any) {
		o["joint_action_set_id"], o["realized_order"] = "joint", json.Number("1"+strings.Repeat("0", 400))
	}}
	view := newBudgetView(t, c, func(map[string]any) {})
	if messages := append(view.compiled(t), view.snapshot(t)...); len(messages) > 0 {
		t.Errorf("a large integer was refused: %v", messages)
	}
}

// The measurements of a result are accounting evidence.
func TestParticipantBudgetMeasurementIsNotAView(t *testing.T) {
	t.Parallel()
	c := budgetViewCase{show: func(o map[string]any) {
		viewMember(o, "action_result")["resource_measurements"] = []any{map[string]any{
			"budget_state_ref": budgetStateReference, "operation_id": "scan-0001", "execution_generation": 1, "resource_kind": "inference_tokens", "unit": "tokens",
			"meter_profile_ref": "tokenizer.example/v1", "measured": 1, "evidence_refs": []any{"evidence.alert"},
		}}
	}}
	view := newBudgetView(t, c, func(map[string]any) {})
	if messages := append(view.compiled(t), view.snapshot(t)...); len(messages) > 0 {
		t.Errorf("a measurement was refused: %v", messages)
	}
}
