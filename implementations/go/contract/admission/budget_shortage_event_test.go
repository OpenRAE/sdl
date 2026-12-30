package admission

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

func shortageDecision(trigger string, response any, blockers ...any) map[string]any {
	return map[string]any{
		"schema_version": "participant-budget-shortage/v1", "name": "stop", "revision": json.Number("1"),
		"policy_digest": "sha256:0992f3543a26f9ee724c5b8c657ed9839b87db7b139515ad17538073452fbedc",
		"candidate_id":  "query", "trigger": trigger, "blockers": blockers, "response": response,
	}
}

func shortageDelay() map[string]any {
	return map[string]any{"wait": json.Number("20"), "clock": "time.clock.scenario", "then": "refuse"}
}

// newRefusedRecords gives a refused dispatch without an action.
func newRefusedRecords(t *testing.T) *budgetRecords {
	t.Helper()
	r := newBudgetRecords(t)
	r.limitEvent("reject", "rejected")
	r.event["evidence_refs"] = []any{"evidence.refusal"}
	r.event["shortage"] = shortageDecision("on_refusal", "refuse", "tokens", "uploads")
	r.use.ActionInstanceID, r.use.Refused = "", true
	r.snapshot["participant_behavior_history"] = map[string]any{}
	return r
}

func TestShortageEventShape(t *testing.T) {
	t.Parallel()
	owner := boundTestOwner(t)
	check := func(t *testing.T, change func(*budgetRecords)) error {
		t.Helper()
		r := newRefusedRecords(t)
		change(r)
		_, err := owner.Validate(contractResourceBudgetEvent, controlJSON(t, r.event), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, nil)
		return err
	}
	throttle := func(r *budgetRecords) { r.event["transition"], r.event["disposition"] = "throttle", "throttled" }
	commit := func(r *budgetRecords) {
		r.event["transition"], r.event["disposition"], r.event["measured"] = "commit", "committed", json.Number("450")
	}
	for _, c := range []struct {
		name   string
		valid  bool
		change func(*budgetRecords)
	}{
		{"refusal", true, func(*budgetRecords) {}},
		{"wait", true, func(r *budgetRecords) {
			throttle(r)
			r.event["shortage"] = shortageDecision("on_refusal", shortageDelay(), "tokens")
		}},
		{"truncation", true, func(r *budgetRecords) {
			r.event["shortage"] = shortageDecision("on_refusal", map[string]any{"truncate": "budget", "assertion_ref": "evaluation.assertion.spent"}, "tokens")
		}},
		{"exhaustion", true, func(r *budgetRecords) {
			commit(r)
			r.event["shortage"] = shortageDecision("on_exhaustion", "refuse", "tokens")
		}},
		{"exhaustion wait", true, func(r *budgetRecords) {
			commit(r)
			r.event["shortage"] = shortageDecision("on_exhaustion", shortageDelay(), "tokens")
		}},
		{"refusal as throttle", false, throttle},
		{"refusal as commit", false, commit},
		{"wait as reject", false, func(r *budgetRecords) {
			r.event["shortage"] = shortageDecision("on_refusal", shortageDelay(), "tokens")
		}},
		{"exhaustion as reject", false, func(r *budgetRecords) {
			r.event["shortage"] = shortageDecision("on_exhaustion", "refuse", "tokens")
		}},
		{"measured refusal", false, func(r *budgetRecords) { r.event["measured"] = json.Number("1") }},
		{"no evidence", false, func(r *budgetRecords) { delete(r.event, "evidence_refs") }},
		{"unsorted blockers", false, func(r *budgetRecords) {
			r.event["shortage"] = shortageDecision("on_refusal", "refuse", "tokens", "images")
		}},
		{"another carrier", false, func(r *budgetRecords) {
			r.event["shortage"] = shortageDecision("on_refusal", "refuse", "actions", "tokens")
		}},
		{"repeated blocker", false, func(r *budgetRecords) {
			r.event["shortage"] = shortageDecision("on_refusal", "refuse", "tokens", "tokens")
		}},
		{"raw balance", false, func(r *budgetRecords) { object(r.event["shortage"])["remaining"] = json.Number("9") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := check(t, c.change); (err == nil) != c.valid {
				t.Fatalf("valid=%v err=%v", c.valid, err)
			}
		})
	}
}

func TestShortageEventAttribution(t *testing.T) {
	t.Parallel()
	runBudgetCases(t, newRefusedRecords, []budgetCase{
		{"throttle", "", func(r *budgetRecords) {
			r.event["transition"], r.event["disposition"] = "throttle", "throttled"
			delete(r.event, "shortage")
		}},
		{"invoked operation", attributionMismatch, func(r *budgetRecords) {
			use := r.use
			use.ActionInstanceID = "green-action"
			object(r.snapshot["participant_behavior_history"])[greenParticipant] = actionRecords(use, r.event)
		}},
		{"other episode", attributionMismatch, func(r *budgetRecords) { r.use.EpisodeID = "green-1" }},
		{"no episode history", attributionMissing, func(r *budgetRecords) { delete(object(r.snapshot["participant_episode_history"]), greenParticipant) }},
		{"no episode", attributionMissing, func(r *budgetRecords) { r.use.EpisodeID = "" }},
		{"no participant", attributionMissing, func(r *budgetRecords) { r.use.ParticipantAddress = "" }},
		{"measured refusal without a decision", attributionMismatch, func(r *budgetRecords) {
			delete(r.event, "shortage")
			r.event["measured"] = json.Number("1")
		}},
		{"measured delay without a decision", attributionMismatch, func(r *budgetRecords) {
			delete(r.event, "shortage")
			r.event["transition"], r.event["disposition"], r.event["measured"] = "throttle", "throttled", json.Number("1")
		}},
		{"no observed refusal", attributionMissing, func(r *budgetRecords) { r.use.Refused = false }},
		{"refusal of an action", attributionMismatch, func(r *budgetRecords) { r.use.ActionInstanceID = "green-action" }},
		{"reservation without action", attributionMismatch, func(r *budgetRecords) {
			r.limitEvent("reserve", "reserved")
			delete(r.event, "shortage")
		}},
		{"retained copy", "", func(r *budgetRecords) { r.retain(r.event) }},
		{"retained decision differs", attributionMismatch, func(r *budgetRecords) {
			r.retain(r.event)
			event := object(at(r.snapshot, "participant_resource_budget_events", stringAt(r.event, "event_id")))
			changed := maps.Clone(event)
			changed["shortage"] = shortageDecision("on_refusal", "refuse", "tokens")
			r.retain(changed)
		}},
	})
}

func TestShortageEventOwner(t *testing.T) {
	t.Parallel()
	r := newRefusedRecords(t)
	r.state["owner_kind"], r.state["owner_ref"], r.event["owner_ref"] = "participant", redParticipant, redParticipant
	r.demand()["owner"] = map[string]any{"owner_id": "red", "kind": "participant", "owner_ref": redParticipant}
	r.bindState(t)
	r.assert(t, attributionMismatch)
}
