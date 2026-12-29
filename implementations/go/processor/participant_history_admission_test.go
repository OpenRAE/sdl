package processor

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

type usageFields = map[string]any

// usageMember returns an object member.
func usageMember(record usageFields, name string) usageFields {
	value, _ := record[name].(usageFields)
	return value
}

// usageItem returns one item of a list member.
func usageItem(record usageFields, name string, index int) usageFields {
	items, _ := record[name].([]any)
	item, _ := items[index].(usageFields)
	return item
}

// usageRecords supplies the records of one usage event to admission.
type usageRecords struct{ Event, Policy, Snapshot usageFields }

func (r usageRecords) ResourceBudgetPolicy() []byte { return rawJSON(r.Policy) }
func (r usageRecords) RuntimeSnapshot() []byte      { return rawJSON(r.Snapshot) }
func (r usageRecords) ResourceBudgetUse() admission.ResourceBudgetUse {
	return admission.ResourceBudgetUse{OperationID: "action-1", ParticipantAddress: "participant.behavior.green", EpisodeID: "green-2", ActionInstanceID: "green-action"}
}

func readUsageRecords(t *testing.T) usageRecords {
	t.Helper()
	raw, err := os.ReadFile("testdata/participant-usage-event.json")
	if err != nil {
		t.Fatal(err)
	}
	var records usageRecords
	if err := participantDecode(raw, &records); err != nil {
		t.Fatal(err)
	}
	return records
}

// TestParticipantHistoryAgreesWithAdmission gives each changed history to admission
// and to the processor check that needs no compiled scenario.
func TestParticipantHistoryAgreesWithAdmission(t *testing.T) {
	t.Parallel()
	owner, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	edge := func(o usageFields) usageFields { return usageItem(o, "attribution_edges", 0) }
	outcome := func(o usageFields) usageFields { return usageItem(o, "outcome_interpretations", 0) }
	source := func(o usageFields, index int) usageFields { return usageItem(outcome(o), "source_bindings", index) }
	target := func(o usageFields) usageFields { return usageItem(outcome(o), "target_bindings", 0) }
	repeated := []any{"same", "same"}
	for name, c := range map[string]struct {
		valid  bool
		change func(attempt, observed usageFields)
	}{
		"complete":                 {true, func(_, _ usageFields) {}},
		"other-interaction":        {true, func(a, _ usageFields) { a["interaction_class"] = "coordination" }},
		"joint-without-order":      {false, func(a, _ usageFields) { delete(a, "realized_order") }},
		"order-without-joint":      {false, func(a, _ usageFields) { delete(a, "joint_action_set_id") }},
		"fraction-order":           {false, func(a, _ usageFields) { a["realized_order"] = json.Number("1.0") }},
		"negative-zero-order":      {true, func(a, _ usageFields) { a["realized_order"] = json.Number("-0") }},
		"exponent-order":           {false, func(a, _ usageFields) { a["realized_order"] = json.Number("1e0") }},
		"interaction-without-ref":  {false, func(a, _ usageFields) { a["interaction_class"] = "coordination"; delete(a, "interaction_ref") }},
		"ref-without-interaction":  {false, func(a, _ usageFields) { delete(a, "interaction_class") }},
		"interaction-alone":        {false, func(a, _ usageFields) { delete(a, "joint_action_set_id"); delete(a, "realized_order") }},
		"contention-without-state": {false, func(a, _ usageFields) { delete(a, "shared_state_refs") }},
		"repeated-shared-state":    {false, func(a, _ usageFields) { a["shared_state_refs"] = repeated }},
		"attempt-details":          {false, func(a, _ usageFields) { a["details"] = usageFields{"visible_refs": []any{"visible"}} }},
		"repeated-visible-ref":     {false, func(_, o usageFields) { usageMember(o, "details")["visible_refs"] = []any{"visible", "visible"} }},
		"repeated-disclosed-ref":   {false, func(_, o usageFields) { usageMember(o, "details")["disclosed_refs"] = repeated }},
		"attempt-edge":             {false, func(a, o usageFields) { a["attribution_edges"] = o["attribution_edges"] }},
		"attempt-outcome":          {false, func(a, o usageFields) { a["outcome_interpretations"] = o["outcome_interpretations"] }},
		"repeated-context": {false, func(_, o usageFields) {
			o["temporal_contexts"] = []any{usageItem(o, "temporal_contexts", 0), usageItem(o, "temporal_contexts", 0)}
		}},
		"repeated-event-point": {false, func(_, o usageFields) { usageItem(o, "temporal_contexts", 0)["event_points"] = []any{"start", "start"} }},
		"repeated-edge":        {false, func(_, o usageFields) { o["attribution_edges"] = []any{edge(o), edge(o)} }},
		"edge-participant":     {false, func(_, o usageFields) { edge(o)["participant_address"] = "participant.behavior.red" }},
		"edge-episode":         {false, func(_, o usageFields) { edge(o)["episode_id"] = "green-1" }},
		"edge-point":           {false, func(_, o usageFields) { edge(o)["observation_point"] = "green-action:other" }},
		"edge-cause":           {false, func(_, o usageFields) { usageMember(edge(o), "cause_candidate")["ref"] = "other-action" }},
		"edge-effect":          {false, func(_, o usageFields) { usageMember(edge(o), "effect_candidate")["ref"] = "unknown" }},
		"edge-outcome-rule": {false, func(_, o usageFields) {
			usageMember(edge(o), "effect_candidate")["candidate_kind"] = "downstream_outcome"
		}},
		"edge-limitations": {false, func(_, o usageFields) { edge(o)["limitations"] = repeated }},
		"edge-adjacency": {false, func(_, o usageFields) {
			edge(o)["support_class"] = "replay_support"
			usageMember(edge(o), "ordering_basis")["basis_kind"] = "timestamp_adjacency"
		}},
		"repeated-outcome":    {false, func(_, o usageFields) { o["outcome_interpretations"] = []any{outcome(o), outcome(o)} }},
		"outcome-rule":        {false, func(_, o usageFields) { outcome(o)["rule_address"] = "answer" }},
		"outcome-participant": {false, func(_, o usageFields) { outcome(o)["participant_address"] = "participant.behavior.red" }},
		"outcome-episode":     {false, func(_, o usageFields) { outcome(o)["episode_id"] = "green-1" }},
		"outcome-point":       {false, func(_, o usageFields) { outcome(o)["observation_point"] = "green-action:other" }},
		"outcome-evidence":    {false, func(_, o usageFields) { outcome(o)["evidence_refs"] = []any{"unknown"} }},
		"repeated-source":     {false, func(_, o usageFields) { source(o, 1)["source_id"] = "action" }},
		"source-action":       {false, func(_, o usageFields) { source(o, 0)["ref"] = "participant.action-contract.other" }},
		"source-status":       {false, func(_, o usageFields) { source(o, 0)["observed_value"] = "failed" }},
		"source-claim":        {false, func(_, o usageFields) { source(o, 1)["ref"] = "unknown" }},
		"source-evidence":     {false, func(_, o usageFields) { source(o, 1)["evidence_refs"] = []any{"unknown"} }},
		"source-episode":      {false, func(_, o usageFields) { source(o, 0)["source_layer"] = "participant_episode_status" }},
		"target-governance":   {false, func(_, o usageFields) { delete(target(o), "governance_ref") }},
		"target-evidence":     {false, func(_, o usageFields) { target(o)["evidence_refs"] = []any{"unknown"} }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			records := readUsageRecords(t)
			histories := usageMember(records.Snapshot, "participant_behavior_history")
			c.change(usageItem(histories, "participant.behavior.green", 0), usageItem(histories, "participant.behavior.green", 2))
			_, admitted := owner.Validate("participant-resource-budget-event-v1", rawJSON(records.Event), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, records)
			findings, err := ParticipantHistoryViolations(rawJSON(histories["participant.behavior.green"]))
			if err != nil {
				t.Fatal(err)
			}
			if (admitted == nil) != c.valid || (len(findings) == 0) != c.valid {
				t.Fatalf("valid = %v, admission %v, processor %v", c.valid, admitted, findings)
			}
		})
	}
}

// TestParticipantEpisodeEndAgreesWithAdmission gives the same episode history
// to both owners as evidence for an outcome.
func TestParticipantEpisodeEndAgreesWithAdmission(t *testing.T) {
	t.Parallel()
	owner, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	const participant = "participant.behavior.green"
	for sequence, valid := range map[json.Number]bool{"0": true, "-0": true, "-1": false, "0.0": false, "0e0": false} {
		records := readUsageRecords(t)
		event := func(kind string, number json.Number) usageFields {
			return usageFields{"event_type": kind, "timestamp": "2026-04-11T10:02:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": number}
		}
		start, end := event("episode_initialized", "0"), event("episode_completed", sequence)
		start["control_action"], end["terminal_reason"] = "initialize", "completed"
		episodes := []any{start, end}
		usageMember(records.Snapshot, "participant_episode_history")[participant] = episodes
		histories := usageMember(records.Snapshot, "participant_behavior_history")
		source := usageItem(usageItem(usageItem(histories, participant, 2), "outcome_interpretations", 0), "source_bindings", 0)
		source["source_layer"], source["observed_value"] = "participant_episode_status", "completed"

		_, admitted := owner.Validate("participant-resource-budget-event-v1", rawJSON(records.Event), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, records)
		analysis := newParticipantHistoryAnalysis(participantHistoryAuthority{})
		if analysis.episodes, err = parseParticipantEpisodeRaw(rawJSON(episodes)); err != nil {
			t.Fatal(err)
		}
		var history []json.RawMessage
		if err := participantDecode(rawJSON(histories[participant]), &history); err != nil {
			t.Fatal(err)
		}
		analysis.normalize(history, participant, false)
		findings, err := analysis.checks()
		if err != nil || (admitted == nil) != valid || (len(findings) == 0) != valid {
			t.Errorf("sequence %s: valid = %v, admission %v, processor %v %v", sequence, valid, admitted, findings, err)
		}
	}
}
