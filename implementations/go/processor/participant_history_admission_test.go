package processor

import (
	"encoding/json"
	"os"
	"strings"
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

func runEpisodeGroundingCheck(t *testing.T, participant string, behaviorRaw any, episodesRaw any) (participantEpisodeHistories, int) {
	t.Helper()
	analysis := newParticipantHistoryAnalysis(participantHistoryAuthority{})
	var parseErr error
	if analysis.episodes, parseErr = parseParticipantEpisodeRaw(rawJSON(episodesRaw)); parseErr != nil {
		t.Fatalf("parseParticipantEpisodeRaw returned unexpected error: %v", parseErr)
	}
	var history []json.RawMessage
	if decodeErr := participantDecode(rawJSON(behaviorRaw), &history); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	analysis.normalize(history, participant, false)
	findings, checkErr := analysis.checks()
	if checkErr != nil {
		t.Fatal(checkErr)
	}
	return analysis.episodes, len(findings)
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
		checkEpisodeSequenceAgreement(t, owner, participant, sequence, valid)
	}
	checkEpisodeConflictAgreement(t, owner, participant)
	checkEpisodeReusedHeadFault(t, owner, participant)
}

func checkEpisodeSequenceAgreement(t *testing.T, owner *admission.Validator, participant string, sequence json.Number, valid bool) {
	t.Helper()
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
	_, findingCount := runEpisodeGroundingCheck(t, participant, histories[participant], episodes)
	if (admitted == nil) != valid || (findingCount == 0) != valid {
		t.Errorf("sequence %s: valid = %v, admission %v, processor findings=%d", sequence, valid, admitted, findingCount)
	}
}

func checkEpisodeConflictAgreement(t *testing.T, owner *admission.Validator, participant string) {
	t.Helper()
	for name, conflict := range map[string][]any{
		"conflicting-terminal-reasons": {
			usageFields{"event_type": "episode_initialized", "timestamp": "2026-04-11T10:00:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0"), "control_action": "initialize"},
			usageFields{"event_type": "episode_completed", "timestamp": "2026-04-11T10:01:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0"), "terminal_reason": "completed"},
			usageFields{"event_type": "episode_timed_out", "timestamp": "2026-04-11T10:02:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0"), "terminal_reason": "timed_out"},
		},
		"running-after-terminal": {
			usageFields{"event_type": "episode_initialized", "timestamp": "2026-04-11T10:00:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0"), "control_action": "initialize"},
			usageFields{"event_type": "episode_completed", "timestamp": "2026-04-11T10:01:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0"), "terminal_reason": "completed"},
			usageFields{"event_type": "episode_running", "timestamp": "2026-04-11T10:02:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0")},
		},
	} {
		t.Run(name, func(t *testing.T) {
			records := readUsageRecords(t)
			usageMember(records.Snapshot, "participant_episode_history")[participant] = conflict
			delete(usageMember(records.Snapshot, "participant_episode_results"), participant)
			histories := usageMember(records.Snapshot, "participant_behavior_history")
			source := usageItem(usageItem(usageItem(histories, participant, 2), "outcome_interpretations", 0), "source_bindings", 0)
			source["source_layer"], source["observed_value"] = "participant_episode_status", "completed"

			_, admitted := owner.Validate("participant-resource-budget-event-v1", rawJSON(records.Event), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, records)
			_, findingCount := runEpisodeGroundingCheck(t, participant, histories[participant], conflict)
			if admitted == nil || findingCount == 0 {
				t.Fatalf("%s: expected rejection by both owners, admission=%v processor findings=%d", name, admitted, findingCount)
			}
			if !strings.Contains(admitted.Error(), "contract-semantic-mismatch") {
				t.Fatalf("%s: expected contract-semantic-mismatch from admission, got %v", name, admitted)
			}
		})
	}
}

func checkEpisodeReusedHeadFault(t *testing.T, owner *admission.Validator, participant string) {
	t.Helper()
	t.Run("reused-head-id-preserves-context-required", func(t *testing.T) {
		records := readUsageRecords(t)
		reused := []any{
			usageFields{"event_type": "episode_initialized", "timestamp": "2026-04-11T10:00:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0"), "control_action": "initialize"},
			usageFields{"event_type": "episode_reset", "timestamp": "2026-04-11T10:01:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("1"), "control_action": "reset"},
			usageFields{"event_type": "episode_completed", "timestamp": "2026-04-11T10:02:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("1"), "terminal_reason": "completed"},
		}
		usageMember(records.Snapshot, "participant_episode_history")[participant] = reused
		delete(usageMember(records.Snapshot, "participant_episode_results"), participant)
		histories := usageMember(records.Snapshot, "participant_behavior_history")
		source := usageItem(usageItem(usageItem(histories, participant, 2), "outcome_interpretations", 0), "source_bindings", 0)
		source["source_layer"], source["observed_value"] = "participant_episode_status", "completed"

		_, admitted := owner.Validate("participant-resource-budget-event-v1", rawJSON(records.Event), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, records)
		if admitted == nil || !strings.Contains(admitted.Error(), "contract-semantic-context-required") {
			t.Fatalf("expected contract-semantic-context-required for reused head ID, got %v", admitted)
		}
	})
}

func TestParticipantEpisodeGroundingLineage(t *testing.T) {
	t.Parallel()
	const participant = "participant.behavior.green"
	records := readUsageRecords(t)
	histories := usageMember(records.Snapshot, "participant_behavior_history")
	source := usageItem(usageItem(usageItem(histories, participant, 2), "outcome_interpretations", 0), "source_bindings", 0)
	source["source_layer"], source["observed_value"] = "participant_episode_status", "completed"

	reused := []any{
		usageFields{"event_type": "episode_initialized", "timestamp": "2026-04-11T10:00:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0"), "control_action": "initialize"},
		usageFields{"event_type": "episode_reset", "timestamp": "2026-04-11T10:01:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("1"), "control_action": "reset"},
		usageFields{"event_type": "episode_completed", "timestamp": "2026-04-11T10:02:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("1"), "terminal_reason": "completed"},
	}
	if _, count := runEpisodeGroundingCheck(t, participant, histories[participant], reused); count == 0 {
		t.Fatal("expected grounding violation for conflicting episode lineage")
	}

	foreignMap := map[string]any{
		participant: []any{
			usageFields{"event_type": "episode_initialized", "timestamp": "2026-04-11T10:00:00Z", "participant_address": "participant.behavior.foreign", "episode_id": "green-2", "sequence_number": json.Number("0"), "control_action": "initialize"},
			usageFields{"event_type": "episode_completed", "timestamp": "2026-04-11T10:01:00Z", "participant_address": "participant.behavior.foreign", "episode_id": "green-2", "sequence_number": json.Number("0"), "terminal_reason": "completed"},
		},
	}
	if _, count := runEpisodeGroundingCheck(t, participant, histories[participant], foreignMap); count == 0 {
		t.Fatal("expected grounding violation for foreign participant episode history")
	}

	forwardEpisodes := []any{
		usageFields{"event_type": "episode_reset", "timestamp": "2026-04-11T10:00:00Z", "participant_address": participant, "episode_id": "green-1", "sequence_number": json.Number("1"), "control_action": "reset", "details": map[string]any{"previous_episode_id": "green-2"}},
		usageFields{"event_type": "episode_reset", "timestamp": "2026-04-11T10:01:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("2"), "control_action": "reset", "details": map[string]any{"previous_episode_id": "green-1"}},
		usageFields{"event_type": "episode_completed", "timestamp": "2026-04-11T10:02:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("2"), "terminal_reason": "completed"},
	}
	if _, count := runEpisodeGroundingCheck(t, participant, histories[participant], forwardEpisodes); count == 0 {
		t.Fatal("expected grounding violation for forward predecessor conflict")
	}

	checkEmptyMappingKeyGrounding(t, participant)
}

func checkEmptyMappingKeyGrounding(t *testing.T, participant string) {
	t.Helper()
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	validEvents := []any{
		usageFields{"event_type": "episode_initialized", "timestamp": "2026-04-11T10:00:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0"), "control_action": "initialize"},
		usageFields{"event_type": "episode_completed", "timestamp": "2026-04-11T10:01:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("0"), "terminal_reason": "completed"},
	}
	validKeyFrag, err := admission.AdmitFragment(owner, admission.RealizationValue, map[string]any{participant: validEvents}, participantRelationLimits())
	if err != nil {
		t.Fatal(err)
	}
	emptyKeyFrag, err := admission.AdmitFragment(owner, admission.RealizationValue, map[string]any{"": validEvents}, participantRelationLimits())
	if err != nil {
		t.Fatal(err)
	}
	pubRecords := readUsageRecords(t)
	pubHistories := usageMember(pubRecords.Snapshot, "participant_behavior_history")
	obs := usageItem(pubHistories, participant, 2)
	obs["temporal_contexts"] = []any{}
	sb := usageItem(usageItem(obs, "outcome_interpretations", 0), "source_bindings", 0)
	sb["source_layer"], sb["observed_value"] = "participant_episode_status", "completed"
	historyFrag, err := admission.AdmitFragment(owner, admission.RealizationValue, pubHistories[participant], participantRelationLimits())
	if err != nil {
		t.Fatal(err)
	}
	admittingModel := &runtimeModel{participants: compiledParticipants{
		actions: map[string]participantAction{"participant.action-contract.query": {}},
		boundaries: map[string]participantBoundary{"participant.observation-boundary.query": {
			ViewRelationTimeline: []viewSnapshot{{
				EffectiveOrder: "-1",
				ViewRelation: map[string]string{
					"visible":         "observable",
					"evidence.detail": "evidence_only",
					"evidence.answer": "evidence_only",
					"evidence.edge":   "evidence_only",
				},
			}},
		}},
	}}
	if validFindings, vErr := ParticipantBehaviorHistoryViolations(admittingModel, participant, historyFrag, validKeyFrag); vErr != nil || len(validFindings) != 0 {
		t.Fatalf("expected correctly keyed mapping to pass ParticipantBehaviorHistoryViolations, findings=%v err=%v", validFindings, vErr)
	}
	emptyFindings, eErr := ParticipantBehaviorHistoryViolations(admittingModel, participant, historyFrag, emptyKeyFrag)
	if eErr != nil || len(emptyFindings) == 0 {
		t.Fatalf("expected ParticipantBehaviorHistoryViolations to reject empty mapping key grounding, findings=%v err=%v", emptyFindings, eErr)
	}
	if !strings.Contains(emptyFindings[0].Message, "participant_episode_status") {
		t.Fatalf("expected missing participant_episode_status grounding diagnostic, got %q", emptyFindings[0].Message)
	}
}

func TestParticipantEpisodeGroundingReasons(t *testing.T) {
	t.Parallel()
	const participant = "participant.behavior.green"
	for _, tc := range []struct {
		eventType string
		reason    string
	}{
		{"episode_completed", "completed"},
		{"episode_timed_out", "timed_out"},
		{"episode_truncated", "truncated"},
		{"episode_interrupted", "interrupted"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			records := readUsageRecords(t)
			episodes := []any{
				usageFields{"event_type": "episode_initialized", "timestamp": "2026-04-11T10:00:00Z", "participant_address": participant, "episode_id": "green-1", "sequence_number": json.Number("0"), "control_action": "initialize"},
				usageFields{"event_type": "episode_completed", "timestamp": "2026-04-11T10:00:30Z", "participant_address": participant, "episode_id": "green-1", "sequence_number": json.Number("0"), "terminal_reason": "completed"},
				usageFields{"event_type": "episode_restarted", "timestamp": "2026-04-11T10:01:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("1"), "control_action": "restart", "details": map[string]any{"previous_episode_id": "green-1"}},
				usageFields{"event_type": tc.eventType, "timestamp": "2026-04-11T10:02:00Z", "participant_address": participant, "episode_id": "green-2", "sequence_number": json.Number("1"), "terminal_reason": tc.reason},
			}
			histories := usageMember(records.Snapshot, "participant_behavior_history")
			source := usageItem(usageItem(usageItem(histories, participant, 2), "outcome_interpretations", 0), "source_bindings", 0)
			source["source_layer"], source["observed_value"] = "participant_episode_status", tc.reason

			parsed, count := runEpisodeGroundingCheck(t, participant, histories[participant], episodes)
			if !parsed.statuses[participantEpisodeKey{participant, "green-1"}]["completed"] {
				t.Fatal("earlier attempt green-1 terminal outcome lost after replacement")
			}
			if !parsed.statuses[participantEpisodeKey{participant, "green-2"}][tc.reason] {
				t.Fatalf("current attempt green-2 missing reason %q", tc.reason)
			}
			if count != 0 {
				t.Fatalf("reason %s failed grounding with %d findings", tc.reason, count)
			}
		})
	}
}
