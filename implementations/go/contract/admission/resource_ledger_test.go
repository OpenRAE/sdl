package admission

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

type ledgerCase struct {
	name   string
	valid  bool
	change func(*testing.T, *budgetRecords)
}

// runLedgerCases admits the snapshot of each changed control without a context.
func runLedgerCases(t *testing.T, control func(*testing.T) *budgetRecords, cases []ledgerCase) {
	t.Helper()
	cases = append(cases, ledgerCase{"control", true, func(*testing.T, *budgetRecords) {}})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			records := control(t)
			c.change(t, records)
			admitted, err := boundTestOwner(t).Validate("runtime-snapshot-v1", controlJSON(t, records.snapshot), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, nil)
			if c.valid {
				if err != nil {
					t.Fatalf("valid snapshot was refused: %v", err)
				}
				return
			}
			refused, ok := errors.AsType[*fault.Error](err)
			if !ok || refused.Code() != modelFailure || admitted.ContractID() != "" {
				t.Fatalf("got %v, want refusal %s without an admitted value", err, modelFailure)
			}
		})
	}
}

// own gives the token budget to an owner and binds it to the pool of that owner.
func (r *budgetRecords) own(t *testing.T, kind, owner string) {
	t.Helper()
	r.state["owner_kind"], r.state["owner_ref"], r.event["owner_ref"] = kind, owner, owner
	r.bindState(t)
}

// addBudget copies the token budget to a new budget with a different owner.
func (r *budgetRecords) addBudget(t *testing.T, id, kind, owner string) {
	t.Helper()
	other := &budgetRecords{snapshot: map[string]any{}, state: copyRecord(t, r.state), event: map[string]any{}}
	other.state["budget_id"], other.state["state_ref"] = id, stringAt(r.state, "policy_address")+".resource-budget-state."+id
	other.own(t, kind, owner)
	for _, field := range []string{"participant_resource_budget_states", "participant_resource_pool_states"} {
		for key, value := range object(other.snapshot[field]) {
			object(r.snapshot[field])[key] = value
		}
	}
}

// setUse sets the cumulative use in the state and in its allocation.
func (r *budgetRecords) setUse(amount string) {
	r.state["cumulative_use"], r.allocation()["cumulative_use"] = json.Number(amount), json.Number(amount)
}

// result gives the result of the green episode after the reset.
func (r *budgetRecords) result() map[string]any {
	result := map[string]any{
		"participant_address": greenParticipant, "episode_id": "green-2", "previous_episode_id": "green-1", "sequence_number": json.Number("1"), "status": "running",
		"last_control_action": "reset", "initialized_at": "2026-04-11T10:02:00Z", "updated_at": "2026-04-11T10:02:00Z",
	}
	object(r.snapshot["participant_episode_results"])[greenParticipant] = result
	return result
}

func TestResourceLedgerOwners(t *testing.T) {
	t.Parallel()
	owners := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		r.addBudget(t, "own", "participant", greenParticipant)
		r.addBudget(t, "tenant", "deployment_tenant", "deployment.tenant.range-a")
		r.addBudget(t, "fleet", "fleet", "fleet.primary")
		if len(object(r.snapshot["participant_resource_pool_states"])) != 4 {
			t.Fatal("the owners do not have separate pools")
		}
		return r
	}
	allocation := func(name string, value any) func(*testing.T, *budgetRecords) {
		return func(_ *testing.T, r *budgetRecords) { r.allocation()[name] = value }
	}
	runLedgerCases(t, owners, []ledgerCase{
		{"shared-counter-as-participant", false, func(_ *testing.T, r *budgetRecords) {
			// The state names the participant, but the shared pool holds its use.
			r.state["owner_kind"], r.state["owner_ref"] = "participant", greenParticipant
		}},
		{"second-pool", false, func(_ *testing.T, r *budgetRecords) {
			for _, pool := range object(r.snapshot["participant_resource_pool_states"]) {
				if stringAt(pool, "owner_kind") == "fleet" {
					object(at(pool, "allocations"))[stringAt(r.state, "state_ref")] = r.allocation()
				}
			}
		}},
		{"allocation-identity", false, func(t *testing.T, r *budgetRecords) {
			t.Helper()
			// Two policy and budget pairs give the same state reference.
			ref := "p.resource-budget-state.a.resource-budget-state.b"
			r.state["policy_address"], r.state["budget_id"], r.state["state_ref"] = "p", "a.resource-budget-state.b", ref
			r.bindState(t)
			r.snapshot["participant_execution_services"] = map[string]any{}
			r.allocation()["policy_address"], r.allocation()["budget_id"] = "p.resource-budget-state.a", "b"
		}},
		{"allocation-generation", false, allocation("generation", json.Number("2"))},
		{"allocation-reserved", false, allocation("reserved", json.Number("1"))},
		{"allocation-current-use", false, allocation("current_use", json.Number("1"))},
		{"allocation-cumulative-use", false, allocation("cumulative_use", json.Number("449"))},
		{"no-state", true, func(_ *testing.T, r *budgetRecords) {
			delete(object(r.snapshot["participant_resource_budget_states"]), stringAt(r.state, "state_ref"))
			r.snapshot["participant_execution_services"] = map[string]any{}
		}},
		{"no-pool", true, func(_ *testing.T, r *budgetRecords) {
			r.snapshot["participant_resource_pool_states"] = map[string]any{}
		}},
	})
}

const inferenceService = "provision.node.inference.service.http"

// resetBudget gives a budget with a retained commit of 450 tokens.
func resetBudget(reset, mode, kind, owner string) func(*testing.T) *budgetRecords {
	return func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		r.state["reset"], r.state["accounting_mode"] = reset, mode
		r.own(t, kind, owner)
		r.snapshot["participant_execution_services"] = map[string]any{}
		r.retain(r.reservation(t), r.event)
		return r
	}
}

// reconcile starts generation 4 and clears the commits that it names.
func (r *budgetRecords) reconcile(t *testing.T, cleared ...any) map[string]any {
	t.Helper()
	event := copyRecord(t, r.event)
	event["event_id"], event["operation_id"], event["predecessor_event_ref"] = "reconcile", "reconcile", r.event["event_id"]
	event["transition"], event["disposition"], event["requested"], event["measured"] = "reconcile", "reconciled", json.Number("0"), json.Number("0")
	event["execution_generation"], event["cleared_event_refs"] = json.Number("4"), append([]any{}, cleared...)
	r.state["generation"], r.allocation()["generation"], r.state["last_event_ref"] = json.Number("4"), json.Number("4"), "reconcile"
	r.retain(event)
	r.setUse("0")
	return event
}

// addCommit retains a second commit of 450 tokens and its reservation.
func (r *budgetRecords) addCommit(t *testing.T, previous, generation string) map[string]any {
	t.Helper()
	commit, reservation := copyRecord(t, r.event), r.reservation(t)
	reservation["event_id"], reservation["predecessor_event_ref"] = "other-reserve", previous
	commit["event_id"], commit["predecessor_event_ref"] = "other-commit", "other-reserve"
	for _, event := range []map[string]any{reservation, commit} {
		event["operation_id"], event["execution_generation"] = "action-2", json.Number(generation)
	}
	r.retain(reservation, commit)
	return commit
}

func TestResourceLedgerReset(t *testing.T) {
	t.Parallel()
	unnamed := func(t *testing.T, r *budgetRecords) {
		t.Helper()
		r.reconcile(t)
	}
	named := func(t *testing.T, r *budgetRecords) {
		t.Helper()
		r.reconcile(t, r.event["event_id"])
	}
	for name, c := range map[string]struct {
		reset, kind, owner string
		clears             bool
	}{
		"episode-tenant":            {"episode", "deployment_tenant", "deployment.tenant.range-a", false},
		"episode-shared-service":    {"episode", "shared_service", inferenceService, false},
		"episode-fleet":             {"episode", "fleet", "fleet.primary", false},
		"episode-other-participant": {"episode", "participant", redParticipant, false},
		"run":                       {"run", "shared_service", inferenceService, false},
		"time_segment":              {"time_segment", "shared_service", inferenceService, true},
		"reconciled":                {"reconciled", "fleet", "fleet.primary", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runLedgerCases(t, resetBudget(c.reset, "cumulative_counter", c.kind, c.owner), []ledgerCase{
				{"cleared", false, func(_ *testing.T, r *budgetRecords) { r.setUse("0") }},
				{"reduced", false, func(_ *testing.T, r *budgetRecords) { r.setUse("449") }},
				{"earlier-use", true, func(_ *testing.T, r *budgetRecords) { r.setUse("451") }},
				{"no-retained-commit", true, func(_ *testing.T, r *budgetRecords) {
					r.setUse("0")
					r.snapshot["participant_resource_budget_events"] = map[string]any{}
				}},
				{"reconciled-unnamed", false, unnamed},
				{"reconciled-named", c.clears, named},
			})
		})
	}
}

func TestResourceLedgerEpisodeReset(t *testing.T) {
	t.Parallel()
	// The action of the commit belongs to the episode before the reset.
	earlier := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := resetBudget("episode", "cumulative_counter", "participant", greenParticipant)(t)
		r.use.EpisodeID = "green-1"
		object(r.snapshot["participant_behavior_history"])[greenParticipant] = actionRecords(r.use, r.event)
		r.reconcile(t, r.event["event_id"])
		return r
	}
	runLedgerCases(t, earlier, []ledgerCase{
		{"matching-result", true, func(_ *testing.T, r *budgetRecords) { r.result() }},
		{"conflicting-result", false, func(_ *testing.T, r *budgetRecords) {
			result := r.result()
			delete(result, "previous_episode_id")
			result["episode_id"], result["sequence_number"], result["last_control_action"] = "green-1", json.Number("0"), "initialize"
		}},
		{"current-episode", false, func(_ *testing.T, r *budgetRecords) {
			r.use.EpisodeID = "green-2"
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = actionRecords(r.use, r.event)
		}},
		{"both-episodes", false, func(_ *testing.T, r *budgetRecords) {
			r.use.EpisodeID, r.use.ActionInstanceID = "green-2", "green-second-action"
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = append(r.history(greenParticipant), actionRecords(r.use, r.event)...)
		}},
		{"no-reset", false, func(_ *testing.T, r *budgetRecords) {
			r.setEpisodes(episodeRecord(greenParticipant, "episode_initialized", "green-1", "0"))
		}},
		{"running-only", false, func(_ *testing.T, r *budgetRecords) {
			r.setEpisodes(episodeRecord(greenParticipant, "episode_running", "green-2", "1"))
		}},
		{"reset-only", true, func(_ *testing.T, r *budgetRecords) {
			r.setEpisodes(episodeRecord(greenParticipant, "episode_reset", "green-2", "1"))
		}},
		{"foreign-reset", false, func(_ *testing.T, r *budgetRecords) {
			r.setEpisodes(episodeRecord(greenParticipant, "episode_initialized", "green-1", "0"), episodeRecord(redParticipant, "episode_reset", "green-2", "1"))
		}},
		{"reused-episode", false, func(_ *testing.T, r *budgetRecords) {
			r.setEpisodes(episodeRecord(greenParticipant, "episode_initialized", "green-2", "0"), episodeRecord(greenParticipant, "episode_reset", "green-2", "1"))
		}},
		{"no-history", false, func(_ *testing.T, r *budgetRecords) {
			r.snapshot["participant_episode_history"] = map[string]any{}
		}},
		{"unnamed", false, func(_ *testing.T, r *budgetRecords) {
			delete(object(at(r.snapshot, "participant_resource_budget_events", "reconcile")), "cleared_event_refs")
		}},
	})
}

// The reconciliation names two commits. The second commit is concurrent with
// the first, so the chain of predecessors does not contain it.
func TestResourceLedgerClearedEvents(t *testing.T) {
	t.Parallel()
	control := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := resetBudget("time_segment", "windowed_counter", "shared_service", inferenceService)(t)
		r.addCommit(t, stringAt(r.event, "predecessor_event_ref"), "3")
		r.reconcile(t, r.event["event_id"], "other-commit")
		return r
	}
	event := func(r *budgetRecords, id string) map[string]any {
		return object(at(r.snapshot, "participant_resource_budget_events", id))
	}
	runLedgerCases(t, control, []ledgerCase{
		{"concurrent-unnamed", false, func(_ *testing.T, r *budgetRecords) {
			event(r, "reconcile")["cleared_event_refs"] = []any{r.event["event_id"]}
		}},
		{"concurrent-unnamed-kept", true, func(_ *testing.T, r *budgetRecords) {
			event(r, "reconcile")["cleared_event_refs"] = []any{r.event["event_id"]}
			r.setUse("450")
		}},
		{"unretained", true, func(_ *testing.T, r *budgetRecords) {
			event(r, "reconcile")["cleared_event_refs"] = append(array(event(r, "reconcile")["cleared_event_refs"]), "unretained")
		}},
		{"later-generation", false, func(_ *testing.T, r *budgetRecords) {
			event(r, "other-reserve")["execution_generation"], event(r, "other-commit")["execution_generation"] = json.Number("4"), json.Number("4")
		}},
		{"commit-after-reconciliation", false, func(_ *testing.T, r *budgetRecords) {
			event(r, "other-reserve")["predecessor_event_ref"] = "reconcile"
			event(r, "other-reserve")["execution_generation"], event(r, "other-commit")["execution_generation"] = json.Number("4"), json.Number("4")
			event(r, "reconcile")["execution_generation"] = json.Number("5")
			r.state["generation"], r.allocation()["generation"] = json.Number("5"), json.Number("5")
		}},
		{"after-generation-start", false, func(t *testing.T, r *budgetRecords) {
			t.Helper()
			throttle := r.reservation(t)
			throttle["event_id"], throttle["operation_id"], throttle["predecessor_event_ref"] = "throttle", "action-3", r.event["event_id"]
			throttle["transition"], throttle["disposition"], throttle["execution_generation"] = "throttle", "throttled", json.Number("4")
			event(r, "reconcile")["predecessor_event_ref"] = "throttle"
			r.retain(throttle)
		}},
		{"reservation", false, func(_ *testing.T, r *budgetRecords) {
			event(r, "reconcile")["cleared_event_refs"] = []any{r.event["event_id"], "other-commit", "other-reserve"}
		}},
		{"other-budget", false, func(t *testing.T, r *budgetRecords) {
			t.Helper()
			r.addBudget(t, "fleet", "fleet", "fleet.primary")
			for _, id := range []string{"other-reserve", "other-commit"} {
				event(r, id)["budget_id"], event(r, id)["owner_ref"] = "fleet", "fleet.primary"
				event(r, id)["budget_state_ref"] = stringAt(r.state, "policy_address") + ".resource-budget-state.fleet"
			}
			object(at(r.snapshot, "participant_resource_budget_states", stringAt(event(r, "other-commit"), "budget_state_ref")))["last_event_ref"] = "unretained"
			// The fleet budget keeps the use, so only the name is the fault.
			for _, value := range object(r.snapshot["participant_resource_pool_states"]) {
				for ref, allocation := range object(at(value, "allocations")) {
					if ref == event(r, "other-commit")["budget_state_ref"] {
						object(allocation)["cumulative_use"] = json.Number("450")
						object(at(r.snapshot, "participant_resource_budget_states", ref))["cumulative_use"] = json.Number("450")
					}
				}
			}
		}},
		{"named-two-times", false, func(t *testing.T, r *budgetRecords) {
			t.Helper()
			second := copyRecord(t, event(r, "reconcile"))
			second["event_id"], second["operation_id"], second["predecessor_event_ref"] = "second", "second", "reconcile"
			r.retain(second)
		}},
	})
}

func TestResourceEventClearedEvents(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		valid  bool
		change func(event map[string]any)
	}{
		"control":  {true, func(map[string]any) {}},
		"absent":   {true, func(event map[string]any) { delete(event, "cleared_event_refs") }},
		"evidence": {false, func(event map[string]any) { delete(event, "evidence_refs") }},
		"repeated": {false, func(event map[string]any) { event["cleared_event_refs"] = []any{"commit", "commit"} }},
		"empty":    {false, func(event map[string]any) { event["cleared_event_refs"] = []any{""} }},
		"commit":   {false, func(event map[string]any) { event["transition"], event["disposition"] = "commit", "committed" }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newBudgetRecords(t)
			event := r.reconcile(t, r.event["event_id"])
			c.change(event)
			_, err := boundTestOwner(t).Validate("participant-resource-budget-event-v1", controlJSON(t, event), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, nil)
			if (err == nil) != c.valid {
				t.Fatalf("got %v, want valid %v", err, c.valid)
			}
		})
	}
}

func TestResourceLedgerEvents(t *testing.T) {
	t.Parallel()
	retained := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		// An earlier generation is valid history.
		earlier := copyRecord(t, r.event)
		earlier["event_id"], earlier["operation_id"], earlier["execution_generation"], earlier["measured"] = "earlier", "action-0", json.Number("2"), json.Number("0")
		delete(earlier, "predecessor_event_ref")
		r.retain(earlier, r.reservation(t), r.event)
		return r
	}
	reservation := func(r *budgetRecords) map[string]any {
		return object(at(r.snapshot, "participant_resource_budget_events", stringAt(r.event, "predecessor_event_ref")))
	}
	event := func(name string, value any) func(*testing.T, *budgetRecords) {
		return func(_ *testing.T, r *budgetRecords) { r.event[name] = value }
	}
	dropState := func(r *budgetRecords) {
		delete(object(r.snapshot["participant_resource_budget_states"]), stringAt(r.state, "state_ref"))
		r.snapshot["participant_execution_services"] = map[string]any{}
	}
	withoutState := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := retained(t)
		dropState(r)
		return r
	}
	backward := func(t *testing.T, r *budgetRecords) {
		t.Helper()
		event := copyRecord(t, reservation(r))
		event["event_id"], event["operation_id"], event["execution_generation"], event["predecessor_event_ref"] = "backward", "action-2", json.Number("2"), r.event["event_id"]
		r.retain(event)
	}
	t.Run("without-state", func(t *testing.T) {
		t.Parallel()
		runLedgerCases(t, withoutState, []ledgerCase{
			{"other-operation", false, func(_ *testing.T, r *budgetRecords) { reservation(r)["operation_id"] = "action-2" }},
			{"stale-commit", false, func(_ *testing.T, r *budgetRecords) { reservation(r)["execution_generation"] = json.Number("2") }},
			{"backward-link", false, backward},
			{"omitted-reservation", false, func(_ *testing.T, r *budgetRecords) { delete(r.event, "predecessor_event_ref") }},
			{"unlinked-owner", false, func(_ *testing.T, r *budgetRecords) {
				object(at(r.snapshot, "participant_resource_budget_events", "earlier"))["owner_ref"] = greenParticipant
			}},
		})
	})
	runLedgerCases(t, retained, []ledgerCase{
		{"future", false, func(_ *testing.T, r *budgetRecords) {
			r.event["execution_generation"], reservation(r)["execution_generation"] = json.Number("4"), json.Number("4")
		}},
		{"future-earlier-event", false, func(_ *testing.T, r *budgetRecords) {
			object(at(r.snapshot, "participant_resource_budget_events", "earlier"))["execution_generation"] = json.Number("4")
		}},
		{"backward-link", false, backward},
		{"forward-link", true, func(_ *testing.T, r *budgetRecords) { reservation(r)["predecessor_event_ref"] = "earlier" }},
		{"cycle", false, func(_ *testing.T, r *budgetRecords) { reservation(r)["predecessor_event_ref"] = r.event["event_id"] }},
		{"other-operation", false, func(_ *testing.T, r *budgetRecords) { reservation(r)["operation_id"] = "action-2" }},
		{"other-request", false, func(_ *testing.T, r *budgetRecords) { reservation(r)["requested"] = json.Number("999") }},
		{"settles-commit", false, func(_ *testing.T, r *budgetRecords) { r.event["predecessor_event_ref"] = "earlier" }},
		{"omitted-reservation", false, func(_ *testing.T, r *budgetRecords) { delete(r.event, "predecessor_event_ref") }},
		{"unretained-reservation", true, func(_ *testing.T, r *budgetRecords) {
			delete(object(r.snapshot["participant_resource_budget_events"]), stringAt(r.event, "predecessor_event_ref"))
		}},
		{"stale-commit", false, func(_ *testing.T, r *budgetRecords) {
			reservation(r)["execution_generation"] = json.Number("2")
		}},
		{"stale-last-event", false, func(_ *testing.T, r *budgetRecords) { r.state["last_event_ref"] = "earlier" }},
		{"unretained-last-event", true, func(_ *testing.T, r *budgetRecords) { r.state["last_event_ref"] = "other" }},
		{"owner", false, event("owner_ref", greenParticipant)},
		{"pool", false, event("pool_ref", "other-pool")},
		{"meter", false, event("meter_profile_ref", "tokenizer.other/v1")},
		{"last-event-of-other-budget", false, func(t *testing.T, r *budgetRecords) {
			t.Helper()
			r.addBudget(t, "fleet", "fleet", "fleet.primary")
			object(at(r.snapshot, "participant_resource_budget_states", stringAt(r.state, "policy_address")+".resource-budget-state.fleet"))["last_event_ref"] = r.event["event_id"]
		}},
	})
}

// The policy permits 20000 tokens and the backend has a capacity of 15000.
func TestResourceLedgerBackendLimit(t *testing.T) {
	t.Parallel()
	limited := func(t *testing.T) *budgetRecords {
		t.Helper()
		r := newBudgetRecords(t)
		r.state["configured_capacity"], r.pool["capacity"] = json.Number("15000"), json.Number("15000")
		return r
	}
	runBudgetCases(t, limited, []budgetCase{
		{"undisclosed-capacity", attributionMismatch, func(r *budgetRecords) { r.state["configured_capacity"] = json.Number("20000") }},
		{"backend-as-portable", attributionMismatch, func(r *budgetRecords) { r.state["limit"] = json.Number("15000") }},
	})
	runLedgerCases(t, limited, []ledgerCase{
		{"undisclosed-capacity", false, func(_ *testing.T, r *budgetRecords) { r.state["configured_capacity"] = json.Number("20000") }},
	})
}
