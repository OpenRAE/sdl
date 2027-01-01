package admission

import (
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const (
	contractResourceBudgetEvent = "participant-resource-budget-event-v1"
	fieldBudgetStateRef         = "budget_state_ref"
	fieldExecutionGeneration    = "execution_generation"
	fieldOperationID            = "operation_id"
	fieldTransition             = "transition"
	fieldClearedEventRefs       = "cleared_event_refs"
	fieldBudgetOwnerRef         = "owner_ref"
	fieldBudgetOwnerKind        = "owner_kind"
	fieldMeterProfileRef        = "meter_profile_ref"
	fieldRequested              = "requested"
	transitionCommit            = "commit"
	transitionReserve           = "reserve"
	transitionRelease           = "release"
	fieldActionInstanceID       = "action_instance_id"
	eventActionAttempted        = "action_attempted"
)

// resourceAttribution joins one budget event to the records of its consumer.
type resourceAttribution struct {
	event, policy, snapshot, state any
	use                            ResourceBudgetUse
	// clock is the address of the policy clock. The consumer can omit it.
	clock string
	// ledger holds the retained events with the selected event.
	ledger         *budgetLedger
	episodeChecked bool
	episodeHasHist bool
	episodeErr     error
	episodeTerms   []string
}

// checkResourceAttribution establishes whose allowance an admitted event used.
// A nil context makes no attribution claim. Missing evidence and conflicting
// evidence give different faults.
func (e *Validator) checkResourceAttribution(admitted validation.Value, limits ingress.Limits, context any) (err error) {
	if admitted.ContractID() != contractResourceBudgetEvent || context == nil {
		return nil
	}
	defer func() {
		if recover() != nil {
			err = invalid()
		}
	}()
	owner, ok := context.(ResourceBudgetContext)
	if !ok {
		return contextRequired()
	}
	a := resourceAttribution{use: owner.ResourceBudgetUse()}
	if a.event, err = ingress.Parse(admitted.JSON(), limits, ingress.Object); err != nil {
		return err
	}
	if a.policy, err = e.attributionDocument(termParticipantResourceBudgetPolicyV1, owner.ResourceBudgetPolicy()); err != nil {
		return err
	}
	if selected, ok := context.(resourceBudgetClock); ok {
		a.clock = selected.ResourceBudgetClock(stringAt(a.policy, "policy_address"))
	}
	if a.snapshot, err = e.attributionDocument(termRuntimeSnapshotV1, owner.RuntimeSnapshot()); err != nil {
		return err
	}
	for _, check := range []func() error{a.budget, a.allocation, a.services, a.operation, a.predecessor, a.participantUse, a.checkWindow} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (e *Validator) attributionDocument(id string, raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, contextRequired()
	}
	return e.contextDocument(id, raw)
}

// budget binds the event to its declared demand and its budget state.
func (a *resourceAttribution) budget() error {
	if !matchingFields(a.event, a.policy, "policy_address") {
		return invalid()
	}
	demand := a.demand()
	if demand == nil {
		return invalid()
	}
	a.state = at(a.snapshot, "participant_resource_budget_states", stringAt(a.event, fieldBudgetStateRef))
	if a.state == nil {
		return contextRequired()
	}
	return require(sameBudget(a.event, a.state) && sameDemand(demand, a.state) &&
		numericEqual(at(a.event, fieldExecutionGeneration), at(a.state, "generation")))
}

// sameDemand compares a declared demand with a budget state.
func sameDemand(demand, state any) bool {
	if window := at(state, fieldWindow); window != nil && !numericEqual(at(demand, "window_ticks"), at(window, "window_ticks")) {
		return false
	}
	return equal(at(demand, "owner", termKind), at(state, fieldBudgetOwnerKind)) && equal(at(demand, "owner", fieldBudgetOwnerRef), at(state, fieldBudgetOwnerRef)) &&
		matchingFields(demand, state, "budget_id", "pool_ref", "limit", "reset") &&
		matchingFields(at(demand, "quantity"), state, "resource_kind", "unit", "accounting_mode", fieldMeterProfileRef)
}

func (a *resourceAttribution) demand() any {
	for _, demand := range array(at(a.policy, "demands")) {
		if matchingFields(demand, a.event, "budget_id") {
			return demand
		}
	}
	return nil
}

// sameBudget compares the budget identity that events and states share.
func sameBudget(a, b any) bool {
	return matchingFields(a, b, "policy_address", "budget_id", fieldBudgetOwnerRef, "pool_ref", "resource_kind", "unit", fieldMeterProfileRef)
}

// allocation requires the share of the event in the physical pool. The
// snapshot check compares the share with the budget state.
func (a *resourceAttribution) allocation() error {
	_, err := a.pool()
	return err
}

// pool returns the identity of the physical pool that holds the budget state.
func (a *resourceAttribution) pool() (string, error) {
	identity, err := resourcePoolIdentity(a.state)
	if err != nil {
		return "", err
	}
	if at(a.snapshot, "participant_resource_pool_states", identity, "allocations", stringAt(a.state, fieldStateRef)) == nil {
		return "", contextRequired()
	}
	return identity, nil
}

// ResourceBudgetPools checks each budget state of an allowance with its demand,
// its pool share and its services. It returns the pool identity for each budget
// ID. A pool share without its budget state is missing evidence. If the budgets
// record their windows, it also proves each balance in these pools.
func (e *Validator) ResourceBudgetPools(policy, snapshot []byte) (pools map[string]string, err error) {
	defer func() {
		if recover() != nil {
			pools, err = nil, invalid()
		}
	}()
	a := resourceAttribution{}
	if a.policy, err = e.attributionDocument(termParticipantResourceBudgetPolicyV1, policy); err != nil {
		return nil, err
	}
	if a.snapshot, err = e.attributionDocument(termRuntimeSnapshotV1, snapshot); err != nil {
		return nil, err
	}
	pools = map[string]string{}
	for _, demand := range array(at(a.policy, "demands")) {
		budget := stringAt(demand, "budget_id")
		reference := resourceStateReference(map[string]any{"policy_address": at(a.policy, "policy_address"), "budget_id": budget})
		if pools[budget], err = a.demandState(demand, reference); err != nil {
			return nil, err
		}
	}
	selected := map[string]bool{}
	for _, pool := range pools {
		selected[pool] = true
	}
	ledger := newBudgetLedger(a.snapshot, object(at(a.snapshot, "participant_resource_budget_events")))
	if !ledger.historyAgrees() {
		return nil, invalid()
	}
	if len(ledger.windows) > 0 {
		if err = ledger.provePools(selected); err != nil {
			return nil, err
		}
	}
	return pools, nil
}

// demandState checks the budget state of a demand and returns its pool identity.
func (a *resourceAttribution) demandState(demand any, reference string) (string, error) {
	if a.state = at(a.snapshot, "participant_resource_budget_states", reference); a.state == nil {
		identity, err := demandPool(demand)
		if err == nil && at(a.snapshot, "participant_resource_pool_states", identity, "allocations", reference) != nil {
			err = contextRequired()
		}
		return identity, err
	}
	if !matchingFields(a.policy, a.state, "policy_address") || !sameDemand(demand, a.state) {
		return "", invalid()
	}
	identity, err := a.pool()
	if err != nil {
		return "", err
	}
	return identity, a.services()
}

// demandPool returns the identity of the pool that a declared demand uses.
func demandPool(demand any) (string, error) {
	identity := maps.Clone(object(at(demand, "quantity")))
	identity["pool_ref"] = at(demand, "pool_ref")
	identity[fieldBudgetOwnerKind], identity[fieldBudgetOwnerRef] = at(demand, "owner", termKind), at(demand, "owner", fieldBudgetOwnerRef)
	return resourcePoolIdentity(identity)
}

// services checks each execution service that draws on the budget state.
func (a *resourceAttribution) services() error {
	for _, service := range object(at(a.snapshot, "participant_execution_services")) {
		if set(at(service, "resource_budget_state_refs"))[stringAt(a.state, fieldStateRef)] && !matchingFields(service, a.state, "policy_address", "generation") {
			return invalid()
		}
	}
	return nil
}

func (a *resourceAttribution) operation() error {
	if a.use.OperationID == "" {
		return contextRequired()
	}
	retained := a.retained(stringAt(a.event, "event_id"))
	return require(stringAt(a.event, fieldOperationID) == a.use.OperationID && (retained == nil || sameResourceEvent(a.event, retained)))
}

func (a *resourceAttribution) retained(eventID string) any {
	return at(a.snapshot, "participant_resource_budget_events", eventID)
}

// sameResourceEvent ignores the wire difference between absent and default members.
func sameResourceEvent(a, b any) bool {
	return sameBudget(a, b) &&
		matchingFields(a, b, fieldOperationID, fieldExecutionGeneration, fieldTransition, fieldRequested, fieldMeasured, "predecessor_event_ref", fieldShortage, fieldWindow) &&
		equalSet(set(at(a, "evidence_refs")), set(at(b, "evidence_refs"))) &&
		equalSet(set(at(a, fieldClearedEventRefs)), set(at(b, fieldClearedEventRefs)))
}

// predecessor checks the event together with the retained events. A commit or a
// release needs its reservation. Another transition needs the previous event of
// the budget.
func (a *resourceAttribution) predecessor() error {
	events := maps.Clone(object(at(a.snapshot, "participant_resource_budget_events")))
	if events == nil {
		events = map[string]any{}
	}
	events[stringAt(a.event, "event_id")] = a.event
	a.ledger = newBudgetLedger(a.snapshot, events)
	if !a.ledger.historyAgrees() {
		return invalid()
	}
	missing := a.earlierEvent
	if settlement(a.event) {
		missing = a.retainsBudget
	}
	if a.retained(stringAt(a.event, "predecessor_event_ref")) == nil && missing() {
		return contextRequired()
	}
	return nil
}

// settlement reports whether the event settles a reservation.
func settlement(event any) bool {
	return slices.Contains([]string{transitionCommit, transitionRelease}, stringAt(event, fieldTransition))
}

// followsEvent reports whether the previous event of the budget can come before
// the event. A reconciliation that clears use starts a new generation.
func followsEvent(event, previous any) bool {
	generation, earlier := at(event, fieldExecutionGeneration), at(previous, fieldExecutionGeneration)
	if len(array(at(event, fieldClearedEventRefs))) > 0 && !numericGreater(generation, earlier) {
		return false
	}
	return sameBudget(event, previous) && !numericGreater(earlier, generation)
}

// settlesReservation reports whether the commit or release settles the event.
func settlesReservation(event, reservation any) bool {
	return stringAt(reservation, fieldTransition) == transitionReserve && sameBudget(event, reservation) &&
		matchingFields(event, reservation, fieldOperationID, fieldExecutionGeneration, fieldRequested) &&
		!numericGreater(at(event, "measured"), at(reservation, fieldRequested))
}

// clearsCommit reports whether the reconciliation can clear the event. The event
// must be a commit of the same budget in an earlier generation.
func clearsCommit(reconciliation, event any) bool {
	return stringAt(event, fieldTransition) == transitionCommit && sameBudget(reconciliation, event) &&
		numericGreater(at(reconciliation, fieldExecutionGeneration), at(event, fieldExecutionGeneration))
}

// earlierEvents returns the events that the event names. Each of them must come
// before the event.
func earlierEvents(event any) []string {
	return append(stringsOf(at(event, fieldClearedEventRefs)), stringAt(event, "predecessor_event_ref"))
}

// eventLinks maps each event to the events before it.
func eventLinks(events map[string]any) map[string][]string {
	links := map[string][]string{}
	for id, event := range events {
		links[id] = earlierEvents(event)
	}
	return links
}

// earlierEvent finds another start of the budget history. An event that has no
// retained predecessor is the first event only if no other event is a start.
func (a *resourceAttribution) earlierEvent() bool {
	selected := stringAt(a.event, "event_id")
	for id, event := range object(at(a.snapshot, "participant_resource_budget_events")) {
		reference := stringAt(event, "predecessor_event_ref")
		if id != selected && reference != selected && matchingFields(event, a.event, fieldBudgetStateRef) && a.retained(reference) == nil {
			return true
		}
	}
	return false
}

// retainsBudget reports whether the snapshot retains an event of the budget.
func (a *resourceAttribution) retainsBudget() bool {
	for _, event := range object(at(a.snapshot, "participant_resource_budget_events")) {
		if matchingFields(event, a.event, fieldBudgetStateRef) {
			return true
		}
	}
	return false
}
