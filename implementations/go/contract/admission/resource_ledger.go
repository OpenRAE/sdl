package admission

import (
	"maps"
	"math/big"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/base/graph"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/episode"
)

// resetReconciled is the reset rule of a budget that only a reconciliation resets.
const resetReconciled = "reconciled"

// budgetLedger joins the budget states of a snapshot to their retained events.
type budgetLedger struct {
	snapshot       any
	states, events map[string]any
	// budgets holds one record that identifies the budget of each reference.
	budgets map[string]any
	// history holds the retained events of each budget.
	history map[string][]any
	// windows holds the clock windows of each budget that records its window.
	windows map[string]*budgetWindows
	// settled holds the reservations that a retained event settles.
	settled map[string]bool
	// followed holds the events that a retained event names as earlier.
	followed map[string]bool
	// reconciled holds the reconciliations of each state and operation.
	reconciled map[[2]string][]any
	// repeated reports a second settlement of a reservation, or a second
	// reservation of an operation in one generation.
	repeated bool
	// reserved holds the state and operation of each retained reservation.
	reserved map[[2]string]bool
	// cleared holds the events that a reconciliation names as cleared.
	cleared map[string]bool
	// current holds the operations of the current episode of each participant
	// that has reset an episode.
	current map[string]map[string]bool
}

// resourceLedger compares the budget states of a snapshot with their pool
// allocations and their retained events. An absent record is not a fault.
func resourceLedger(snapshot any) error {
	l := newBudgetLedger(snapshot, object(at(snapshot, "participant_resource_budget_events")))
	return require(l.allocationsAgree() && l.historyAgrees() && l.useAgrees())
}

func newBudgetLedger(snapshot any, events map[string]any) *budgetLedger {
	l := &budgetLedger{
		snapshot: snapshot, states: object(at(snapshot, "participant_resource_budget_states")), events: events,
		budgets: map[string]any{}, history: map[string][]any{}, windows: map[string]*budgetWindows{}, settled: map[string]bool{}, followed: map[string]bool{},
		reconciled: map[[2]string][]any{},
		reserved:   map[[2]string]bool{}, cleared: map[string]bool{}, current: map[string]map[string]bool{},
	}
	l.index()
	return l
}

// historyAgrees checks the events with their budgets and with each other.
func (l *budgetLedger) historyAgrees() bool {
	return !graph.HasCycle(eventLinks(l.events)) && !l.repeated && l.eventsAgree() && l.clearingsAgree() && l.windowsAgree()
}

func (l *budgetLedger) index() {
	type reservation struct{ ref, operation, generation string }
	reservations := map[reservation]bool{}
	for _, event := range l.events {
		ref := stringAt(event, fieldBudgetStateRef)
		l.budgets[ref] = event
		l.history[ref] = append(l.history[ref], event)
		for _, earlier := range earlierEvents(event) {
			l.followed[earlier] = true
		}
		if stringAt(event, fieldTransition) == termReconcile {
			key := [2]string{ref, stringAt(event, fieldOperationID)}
			l.reconciled[key] = append(l.reconciled[key], event)
		}
		if stringAt(event, fieldTransition) == transitionReserve {
			operation := stringAt(event, fieldOperationID)
			key := reservation{ref, operation, resourceText(at(event, fieldExecutionGeneration))}
			l.repeated = l.repeated || reservations[key]
			reservations[key], l.reserved[[2]string{ref, operation}] = true, true
		}
		if reference := stringAt(event, "predecessor_event_ref"); settlement(event) && reference != "" {
			l.repeated = l.repeated || l.settled[reference]
			l.settled[reference] = true
		}
	}
	maps.Copy(l.budgets, l.states)
}

// allocationsAgree checks that each allocation is the share of its budget state
// in the pool of the budget owner. The pool identity contains the owner.
func (l *budgetLedger) allocationsAgree() bool {
	for key, pool := range object(at(l.snapshot, "participant_resource_pool_states")) {
		for ref, allocation := range object(at(pool, "allocations")) {
			state := l.states[ref]
			if state == nil {
				continue
			}
			identity, err := resourcePoolIdentity(state)
			if err != nil || identity != key || !numericEqual(at(state, "configured_capacity"), at(pool, "capacity")) ||
				!matchingFields(state, allocation, "policy_address", "budget_id", "generation", "reserved", "current_use", "cumulative_use") {
				return false
			}
		}
	}
	return true
}

// eventsAgree checks each retained event with its budget and with the event
// before it. An event of an earlier generation is history. Without a budget
// state, the events of the budget must still agree with each other.
func (l *budgetLedger) eventsAgree() bool {
	for _, event := range l.events {
		ref := stringAt(event, fieldBudgetStateRef)
		if !sameBudget(l.budgets[ref], event) || !l.linked(event) {
			return false
		}
		if state := l.states[ref]; state != nil && numericGreater(at(event, fieldExecutionGeneration), at(state, "generation")) {
			return false
		}
	}
	for ref, state := range l.states {
		last := l.events[stringAt(state, "last_event_ref")]
		if last != nil && (stringAt(last, fieldBudgetStateRef) != ref || !numericEqual(at(last, fieldExecutionGeneration), at(state, "generation"))) {
			return false
		}
	}
	return true
}

// linked checks the predecessor of the event, if the snapshot retains it.
func (l *budgetLedger) linked(event any) bool {
	reference := stringAt(event, "predecessor_event_ref")
	previous := l.events[reference]
	switch {
	case !settlement(event):
		return previous == nil || followsEvent(event, previous)
	case previous == nil:
		return reference != "" || !l.reserved[[2]string{stringAt(event, fieldBudgetStateRef), stringAt(event, fieldOperationID)}]
	default:
		return settlesReservation(event, previous)
	}
}

// clearingsAgree checks each commit that a reconciliation names as cleared. The
// name shows that the commit came before the reconciliation. Only one
// reconciliation can clear a commit.
func (l *budgetLedger) clearingsAgree() bool {
	for _, event := range l.events {
		for _, id := range stringsOf(at(event, fieldClearedEventRefs)) {
			if commit := l.events[id]; l.cleared[id] || commit != nil && !clearsCommit(event, commit) {
				return false
			}
			l.cleared[id] = true
		}
	}
	return true
}

// budgetTotals holds the use and the open reservations that the retained events
// of a budget show.
type budgetTotals struct {
	use, held *big.Rat
}

// totals adds the retained events of each budget state. It reports false for an
// amount that is not valid.
func (l *budgetLedger) totals() (map[string]budgetTotals, bool) {
	totals := map[string]budgetTotals{}
	for ref, state := range l.states {
		total := budgetTotals{new(big.Rat), new(big.Rat)}
		for _, event := range l.history[ref] {
			amount, field := total.use, fieldMeasured
			switch {
			case stringAt(event, fieldTransition) == transitionCommit && !l.ownerCleared(state, event) && !l.expired(ref, event):
			case l.open(ref, event):
				amount, field = total.held, fieldRequested
			default:
				continue
			}
			value, ok := number(at(event, field))
			if !ok {
				return nil, false
			}
			amount.Add(amount, value)
		}
		totals[ref] = total
	}
	return totals, true
}

// expired reports whether the window of the commit ended. A commit without a
// window stays in the total.
func (l *budgetLedger) expired(ref string, commit any) bool {
	windows, charged := l.windows[ref], eventWindow(commit)
	return windows != nil && charged != nil && windows.expired(charged)
}

// open reports whether the event is a reservation that no retained event settles
// or reconciles. A new generation alone does not free the reservation. The
// reconciliation names the operation and has a later generation.
func (l *budgetLedger) open(ref string, event any) bool {
	return stringAt(event, fieldTransition) == transitionReserve && !l.settled[stringAt(event, "event_id")] &&
		!slices.ContainsFunc(l.reconciled[[2]string{ref, stringAt(event, fieldOperationID)}], func(reconciliation any) bool {
			return numericGreater(at(reconciliation, fieldExecutionGeneration), at(event, fieldExecutionGeneration))
		})
}

// useAgrees checks that each budget keeps the retained commits that its owner
// did not clear and that did not expire. A budget that records its window also
// keeps its open reservations within its limit, and no retained event follows its
// last event.
func (l *budgetLedger) useAgrees() bool {
	totals, ok := l.totals()
	if !ok {
		return false
	}
	for ref, state := range l.states {
		if use, ok := number(at(state, fieldCumulativeUse)); !ok || use.Cmp(totals[ref].use) < 0 {
			return false
		}
		if l.windows[ref] == nil {
			continue
		}
		held, ok := number(at(state, fieldReserved))
		if !ok || l.followed[stringAt(state, "last_event_ref")] || held.Cmp(totals[ref].held) < 0 || !resourceNumbersWithin(at(state, "limit"), at(state, fieldCumulativeUse), at(state, fieldReserved)) {
			return false
		}
	}
	return true
}

// windowsAgree checks that each recorded window is the current window of its
// clock, that the clock was in the window of each event, and that no event is in
// a later window than its successor. If one windowed budget records its window, each of them must.
func (l *budgetLedger) windowsAgree() bool {
	windowed := 0
	for ref, state := range l.states {
		if stringAt(state, "accounting_mode") == termWindowedCounter {
			windowed++
		}
		if at(state, fieldWindow) == nil {
			continue
		}
		windows, ok := snapshotWindows(l.snapshot, state)
		if !ok {
			return false
		}
		l.windows[ref] = windows
	}
	if len(l.windows) > 0 && len(l.windows) != windowed {
		return false
	}
	for _, event := range l.events {
		if window := eventWindow(event); window != nil && !l.eventWindowAgrees(event, window) {
			return false
		}
	}
	return true
}

func (l *budgetLedger) eventWindowAgrees(event any, window *clockWindow) bool {
	ref := stringAt(event, fieldBudgetStateRef)
	if state := l.states[ref]; state != nil && stringAt(state, "accounting_mode") != termWindowedCounter {
		return false
	}
	if windows := l.windows[ref]; windows != nil && !windows.occupied[window.windowKey()] {
		return false
	}
	previous := eventWindow(l.events[stringAt(event, "predecessor_event_ref")])
	return previous == nil || !previous.after(window)
}

// provePools proves the balances of each budget in the pools. The records must
// show each budget, because a missing share hides use of the pool.
func (l *budgetLedger) provePools(pools map[string]bool) error {
	totals, ok := l.totals()
	if !ok {
		return invalid()
	}
	for ref, state := range l.states {
		pool, err := resourcePoolIdentity(state)
		if err != nil {
			return err
		}
		if !pools[pool] || l.windows[ref] == nil {
			continue
		}
		if at(l.snapshot, "participant_resource_pool_states", pool, "allocations", ref) == nil {
			return contextRequired()
		}
		if err := l.proveBudget(ref, state, totals[ref]); err != nil {
			return err
		}
	}
	return l.sharesHaveStates(pools)
}

// proveBudget compares the balances of a budget with its complete events.
func (l *budgetLedger) proveBudget(ref string, state any, total budgetTotals) error {
	if !l.complete(ref, state) {
		return contextRequired()
	}
	return require(resourceEquals(at(state, fieldCumulativeUse), total.use) && resourceEquals(at(state, fieldReserved), total.held))
}

// sharesHaveStates requires the budget state of each share of the windowed
// pools.
func (l *budgetLedger) sharesHaveStates(pools map[string]bool) error {
	for pool := range pools {
		record := at(l.snapshot, "participant_resource_pool_states", pool)
		for ref := range object(at(record, "allocations")) {
			if l.states[ref] == nil && stringAt(record, "accounting_mode") == termWindowedCounter {
				return contextRequired()
			}
		}
	}
	return nil
}

// complete reports whether the snapshot retains each event of the budget. The
// reference "initial:" with the state reference names the start of a budget.
func (l *budgetLedger) complete(ref string, state any) bool {
	start, starts := "initial:"+ref, 0
	for _, event := range l.history[ref] {
		// A measured reconciliation can set a use that no commit shows.
		if stringAt(event, fieldTransition) == termReconcile && numericGreater(at(event, fieldMeasured), jsonZero) {
			return false
		}
		previous := stringAt(event, "predecessor_event_ref")
		if l.events[previous] != nil {
			continue
		}
		if settlement(event) || previous != "" && previous != start {
			return false
		}
		starts++
	}
	last := stringAt(state, "last_event_ref")
	return starts <= 1 && (l.events[last] != nil || starts == 0 && last == start)
}

// ownerCleared reports whether a reconciliation cleared the commit and the
// reset rule of the budget permits it. An episode reset clears only the use of
// a participant in its earlier episodes.
func (l *budgetLedger) ownerCleared(state, commit any) bool {
	if !l.cleared[stringAt(commit, "event_id")] {
		return false
	}
	switch stringAt(state, retryReset) {
	case "episode":
		current := l.currentOperations(stringAt(state, fieldBudgetOwnerRef))
		return stringAt(state, fieldBudgetOwnerKind) == termParticipant && current != nil && !current[stringAt(commit, fieldOperationID)]
	case "time_segment", resetReconciled:
		return true
	default:
		return false
	}
}

// currentOperations returns the operations of the current episode of the
// participant. It returns nil if the history retains no reset or restart, is not
// valid or does not agree with the episode result.
func (l *budgetLedger) currentOperations(participant string) map[string]bool {
	if operations, present := l.current[participant]; present {
		return operations
	}
	l.current[participant] = nil
	events, ok := parseEpisodeEvents(array(at(l.snapshot, "participant_episode_history", participant)), participant)
	if !ok || !slices.ContainsFunc(events, startsLaterEpisode) || len(episode.CheckSequence(events))+len(episode.CheckLineage(events)) > 0 ||
		!episodeResultAgrees(l.snapshot, participant, events) {
		return nil
	}
	operations := map[string]bool{}
	for _, record := range array(at(l.snapshot, "participant_behavior_history", participant)) {
		if stringAt(record, fieldEpisodeID) == events[len(events)-1].EpisodeID {
			maps.Copy(operations, recordOperations(record))
		}
	}
	l.current[participant] = operations
	return operations
}

// startsLaterEpisode reports whether the event is a reset or a restart.
func startsLaterEpisode(event episode.Event) bool {
	return event.ControlAction == retryReset || event.ControlAction == "restart"
}
