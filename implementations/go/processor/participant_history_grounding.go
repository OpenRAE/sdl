package processor

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/behavior"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/runtimestate"
)

type participantEpisodeKey struct{ participant, episode string }
type participantEpisodeHistories struct {
	statuses map[participantEpisodeKey]map[string]bool
	list     bool
}

func parseParticipantEpisodeHistories(expectedParticipant string, input admission.Fragment) (participantEpisodeHistories, error) {
	result := participantEpisodeHistories{statuses: map[participantEpisodeKey]map[string]bool{}}
	if input == nil {
		return result, nil
	}
	raw, err := participantFragmentBytes(input, admission.RealizationValue)
	if err != nil {
		return result, err
	}
	parsed, _, err := parseParticipantEpisodeForParticipant(expectedParticipant, nil, raw)
	return parsed, err
}

// parseParticipantEpisodeRaw indexes the valid terminal events of a history
// list or of a mapping of histories.
func parseParticipantEpisodeRaw(raw []byte) (participantEpisodeHistories, error) {
	parsed, _, err := parseParticipantEpisodeForParticipant("", nil, raw)
	return parsed, err
}

// parseParticipantEpisodeForParticipant validates schema and episode lineage
// per participant before indexing history-backed terminal reasons. Lineage
// findings invalidate that participant's indexed outcomes without returning a
// Go error so callers do not misclassify semantic conflicts as limit errors.
func parseParticipantEpisodeForParticipant(expectedParticipant string, state []byte, raw []byte) (participantEpisodeHistories, bool, error) {
	result := participantEpisodeHistories{statuses: map[participantEpisodeKey]map[string]bool{}}
	owner, err := processorAdmissionOwner()
	if err != nil {
		return result, false, err
	}
	groups, isList := participantEpisodeGroups(expectedParticipant, raw)
	result.list = isList
	allValid := true
	for _, group := range groups {
		if !indexDecodedEpisodeGroup(owner, group, isList, state, result.statuses) {
			allValid = false
		}
	}
	return result, allValid, nil
}

func indexDecodedEpisodeGroup(owner *admission.Validator, group participantEpisodeGroup, isList bool, state []byte, statuses map[participantEpisodeKey]map[string]bool) bool {
	var entries []json.RawMessage
	if participantDecode(group.raw, &entries) != nil {
		return false
	}
	if !isList || group.participant != "" {
		return indexParticipantEpisodeGroup(owner, group.participant, state, entries, statuses)
	}
	// Unscoped list: partition by each event's participant_address and
	// validate each participant's history through the shared lineage check.
	byParticipant, order, ok := groupEpisodeEntriesByParticipant(entries)
	for _, participant := range order {
		if !indexParticipantEpisodeGroup(owner, participant, nil, byParticipant[participant], statuses) {
			ok = false
		}
	}
	return ok
}

type participantEpisodeGroup struct {
	participant string
	raw         json.RawMessage
}

func participantEpisodeGroups(expectedParticipant string, raw []byte) ([]participantEpisodeGroup, bool) {
	if len(raw) > 0 && raw[0] == '[' {
		return []participantEpisodeGroup{{participant: expectedParticipant, raw: raw}}, true
	}
	var mapping map[string]json.RawMessage
	valid := participantDecode(raw, &mapping) == nil
	if !valid {
		return nil, false
	}
	result := []participantEpisodeGroup{}
	for _, key := range sortedParticipantKeys(mapping) {
		result = append(result, participantEpisodeGroup{participant: key, raw: mapping[key]})
	}
	return result, false
}

func groupEpisodeEntriesByParticipant(entries []json.RawMessage) (map[string][]json.RawMessage, []string, bool) {
	byParticipant := map[string][]json.RawMessage{}
	order := []string{}
	ok := true
	for _, raw := range entries {
		var header struct {
			Participant string `json:"participant_address"`
		}
		if participantDecode(raw, &header) != nil || header.Participant == "" {
			ok = false
			continue
		}
		if _, exists := byParticipant[header.Participant]; !exists {
			order = append(order, header.Participant)
		}
		byParticipant[header.Participant] = append(byParticipant[header.Participant], raw)
	}
	return byParticipant, order, ok
}

func indexParticipantEpisodeGroup(owner *admission.Validator, participant string, state []byte, entries []json.RawMessage, statuses map[participantEpisodeKey]map[string]bool) bool {
	rawEntries := make([][]byte, 0, len(entries))
	for _, raw := range entries {
		if owner.CheckModelFragment("runtime-snapshot-v1", "#/$defs/ParticipantEpisodeHistoryEventModel", raw, participantRelationLimits()) != nil {
			return false
		}
		rawEntries = append(rawEntries, raw)
	}
	known, findings := runtimestate.CheckEpisodeLineage(participant, state, rawEntries, false)
	if len(findings) > 0 {
		return false
	}
	for episodeID, reason := range known {
		if reason == "" {
			continue
		}
		key := participantEpisodeKey{participant, episodeID}
		if statuses[key] == nil {
			statuses[key] = map[string]bool{}
		}
		statuses[key][reason] = true
	}
	return true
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
