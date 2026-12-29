package processor

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/behavior"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/episode"
)

type participantEpisodeHistory struct {
	Type        string      `json:"event_type"`
	Participant string      `json:"participant_address"`
	Episode     string      `json:"episode_id"`
	Timestamp   string      `json:"timestamp"`
	Sequence    json.Number `json:"sequence_number"`
	Reason      *string     `json:"terminal_reason"`
	Control     *string     `json:"control_action"`
}
type participantEpisodeKey struct{ participant, episode string }
type participantEpisodeHistories struct {
	statuses map[participantEpisodeKey]map[string]bool
	list     bool
}

func parseParticipantEpisodeHistories(input admission.Fragment) (participantEpisodeHistories, error) {
	result := participantEpisodeHistories{statuses: map[participantEpisodeKey]map[string]bool{}}
	if input == nil {
		return result, nil
	}
	raw, err := participantFragmentBytes(input, admission.RealizationValue)
	if err != nil {
		return result, err
	}
	return parseParticipantEpisodeRaw(raw)
}

// parseParticipantEpisodeRaw indexes the valid terminal events of a history
// list or of a mapping of histories.
func parseParticipantEpisodeRaw(raw []byte) (participantEpisodeHistories, error) {
	result := participantEpisodeHistories{statuses: map[participantEpisodeKey]map[string]bool{}}
	groups, isList := participantEpisodeGroups(raw)
	result.list = isList
	owner, err := processorAdmissionOwner()
	if err != nil {
		return result, err
	}
	for _, group := range groups {
		var entries []json.RawMessage
		if participantDecode(group, &entries) != nil {
			continue
		}
		for _, raw := range entries {
			event, valid := participantValidTerminalEpisode(raw, owner)
			if !valid {
				continue
			}
			key := participantEpisodeKey{event.ParticipantAddress, event.EpisodeID}
			if result.statuses[key] == nil {
				result.statuses[key] = map[string]bool{}
			}
			result.statuses[key][event.TerminalReason] = true
		}
	}
	return result, nil
}
func participantEpisodeGroups(raw []byte) ([]json.RawMessage, bool) {
	if len(raw) > 0 && raw[0] == '[' {
		return []json.RawMessage{raw}, true
	}
	var mapping map[string]json.RawMessage
	valid := participantDecode(raw, &mapping) == nil
	if !valid {
		return nil, false
	}
	result := []json.RawMessage{}
	for _, key := range sortedParticipantKeys(mapping) {
		result = append(result, mapping[key])
	}
	return result, false
}
func participantValidTerminalEpisode(raw json.RawMessage, owner *admission.Validator) (episode.Event, bool) {
	var record participantEpisodeHistory
	if owner.CheckModelFragment("runtime-snapshot-v1", "#/$defs/ParticipantEpisodeHistoryEventModel", raw, participantRelationLimits()) != nil || participantDecode(raw, &record) != nil || !pyrepr.IsNonNegativeInteger(record.Sequence) {
		return episode.Event{}, false
	}
	event := episode.Event{
		Type: record.Type, Timestamp: record.Timestamp, ParticipantAddress: record.Participant, EpisodeID: record.Episode,
		TerminalReason: participantText(record.Reason), ControlAction: participantText(record.Control), Sequence: exactInteger(record.Sequence),
	}
	return event, event.Valid() && event.Terminal()
}
func (episodes participantEpisodeHistories) closes(events []behavior.Record) bool {
	if !episodes.list || len(events) == 0 {
		return false
	}
	for _, event := range events {
		if len(episodes.statuses[participantEpisodeKey{event.Participant, event.Episode}]) == 0 {
			return false
		}
	}
	return true
}
func (analysis *participantHistoryAnalysis) outcomeGroundingViolations() {
	for index, event := range analysis.events {
		statuses := sortedParticipantKeys(analysis.episodes.statuses[participantEpisodeKey{event.Participant, event.Episode}])
		event.OutcomeViolations(statuses, func(message string) { analysis.add(participantEventLocator(index), message) })
	}
}
func participantTupleRepr(values []string) string {
	quoted := slices.Clone(values)
	for index := range quoted {
		quoted[index] = pyrepr.Quote(quoted[index])
	}
	if len(quoted) == 1 {
		return "(" + quoted[0] + ",)"
	}
	return "(" + strings.Join(quoted, ", ") + ")"
}
func (analysis *participantHistoryAnalysis) temporalViolations() {
	for index, event := range analysis.events {
		if len(event.Temporal) == 0 {
			continue
		}
		pointer := participantEventLocator(index)
		action, present := analysis.authority.actions[participantText(event.Action)]
		if !present {
			analysis.add(pointer, "temporal context cannot resolve action contract "+pyrepr.Quote(participantText(event.Action)))
			continue
		}
		declared := map[string]participantTemporalDeclaration{}
		for _, definition := range action.temporal {
			declared[definition.ID] = definition
		}
		for _, context := range event.Temporal {
			definition, present := declared[context.ID]
			if !present {
				analysis.add(pointer, "temporal context references undeclared temporal_contract_id "+pyrepr.Quote(context.ID))
				continue
			}
			analysis.temporalContextViolations(pointer, context, definition, action)
		}
	}
}
func (analysis *participantHistoryAnalysis) temporalContextViolations(pointer string, context behavior.TemporalContext, definition participantTemporalDeclaration, action participantAction) {
	prefix := "temporal context " + pyrepr.Quote(context.ID)
	for _, field := range []struct{ name, actual, expected string }{{"time_domain", context.Domain, definition.Domain}, {"clock_authority", context.Authority, definition.Authority}} {
		if field.actual != field.expected {
			analysis.add(pointer, fmt.Sprintf("%s %s %s does not match compiled contract %s", prefix, field.name, pyrepr.Quote(field.actual), pyrepr.Quote(field.expected)))
		}
	}
	if !slices.Equal(context.EventPoints, definition.EventPoints) {
		analysis.add(pointer, fmt.Sprintf("%s event_points %s do not match compiled contract %s", prefix, participantTupleRepr(context.EventPoints), participantTupleRepr(definition.EventPoints)))
	}
	for _, ref := range analysis.violations.difference(context.BackendDisclosureRefs, definition.BackendDisclosureRefs) {
		analysis.add(pointer, fmt.Sprintf("%s reports backend_disclosure_ref %s not declared by the temporal contract", prefix, pyrepr.Quote(ref)))
	}
	disclosures := []string{}
	for _, disclosure := range action.BackendTimingDisclosures {
		disclosures = append(disclosures, disclosure.DisclosureID)
	}
	for _, ref := range analysis.violations.difference(context.BackendDisclosureRefs, disclosures) {
		analysis.add(pointer, fmt.Sprintf("%s reports unknown backend_disclosure_ref %s", prefix, pyrepr.Quote(ref)))
	}
	for _, field := range []struct {
		name             string
		actual, expected *string
	}{{"reset_boundary", context.Reset, definition.Reset}, {termReplayBoundary, context.Replay, definition.Replay}} {
		if field.expected != nil && !participantOptionalEqual(field.actual, field.expected) {
			analysis.add(pointer, fmt.Sprintf("%s %s %s does not match compiled contract %s", prefix, field.name, participantOptionalRepr(field.actual), participantOptionalRepr(field.expected)))
		}
	}
}
