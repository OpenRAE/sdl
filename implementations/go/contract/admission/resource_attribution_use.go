package admission

import (
	"encoding/json"
	"maps"
	"math/big"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/behavior"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/episode"
)

// participantUse binds the event to one participant action in its current
// episode. The budget owner never identifies the participant.
func (a *resourceAttribution) participantUse() error {
	actions, err := a.operationActions()
	if err != nil {
		return err
	}
	selected := ResourceBudgetUse{OperationID: a.use.OperationID}
	if a.use == selected {
		return a.ownerUse(len(actions))
	}
	if a.use.Refused {
		return a.refusedUse(len(actions))
	}
	beforeDispatch := len(actions) == 0 && a.beforeDispatch()
	if a.use.ParticipantAddress == "" || a.use.EpisodeID == "" || a.use.ActionInstanceID == "" || len(actions) != 1 && !beforeDispatch {
		return contextRequired()
	}
	if !beforeDispatch && !actions[a.use] || stringAt(a.state, fieldBudgetOwnerKind) == termParticipant && stringAt(a.state, fieldBudgetOwnerRef) != a.use.ParticipantAddress {
		return invalid()
	}
	if beforeDispatch {
		return a.episode()
	}
	if err := a.action(); err != nil {
		return err
	}
	if err := a.measurements(); err != nil {
		return err
	}
	return a.episode()
}

// beforeDispatch reports whether the transition can precede its action. Only a
// reservation or its release can, on a budget that records its window. The
// consumer then supplies the participant use. A refusal follows refusedUse and a
// commit always needs its action.
func (a *resourceAttribution) beforeDispatch() bool {
	records, transition := at(a.snapshot, "participant_behavior_history", a.use.ParticipantAddress), stringAt(a.event, fieldTransition)
	return at(a.state, fieldWindow) != nil && (transition == transitionReserve || transition == transitionRelease) && !rowSet(records, fieldActionInstanceID)[a.use.ActionInstanceID]
}

// ownerUse admits an operation without participant use. A reconciliation
// changes the budget itself, so it has no action. A commit of a budget that
// records its window always needs its action.
func (a *resourceAttribution) ownerUse(actions int) error {
	if actions > 0 || at(a.state, fieldWindow) != nil && stringAt(a.event, fieldTransition) == transitionCommit || stringAt(a.state, fieldBudgetOwnerKind) == termParticipant && stringAt(a.event, fieldTransition) != termReconcile {
		return contextRequired()
	}
	return nil
}

// operationActions returns each distinct action that names the operation. Each
// record must agree with its participant key and its result.
func (a *resourceAttribution) operationActions() (map[ResourceBudgetUse]bool, error) {
	actions := map[ResourceBudgetUse]bool{}
	for participant, records := range object(at(a.snapshot, "participant_behavior_history")) {
		for _, record := range array(records) {
			result := at(record, "action_result")
			if stringAt(record, fieldParticipantAddress) != participant || result != nil && !matchingFields(record, result, fieldParticipantAddress, fieldEpisodeID, fieldActionInstanceID) {
				return nil, invalid()
			}
			if a.namesOperation(record) {
				actions[ResourceBudgetUse{OperationID: a.use.OperationID, ParticipantAddress: participant, EpisodeID: stringAt(record, fieldEpisodeID), ActionInstanceID: stringAt(record, fieldActionInstanceID)}] = true
			}
		}
	}
	return actions, nil
}

// action checks the records of the selected action with the participant history
// rules. An unfinished action can hold a reservation but not a commit.
func (a *resourceAttribution) action() error {
	a.checkEpisode()
	records, contracts, err := a.collectActionRecords()
	if err != nil {
		return err
	}
	action, complete := behavior.CheckAction(records), !contracts[""]
	delete(contracts, "")
	if action.Conflict || len(contracts) > 1 {
		return invalid()
	}
	unfinished := action.Unfinished && stringAt(a.event, fieldTransition) != transitionCommit
	if !complete || action.Message != "" && !unfinished {
		return contextRequired()
	}
	return nil
}

func (a *resourceAttribution) collectActionRecords() ([]behavior.Record, map[string]bool, error) {
	records, contracts := []behavior.Record{}, map[string]bool{}
	for _, value := range array(at(a.snapshot, "participant_behavior_history", a.use.ParticipantAddress)) {
		if stringAt(value, fieldActionInstanceID) != a.use.ActionInstanceID {
			continue
		}
		record, ok := behaviorRecord(value)
		if !ok || !a.sameUse(value) {
			return nil, nil, invalid()
		}
		if !record.Consistent(a.episodeTerms) {
			if a.episodeHasHist && a.episodeErr != nil {
				return nil, nil, a.episodeErr
			}
			return nil, nil, invalid()
		}
		records = append(records, record)
		contracts[stringAt(value, fieldActionContractAddress)] = true
	}
	return records, contracts, nil
}

// sameUse reports whether the record gives the selected episode and no other
// operation.
func (a *resourceAttribution) sameUse(record any) bool {
	operation := stringAt(record, "operation_ref")
	return stringAt(record, fieldEpisodeID) == a.use.EpisodeID && (operation == "" || operation == a.use.OperationID)
}

func behaviorRecord(value any) (behavior.Record, bool) {
	var record behavior.Record
	data, err := json.Marshal(value)
	return record, err == nil && json.Unmarshal(data, &record) == nil
}

func (a *resourceAttribution) namesOperation(record any) bool {
	return recordOperations(record)[a.use.OperationID]
}

// recordOperations returns the operations that a behavior record names.
func recordOperations(record any) map[string]bool {
	operations := rowSet(array(at(record, "action_result", "resource_measurements")), fieldOperationID)
	if operation := stringAt(record, "operation_ref"); operation != "" {
		operations[operation] = true
	}
	return operations
}

// measurements checks the measured use of the operation on this budget state.
func (a *resourceAttribution) measurements() error {
	commit, found := stringAt(a.event, fieldTransition) == transitionCommit, false
	for _, record := range array(at(a.snapshot, "participant_behavior_history", a.use.ParticipantAddress)) {
		for _, measurement := range array(at(record, "action_result", "resource_measurements")) {
			if !matchingFields(measurement, a.event, fieldOperationID, fieldBudgetStateRef) {
				continue
			}
			found = true
			if !matchingFields(measurement, a.event, fieldExecutionGeneration, "resource_kind", "unit", fieldMeterProfileRef) ||
				commit && (!matchingFields(measurement, a.event, "measured") || !subset(stringsOf(at(measurement, "evidence_refs")), set(at(a.event, "evidence_refs")))) {
				return invalid()
			}
		}
	}
	if commit && !found {
		return contextRequired()
	}
	return nil
}

// episode checks that the action belongs to the current episode. The episode
// sequence is independent of the execution generation.
func (a *resourceAttribution) episode() error {
	a.checkEpisode()
	return a.episodeErr
}

// checkEpisode decodes and validates the participant's episode history once
// using the shared internal/contract/episode rules, preserving the distinction
// between missing context (contextRequired) and invalid evidence (invalid).
func (a *resourceAttribution) checkEpisode() {
	if a.episodeChecked {
		return
	}
	a.episodeChecked = true
	history := array(at(a.snapshot, "participant_episode_history", a.use.ParticipantAddress))
	if len(history) == 0 {
		a.episodeErr = contextRequired()
		return
	}
	a.episodeHasHist = true
	events, ok := parseEpisodeEvents(history, a.use.ParticipantAddress)
	if !ok {
		a.episodeErr = invalid()
		return
	}
	a.episodeErr = a.validateEpisodeEvents(events)
	if a.episodeErr == nil {
		a.episodeTerms = collectEpisodeTerms(events, a.use.EpisodeID)
	}
}

// parseEpisodeEvents reads the episode history of one participant. It refuses an
// event of another participant.
func parseEpisodeEvents(history []any, participant string) ([]episode.Event, bool) {
	events := make([]episode.Event, 0, len(history))
	for _, record := range history {
		event, ok := episodeEvent(record)
		if !ok || event.ParticipantAddress != participant {
			return nil, false
		}
		events = append(events, event)
	}
	return events, true
}

func (a *resourceAttribution) validateEpisodeEvents(events []episode.Event) error {
	head := events[len(events)-1]
	if len(episode.CheckSequence(events)) > 0 || head.EpisodeID != a.use.EpisodeID {
		return invalid()
	}
	if !episodeResultAgrees(a.snapshot, a.use.ParticipantAddress, events) {
		return invalid()
	}
	for _, event := range events {
		if event.EpisodeID == head.EpisodeID && event.Sequence.Cmp(head.Sequence) != 0 {
			return contextRequired()
		}
	}
	if len(episode.CheckLineage(events)) > 0 {
		return invalid()
	}
	return nil
}

// episodeResultAgrees compares the episode result of the participant with the
// history. An absent result is not a fault.
func episodeResultAgrees(snapshot any, participant string, events []episode.Event) bool {
	result := at(snapshot, "participant_episode_results", participant)
	if result == nil {
		return true
	}
	state, ok := episodeState(result)
	return ok && state.ParticipantAddress == participant && episode.CheckResult(state, events) == ""
}

func collectEpisodeTerms(events []episode.Event, episodeID string) []string {
	statuses := map[string]bool{}
	for _, event := range events {
		if event.EpisodeID == episodeID && event.TerminalReason != "" {
			statuses[event.TerminalReason] = true
		}
	}
	return slices.Sorted(maps.Keys(statuses))
}

func episodeEvent(record any) (episode.Event, bool) {
	sequence, ok := exactInteger(at(record, "sequence_number"))
	if !ok || emptyText(record, "terminal_reason", "control_action") {
		return episode.Event{}, false
	}
	event := episode.Event{
		Type: stringAt(record, "event_type"), Timestamp: stringAt(record, "timestamp"), ParticipantAddress: stringAt(record, fieldParticipantAddress),
		EpisodeID: stringAt(record, fieldEpisodeID), Sequence: sequence, TerminalReason: stringAt(record, "terminal_reason"), ControlAction: stringAt(record, "control_action"),
	}
	if event.Type == "episode_reset" || event.Type == "episode_restarted" {
		details := object(at(record, "details"))
		if rawPrev, present := details["previous_episode_id"]; present && rawPrev != nil {
			prev, isString := rawPrev.(string)
			if !isString || prev == "" {
				return episode.Event{}, false
			}
			event.PreviousEpisodeID = prev
		}
	}
	return event, event.Valid()
}

func episodeState(record any) (episode.State, bool) {
	sequence, ok := exactInteger(at(record, "sequence_number"))
	if !ok || emptyText(record, "previous_episode_id", "terminal_reason", "terminated_at") {
		return episode.State{}, false
	}
	state := episode.State{
		ParticipantAddress: stringAt(record, fieldParticipantAddress), EpisodeID: stringAt(record, fieldEpisodeID), PreviousEpisodeID: stringAt(record, "previous_episode_id"),
		Status: stringAt(record, "status"), TerminalReason: stringAt(record, "terminal_reason"), LastAction: stringAt(record, "last_control_action"), Sequence: sequence,
		InitializedAt: stringAt(record, "initialized_at"), UpdatedAt: stringAt(record, "updated_at"), TerminatedAt: stringAt(record, "terminated_at"),
	}
	return state, state.Valid()
}

// exactInteger refuses a negative number, a fraction and an exponent, as the
// runtime-state checks do.
func exactInteger(value any) (*big.Int, bool) {
	exact, ok := number(value)
	if !ok {
		return nil, false
	}
	literal, ok := value.(json.Number)
	return exact.Num(), ok && pyrepr.IsNonNegativeInteger(literal)
}

// emptyText reports whether an optional member is present but has no text.
func emptyText(record any, names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return at(record, name) != nil && stringAt(record, name) == "" })
}
