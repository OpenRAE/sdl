package admission

import (
	"encoding/json"
	"errors"
	"maps"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const (
	windowClockAddress = "time.clock.scenario-clock"
	peerPolicyAddress  = "participant.autonomous-execution.red"
)

type windowContext struct {
	budgetContext

	clock string
}

func (c windowContext) ResourceBudgetClock(string) string { return c.clock }

// windowRun holds a run of transitions on one budget. The width of the window
// is ten ticks and each reservation requests two units of a limit of three.
type windowRun struct {
	*budgetRecords

	clock   string
	segment int
}

// windowStep gives one transition and the balances that it must produce.
type windowStep struct {
	tick                  int
	transition, operation string
	measured              int
	use, reserved         int
}

type windowCase struct {
	name, code string
	change     func(*windowRun)
}

func jsonInt(value int) json.Number { return json.Number(strconv.Itoa(value)) }

func windowCoordinate(segment, tick int) map[string]any {
	return map[string]any{"segment": jsonInt(segment), "tick": jsonInt(tick), "microstep": jsonInt(0)}
}

func windowOf(segment, number int) map[string]any {
	return map[string]any{"segment": jsonInt(segment), "number": jsonInt(number)}
}

func newWindowRun(t *testing.T, budget string, tick int, steps ...windowStep) *windowRun {
	t.Helper()
	w := &windowRun{budgetRecords: newBudgetRecords(t), clock: windowClockAddress}
	for _, demand := range array(w.policy["demands"]) {
		if stringAt(demand, "budget_id") == budget {
			w.bindDemand(object(demand))
		}
	}
	w.bindState(t)
	w.allocation()["cumulative_use"] = jsonInt(0)
	service := w.service(t)
	digest := "sha256:508172cdded1e04945fcf5dce643408789536d8c8088c33c63121343dcedef16"
	service["time_declaration_digest"] = digest
	w.snapshot["participant_execution_services"] = map[string]any{"scope": service}
	w.snapshot["participant_behavior_history"] = map[string]any{greenParticipant: []any{}}
	start := windowCoordinate(0, tick)
	w.snapshot["time_model_state"] = map[string]any{"declaration_digest": digest, "clocks": map[string]any{windowClockAddress: map[string]any{
		"clock_address": windowClockAddress, "time_domain_address": "time.domain.scenario", "progression_policy_address": "time.policy.scenario-progression",
		"authority_kind": "runtime", "authority_ref": "runtime.time-coordinator", "state": "running", "coordinate": start, "sequence": jsonInt(0),
		"history": []any{map[string]any{"sequence": jsonInt(0), "kind": "initialize", "previous": nil, "resulting": start, "resulting_state": "running"}},
	}}}
	for _, step := range steps {
		w.step(step)
	}
	return w
}

func (w *windowRun) bindDemand(demand map[string]any) {
	demand["limit"], demand["reservation"], demand["window_ticks"] = jsonInt(3), jsonInt(2), jsonInt(10)
	quantity := object(demand["quantity"])
	quantity["accounting_mode"] = "windowed_counter"
	w.state["budget_id"], w.state["pool_ref"], w.state["reset"] = demand["budget_id"], demand["pool_ref"], demand["reset"]
	w.state["owner_kind"], w.state["owner_ref"] = at(demand, "owner", "kind"), at(demand, "owner", "owner_ref")
	for _, field := range []string{"resource_kind", "unit", "accounting_mode", "meter_profile_ref"} {
		w.state[field] = quantity[field]
	}
	w.state["state_ref"] = resourceStateReference(w.state)
	w.state["limit"], w.state["cumulative_use"] = jsonInt(3), jsonInt(0)
	w.state["last_event_ref"] = "initial:" + stringAt(w.state, "state_ref")
	w.state["window"] = map[string]any{"clock_address": windowClockAddress, "window_ticks": jsonInt(10), "number": jsonInt(0)}
}

func (w *windowRun) clockState() map[string]any {
	return object(at(w.snapshot, "time_model_state", "clocks", windowClockAddress))
}

// moveClock records a clock event.
func (w *windowRun) moveClock(kind string, segment, tick int) {
	clock, resulting := w.clockState(), windowCoordinate(segment, tick)
	history := array(clock["history"])
	clock["history"] = append(history, map[string]any{"sequence": jsonInt(len(history)), "kind": kind, "previous": clock["coordinate"], "resulting": resulting, "resulting_state": "running"})
	clock["coordinate"], clock["sequence"], w.segment = resulting, jsonInt(len(history)), segment
}

func (w *windowRun) step(s windowStep) {
	if !numericEqual(at(w.clockState(), "coordinate", "tick"), jsonInt(s.tick)) {
		w.moveClock("advance", w.segment, s.tick)
	}
	number := s.tick / 10
	if s.tick < 0 && s.tick%10 != 0 {
		number--
	}
	object(w.state["window"])["number"] = jsonInt(number)
	event := map[string]any{
		"event_id": s.operation + ":" + s.transition, "operation_id": s.operation, "budget_state_ref": w.state["state_ref"], "execution_generation": w.state["generation"],
		"transition": s.transition, "disposition": map[string]string{"reserve": "reserved", "commit": "committed", "release": "released", "throttle": "throttled", "reject": "rejected", "reconcile": "reconciled"}[s.transition],
		"requested": jsonInt(2), "predecessor_event_ref": w.state["last_event_ref"], "evidence_refs": []any{"evidence.meter"}, "window": windowOf(w.segment, number),
	}
	for _, field := range []string{"budget_id", "policy_address", "owner_ref", "pool_ref", "resource_kind", "unit", "meter_profile_ref"} {
		event[field] = w.state[field]
	}
	if s.transition == "commit" || s.transition == "release" {
		event["predecessor_event_ref"] = s.operation + ":reserve"
	}
	w.use = ResourceBudgetUse{OperationID: s.operation, ParticipantAddress: greenParticipant, EpisodeID: "green-2", ActionInstanceID: s.operation + "-action"}
	if s.transition == "reject" || s.transition == "throttle" {
		w.use.ActionInstanceID, w.use.Refused = "", true
	}
	// The other transitions occur before dispatch, so they have no action.
	if s.transition == "commit" {
		event["measured"] = jsonInt(s.measured)
		object(w.snapshot["participant_behavior_history"])[greenParticipant] = append(w.history(greenParticipant), actionRecords(w.use, event)...)
	}
	w.event = event
	w.retain(event)
	w.state["last_event_ref"] = event["event_id"]
	w.balance(s.use, s.reserved)
}

func (w *windowRun) balance(use, reserved int) {
	for _, record := range []map[string]any{w.state, w.allocation()} {
		record["cumulative_use"], record["reserved"] = jsonInt(use), jsonInt(reserved)
	}
}

func (w *windowRun) events() map[string]any {
	return object(w.snapshot["participant_resource_budget_events"])
}

func (w *windowRun) assert(t *testing.T, code string) {
	t.Helper()
	assertAttribution(t, w.event, windowContext{budgetContext{controlJSON(t, w.policy), controlJSON(t, w.snapshot), w.use}, w.clock}, code)
}

// assertSnapshot admits the snapshot alone.
func (w *windowRun) assertSnapshot(t *testing.T, valid bool) {
	t.Helper()
	_, err := boundTestOwner(t).Validate("runtime-snapshot-v1", controlJSON(t, w.snapshot), ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, nil)
	refused, ok := errors.AsType[*fault.Error](err)
	if valid && err != nil || !valid && (!ok || refused.Code() != modelFailure) {
		t.Fatalf("got %v, want valid %t", err, valid)
	}
}

func runWindowCases(t *testing.T, control func(*testing.T) *windowRun, cases []windowCase) {
	t.Helper()
	t.Run("control", func(t *testing.T) { control(t).assert(t, "") })
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := control(t)
			c.change(w)
			w.assert(t, c.code)
		})
	}
}

// usedWindow commits two of the three units at tick 8.
func usedWindow(t *testing.T, steps ...windowStep) *windowRun {
	t.Helper()
	return newWindowRun(t, "actions", 2, append([]windowStep{{2, "reserve", "action-1", 0, 0, 2}, {8, "commit", "action-1", 2, 2, 0}}, steps...)...)
}

// openWindow holds a reservation from tick 8.
func openWindow(t *testing.T, steps ...windowStep) *windowRun {
	t.Helper()
	return newWindowRun(t, "actions", 2, append([]windowStep{{2, "reserve", "action-1", 0, 0, 2}, {3, "commit", "action-1", 1, 1, 0}, {8, "reserve", "action-2", 0, 1, 2}}, steps...)...)
}

func rolledCommit(t *testing.T) *windowRun {
	t.Helper()
	return openWindow(t, windowStep{12, "commit", "action-2", 1, 1, 0})
}

func rolledReserve(t *testing.T) *windowRun {
	t.Helper()
	return usedWindow(t, windowStep{10, "reserve", "action-2", 0, 0, 2})
}

func TestResourceWindowBoundary(t *testing.T) {
	t.Parallel()
	refusal, retry := windowStep{9, "reject", "action-2", 0, 2, 0}, windowStep{10, "reserve", "action-2", 0, 0, 2}
	for _, c := range []struct {
		name, code string
		run        *windowRun
	}{
		{"first-transition", "", newWindowRun(t, "actions", 2, windowStep{2, "reserve", "action-1", 0, 0, 2})},
		{"use-inside-window", "", usedWindow(t)},
		{"refused-inside-window", "", usedWindow(t, refusal)},
		{"admitted-inside-window", attributionMismatch, usedWindow(t, windowStep{9, "reserve", "action-2", 0, 2, 2})},
		{"expired-early", attributionMismatch, usedWindow(t, windowStep{9, "reserve", "action-2", 0, 0, 2})},
		{"same-attempt-after-rollover", "", usedWindow(t, refusal, retry)},
		{"use-kept-after-rollover", attributionMismatch, usedWindow(t, refusal, windowStep{10, "reject", "action-3", 0, 2, 0})},
		{"second-window-use", attributionMismatch, usedWindow(t, retry, windowStep{19, "commit", "action-2", 2, 0, 0})},
		{"several-windows", "", usedWindow(t, windowStep{1000000007, "reserve", "action-2", 0, 0, 2})},
	} {
		t.Run(c.name, func(t *testing.T) { c.run.assert(t, c.code) })
	}
}

func TestResourceWindowNegativeTicks(t *testing.T) {
	t.Parallel()
	start := []windowStep{{-9, "reserve", "action-1", 0, 0, 2}, {-8, "commit", "action-1", 2, 2, 0}}
	newWindowRun(t, "actions", -10, append(start, windowStep{-1, "reserve", "action-2", 0, 0, 2})...).assert(t, attributionMismatch)
	newWindowRun(t, "actions", -10, append(start, windowStep{0, "reserve", "action-2", 0, 0, 2})...).assert(t, "")
}

func TestResourceWindowOpenReservation(t *testing.T) {
	t.Parallel()
	refusal := windowStep{11, "throttle", "action-3", 0, 0, 2}
	for _, c := range []struct {
		name, code string
		run        *windowRun
	}{
		{"commit", "", rolledCommit(t)},
		{"commit-after-other-event", "", openWindow(t, refusal, windowStep{12, "commit", "action-2", 1, 1, 0})},
		{"release", "", openWindow(t, windowStep{12, "release", "action-2", 0, 0, 0})},
		{"hold-stays", "", openWindow(t, refusal)},
		{"hold-dropped", attributionMismatch, openWindow(t, windowStep{11, "throttle", "action-3", 0, 0, 0})},
		{"hold-ignored", attributionMismatch, openWindow(t, windowStep{11, "reserve", "action-3", 0, 0, 2})},
		{"commit-to-expired-window", attributionMismatch, openWindow(t, windowStep{12, "commit", "action-2", 1, 0, 0})},
		{"expired-use-kept", attributionMismatch, openWindow(t, windowStep{12, "commit", "action-2", 1, 2, 0})},
		{"release-charged", attributionMismatch, openWindow(t, windowStep{12, "release", "action-2", 0, 2, 0})},
		{"partial-return", attributionMismatch, openWindow(t, windowStep{12, "commit", "action-2", 1, 1, 1})},
	} {
		t.Run(c.name, func(t *testing.T) { c.run.assert(t, c.code) })
	}
}

// The snapshot alone must show why a budget has less use than its commits.
func TestResourceWindowSnapshot(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		valid  bool
		tick   int
		change func(*windowRun)
	}{
		{"expired", true, 10, func(*windowRun) {}},
		{"inside-window", false, 9, func(*windowRun) {}},
		{"no-window", false, 10, func(w *windowRun) { delete(w.state, "window") }},
		{"no-commit-window", false, 10, func(w *windowRun) { delete(object(w.events()["action-1:commit"]), "window") }},
		{"no-time", false, 10, func(w *windowRun) { delete(w.snapshot, "time_model_state") }},
		{"unknown-clock", false, 10, func(w *windowRun) { object(w.state["window"])["clock_address"] = "time.clock.other" }},
		{"earlier-window", false, 10, func(w *windowRun) { object(w.state["window"])["number"] = jsonInt(0) }},
		{"later-window", false, 10, func(w *windowRun) { object(w.state["window"])["number"] = jsonInt(2) }},
		{"commit-in-later-window", false, 10, func(w *windowRun) { object(w.events()["action-1:commit"])["window"] = windowOf(0, 2) }},
		{"commit-before-its-reservation", false, 10, func(w *windowRun) { object(w.events()["action-1:commit"])["window"] = windowOf(0, -1) }},
		{"commit-in-unreached-window", false, 10, func(w *windowRun) {
			for _, id := range []string{"action-1:reserve", "action-1:commit"} {
				object(w.events()[id])["window"] = windowOf(0, -1)
			}
		}},
		{"jump-before-the-end", false, 8, func(w *windowRun) {
			w.moveClock("jump", 1, 10)
			object(w.state["window"])["number"] = jsonInt(1)
		}},
		{"jump-after-the-end", true, 10, func(w *windowRun) { w.moveClock("jump", 1, 10) }},
		{"followed-last-event", false, 10, func(w *windowRun) { w.state["last_event_ref"] = "action-1:reserve" }},
		{"dropped-hold", false, 10, func(w *windowRun) { delete(w.events(), "action-1:commit") }},
		{"window-of-other-mode", false, 8, func(w *windowRun) {
			w.balance(2, 0)
			w.state["resource_kind"], w.state["unit"] = "inference_tokens", "tokens"
			w.state["accounting_mode"] = "cumulative_counter"
			w.snapshot["participant_resource_pool_states"], w.snapshot["participant_resource_budget_events"] = map[string]any{}, map[string]any{}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := usedWindow(t)
			if c.tick != 8 {
				w.moveClock("advance", 0, c.tick)
			}
			object(w.state["window"])["number"] = jsonInt(c.tick / 10)
			w.balance(0, 0)
			c.change(w)
			w.assertSnapshot(t, c.valid)
		})
	}
	// A microstep does not start a window.
	w := usedWindow(t)
	clock := w.clockState()
	w.moveClock("advance", 0, 8)
	object(clock["coordinate"])["microstep"] = jsonInt(1)
	w.assertSnapshot(t, true)
	w.balance(0, 0)
	w.assertSnapshot(t, false)
}

func TestResourceWindowEvidence(t *testing.T) {
	t.Parallel()
	runWindowCases(t, rolledReserve, []windowCase{
		{"no-clock", attributionMissing, func(w *windowRun) { w.clock = "" }},
		{"other-clock", attributionMismatch, func(w *windowRun) { w.clock = "time.clock.other" }},
		{"no-event-window", attributionMissing, func(w *windowRun) { delete(w.event, "window") }},
		{"earlier-event-window", attributionMismatch, func(w *windowRun) { w.event["window"] = windowOf(0, 0) }},
		{"other-segment", attributionMismatch, func(w *windowRun) { w.event["window"] = windowOf(1, 0) }},
		{"no-state-window", attributionMissing, func(w *windowRun) {
			delete(w.state, "window")
			w.balance(2, 0)
		}},
		{"unretained-event", attributionMissing, func(w *windowRun) {
			delete(w.events(), "action-2:reserve")
			w.state["last_event_ref"] = "action-1:commit"
			w.balance(0, 0)
		}},
		{"later-head", attributionMismatch, func(w *windowRun) {
			w.event = object(w.events()["action-1:commit"])
			w.use.OperationID, w.use.ActionInstanceID = "action-1", "action-1-action"
		}},
		{"policy-width", attributionMismatch, func(w *windowRun) {
			for _, demand := range array(w.policy["demands"]) {
				if stringAt(demand, "budget_id") == "actions" {
					object(demand)["window_ticks"] = jsonInt(20)
				}
			}
		}},
		{"service-declaration", attributionMismatch, func(w *windowRun) {
			object(at(w.snapshot, "participant_execution_services", "scope"))["time_declaration_digest"] = w.policy["policy_digest"]
		}},
		{"smaller-request", attributionMismatch, func(w *windowRun) {
			w.event["requested"] = jsonInt(1)
			w.balance(0, 1)
		}},
		{"generation", attributionMismatch, func(w *windowRun) { w.event["execution_generation"] = jsonInt(2) }},
		{"dropped-commit", attributionMismatch, func(w *windowRun) { delete(w.events(), "action-1:commit") }},
		{"dropped-history", attributionMissing, func(w *windowRun) {
			delete(w.events(), "action-1:commit")
			delete(w.events(), "action-1:reserve")
		}},
		{"dropped-reservation", attributionMissing, func(w *windowRun) { delete(w.events(), "action-1:reserve") }},
	})
}

// The operation settles its reservation once and reserves once in a generation.
func TestResourceWindowRetry(t *testing.T) {
	t.Parallel()
	repeat := func(transition, disposition, id string) func(*windowRun) {
		return func(w *windowRun) {
			event := maps.Clone(w.event)
			event["event_id"], event["transition"], event["disposition"] = id, transition, disposition
			delete(event, "measured")
			if transition == "commit" {
				event["measured"] = jsonInt(0)
			}
			if transition == "reserve" {
				event["predecessor_event_ref"] = w.event["event_id"]
			}
			w.event, w.state["last_event_ref"] = event, id
			w.retain(event)
		}
	}
	for _, c := range []windowCase{
		{"commit", attributionMismatch, repeat("commit", "committed", "again")},
		{"release", attributionMismatch, repeat("release", "released", "again")},
		{"reserve", attributionMismatch, repeat("reserve", "reserved", "again")},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := rolledCommit(t)
			c.change(w)
			w.assert(t, c.code)
			w.assertSnapshot(t, false)
		})
	}
}

func TestResourceWindowModes(t *testing.T) {
	t.Parallel()
	for _, budget := range []string{"actions", "tokens", "images"} {
		steps := []windowStep{{2, "reserve", "action-1", 0, 0, 2}, {8, "commit", "action-1", 2, 2, 0}}
		t.Run(budget, func(t *testing.T) {
			newWindowRun(t, budget, 2, append(steps, windowStep{10, "reserve", "action-2", 0, 0, 2})...).assert(t, "")
			newWindowRun(t, budget, 2, append(steps, windowStep{9, "reserve", "action-2", 0, 0, 2})...).assert(t, attributionMismatch)
		})
	}
	t.Run("shared-service-commit-without-action", func(t *testing.T) {
		w := newWindowRun(t, "tokens", 2, windowStep{2, "reserve", "action-1", 0, 0, 2}, windowStep{8, "commit", "action-1", 2, 2, 0})
		w.assert(t, "")
		w.use = ResourceBudgetUse{OperationID: "action-1"}
		w.snapshot["participant_behavior_history"] = map[string]any{}
		w.assert(t, attributionMissing)
	})
}

// A new generation keeps the use of the current window, and use still expires
// at the end of that window. A new segment proves no expiry.
func TestResourceWindowDiscontinuity(t *testing.T) {
	t.Parallel()
	reconciled := func(t *testing.T, jump bool, use int, steps ...windowStep) *windowRun {
		t.Helper()
		w := newWindowRun(t, "tokens", 2, windowStep{2, "reserve", "action-1", 0, 0, 2}, windowStep{8, "commit", "action-1", 2, 2, 0})
		service := object(at(w.snapshot, "participant_execution_services", "scope"))
		for _, record := range []map[string]any{w.state, w.allocation(), service} {
			record["generation"] = jsonInt(4)
		}
		if jump {
			w.moveClock("jump", 1, 25)
		}
		w.step(windowStep{map[bool]int{false: 9, true: 25}[jump], "reconcile", "reconcile", 0, use, 0})
		w.use = ResourceBudgetUse{OperationID: "reconcile"}
		for _, step := range steps {
			w.step(step)
		}
		return w
	}
	reconciled(t, false, 2).assert(t, "")
	reconciled(t, false, 0).assert(t, attributionMismatch)
	reconciled(t, false, 2, windowStep{10, "reserve", "action-2", 0, 0, 2}).assert(t, "")
	reconciled(t, true, 2).assert(t, "")
	reconciled(t, true, 0).assert(t, attributionMismatch)
	cleared := reconciled(t, true, 0)
	cleared.event["cleared_event_refs"] = []any{"action-1:commit"}
	cleared.state["reset"] = "time_segment"
	for _, demand := range array(cleared.policy["demands"]) {
		if stringAt(demand, "budget_id") == "tokens" {
			object(demand)["reset"] = "time_segment"
		}
	}
	cleared.assert(t, "")
	expired := newWindowRun(t, "tokens", 2, windowStep{2, "reserve", "action-1", 0, 0, 2}, windowStep{8, "commit", "action-1", 2, 2, 0}, windowStep{10, "throttle", "action-2", 0, 0, 0})
	expired.moveClock("jump", 1, 0)
	expired.step(windowStep{0, "reserve", "action-3", 0, 0, 2})
	expired.assert(t, "")
	expired.balance(2, 0)
	expired.assert(t, attributionMismatch)
	measured := reconciled(t, false, 3)
	measured.event["measured"] = jsonInt(1)
	measured.assert(t, attributionMissing)
}

// A new generation keeps an open reservation until a reconciliation names its
// operation.
func TestResourceWindowGenerationHold(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, code, operation string
		held                  int
	}{
		{"dropped", attributionMismatch, "other", 0},
		{"kept", "", "other", 2},
		{"reconciled", "", "action-1", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWindowRun(t, "tokens", 2, windowStep{2, "reserve", "action-1", 0, 0, 2})
			for _, record := range []map[string]any{w.state, w.allocation(), object(at(w.snapshot, "participant_execution_services", "scope"))} {
				record["generation"] = jsonInt(4)
			}
			w.step(windowStep{8, "reconcile", c.operation, 0, 0, c.held})
			w.use = ResourceBudgetUse{OperationID: c.operation}
			w.assert(t, c.code)
			w.assertSnapshot(t, c.code == "")
		})
	}
}

// A transition before dispatch has no action record. A commit needs its action.
func TestResourceWindowDispatch(t *testing.T) {
	t.Parallel()
	runWindowCases(t, rolledReserve, []windowCase{
		{"participant", attributionMismatch, func(w *windowRun) { w.use.ParticipantAddress, w.use.EpisodeID = redParticipant, "red-1" }},
		{"episode", attributionMismatch, func(w *windowRun) { w.use.EpisodeID = "green-1" }},
		{"no-action", attributionMissing, func(w *windowRun) { w.use.ActionInstanceID = "" }},
		{"action-of-other-operation", attributionMissing, func(w *windowRun) { w.use.ActionInstanceID = "action-1-action" }},
	})
	runWindowCases(t, rolledCommit, []windowCase{
		{"commit-without-action", attributionMissing, func(w *windowRun) { w.snapshot["participant_behavior_history"] = map[string]any{} }},
	})
}

// peerRun is a reservation at tick 10 that shares its pool with a second budget.
// That budget committed one unit at tick 8 and holds one unit. The capacity
// permits the reservation only without the expired unit.
type peerRun struct {
	*windowRun

	state map[string]any
}

func newPeerRun(t *testing.T) *peerRun {
	t.Helper()
	w := rolledReserve(t)
	p := &peerRun{windowRun: w, state: copyRecord(t, w.state)}
	allocation := copyRecord(t, w.allocation())
	p.state["policy_address"], allocation["policy_address"] = peerPolicyAddress, peerPolicyAddress
	ref := resourceStateReference(p.state)
	p.state["state_ref"], allocation["budget_state_ref"] = ref, ref
	object(w.snapshot["participant_resource_budget_states"])[ref] = p.state
	object(w.pool["allocations"])[ref] = allocation
	p.capacity(3)
	p.record("peer-1:reserve", "initial:"+ref, "reserve", "peer-1", 0)
	p.record("peer-1:commit", "peer-1:reserve", "commit", "peer-1", 0)
	p.record("peer-2:reserve", "peer-1:commit", "reserve", "peer-2", 0)
	p.settle("peer-2:reserve", 0, 1)
	return p
}

func (p *peerRun) capacity(value int) {
	p.pool["capacity"] = jsonInt(value)
	p.windowRun.state["configured_capacity"], p.state["configured_capacity"] = jsonInt(value), jsonInt(value)
}

func (p *peerRun) share() map[string]any {
	return object(at(p.pool, "allocations", stringAt(p.state, "state_ref")))
}

// settle sets the last event and the balances of the second budget.
func (p *peerRun) settle(last string, use, held int) {
	p.state["last_event_ref"] = last
	for _, record := range []map[string]any{p.state, p.share()} {
		record["cumulative_use"], record["reserved"] = jsonInt(use), jsonInt(held)
	}
}

// record retains an event of the second budget for one unit.
func (p *peerRun) record(id, predecessor, transition, operation string, window int) {
	event := maps.Clone(p.event)
	event["event_id"], event["predecessor_event_ref"], event["transition"], event["operation_id"] = id, predecessor, transition, operation
	event["policy_address"], event["budget_state_ref"], event["requested"] = peerPolicyAddress, p.state["state_ref"], jsonInt(1)
	event["disposition"], event["window"] = map[string]string{"reserve": "reserved", "commit": "committed", "release": "released", "reject": "rejected"}[transition], windowOf(0, window)
	if transition == "commit" {
		event["measured"] = jsonInt(1)
	}
	p.retain(event)
}

// The records of each other budget in the pool prove its balances.
func TestResourceWindowPool(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, code string
		change     func(*peerRun)
	}{
		{"expired", "", func(*peerRun) {}},
		{"use-in-current-window", attributionMismatch, func(p *peerRun) {
			p.record("peer-2:commit", "peer-2:reserve", "commit", "peer-2", 1)
			p.settle("peer-2:commit", 0, 0)
		}},
		{"kept-use", attributionMismatch, func(p *peerRun) {
			p.capacity(4)
			p.settle("peer-2:reserve", 1, 1)
		}},
		{"dropped-hold", attributionMismatch, func(p *peerRun) { p.settle("peer-2:reserve", 0, 0) }},
		{"hold-dropped-by-generation", attributionMismatch, func(p *peerRun) {
			p.record("peer-3:reject", "peer-2:reserve", "reject", "peer-3", 1)
			object(p.events()["peer-3:reject"])["execution_generation"] = jsonInt(4)
			p.state["generation"], p.share()["generation"] = jsonInt(4), jsonInt(4)
			p.settle("peer-3:reject", 0, 0)
		}},
		{"release", "", func(p *peerRun) {
			p.record("peer-2:release", "peer-2:reserve", "release", "peer-2", 1)
			p.settle("peer-2:release", 0, 0)
		}},
		{"commit-in-new-window", "", func(p *peerRun) {
			p.record("peer-2:commit", "peer-2:reserve", "commit", "peer-2", 1)
			p.settle("peer-2:commit", 1, 0)
		}},
		{"release-without-reservation", attributionMismatch, func(p *peerRun) {
			p.record("other:release", "other:reserve", "release", "other", 1)
			p.settle("other:release", 0, 0)
		}},
		{"unknown-release", attributionMissing, func(p *peerRun) {
			p.record("other:release", "other:reserve", "release", "other", 1)
			p.settle("other:release", 0, 1)
		}},
		{"release-of-settled-reservation", attributionMismatch, func(p *peerRun) {
			p.record("peer-1:release", "peer-1:reserve", "release", "peer-1", 1)
			p.settle("peer-1:release", 0, 0)
		}},
		{"repeated-release", attributionMismatch, func(p *peerRun) {
			p.record("peer-2:release", "peer-2:reserve", "release", "peer-2", 1)
			p.record("peer-2:release:again", "peer-2:reserve", "release", "peer-2", 1)
			p.settle("peer-2:release", 0, 0)
		}},
		{"release-of-other-generation", attributionMismatch, func(p *peerRun) {
			p.record("peer-2:release", "peer-2:reserve", "release", "peer-2", 1)
			object(p.events()["peer-2:release"])["execution_generation"] = jsonInt(2)
			p.settle("peer-2:release", 0, 0)
		}},
		{"release-of-other-operation", attributionMismatch, func(p *peerRun) {
			p.record("peer-2:release", "peer-2:reserve", "release", "peer-3", 1)
			p.settle("peer-2:release", 0, 0)
		}},
		{"release-of-other-quantity", attributionMismatch, func(p *peerRun) {
			p.record("peer-2:release", "peer-2:reserve", "release", "peer-2", 1)
			object(p.events()["peer-2:release"])["requested"] = jsonInt(2)
			p.settle("peer-2:release", 0, 0)
		}},
		{"dropped-commit", attributionMissing, func(p *peerRun) {
			delete(p.events(), "peer-1:commit")
			delete(p.events(), "peer-1:reserve")
		}},
		{"dropped-events", attributionMissing, func(p *peerRun) {
			for _, id := range []string{"peer-1:reserve", "peer-1:commit", "peer-2:reserve"} {
				delete(p.events(), id)
			}
			p.settle("peer-2:reserve", 0, 1)
		}},
		{"no-transitions", "", func(p *peerRun) {
			for _, id := range []string{"peer-1:reserve", "peer-1:commit", "peer-2:reserve"} {
				delete(p.events(), id)
			}
			p.settle("initial:"+stringAt(p.state, "state_ref"), 0, 0)
		}},
		{"no-window", attributionMismatch, func(p *peerRun) { delete(p.state, "window") }},
		{"no-share", attributionMissing, func(p *peerRun) { delete(object(p.pool["allocations"]), stringAt(p.state, "state_ref")) }},
		{"no-state", attributionMissing, func(p *peerRun) {
			delete(object(p.snapshot["participant_resource_budget_states"]), stringAt(p.state, "state_ref"))
		}},
		{"forged-share", attributionMismatch, func(p *peerRun) { p.share()["reserved"] = jsonInt(0) }},
		{"over-capacity", attributionMismatch, func(p *peerRun) { p.capacity(2) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPeerRun(t)
			c.change(p)
			p.assert(t, c.code)
		})
	}
}
