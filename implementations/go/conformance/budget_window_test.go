package conformance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

const (
	windowEvent  = "participant-resource-budget-event-v1"
	windowClock  = "time.clock.scenario-clock"
	otherClock   = "time.clock.other"
	windowPolicy = "participant.autonomous-execution.participant-behavior"
	peerPolicy   = "participant.autonomous-execution.participant-peer"
	stateInfix   = ".resource-budget-state."
	windowState  = windowPolicy + stateInfix + "tokens"
)

type usageBudget struct {
	shortageBudget

	use admission.ResourceBudgetUse
}

func (b usageBudget) ResourceBudgetUse() admission.ResourceBudgetUse { return b.use }

// clockBudget names the clock without a compiled model.
type clockBudget struct {
	admission.ResourceBudgetContext
}

func (clockBudget) ResourceBudgetClock(string) string { return windowClock }

// windowRecords holds the token budget of the shared fixture. Its limit is 20000
// tokens in 100 ticks, and each dispatch reserves 500 tokens. The run starts at
// tick 80 with an earlier commit.
type windowRecords struct {
	event, snapshot map[string]any
	policy          json.RawMessage
	action          []any
	context         processor.BudgetShortageContext
	use             admission.ResourceBudgetUse
}

// windowClockState gives a clock that starts at the coordinate.
func windowClockState(address string, coordinate map[string]any) map[string]any {
	return map[string]any{
		"clock_address": address, "time_domain_address": "time.domain.scenario", "progression_policy_address": "time.policy.scenario-progression",
		"authority_kind": "runtime", "authority_ref": "runtime.time-coordinator", "state": "running", "coordinate": coordinate, "sequence": 0,
		"history": []any{map[string]any{"sequence": 0, "kind": "initialize", "previous": nil, "resulting": coordinate, "resulting_state": "running"}},
	}
}

func newWindowRecords(t *testing.T, use int, change ...func(map[string]json.RawMessage, map[string]map[string]any)) *windowRecords {
	t.Helper()
	event, context := shortageEvent(t, change...)
	var records struct{ Action []any }
	shortageFixture(t, "budget-shortage-records.json", &records)
	budget, ok := context.Budget.(shortageBudget)
	if !ok {
		t.Fatal("the fixture has another budget context")
	}
	w := &windowRecords{event: event, policy: budget.policy, action: records.Action, context: context, use: budget.ResourceBudgetUse()}
	if err := json.Unmarshal(budget.snapshot, &w.snapshot); err != nil {
		t.Fatal(err)
	}
	coordinate := map[string]any{"segment": 0, "tick": 80, "microstep": 0}
	w.snapshot["time_model_state"] = map[string]any{
		"declaration_digest": "sha256:1111111111111111111111111111111111111111111111111111111111111111",
		"clocks":             map[string]any{windowClock: windowClockState(windowClock, coordinate), otherClock: windowClockState(otherClock, coordinate)},
	}
	w.snapshot["participant_resource_budget_events"] = map[string]any{}
	w.state(windowState)["window"] = map[string]any{"clock_address": windowClock, "window_ticks": 100, "number": 0}
	w.spend(windowState, use)
	return w
}

// windowMember gives an object, or nil for another value.
func windowMember(value any) map[string]any {
	member, _ := value.(map[string]any)
	return member
}

func (w *windowRecords) member(path ...string) map[string]any {
	current := w.snapshot
	for _, name := range path {
		current = windowMember(current[name])
	}
	return current
}

func (w *windowRecords) state(ref string) map[string]any {
	return w.member("participant_resource_budget_states", ref)
}

func (w *windowRecords) balance(ref string, use, reserved int) {
	records := []map[string]any{w.state(ref)}
	for _, pool := range w.member("participant_resource_pool_states") {
		if allocation := windowMember(windowMember(windowMember(pool)["allocations"])[ref]); allocation != nil {
			records = append(records, allocation)
		}
	}
	for _, record := range records {
		record["cumulative_use"], record["reserved"] = use, reserved
	}
}

// spend retains commits of the amount in the first window. Each operation
// reserves the declared amount of the demand.
func (w *windowRecords) spend(ref string, amount int) {
	state, reservation := w.state(ref), 500
	if state["budget_id"] == "participant-actions" {
		reservation = 1
	}
	previous := any("initial:" + ref)
	for used := 0; used < amount; used += reservation {
		operation := fmt.Sprintf("%s:earlier-%d", ref, used/reservation)
		for _, transition := range [][2]string{{"reserve", "reserved"}, {"commit", "committed"}} {
			id := operation + ":" + transition[0]
			event := map[string]any{
				"event_id": id, "operation_id": operation, "budget_state_ref": ref, "execution_generation": state["generation"], "transition": transition[0],
				"disposition": transition[1], "requested": reservation, "predecessor_event_ref": previous, "window": map[string]any{"segment": 0, "number": 0},
			}
			for _, field := range []string{"budget_id", "policy_address", "owner_ref", "pool_ref", "resource_kind", "unit", "meter_profile_ref"} {
				event[field] = state[field]
			}
			if transition[0] == "commit" {
				event["measured"] = min(reservation, amount-used)
			}
			w.member("participant_resource_budget_events")[id], previous = event, id
		}
	}
	state["last_event_ref"] = previous
	w.balance(ref, amount, 0)
}

// step moves the clock and records one transition.
func (w *windowRecords) step(t *testing.T, tick int, transition, disposition string, use, reserved int) {
	t.Helper()
	w.advance(t, tick)
	state := w.state(windowState)
	w.event = maps.Clone(w.event)
	id := "dispatch-1:tokens:" + transition
	w.event["event_id"], w.event["transition"], w.event["disposition"] = id, transition, disposition
	w.event["predecessor_event_ref"], w.event["window"] = state["last_event_ref"], map[string]any{"segment": 0, "number": tick / 100}
	w.use.Refused, w.use.ActionInstanceID = transition == "reject", ""
	if !w.use.Refused {
		w.use.ActionInstanceID, w.context.Trigger, w.context.Blockers = "probe-1", "", nil
		delete(w.event, "shortage")
	}
	if transition == "commit" {
		w.event["measured"] = 200
		w.snapshot["participant_behavior_history"] = map[string]any{w.use.ParticipantAddress: w.action}
	}
	w.member("participant_resource_budget_events")[id] = w.event
	state["last_event_ref"] = id
	w.balance(windowState, use, reserved)
}

// advance moves the clocks and records the current window of each budget.
func (w *windowRecords) advance(t *testing.T, tick int) {
	t.Helper()
	for _, address := range []string{windowClock, otherClock} {
		clock := w.member("time_model_state", "clocks", address)
		history, ok := clock["history"].([]any)
		if !ok {
			t.Fatal("the clock has no history")
		}
		resulting := map[string]any{"segment": 0, "tick": tick, "microstep": 0}
		clock["history"] = append(history, map[string]any{"sequence": len(history), "kind": "advance", "previous": clock["coordinate"], "resulting": resulting, "resulting_state": "running"})
		clock["coordinate"], clock["sequence"] = resulting, len(history)
	}
	for _, state := range w.member("participant_resource_budget_states") {
		if window := windowMember(windowMember(state)["window"]); window != nil {
			width, _ := window["window_ticks"].(int)
			window["number"] = tick / width
		}
	}
}

func (w *windowRecords) assert(t *testing.T, want ...string) {
	t.Helper()
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := json.Marshal(w.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	w.context.Budget = usageBudget{shortageBudget{w.policy, snapshot}, w.use}
	raw, err := json.Marshal(w.event)
	if err != nil {
		t.Fatal(err)
	}
	if got := codes(t, checker, windowEvent, raw, w.context); !slices.Equal(got, want) {
		t.Fatalf("codes = %v want %v", got, want)
	}
}

// The checker refuses an attempt inside the window and admits the same attempt
// after rollover.
func TestBudgetWindowRetry(t *testing.T) {
	w := newWindowRecords(t, 19800)
	w.step(t, 90, "reject", "rejected", 19800, 0)
	w.assert(t)
	early := newWindowRecords(t, 19800)
	early.step(t, 90, "reject", "rejected", 19800, 0)
	early.step(t, 99, "reserve", "reserved", 0, 500)
	early.assert(t, CodeSemanticInvalid)
	w.step(t, 100, "reserve", "reserved", 0, 500)
	w.assert(t)
	for name, change := range map[string]func(window map[string]any){
		"clock": func(window map[string]any) { window["clock_address"] = otherClock },
		"width": func(window map[string]any) { window["window_ticks"], window["number"] = 50, 2 },
	} {
		t.Run(name, func(t *testing.T) {
			other := newWindowRecords(t, 19800)
			other.step(t, 100, "reserve", "reserved", 0, 500)
			window := windowMember(other.state(windowState)["window"])
			change(window)
			other.event["window"] = map[string]any{"segment": 0, "number": window["number"]}
			other.assert(t, CodeSemanticInvalid)
		})
	}
	delete(w.state(windowState), "window")
	w.balance(windowState, 0, 500)
	w.assert(t, CodeSemanticInvalid)
}

// A commit after rollover settles the open reservation in the new window.
func TestBudgetWindowOpenReservation(t *testing.T) {
	for _, c := range []struct {
		name string
		use  int
		want []string
	}{
		{"new window", 200, nil},
		{"expired use", 19200, []string{CodeSemanticInvalid}},
		{"no charge", 0, []string{CodeSemanticInvalid}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWindowRecords(t, 19000)
			w.step(t, 90, "reserve", "reserved", 19000, 500)
			w.assert(t)
			w.step(t, 110, "commit", "committed", c.use, 0)
			w.assert(t, c.want...)
		})
	}
}

// addActions gives the policy the state and the pool of its action budget.
func (w *windowRecords) addActions(t *testing.T) string {
	t.Helper()
	const budget = "participant-actions"
	var declared struct {
		Demands []map[string]any `json:"demands"`
	}
	if err := json.Unmarshal(w.policy, &declared); err != nil {
		t.Fatal(err)
	}
	ref := windowPolicy + stateInfix + budget
	for _, demand := range declared.Demands {
		if demand["budget_id"] != budget {
			continue
		}
		owner := windowMember(demand["owner"])
		state := maps.Clone(w.state(windowState))
		state["owner_kind"], state["owner_ref"] = owner["kind"], owner["owner_ref"]
		state["budget_id"], state["state_ref"], state["last_event_ref"] = budget, ref, "initial:"+ref
		state["pool_ref"], state["reset"], state["limit"], state["configured_capacity"] = demand["pool_ref"], demand["reset"], demand["limit"], demand["limit"]
		quantity := windowMember(demand["quantity"])
		for _, field := range []string{"resource_kind", "unit", "accounting_mode", "meter_profile_ref"} {
			state[field] = quantity[field]
		}
		state["window"] = maps.Clone(windowMember(state["window"]))
		w.member("participant_resource_budget_states")[ref] = state
		w.addPool(t, state)
	}
	return ref
}

// addPool gives the budget its own pool with the terms of the token pool.
func (w *windowRecords) addPool(t *testing.T, state map[string]any) {
	t.Helper()
	pools := w.member("participant_resource_pool_states")
	for _, value := range pools {
		share := windowMember(windowMember(windowMember(value)["allocations"])[windowState])
		if share == nil {
			continue
		}
		pool, allocation := maps.Clone(windowMember(value)), maps.Clone(share)
		for _, field := range []string{"pool_ref", "owner_kind", "owner_ref", "resource_kind", "unit", "accounting_mode", "meter_profile_ref"} {
			pool[field] = state[field]
		}
		ref := windowPolicy + stateInfix + "participant-actions"
		allocation["budget_id"], allocation["budget_state_ref"] = state["budget_id"], ref
		identity, err := json.Marshal([]any{state["pool_ref"], state["owner_kind"], state["owner_ref"], state["resource_kind"], state["unit"], state["accounting_mode"], state["meter_profile_ref"]})
		if err != nil {
			t.Fatal(err)
		}
		pool["pool_state_ref"], pool["capacity"] = "participant-resource-pool:"+digest.SHA256(identity), state["limit"]
		pool["allocations"] = map[string]any{ref: allocation}
		pools["participant-resource-pool:"+digest.SHA256(identity)] = pool
		return
	}
	t.Fatal("the fixture has no token pool")
}

// A refusal reads each windowed demand, so the use of each one must be current.
func TestBudgetWindowRefusalDemands(t *testing.T) {
	for _, c := range []struct {
		name     string
		tick     int
		use      int
		blockers []string
		want     []string
	}{
		{"current use", 90, 24, []string{"participant-actions", "tokens"}, nil},
		{"undisclosed blocker", 90, 24, []string{"tokens"}, []string{CodeSemanticInvalid}},
		{"early expiry", 90, 0, []string{"tokens"}, []string{CodeSemanticInvalid}},
		{"expired use", 110, 0, []string{"tokens"}, nil},
		{"kept use", 110, 24, []string{"participant-actions", "tokens"}, []string{CodeSemanticInvalid}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWindowRecords(t, 19800)
			ref := w.addActions(t)
			w.spend(ref, 24)
			w.advance(t, c.tick-1)
			if c.tick > 100 {
				w.spendNow()
			}
			w.step(t, c.tick, "reject", "rejected", 19800, 0)
			w.balance(ref, c.use, 0)
			w.context.Blockers = c.blockers
			w.decide(c.blockers)
			w.assert(t, c.want...)
		})
	}
}

// spendNow puts the earlier token use in the second window.
func (w *windowRecords) spendNow() {
	for _, value := range w.member("participant_resource_budget_events") {
		if event := windowMember(value); event["budget_state_ref"] == windowState {
			event["window"] = map[string]any{"segment": 0, "number": 1}
		}
	}
}

// decide moves the decision to the event of the first sorted blocker.
func (w *windowRecords) decide(blockers []string) {
	if blockers[0] != "tokens" {
		delete(w.event, "shortage")
		return
	}
	windowMember(w.event["shortage"])["blockers"] = blockers
}

// sharePool gives a second participant the same demands and the given token
// window.
func sharePool(t *testing.T, window int) func(map[string]json.RawMessage, map[string]map[string]any) {
	t.Helper()
	return func(scenario map[string]json.RawMessage, specifications map[string]map[string]any) {
		t.Helper()
		agents, peer := windowMember(windowCopy(t, scenario["agents"])), windowMember(windowCopy(t, specifications["participant-behavior"]))
		agents["peer-agent"] = agents["participant-agent"]
		constraints := windowMember(windowCopy(t, scenario["temporal_constraints"]))
		for _, name := range []string{"work-window", "pause-window"} {
			constraint := windowMember(constraints[name])
			subjects, _ := constraint["subject_refs"].([]any)
			constraint["subject_refs"] = append(subjects, "peer-agent")
		}
		for section, records := range map[string]map[string]any{"agents": agents, "temporal_constraints": constraints} {
			raw, err := json.Marshal(records)
			if err != nil {
				t.Fatal(err)
			}
			scenario[section] = raw
		}
		budget := windowMember(windowMember(peer["autonomous_execution"])["resource_budget"])
		windowMember(windowMember(budget["owners"])["green"])["ref"] = "peer-agent"
		windowMember(windowMember(budget["dimensions"])["tokens"])["window_ticks"] = window
		peer["participant_refs"], peer["participant_role_refs"] = []string{"peer-agent"}, []string{}
		specifications["participant-behavior"]["participant_role_refs"] = []string{}
		specifications["participant-peer"] = peer
	}
}

// windowCopy gives a separate copy of the JSON value.
func windowCopy(t *testing.T, value any) any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var result any
	if err = json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// addPeer adds the second budget to the token pool with an earlier commit.
func (w *windowRecords) addPeer(window, use int) string {
	ref := peerPolicy + stateInfix + "tokens"
	state := maps.Clone(w.state(windowState))
	state["policy_address"], state["state_ref"] = peerPolicy, ref
	state["window"] = map[string]any{"clock_address": windowClock, "window_ticks": window, "number": 80 / window}
	w.member("participant_resource_budget_states")[ref] = state
	for _, pool := range w.member("participant_resource_pool_states") {
		allocations := windowMember(windowMember(pool)["allocations"])
		if share := windowMember(allocations[windowState]); share != nil {
			allocation := maps.Clone(share)
			allocation["policy_address"], allocation["budget_state_ref"] = peerPolicy, ref
			allocations[ref] = allocation
		}
	}
	w.spend(ref, use)
	return ref
}

// Two budgets fill one pool. The checker admits the attempt after rollover if
// the use of the other budget expired too.
func TestBudgetWindowSharedPool(t *testing.T) {
	for _, c := range []struct {
		name             string
		compiled, window int
		want             []string
	}{
		{"expired", 100, 100, nil},
		{"window not passed", 1000, 1000, []string{CodeSemanticInvalid}},
		{"other window than the model", 1000, 100, []string{CodeSemanticInvalid}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWindowRecords(t, 200, sharePool(t, c.compiled))
			ref := w.addPeer(c.window, 19800)
			w.step(t, 100, "reserve", "reserved", 0, 500)
			w.balance(ref, 0, 0)
			w.assert(t, c.want...)
		})
	}
}

// The peer policy gives its tokens a window of 1000 ticks and its actions a
// window of 100 ticks. Token use that is recorded as action use does not expire
// with the window of the actions.
func TestBudgetWindowPeerTerms(t *testing.T) {
	w := newWindowRecords(t, 200, sharePool(t, 1000))
	const actions = peerPolicy + stateInfix + "participant-actions"
	ref := w.addPeer(100, 19800)
	w.step(t, 100, "reserve", "reserved", 0, 500)
	w.balance(ref, 0, 0)
	w.rename(t, ref, actions)
	w.assert(t, CodeSemanticInvalid)
	// The records agree with each other. Only the compiled model shows the fault.
	validator, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(w.event)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = validator.Validate(windowEvent, raw, ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}, clockBudget{w.context.Budget}); err != nil {
		t.Fatal(err)
	}
}

// rename records the budget with the reference and ID of another demand.
func (w *windowRecords) rename(t *testing.T, ref, target string) {
	t.Helper()
	raw, err := json.Marshal(w.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	w.snapshot = nil
	if err = json.Unmarshal(bytes.ReplaceAll(raw, []byte(ref), []byte(target)), &w.snapshot); err != nil {
		t.Fatal(err)
	}
	budget := strings.TrimPrefix(target, peerPolicy+stateInfix)
	w.state(target)["budget_id"] = budget
	for _, pool := range w.member("participant_resource_pool_states") {
		if share := windowMember(windowMember(windowMember(pool)["allocations"])[target]); share != nil {
			share["budget_id"] = budget
		}
	}
	for _, value := range w.member("participant_resource_budget_events") {
		if event := windowMember(value); event["budget_state_ref"] == target {
			event["budget_id"] = budget
		}
	}
}
