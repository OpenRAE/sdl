package runtimestate

import (
	"encoding/json"
	"math/big"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/episode"
)

const episodeSchemaVersion = "participant-episode-state/v1"

// CheckEpisodeState reports whether a participant episode state envelope
// satisfies the episode state rules.
func CheckEpisodeState(data []byte) error {
	_, err := parseEpisodeState(data, false)
	return err
}

func parseEpisodeState(data []byte, dumped bool) (episode.State, error) {
	required := []string{fieldStateSchemaVersion, fieldParticipantAddress, fieldEpisodeID, fieldSequenceNumber, fieldStatus, "initialized_at", fieldUpdatedAt, "last_control_action"}
	if dumped {
		required = required[1:]
	}
	fields, ok := requiredFields(data, required)
	if !ok {
		return episode.State{}, errState
	}
	sequence, ok := nonNegativeInteger(fields[fieldSequenceNumber])
	if !ok {
		return episode.State{}, errState
	}
	state := episode.State{
		ParticipantAddress: pyrepr.Str(fields[fieldParticipantAddress]),
		EpisodeID:          pyrepr.Str(fields[fieldEpisodeID]), PreviousEpisodeID: textOrEmpty(fields["previous_episode_id"]), Status: pyrepr.Str(fields[fieldStatus]),
		TerminalReason: textOrEmpty(fields["terminal_reason"]), LastAction: pyrepr.Str(fields["last_control_action"]), Sequence: sequence,
		InitializedAt: pyrepr.Str(fields["initialized_at"]), UpdatedAt: pyrepr.Str(fields[fieldUpdatedAt]), TerminatedAt: textOrEmpty(fields["terminated_at"]),
	}
	if pyrepr.Str(valueOr(fields, fieldStateSchemaVersion, episodeSchemaVersion)) == "" || emptyText(fields, "previous_episode_id", "terminal_reason", "terminated_at") || !state.Valid() {
		return episode.State{}, errState
	}
	return state, nil
}

// requiredFields decodes a JSON object that has every required member.
func requiredFields(data []byte, required []string) (map[string]any, bool) {
	var fields map[string]any
	if decode(data, &fields) != nil || fields == nil {
		return nil, false
	}
	for _, key := range required {
		if _, present := fields[key]; !present {
			return nil, false
		}
	}
	return fields, true
}

// textOrEmpty returns the text of a value, or the empty string for null.
func textOrEmpty(value any) string {
	if value == nil {
		return ""
	}
	return pyrepr.Str(value)
}

// emptyText reports whether an optional member is present but has no text.
func emptyText(fields map[string]any, names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return fields[name] != nil && pyrepr.Str(fields[name]) == "" })
}

// nonNegativeInteger returns the exact value of an integer JSON number that
// is at least zero.
func nonNegativeInteger(value any) (*big.Int, bool) {
	number, ok := value.(json.Number)
	if !ok || !pyrepr.IsNonNegativeInteger(number) {
		return nil, false
	}
	return new(big.Int).SetString(number.String(), 10)
}

// CheckEpisodeEvent reports whether one participant episode history event
// satisfies the event rules.
func CheckEpisodeEvent(data []byte) error {
	_, err := parseEpisodeEvent(data)
	return err
}

func parseEpisodeEvent(data []byte) (episode.Event, error) {
	event, _, _, err := parseEpisodeEventWithDetail(data)
	return event, err
}

// parseEpisodeEventWithDetail parses one episode event and extracts the
// optional details.previous_episode_id extension for reset and restart events.
// badDetail is true only when details.previous_episode_id is present, non-null,
// and not a nonempty string on a reset or restart event.
func parseEpisodeEventWithDetail(data []byte) (episode.Event, string, bool, error) {
	fields, ok := requiredFields(data, []string{"event_type", "timestamp", fieldParticipantAddress, fieldEpisodeID, fieldSequenceNumber})
	if !ok {
		return episode.Event{}, "", false, errState
	}
	sequence, ok := nonNegativeInteger(fields[fieldSequenceNumber])
	if !ok {
		return episode.Event{}, "", false, errState
	}
	event := episode.Event{
		Timestamp: pyrepr.Str(fields["timestamp"]), ParticipantAddress: pyrepr.Str(fields[fieldParticipantAddress]),
		Type: pyrepr.Str(fields["event_type"]), EpisodeID: pyrepr.Str(fields[fieldEpisodeID]), Sequence: sequence,
		TerminalReason: textOrEmpty(fields["terminal_reason"]), ControlAction: textOrEmpty(fields["control_action"]),
	}
	if emptyText(fields, "terminal_reason", "control_action") || !event.Valid() {
		return episode.Event{}, "", false, errState
	}
	if event.Type != "episode_reset" && event.Type != "episode_restarted" {
		return event, "", false, nil
	}
	details, ok := fields["details"].(map[string]any)
	if !ok || details == nil {
		return event, "", false, nil
	}
	rawPrev, present := details["previous_episode_id"]
	if !present || rawPrev == nil {
		return event, "", false, nil
	}
	prev, isString := rawPrev.(string)
	if !isString || prev == "" {
		return event, "", true, nil
	}
	event.PreviousEpisodeID = prev
	return event, prev, false, nil
}
