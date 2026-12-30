package admission

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const (
	attributionMismatch = "contract-semantic-mismatch"
	attributionMissing  = "contract-semantic-context-required"
	greenParticipant    = "participant.behavior.green"
	redParticipant      = "participant.behavior.red"
	budgetFixtures      = "fixtures/participant-runtime/participant-resource-budget-"
)

// budgetRecords holds one event and the records that a consumer supplies for it.
type budgetRecords struct {
	policy, snapshot, state, pool, event map[string]any
	use                                  ResourceBudgetUse
}

type budgetContext struct {
	policy, snapshot []byte
	use              ResourceBudgetUse
}

func (c budgetContext) ResourceBudgetPolicy() []byte         { return c.policy }
func (c budgetContext) RuntimeSnapshot() []byte              { return c.snapshot }
func (c budgetContext) ResourceBudgetUse() ResourceBudgetUse { return c.use }

type budgetCase struct {
	name, code string
	change     func(*budgetRecords)
}

// newBudgetRecords gives a commit of the green participant on a shared token
// budget. The execution generation is 3 and the current episode sequence is 1.
// The snapshot retains no budget event, so each case tests one relation.
func newBudgetRecords(t *testing.T) *budgetRecords {
	t.Helper()
	r := &budgetRecords{
		policy:   fixtureObject(t, budgetFixtures+"policy-v1/valid/complete-resource-vector.json"),
		snapshot: fixtureObject(t, "fixtures/snapshots/runtime-snapshot-v1/valid/reference.json"),
		state:    fixtureObject(t, budgetFixtures+"state-v1/valid/token-budget-state.json"),
		event:    fixtureObject(t, budgetFixtures+"event-v1/valid/token-commit-event.json"),
		use:      ResourceBudgetUse{OperationID: "action-1", ParticipantAddress: greenParticipant, EpisodeID: "green-2", ActionInstanceID: "green-action"},
	}
	r.bindState(t)
	r.snapshot["participant_execution_services"] = map[string]any{"scope": r.service(t)}
	r.snapshot["participant_resource_budget_events"] = map[string]any{}
	r.snapshot["participant_episode_results"] = map[string]any{}
	r.snapshot["participant_episode_history"] = map[string]any{
		greenParticipant: []any{episodeRecord(greenParticipant, "episode_initialized", "green-1", "0"), episodeRecord(greenParticipant, "episode_reset", "green-2", "1")},
		redParticipant:   []any{episodeRecord(redParticipant, "episode_initialized", "red-1", "0")},
	}
	r.snapshot["participant_behavior_history"] = map[string]any{
		greenParticipant: actionRecords(r.use, r.event),
	}
	return r
}

// bindState puts the budget state and its pool allocation in the snapshot.
func (r *budgetRecords) bindState(t *testing.T) {
	t.Helper()
	identity, err := resourcePoolIdentity(r.state)
	if err != nil {
		t.Fatal(err)
	}
	ref := stringAt(r.state, "state_ref")
	r.pool = map[string]any{
		"pool_state_ref": identity, "capacity": json.Number("20000"), "protected_capacity": json.Number("0"), "fairness_policy": "weighted_fair",
		"priority_classes": []any{"standard"}, "borrowing": "lendable_only", "reclaim": "yield", "max_queue_ticks": json.Number("20"), "starvation_bound_ticks": json.Number("100"),
		"allocations": map[string]any{ref: map[string]any{
			"budget_state_ref": ref, "policy_address": r.state["policy_address"], "budget_id": r.state["budget_id"], "generation": r.state["generation"],
			"priority_class": "standard", "weight": json.Number("1"), "protected": false, "borrowing": "lendable_only", "reclaim": "yield",
			"max_queue_ticks": json.Number("20"), "starvation_bound_ticks": json.Number("100"), "reserved": json.Number("0"), "current_use": json.Number("0"), "cumulative_use": json.Number("450"),
		}},
	}
	for _, field := range []string{"pool_ref", "owner_kind", "owner_ref", "resource_kind", "unit", "accounting_mode", "meter_profile_ref"} {
		r.pool[field] = r.state[field]
	}
	r.snapshot["participant_resource_budget_states"] = map[string]any{ref: r.state}
	r.snapshot["participant_resource_pool_states"] = map[string]any{identity: r.pool}
}

func (r *budgetRecords) service(t *testing.T) map[string]any {
	t.Helper()
	service := fixtureObject(t, "fixtures/participant-runtime/participant-execution-service-state-v1/valid/running-ready.json")
	service["execution_scope_ref"], service["policy_address"] = "scope", r.state["policy_address"]
	service["generation"], service["observed_generation"] = json.Number("3"), json.Number("2")
	service["resource_budget_state_refs"] = []any{r.state["state_ref"]}
	return service
}

func (r *budgetRecords) allocation() map[string]any {
	return object(at(r.pool, "allocations", stringAt(r.state, "state_ref")))
}

func (r *budgetRecords) demand() map[string]any {
	for _, demand := range array(r.policy["demands"]) {
		if stringAt(demand, "budget_id") == "tokens" {
			return object(demand)
		}
	}
	return nil
}

func (r *budgetRecords) retain(events ...map[string]any) {
	for _, event := range events {
		object(r.snapshot["participant_resource_budget_events"])[stringAt(event, "event_id")] = event
	}
}

// reservation gives the reserve event that the commit names.
func (r *budgetRecords) reservation(t *testing.T) map[string]any {
	t.Helper()
	event := copyRecord(t, r.event)
	event["event_id"], event["transition"], event["disposition"] = r.event["predecessor_event_ref"], "reserve", "reserved"
	event["predecessor_event_ref"] = "initial:" + stringAt(r.state, "state_ref")
	delete(event, "measured")
	delete(event, "evidence_refs")
	return event
}

func (r *budgetRecords) history(participant string) []any {
	return array(at(r.snapshot, "participant_behavior_history", participant))
}

// observation gives the last record of the green action.
func (r *budgetRecords) observation() map[string]any {
	return object(r.history(greenParticipant)[2])
}

func (r *budgetRecords) measurement() map[string]any {
	return object(array(at(r.observation(), "action_result", "resource_measurements"))[0])
}

func (r *budgetRecords) setEpisodes(events ...any) {
	object(r.snapshot["participant_episode_history"])[greenParticipant] = events
}

func (r *budgetRecords) limitEvent(transition, disposition string) {
	r.event["transition"], r.event["disposition"] = transition, disposition
	delete(r.event, "measured")
	delete(r.event, "evidence_refs")
}

func copyRecord(t *testing.T, value map[string]any) map[string]any {
	t.Helper()
	parsed, err := ingress.Parse(controlJSON(t, value), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, ingress.Object)
	if err != nil {
		t.Fatal(err)
	}
	return object(parsed)
}

func episodeRecord(participant, kind, episode, sequence string) map[string]any {
	record := map[string]any{"event_type": kind, "timestamp": "2026-04-11T10:00:00Z", "participant_address": participant, "episode_id": episode, "sequence_number": json.Number(sequence)}
	if action := map[string]string{"episode_initialized": "initialize", "episode_reset": "reset"}[kind]; action != "" {
		record["control_action"] = action
	}
	return record
}

// actionRecords binds an operation through an execution attempt and a result.
func actionRecords(use ResourceBudgetUse, event map[string]any) []any {
	row := func(kind, phase string) map[string]any {
		return map[string]any{
			"event_type": kind, "timestamp": "2026-04-11T10:01:00Z", "participant_address": use.ParticipantAddress, "episode_id": use.EpisodeID,
			"action_instance_id": use.ActionInstanceID, "action_contract_address": "participant.action-contract.query", "lifecycle_phase": phase, "phase_realization": "runtime_mediated",
		}
	}
	attempt, changed, observed := row("action_attempted", "execution_attempt"), row("state_transition_recorded", "state_update_commit"), row("observation_emitted", "observation_emission")
	changed["state_transition_kind"], changed["post_state_digest"] = "query", "state"
	attempt["operation_ref"], attempt["operation_state"], attempt["actor_provenance"] = use.OperationID, "completed", "agent"
	observed["observation_boundary_address"], observed["observation_status"], observed["post_state_digest"] = "participant.observation-boundary.query", "terminal", "state"
	observed["action_result"] = map[string]any{
		"status": "succeeded", "participant_address": use.ParticipantAddress, "episode_id": use.EpisodeID, "action_instance_id": use.ActionInstanceID,
		"action_contract_address": "participant.action-contract.query", "observation_point": use.ActionInstanceID + ":after",
		"preconditions": []any{map[string]any{
			"precondition_id": "ready", "precondition_class": "resource", "status": "satisfied", "participant_address": use.ParticipantAddress, "episode_id": use.EpisodeID,
			"action_contract_address": "participant.action-contract.query", "observation_point": use.ActionInstanceID + ":before",
		}},
		"effects": []any{map[string]any{"effect_id": "answer", "effect_class": "intended_effect", "description": "The model gives an answer.", "evidence_refs": []any{"evidence.answer"}}},
		"resource_measurements": []any{map[string]any{
			"budget_state_ref": event["budget_state_ref"], "operation_id": use.OperationID, "execution_generation": event["execution_generation"], "resource_kind": event["resource_kind"],
			"unit": event["unit"], "meter_profile_ref": event["meter_profile_ref"], "measured": event["measured"], "evidence_refs": event["evidence_refs"],
		}},
	}
	return []any{attempt, changed, observed}
}

func assertAttribution(t *testing.T, event map[string]any, context any, code string) {
	t.Helper()
	admitted, err := boundTestOwner(t).Validate("participant-resource-budget-event-v1", controlJSON(t, event), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, context)
	if code == "" {
		if err != nil || admitted.ContractID() == "" {
			t.Fatalf("valid attribution was refused: %v", err)
		}
		return
	}
	refused, ok := errors.AsType[*fault.Error](err)
	if !ok || refused.Category() != fault.InvalidInput || refused.Code() != code || admitted.ContractID() != "" {
		t.Fatalf("got %v, want refusal %s without an admitted value", err, code)
	}
}

func (r *budgetRecords) assert(t *testing.T, code string) {
	t.Helper()
	assertAttribution(t, r.event, budgetContext{controlJSON(t, r.policy), controlJSON(t, r.snapshot), r.use}, code)
}

func runBudgetCases(t *testing.T, control func(*testing.T) *budgetRecords, cases []budgetCase) {
	t.Helper()
	t.Run("control", func(t *testing.T) { control(t).assert(t, "") })
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			records := control(t)
			c.change(records)
			records.assert(t, c.code)
		})
	}
}

func TestResourceEventBudgetAttribution(t *testing.T) {
	t.Parallel()
	runBudgetCases(t, newBudgetRecords, []budgetCase{
		{"reserve", "", func(r *budgetRecords) { r.limitEvent("reserve", "reserved") }},
		{"throttle", "", func(r *budgetRecords) { r.limitEvent("throttle", "throttled") }},
		{"reject", "", func(r *budgetRecords) { r.limitEvent("reject", "rejected") }},
		{"event-owner", attributionMismatch, func(r *budgetRecords) { r.event["owner_ref"] = "fleet.primary" }},
		{"event-pool", attributionMismatch, func(r *budgetRecords) { r.event["pool_ref"] = "accelerator-pool" }},
		{"event-meter", attributionMismatch, func(r *budgetRecords) { r.event["meter_profile_ref"] = "tokenizer.other/v1" }},
		{"event-unit", attributionMismatch, func(r *budgetRecords) { r.event["unit"] = "images" }},
		{"event-resource", attributionMismatch, func(r *budgetRecords) { r.event["resource_kind"] = "image_generations" }},
		{"event-operation", attributionMismatch, func(r *budgetRecords) { r.event["operation_id"] = "action-2" }},
		{"selected-operation", attributionMismatch, func(r *budgetRecords) { r.use.OperationID = "action-2" }},
		{"policy", attributionMismatch, func(r *budgetRecords) { r.policy["policy_address"] = "participant.autonomous-execution.red" }},
		{"undeclared-budget", attributionMismatch, func(r *budgetRecords) { r.demand()["budget_id"] = "other" }},
		{"demand-owner", attributionMismatch, func(r *budgetRecords) {
			r.demand()["owner"] = map[string]any{"owner_id": "fleet", "kind": "fleet", "owner_ref": "fleet.primary"}
		}},
		{"demand-pool", attributionMismatch, func(r *budgetRecords) { r.demand()["pool_ref"] = "other-pool" }},
		{"demand-meter", attributionMismatch, func(r *budgetRecords) {
			object(r.demand()["quantity"])["meter_profile_ref"] = "tokenizer.other/v1"
		}},
		{"demand-limit", attributionMismatch, func(r *budgetRecords) { r.demand()["limit"] = json.Number("19999") }},
		{"demand-reset", attributionMismatch, func(r *budgetRecords) { r.demand()["reset"] = "run" }},
		{"allocation-budget", attributionMismatch, func(r *budgetRecords) { r.allocation()["budget_id"] = "images" }},
		{"allocation-policy", attributionMismatch, func(r *budgetRecords) { r.allocation()["policy_address"] = "participant.autonomous-execution.red" }},
		{"service-policy", attributionMismatch, func(r *budgetRecords) {
			object(at(r.snapshot, "participant_execution_services", "scope"))["policy_address"] = "participant.autonomous-execution.red"
		}},
	})
}

func TestResourceEventOwnerKind(t *testing.T) {
	t.Parallel()
	r := newBudgetRecords(t)
	r.state["owner_kind"] = "fleet"
	r.bindState(t)
	r.assert(t, attributionMismatch)
}

func TestResourceEventPrivateResource(t *testing.T) {
	t.Parallel()
	private := func(t *testing.T) *budgetRecords {
		t.Helper()
		kind := func() map[string]any {
			return map[string]any{"namespace": "example", "authority": "https://example.test/profiles", "profile_id": "turns", "revision": "1", "definition_digest": stringAt(newBudgetRecords(t).policy, "policy_digest")}
		}
		r := newBudgetRecords(t)
		demand := copyRecord(t, r.demand())
		demand["budget_id"] = "turns"
		object(demand["quantity"])["resource_kind"] = kind()
		r.policy["demands"] = append(array(r.policy["demands"]), demand)
		ref := stringAt(r.state, "policy_address") + ".resource-budget-state.turns"
		r.state["budget_id"], r.state["state_ref"], r.state["resource_kind"] = "turns", ref, kind()
		r.event["budget_id"], r.event["budget_state_ref"], r.event["resource_kind"] = "turns", ref, kind()
		r.bindState(t)
		r.snapshot["participant_execution_services"] = map[string]any{}
		r.snapshot["participant_behavior_history"] = map[string]any{greenParticipant: actionRecords(r.use, r.event)}
		return r
	}
	runBudgetCases(t, private, []budgetCase{
		{"revision", attributionMismatch, func(r *budgetRecords) { object(r.event["resource_kind"])["revision"] = "2" }},
	})
}

func TestResourceEventClearing(t *testing.T) {
	t.Parallel()
	// The selected reconciliation starts generation 3 and clears a commit of
	// generation 2.
	control := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		commit := copyRecord(t, r.event)
		commit["event_id"], commit["execution_generation"] = "earlier", json.Number("2")
		r.event["event_id"], r.event["transition"], r.event["disposition"], r.event["predecessor_event_ref"] = "reconcile", "reconcile", "reconciled", "earlier"
		r.event["measured"], r.event["cleared_event_refs"] = json.Number("0"), []any{"earlier"}
		r.retain(commit)
		r.use = ResourceBudgetUse{OperationID: r.use.OperationID}
		r.snapshot["participant_behavior_history"] = map[string]any{}
		r.state["reset"], r.demand()["reset"] = "reconciled", "reconciled"
		r.setUse("450")
		return r
	}
	retained := func(r *budgetRecords, id string) map[string]any {
		return object(at(r.snapshot, "participant_resource_budget_events", id))
	}
	runBudgetCases(t, control, []budgetCase{
		{"retained-copy", "", func(r *budgetRecords) { r.retain(copyRecord(t, r.event)) }},
		{"other-copy", attributionMismatch, func(r *budgetRecords) {
			r.retain(copyRecord(t, r.event))
			r.event["cleared_event_refs"] = []any{"other"}
		}},
		{"same-generation", attributionMismatch, func(r *budgetRecords) {
			retained(r, "earlier")["execution_generation"] = json.Number("3")
			r.event["predecessor_event_ref"] = "earlier"
		}},
		{"after-generation-start", attributionMismatch, func(r *budgetRecords) {
			throttle := copyRecord(t, r.event)
			throttle["event_id"], throttle["transition"], throttle["disposition"] = "throttle", "throttle", "throttled"
			delete(throttle, "measured")
			delete(throttle, "cleared_event_refs")
			r.retain(throttle)
			r.event["predecessor_event_ref"] = "throttle"
		}},
		{"cleared-two-times", attributionMismatch, func(r *budgetRecords) {
			first := copyRecord(t, r.event)
			first["event_id"] = "first"
			r.retain(first)
		}},
		{"selected-event-is-not-a-commit", attributionMismatch, func(r *budgetRecords) {
			// The retained reconciliation names the selected event.
			first := copyRecord(t, r.event)
			first["event_id"], first["cleared_event_refs"] = "first", []any{"reconcile"}
			r.retain(first)
			delete(r.event, "cleared_event_refs")
		}},
	})
}

func TestResourceEventPredecessor(t *testing.T) {
	t.Parallel()
	retained := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		r.retain(r.reservation(t), copyRecord(t, r.event))
		return r
	}
	reservation := func(r *budgetRecords) map[string]any {
		return object(at(r.snapshot, "participant_resource_budget_events", stringAt(r.event, "predecessor_event_ref")))
	}
	forget := func(r *budgetRecords) {
		delete(object(r.snapshot["participant_resource_budget_events"]), stringAt(r.event, "event_id"))
	}
	cases := []budgetCase{
		{"retained-copy", attributionMismatch, func(r *budgetRecords) {
			object(at(r.snapshot, "participant_resource_budget_events", stringAt(r.event, "event_id")))["measured"] = json.Number("449")
		}},
		{"equivalent-copy", "", func(r *budgetRecords) {
			delete(object(at(r.snapshot, "participant_resource_budget_events", stringAt(r.event, "event_id"))), "schema_version")
		}},
		{"self", attributionMismatch, func(r *budgetRecords) {
			forget(r)
			r.event["predecessor_event_ref"] = r.event["event_id"]
		}},
		{"cycle", attributionMismatch, func(r *budgetRecords) { reservation(r)["predecessor_event_ref"] = r.event["event_id"] }},
		{"unretained", attributionMissing, func(r *budgetRecords) {
			delete(object(r.snapshot["participant_resource_budget_events"]), stringAt(r.event, "predecessor_event_ref"))
		}},
		{"omitted", attributionMismatch, func(r *budgetRecords) {
			forget(r)
			delete(r.event, "predecessor_event_ref")
		}},
		{"measured-above-reserved", attributionMismatch, func(r *budgetRecords) {
			forget(r)
			r.event["measured"], r.measurement()["measured"] = json.Number("501"), json.Number("501")
		}},
	}
	for field, value := range map[string]any{
		"operation_id": "action-2", "requested": json.Number("499"), "execution_generation": json.Number("2"), "owner_ref": "fleet.primary",
		"pool_ref": "accelerator-pool", "unit": "images", "meter_profile_ref": "tokenizer.other/v1", "resource_kind": "image_generations",
	} {
		cases = append(cases, budgetCase{"reservation-" + field, attributionMismatch, func(r *budgetRecords) { reservation(r)[field] = value }})
	}
	runBudgetCases(t, retained, append(cases,
		budgetCase{"reservation-transition", attributionMismatch, func(r *budgetRecords) {
			reservation(r)["transition"], reservation(r)["disposition"] = "throttle", "throttled"
		}},
		budgetCase{"reservation-budget", attributionMismatch, func(r *budgetRecords) {
			reservation(r)["budget_id"], reservation(r)["budget_state_ref"] = "images", stringAt(r.state, "policy_address")+".resource-budget-state.images"
		}},
	))
}

// A reservation names the previous event of the budget. That event can belong
// to another operation or generation, but not to another budget or the future.
func TestResourceEventReservationPredecessor(t *testing.T) {
	t.Parallel()
	next := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		prior := r.reservation(t)
		prior["event_id"], prior["operation_id"], prior["execution_generation"] = "prior", "action-0", json.Number("2")
		r.retain(prior)
		r.limitEvent("reserve", "reserved")
		r.event["event_id"], r.event["predecessor_event_ref"] = "next", "prior"
		return r
	}
	prior := func(r *budgetRecords) map[string]any {
		return object(at(r.snapshot, "participant_resource_budget_events", "prior"))
	}
	runBudgetCases(t, next, []budgetCase{
		{"first", "", func(r *budgetRecords) {
			r.event["predecessor_event_ref"] = "initial"
			prior(r)["predecessor_event_ref"], prior(r)["execution_generation"] = "next", json.Number("3")
		}},
		{"unknown", attributionMissing, func(r *budgetRecords) { r.event["predecessor_event_ref"] = "unknown" }},
		{"omitted", attributionMissing, func(r *budgetRecords) { delete(r.event, "predecessor_event_ref") }},
		{"cycle", attributionMismatch, func(r *budgetRecords) { prior(r)["predecessor_event_ref"] = "next" }},
		{"separate-cycle", attributionMismatch, func(r *budgetRecords) {
			left, right := maps.Clone(prior(r)), maps.Clone(prior(r))
			left["event_id"], left["predecessor_event_ref"] = "left", "right"
			right["event_id"], right["predecessor_event_ref"] = "right", "left"
			r.retain(left, right)
		}},
		{"future", attributionMismatch, func(r *budgetRecords) { prior(r)["execution_generation"] = json.Number("4") }},
		{"owner", attributionMismatch, func(r *budgetRecords) { prior(r)["owner_ref"] = "fleet.primary" }},
		{"budget", attributionMismatch, func(r *budgetRecords) {
			prior(r)["budget_id"], prior(r)["budget_state_ref"] = "images", stringAt(r.state, "policy_address")+".resource-budget-state.images"
		}},
	})
}

func TestResourceEventGeneration(t *testing.T) {
	t.Parallel()
	var cases []budgetCase
	for name, value := range map[string]json.Number{"stale": "2", "future": "4"} {
		cases = append(cases,
			budgetCase{name + "-event", attributionMismatch, func(r *budgetRecords) {
				r.event["execution_generation"], r.measurement()["execution_generation"] = value, value
			}},
			budgetCase{name + "-state", attributionMismatch, func(r *budgetRecords) { r.state["generation"] = value }},
			budgetCase{name + "-allocation", attributionMismatch, func(r *budgetRecords) { r.allocation()["generation"] = value }},
			budgetCase{name + "-service", attributionMismatch, func(r *budgetRecords) {
				object(at(r.snapshot, "participant_execution_services", "scope"))["generation"] = value
			}},
			budgetCase{name + "-measurement", attributionMismatch, func(r *budgetRecords) { r.measurement()["execution_generation"] = value }},
		)
	}
	runBudgetCases(t, newBudgetRecords, cases)
}

func TestResourceEventEpisodeAttribution(t *testing.T) {
	t.Parallel()
	result := func(episode, sequence string) map[string]any {
		return map[string]any{greenParticipant: map[string]any{
			"participant_address": greenParticipant, "episode_id": episode, "sequence_number": json.Number(sequence), "status": "running",
			"initialized_at": "2026-04-11T10:00:00Z", "updated_at": "2026-04-11T10:00:00Z", "last_control_action": "reset", "previous_episode_id": map[string]string{"green-1": "green-0", "green-2": "green-1"}[episode],
		}}
	}
	first := episodeRecord(greenParticipant, "episode_initialized", "green-1", "0")
	current := episodeRecord(greenParticipant, "episode_reset", "green-2", "1")
	runBudgetCases(t, newBudgetRecords, []budgetCase{
		{"participant", attributionMismatch, func(r *budgetRecords) { r.use.ParticipantAddress = redParticipant }},
		{"episode", attributionMismatch, func(r *budgetRecords) { r.use.EpisodeID = "green-3" }},
		{"action", attributionMismatch, func(r *budgetRecords) { r.use.ActionInstanceID = "other-action" }},
		{"before-reset", attributionMismatch, func(r *budgetRecords) {
			r.use.EpisodeID = "green-1"
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = actionRecords(r.use, r.event)
		}},
		{"later-reset", attributionMismatch, func(r *budgetRecords) {
			r.setEpisodes(first, current, episodeRecord(greenParticipant, "episode_reset", "green-3", "2"))
		}},
		{"later-event", "", func(r *budgetRecords) {
			r.setEpisodes(first, current, episodeRecord(greenParticipant, "episode_running", "green-2", "1"))
		}},
		{"change-without-reset", attributionMismatch, func(r *budgetRecords) {
			r.setEpisodes(first, episodeRecord(greenParticipant, "episode_running", "green-2", "1"))
		}},
		{"reset-without-action", attributionMismatch, func(r *budgetRecords) {
			event := maps.Clone(current)
			delete(event, "control_action")
			r.setEpisodes(first, event)
		}},
		{"sequence-regression", attributionMismatch, func(r *budgetRecords) {
			r.setEpisodes(episodeRecord(greenParticipant, "episode_reset", "green-1", "2"), current)
		}},
		{"sequence-identity", attributionMismatch, func(r *budgetRecords) {
			r.setEpisodes(episodeRecord(greenParticipant, "episode_reset", "green-1", "1"), current)
		}},
		{"reused-episode", attributionMissing, func(r *budgetRecords) {
			r.setEpisodes(episodeRecord(greenParticipant, "episode_initialized", "green-2", "0"), current)
		}},
		{"history-participant", attributionMismatch, func(r *budgetRecords) {
			r.setEpisodes(first, episodeRecord(redParticipant, "episode_reset", "green-2", "1"))
		}},
		{"result", "", func(r *budgetRecords) { r.snapshot["participant_episode_results"] = result("green-2", "1") }},
		{"unknown-event", attributionMismatch, func(r *budgetRecords) {
			r.setEpisodes(first, current, episodeRecord(greenParticipant, "episode_paused", "green-2", "1"))
		}},
		{"negative-sequence", attributionMismatch, func(r *budgetRecords) {
			r.setEpisodes(episodeRecord(greenParticipant, "episode_running", "green-0", "-1"), first, current)
		}},
		{"fraction-sequence", attributionMismatch, func(r *budgetRecords) {
			r.setEpisodes(first, episodeRecord(greenParticipant, "episode_reset", "green-2", "1.0"))
		}},
		{"exponent-sequence", attributionMismatch, func(r *budgetRecords) {
			r.setEpisodes(first, episodeRecord(greenParticipant, "episode_reset", "green-2", "1e0"))
		}},
		{"result-fraction-sequence", attributionMismatch, func(r *budgetRecords) { r.snapshot["participant_episode_results"] = result("green-2", "1.0") }},
		{"result-exponent-sequence", attributionMismatch, func(r *budgetRecords) { r.snapshot["participant_episode_results"] = result("green-2", "1e0") }},
		{"event-without-time", attributionMismatch, func(r *budgetRecords) {
			event := maps.Clone(current)
			event["timestamp"] = ""
			r.setEpisodes(first, event)
		}},
		{"unknown-result-status", attributionMismatch, func(r *budgetRecords) {
			r.snapshot["participant_episode_results"] = result("green-2", "1")
			object(at(r.snapshot, "participant_episode_results", greenParticipant))["status"] = "paused"
		}},
		{"result-previous", attributionMismatch, func(r *budgetRecords) {
			r.snapshot["participant_episode_results"] = result("green-2", "1")
			object(at(r.snapshot, "participant_episode_results", greenParticipant))["previous_episode_id"] = "green-0"
		}},
		{"result-without-previous", attributionMismatch, func(r *budgetRecords) {
			r.snapshot["participant_episode_results"] = result("green-2", "1")
			delete(object(at(r.snapshot, "participant_episode_results", greenParticipant)), "previous_episode_id")
		}},
		{"result-after-end", attributionMismatch, func(r *budgetRecords) {
			ended := episodeRecord(greenParticipant, "episode_completed", "green-2", "1")
			ended["terminal_reason"] = "completed"
			r.setEpisodes(first, current, ended)
			r.snapshot["participant_episode_results"] = result("green-2", "1")
		}},
		{"result-episode", attributionMismatch, func(r *budgetRecords) { r.snapshot["participant_episode_results"] = result("green-1", "1") }},
		{"result-generation-as-sequence", attributionMismatch, func(r *budgetRecords) { r.snapshot["participant_episode_results"] = result("green-2", "3") }},
		{"action-result-episode", attributionMismatch, func(r *budgetRecords) {
			object(at(r.observation(), "action_result"))["episode_id"] = "green-1"
		}},
		{"attempt-operation", attributionMismatch, func(r *budgetRecords) {
			object(r.history(greenParticipant)[0])["operation_ref"] = "action-2"
		}},
		{"second-attempt", attributionMismatch, func(r *budgetRecords) {
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = append(r.history(greenParticipant), r.history(greenParticipant)[0])
		}},
		{"result-on-attempt", attributionMismatch, func(r *budgetRecords) {
			attempt := object(r.history(greenParticipant)[0])
			attempt["action_result"] = r.observation()["action_result"]
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = []any{attempt}
		}},
		{"no-precondition", attributionMismatch, func(r *budgetRecords) { delete(object(r.observation()["action_result"]), "preconditions") }},
		{"no-effect", attributionMismatch, func(r *budgetRecords) { delete(object(r.observation()["action_result"]), "effects") }},
		{"precondition-episode", attributionMismatch, func(r *budgetRecords) {
			object(array(at(r.observation(), "action_result", "preconditions"))[0])["episode_id"] = "green-1"
		}},
		{"precondition-action", attributionMismatch, func(r *budgetRecords) {
			object(array(at(r.observation(), "action_result", "preconditions"))[0])["observation_point"] = "other-action:before"
		}},
		{"missing-transition", attributionMissing, func(r *budgetRecords) {
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = []any{r.history(greenParticipant)[0], r.observation()}
		}},
		{"other-state", attributionMismatch, func(r *budgetRecords) { r.observation()["post_state_digest"] = "other" }},
		{"second-observation", attributionMismatch, func(r *budgetRecords) {
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = append(r.history(greenParticipant), r.observation())
		}},
		{"attempt-without-actor", attributionMismatch, func(r *budgetRecords) {
			delete(object(r.history(greenParticipant)[0]), "actor_provenance")
		}},
		{"result-point", attributionMismatch, func(r *budgetRecords) {
			object(at(r.observation(), "action_result"))["observation_point"] = "other-action:after"
		}},
		{"unfinished-reservation", "", func(r *budgetRecords) {
			r.limitEvent("reserve", "reserved")
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = r.history(greenParticipant)[:1]
		}},
		{"missing-attempt", attributionMissing, func(r *budgetRecords) {
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = r.history(greenParticipant)[1:]
		}},
		{"attempt-contract", attributionMismatch, func(r *budgetRecords) {
			object(r.history(greenParticipant)[0])["action_contract_address"] = "participant.action-contract.other"
		}},
		{"result-contract", attributionMismatch, func(r *budgetRecords) {
			object(at(r.observation(), "action_result"))["action_contract_address"] = "participant.action-contract.other"
		}},
		{"omitted-contract", attributionMissing, func(r *budgetRecords) {
			delete(r.observation(), "action_contract_address")
		}},
		{"action-key", attributionMismatch, func(r *budgetRecords) {
			object(r.history(greenParticipant)[0])["participant_address"] = redParticipant
		}},
		{"measured", attributionMismatch, func(r *budgetRecords) { r.measurement()["measured"] = json.Number("449") }},
		{"measurement-meter", attributionMismatch, func(r *budgetRecords) { r.measurement()["meter_profile_ref"] = "tokenizer.other/v1" }},
		{"measurement-evidence", attributionMismatch, func(r *budgetRecords) { r.measurement()["evidence_refs"] = []any{"evidence.other"} }},
		{"more-event-evidence", "", func(r *budgetRecords) {
			r.event["evidence_refs"] = append([]any{"evidence.other-resource"}, array(r.event["evidence_refs"])...)
		}},
		{"unmeasured-commit", attributionMissing, func(r *budgetRecords) {
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = r.history(greenParticipant)[:1]
		}},
	})
}

// Each record of the action must identify it, also when the record does not
// name the operation.
func TestResourceEventActionRecords(t *testing.T) {
	t.Parallel()
	changed := func(r *budgetRecords) map[string]any { return object(r.history(greenParticipant)[1]) }
	var cases []budgetCase
	for field, value := range map[string]string{"participant_address": redParticipant, "episode_id": "green-1", "action_contract_address": "participant.action-contract.other"} {
		cases = append(cases,
			budgetCase{"record-" + field, attributionMismatch, func(r *budgetRecords) { changed(r)[field] = value }},
			budgetCase{"result-" + field, attributionMismatch, func(r *budgetRecords) { object(r.observation()["action_result"])[field] = value }},
		)
	}
	runBudgetCases(t, newBudgetRecords, append(cases,
		budgetCase{"result-instance", attributionMismatch, func(r *budgetRecords) {
			object(r.observation()["action_result"])["action_instance_id"] = "other-action"
		}},
		budgetCase{"record-instance", attributionMissing, func(r *budgetRecords) { changed(r)["action_instance_id"] = "other-action" }},
		budgetCase{"record-key", attributionMismatch, func(r *budgetRecords) {
			object(r.snapshot["participant_behavior_history"])[redParticipant] = []any{changed(r)}
		}},
		budgetCase{"indeterminate-action", "", func(r *budgetRecords) {
			observed := r.observation()
			observed["observation_status"] = "orphaned_action"
			delete(observed, "post_state_digest")
			result := object(observed["action_result"])
			result["status"], result["failure_class"] = "unknown", "unknown"
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = []any{r.history(greenParticipant)[0], observed}
		}},
		budgetCase{"other-action", "", func(r *budgetRecords) {
			other := maps.Clone(object(r.history(greenParticipant)[0]))
			other["action_instance_id"], other["operation_ref"] = "other-action", "action-0"
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = append(r.history(greenParticipant), other)
		}},
	))
}

func TestResourceEventMeasuredBudgets(t *testing.T) {
	t.Parallel()
	second := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		other := copyRecord(t, r.measurement())
		other["budget_state_ref"] = stringAt(r.state, "policy_address") + ".resource-budget-state.other"
		result := object(at(r.observation(), "action_result"))
		result["resource_measurements"] = append(array(result["resource_measurements"]), other)
		return r
	}
	other := func(r *budgetRecords) map[string]any {
		return object(array(at(r.observation(), "action_result", "resource_measurements"))[1])
	}
	runBudgetCases(t, second, []budgetCase{
		{"duplicate", attributionMismatch, func(r *budgetRecords) { other(r)["budget_state_ref"] = r.event["budget_state_ref"] }},
		{"duplicate-operation", attributionMismatch, func(r *budgetRecords) {
			other(r)["budget_state_ref"], other(r)["operation_id"], other(r)["measured"] = r.event["budget_state_ref"], "action-2", json.Number("1")
		}},
	})
}

// A settlement names its reservation. Without history, the event passes only
// the other attribution checks.
func TestResourceEventOmittedReservation(t *testing.T) {
	t.Parallel()
	for transition, disposition := range map[string]string{"commit": "committed", "release": "released"} {
		t.Run(transition, func(t *testing.T) {
			t.Parallel()
			omitted := func(t *testing.T) *budgetRecords {
				t.Helper()
				r := newBudgetRecords(t)
				if transition == "release" {
					r.limitEvent(transition, disposition)
				}
				delete(r.event, "predecessor_event_ref")
				return r
			}
			runBudgetCases(t, omitted, []budgetCase{
				{"own-history", attributionMissing, func(r *budgetRecords) { r.retain(r.event) }},
				{"other-history", attributionMissing, func(r *budgetRecords) {
					other := maps.Clone(r.event)
					other["event_id"], other["operation_id"] = "other", "action-2"
					r.retain(other)
				}},
			})
		})
	}
}

func TestResourceEventSharedUse(t *testing.T) {
	t.Parallel()
	shared := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		red := newBudgetRecords(t)
		red.event["event_id"], red.event["operation_id"], red.event["predecessor_event_ref"] = "red-commit", "action-2", "red-reserve"
		red.use = ResourceBudgetUse{OperationID: "action-2", ParticipantAddress: redParticipant, EpisodeID: "red-1", ActionInstanceID: "red-action"}
		object(r.snapshot["participant_behavior_history"])[redParticipant] = actionRecords(red.use, red.event)
		reservation := red.reservation(t)
		reservation["predecessor_event_ref"] = r.event["event_id"]
		r.retain(r.reservation(t), copyRecord(t, r.event), reservation, red.event)
		r.setUse("900")
		return r
	}
	select2 := func(r *budgetRecords, event string) {
		r.event = object(at(r.snapshot, "participant_resource_budget_events", event))
		r.use = ResourceBudgetUse{OperationID: "action-2", ParticipantAddress: redParticipant, EpisodeID: "red-1", ActionInstanceID: "red-action"}
	}
	runBudgetCases(t, shared, []budgetCase{
		{"reservation", "", func(r *budgetRecords) {
			r.event = object(at(r.snapshot, "participant_resource_budget_events", stringAt(r.event, "predecessor_event_ref")))
		}},
		{"other-reservation", "", func(r *budgetRecords) { select2(r, "red-reserve") }},
		{"other-commit", "", func(r *budgetRecords) { select2(r, "red-commit") }},
		{"owner-after-reset", attributionMismatch, func(r *budgetRecords) { r.event["owner_ref"] = greenParticipant }},
		{"participant-swap", attributionMismatch, func(r *budgetRecords) {
			r.use.ParticipantAddress, r.use.EpisodeID, r.use.ActionInstanceID = redParticipant, "red-1", "red-action"
		}},
		{"other-reservation-as-predecessor", attributionMismatch, func(r *budgetRecords) {
			delete(object(r.snapshot["participant_resource_budget_events"]), stringAt(r.event, "event_id"))
			r.event["predecessor_event_ref"] = "red-reserve"
		}},
		{"two-actions", attributionMissing, func(r *budgetRecords) {
			object(r.history(redParticipant)[0])["operation_ref"] = "action-1"
		}},
	})
}

func TestResourceEventParticipantOwner(t *testing.T) {
	t.Parallel()
	owned := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		r.demand()["owner"] = map[string]any{"owner_id": "participant", "kind": "participant", "owner_ref": greenParticipant}
		r.state["owner_kind"], r.state["owner_ref"], r.event["owner_ref"] = "participant", greenParticipant, greenParticipant
		r.bindState(t)
		return r
	}
	runBudgetCases(t, owned, []budgetCase{
		{"other-participant", attributionMismatch, func(r *budgetRecords) {
			r.use = ResourceBudgetUse{OperationID: "action-1", ParticipantAddress: redParticipant, EpisodeID: "red-1", ActionInstanceID: "red-action"}
			r.snapshot["participant_behavior_history"] = map[string]any{redParticipant: actionRecords(r.use, r.event)}
		}},
		{"omitted-participant", attributionMissing, func(r *budgetRecords) {
			r.use = ResourceBudgetUse{OperationID: "action-1"}
			r.snapshot["participant_behavior_history"] = map[string]any{}
		}},
		{"reconciliation", "", func(r *budgetRecords) {
			r.limitEvent("reconcile", "reconciled")
			r.event["operation_id"], r.use = "reconcile-3", ResourceBudgetUse{OperationID: "reconcile-3"}
		}},
	})
}

func TestResourceEventAttributionContext(t *testing.T) {
	t.Parallel()
	runBudgetCases(t, newBudgetRecords, []budgetCase{
		{"no-operation", attributionMissing, func(r *budgetRecords) { r.use.OperationID = "" }},
		{"no-participant", attributionMissing, func(r *budgetRecords) { r.use.ParticipantAddress = "" }},
		{"no-episode", attributionMissing, func(r *budgetRecords) { r.use.EpisodeID = "" }},
		{"no-action", attributionMissing, func(r *budgetRecords) { r.use.ActionInstanceID = "" }},
		{"omitted-participant-use", attributionMissing, func(r *budgetRecords) { r.use = ResourceBudgetUse{OperationID: "action-1"} }},
		{"aggregate-operation", "", func(r *budgetRecords) {
			r.use = ResourceBudgetUse{OperationID: "action-1"}
			r.snapshot["participant_behavior_history"] = map[string]any{}
		}},
		{"missing-state", attributionMissing, func(r *budgetRecords) {
			r.snapshot["participant_execution_services"], r.snapshot["participant_resource_budget_states"] = map[string]any{}, map[string]any{}
		}},
		{"missing-pool", attributionMissing, func(r *budgetRecords) { r.snapshot["participant_resource_pool_states"] = map[string]any{} }},
		{"missing-allocation", attributionMissing, func(r *budgetRecords) { r.pool["allocations"] = map[string]any{} }},
		{"missing-action", attributionMissing, func(r *budgetRecords) { r.snapshot["participant_behavior_history"] = map[string]any{} }},
		{"missing-episode-history", attributionMissing, func(r *budgetRecords) { r.snapshot["participant_episode_history"] = map[string]any{} }},
		{"invalid-policy", attributionMismatch, func(r *budgetRecords) {
			r.policy["owners"] = append(array(r.policy["owners"]), array(r.policy["owners"])[0])
		}},
	})
	r := newBudgetRecords(t)
	policy, snapshot := controlJSON(t, r.policy), controlJSON(t, r.snapshot)
	var absent *budgetContext
	for name, c := range map[string]struct {
		context any
		code    string
	}{
		"nil-context":      {nil, ""},
		"other-context":    {"trusted", attributionMissing},
		"absent-owner":     {absent, attributionMismatch},
		"missing-policy":   {budgetContext{nil, snapshot, r.use}, attributionMissing},
		"missing-snapshot": {budgetContext{policy, nil, r.use}, attributionMissing},
	} {
		t.Run(name, func(t *testing.T) { assertAttribution(t, r.event, c.context, c.code) })
	}
}
