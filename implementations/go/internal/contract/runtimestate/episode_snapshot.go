package runtimestate

import (
	"bytes"
	"encoding/json"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/episode"
)

// Finding is one violation of a cross-record rule and its address.
type Finding struct{ Address, Message string }

// CheckEpisodeLineage validates one participant's optional episode state and
// retained episode history. When replacing is true, it also rejects state-only
// partial snapshots whose replacement would discard the only remaining
// previous_episode_id reference. On success it returns a map from every known
// episode ID to its history-backed terminal reason (empty string when no
// retained terminal event establishes an outcome). On any finding it returns
// nil and the findings.
func CheckEpisodeLineage(address string, state []byte, history [][]byte, replacing bool) (map[string]string, []Finding) {
	if address == "" {
		return nil, []Finding{{"runtime.snapshot.participant-episode-results", "Participant episode address must be nonempty."}}
	}
	st, hasState, findings := parseOptionalParticipantState(address, state)
	events, histFindings := checkHistorySliceLineage(address, history)
	findings = append(findings, histFindings...)
	if hasState && len(events) > 0 {
		if message := episode.CheckResult(st, events); message != "" {
			findings = append(findings, Finding{address, message})
		}
	}
	if replacing && hasState && st.Sequence.Sign() > 0 && st.PreviousEpisodeID != "" && !predecessorPreserved(st, events) {
		findings = append(findings, Finding{address, "Cannot replace a partial episode snapshot that would discard its only previous_episode_id reference."})
	}
	if len(findings) > 0 {
		return nil, findings
	}
	return buildKnownEpisodeIndex(st, hasState, events), nil
}

func parseOptionalParticipantState(address string, state []byte) (episode.State, bool, []Finding) {
	trimmed := bytes.TrimSpace(state)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return episode.State{}, false, nil
	}
	parsed, err := parseEpisodeState(trimmed, true)
	switch {
	case err != nil:
		return episode.State{}, false, []Finding{{address, "The participant episode result is invalid."}}
	case parsed.ParticipantAddress != address:
		return episode.State{}, false, []Finding{{address, "The participant episode result key does not match its participant address."}}
	default:
		return parsed, true, nil
	}
}

func checkHistorySliceLineage(address string, history [][]byte) ([]episode.Event, []Finding) {
	if len(history) == 0 {
		return nil, nil
	}
	raw := make([]json.RawMessage, len(history))
	for i, item := range history {
		raw[i] = item
	}
	events, problems := parseParticipantHistory(address, raw)
	if len(problems) > 0 {
		return events, problems
	}
	findings := episodeViolations(address, episode.CheckSequence(events))
	return events, append(findings, episodeViolations(address, episode.CheckLineage(events))...)
}

func buildKnownEpisodeIndex(st episode.State, hasState bool, events []episode.Event) map[string]string {
	known := map[string]string{}
	recordKnown := func(id string) {
		if id != "" {
			if _, exists := known[id]; !exists {
				known[id] = ""
			}
		}
	}
	for _, event := range events {
		recordKnown(event.EpisodeID)
		if event.Terminal() {
			known[event.EpisodeID] = event.TerminalReason
		}
		recordKnown(event.PreviousEpisodeID)
	}
	if hasState {
		recordKnown(st.EpisodeID)
		recordKnown(st.PreviousEpisodeID)
	}
	return known
}

func predecessorPreserved(st episode.State, events []episode.Event) bool {
	for _, event := range events {
		if event.EpisodeID == st.PreviousEpisodeID {
			return true
		}
		if event.Sequence.Cmp(st.Sequence) == 0 && event.PreviousEpisodeID == st.PreviousEpisodeID {
			return true
		}
	}
	return false
}

// episodeFindings checks the participant episode results, their histories
// and the agreement of each result with the head of its history.
func episodeFindings(s snapshot) []Finding {
	findings := []Finding{}
	for _, address := range s.EpisodeResults.keys {
		if address == "" {
			findings = append(findings, Finding{"runtime.snapshot.participant-episode-results", "Participant episode result keys must be nonempty."})
			continue
		}
		state, err := parseEpisodeState(s.EpisodeResults.values[address], true)
		if err != nil {
			findings = append(findings, Finding{address, "The participant episode result is invalid."})
			continue
		}
		if state.ParticipantAddress != address {
			findings = append(findings, Finding{address, "The participant episode result key does not match its participant address."})
		}
	}
	for _, address := range s.EpisodeHistory.keys {
		if address == "" {
			findings = append(findings, Finding{"runtime.snapshot.participant-episode-history", "Participant episode history keys must be nonempty."})
			continue
		}
		events, problems := parseParticipantHistory(address, s.EpisodeHistory.values[address])
		if len(problems) > 0 {
			findings = append(findings, problems...)
			continue
		}
		findings = append(findings, episodeViolations(address, episode.CheckSequence(events))...)
		findings = append(findings, episodeViolations(address, episode.CheckLineage(events))...)
	}
	return append(findings, episodeHeadFindings(s)...)
}

func parseParticipantHistory(address string, history []json.RawMessage) ([]episode.Event, []Finding) {
	events := make([]episode.Event, 0, len(history))
	findings := []Finding{}
	for index, raw := range history {
		locator := address + "[" + strconv.Itoa(index) + "]"
		event, badDetail, err := parseEpisodeEventWithDetail(raw)
		if err != nil {
			findings = append(findings, Finding{locator, "The participant episode history event is invalid."})
			continue
		}
		if event.ParticipantAddress != address {
			findings = append(findings, Finding{locator, "The participant episode history event key does not match its participant address."})
			continue
		}
		if badDetail {
			findings = append(findings, Finding{locator, "The participant episode history event details.previous_episode_id must be a nonempty string."})
			continue
		}
		events = append(events, event)
	}
	return events, findings
}

func episodeViolations(address string, violations []episode.Violation) []Finding {
	findings := make([]Finding, 0, len(violations))
	for _, violation := range violations {
		findings = append(findings, Finding{address + "[" + strconv.Itoa(violation.Index) + "]", violation.Message})
	}
	return findings
}

// episodeHeadFindings compares each valid result with the valid events of its
// participant.
func episodeHeadFindings(s snapshot) []Finding {
	findings := []Finding{}
	for _, address := range s.EpisodeResults.keys {
		history := s.EpisodeHistory.values[address]
		if address == "" || len(history) == 0 {
			continue
		}
		state, err := parseEpisodeState(s.EpisodeResults.values[address], true)
		if err != nil {
			continue
		}
		events, _ := parseParticipantHistory(address, history)
		if len(events) == 0 {
			continue
		}
		if message := episode.CheckResult(state, events); message != "" {
			findings = append(findings, Finding{address, message})
		}
	}
	return findings
}
