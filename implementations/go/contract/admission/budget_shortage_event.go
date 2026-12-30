package admission

import "slices"

const (
	fieldShortage          = "shortage"
	fieldMeasured          = "measured"
	transitionReject       = "reject"
	transitionThrottle     = "throttle"
	shortageExhaustionName = "on_exhaustion"
)

// resourceShortage checks the shape of a shortage decision against the event
// that carries it. The event of the first sorted blocker is the carrier.
func resourceShortage(event any) error {
	decision := at(event, fieldShortage)
	if decision == nil {
		return nil
	}
	blockers := stringsOf(at(decision, "blockers"))
	return require(slices.IsSorted(blockers) && len(blockers) > 0 && blockers[0] == stringAt(event, "budget_id") &&
		len(array(at(event, "evidence_refs"))) > 0 &&
		stringAt(event, fieldTransition) == shortageTransition(decision) &&
		(at(event, fieldMeasured) != nil) == (stringAt(decision, "trigger") == shortageExhaustionName))
}

// shortageTransition gives the accounting transition that a decision needs.
func shortageTransition(decision any) string {
	switch {
	case stringAt(decision, "trigger") == shortageExhaustionName:
		return transitionCommit
	case at(decision, "response", shortageWait) != nil:
		return transitionThrottle
	default:
		return transitionReject
	}
}

// refusedUse binds a refused or delayed dispatch to its participant and current
// episode. The dispatch has no action, so no record can name its operation and
// the event has no measured use.
func (a *resourceAttribution) refusedUse(actions int) error {
	if a.use.ParticipantAddress == "" || a.use.EpisodeID == "" {
		return contextRequired()
	}
	transition := stringAt(a.event, fieldTransition)
	if a.use.ActionInstanceID != "" || actions > 0 || at(a.event, fieldMeasured) != nil || transition != transitionReject && transition != transitionThrottle ||
		stringAt(a.state, fieldBudgetOwnerKind) == termParticipant && stringAt(a.state, fieldBudgetOwnerRef) != a.use.ParticipantAddress {
		return invalid()
	}
	return a.episode()
}
