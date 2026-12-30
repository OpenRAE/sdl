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
		budgets: map[string]any{}, reserved: map[[2]string]bool{}, cleared: map[string]bool{}, current: map[string]map[string]bool{},
	}
	l.index()
	return l
}

// historyAgrees checks the events with their budgets and with each other.
func (l *budgetLedger) historyAgrees() bool {
	return !graph.HasCycle(eventLinks(l.events)) && l.eventsAgree() && l.clearingsAgree()
}

func (l *budgetLedger) index() {
	for _, event := range l.events {
		ref := stringAt(event, fieldBudgetStateRef)
		l.budgets[ref] = event
		if stringAt(event, fieldTransition) == transitionReserve {
			l.reserved[[2]string{ref, stringAt(event, fieldOperationID)}] = true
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

// useAgrees checks that each budget keeps the retained commits that its owner
// did not clear.
func (l *budgetLedger) useAgrees() bool {
	kept := map[string]*big.Rat{}
	for ref := range l.states {
		kept[ref] = new(big.Rat)
	}
	for _, event := range l.events {
		ref := stringAt(event, fieldBudgetStateRef)
		if l.states[ref] == nil || stringAt(event, fieldTransition) != transitionCommit || l.ownerCleared(l.states[ref], event) {
			continue
		}
		amount, ok := number(at(event, "measured"))
		if !ok {
			return false
		}
		kept[ref].Add(kept[ref], amount)
	}
	for ref, state := range l.states {
		if use, ok := number(at(state, "cumulative_use")); !ok || use.Cmp(kept[ref]) < 0 {
			return false
		}
	}
	return true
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
