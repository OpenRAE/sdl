package runtimestate

import (
	"encoding/json"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/episode"
)

// Finding is one violation of a cross-record rule and its address.
type Finding struct{ Address, Message string }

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
		events, problems := normalizeEpisodeHistory(address, s.EpisodeHistory.values[address])
		if len(problems) > 0 {
			findings = append(findings, problems...)
			continue
		}
		findings = append(findings, episodeSequenceFindings(address, events)...)
	}
	return append(findings, episodeHeadFindings(s)...)
}

func normalizeEpisodeHistory(address string, history []json.RawMessage) ([]episode.Event, []Finding) {
	events := []episode.Event{}
	findings := []Finding{}
	for index, raw := range history {
		locator := address + "[" + strconv.Itoa(index) + "]"
		event, err := parseEpisodeEvent(raw)
		if err != nil {
			findings = append(findings, Finding{locator, "The participant episode history event is invalid."})
			continue
		}
		if event.ParticipantAddress != address {
			findings = append(findings, Finding{locator, "The participant episode history event key does not match its participant address."})
			continue
		}
		events = append(events, event)
	}
	return events, findings
}

// episodeSequenceFindings gives each broken sequence rule its address.
func episodeSequenceFindings(address string, events []episode.Event) []Finding {
	findings := []Finding{}
	for _, violation := range episode.CheckSequence(events) {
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
		events := []episode.Event{}
		for _, raw := range history {
			if event, eventErr := parseEpisodeEvent(raw); eventErr == nil && event.ParticipantAddress == address {
				events = append(events, event)
			}
		}
		if err != nil || len(events) == 0 {
			continue
		}
		if message := episode.CheckResult(state, events); message != "" {
			findings = append(findings, Finding{address, message})
		}
	}
	return findings
}
