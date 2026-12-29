// Package episode checks the rules that join the state and the history events
// of a participant episode. Callers decode the records.
package episode

import (
	"math/big"
	"slices"
)

const (
	initialized = "episode_initialized"
	reset       = "episode_reset"
	restarted   = "episode_restarted"
	terminated  = "terminated"
	initialize  = "initialize"
)

// State is the current state of a participant episode. An absent text value
// is empty.
type State struct {
	ParticipantAddress, EpisodeID, PreviousEpisodeID string
	Status, TerminalReason, LastAction               string
	InitializedAt, UpdatedAt, TerminatedAt           string
	Sequence                                         *big.Int
}

// Event is one participant episode history event. An absent text value is empty.
type Event struct {
	Type, Timestamp, ParticipantAddress, EpisodeID string
	TerminalReason, ControlAction                  string
	Sequence                                       *big.Int
}

// Violation is a broken history rule and the index of its event.
type Violation struct {
	Index   int
	Message string
}

// TerminalReasons returns the reasons that can end an episode.
func TerminalReasons() []string {
	return []string{"completed", "timed_out", "truncated", "interrupted"}
}

// Valid checks the vocabulary, the required fields, the terminal fields and the
// link to the previous episode.
func (s State) Valid() bool {
	terminal := s.Status == terminated
	if slices.Contains([]string{s.ParticipantAddress, s.EpisodeID, s.InitializedAt, s.UpdatedAt}, "") || s.Sequence.Sign() < 0 ||
		!terminal && s.Status != "initializing" && s.Status != "running" {
		return false
	}
	if terminal != slices.Contains(TerminalReasons(), s.TerminalReason) || !terminal && s.TerminalReason != "" || terminal != (s.TerminatedAt != "") {
		return false
	}
	if s.Sequence.Sign() == 0 {
		return s.LastAction == initialize && s.PreviousEpisodeID == ""
	}
	return (s.LastAction == "reset" || s.LastAction == "restart") && s.PreviousEpisodeID != "" && s.PreviousEpisodeID != s.EpisodeID
}

// Valid checks the vocabulary and the required fields. It also checks the
// terminal reason, control action and sequence that the event type requires.
func (e Event) Valid() bool {
	if slices.Contains([]string{e.Timestamp, e.ParticipantAddress, e.EpisodeID}, "") || e.Sequence.Sign() < 0 ||
		e.Type != "episode_running" && !e.Terminal() && controlAction(e.Type) == "" {
		return false
	}
	if e.TerminalReason != terminalReason(e.Type) || e.ControlAction != controlAction(e.Type) {
		return false
	}
	return (e.Type != initialized || e.Sequence.Sign() == 0) && (!e.starts() || e.Sequence.Sign() != 0)
}

// Terminal reports whether the event ends its episode.
func (e Event) Terminal() bool { return terminalReason(e.Type) != "" }

// starts reports whether the event starts a later episode.
func (e Event) starts() bool { return e.Type == reset || e.Type == restarted }

func terminalReason(eventType string) string {
	return map[string]string{"episode_completed": "completed", "episode_timed_out": "timed_out", "episode_truncated": "truncated", "episode_interrupted": "interrupted"}[eventType]
}

func controlAction(eventType string) string {
	return map[string]string{initialized: initialize, reset: "reset", restarted: "restart"}[eventType]
}

// CheckSequence checks that sequence numbers never decrease, that a new
// sequence starts with a reset or restart and that an episode keeps its ID
// within a sequence.
func CheckSequence(events []Event) []Violation {
	violations := []Violation{}
	var last *big.Int
	episodes := map[string]string{}
	for index, event := range events {
		if last != nil && event.Sequence.Cmp(last) < 0 {
			violations = append(violations, Violation{index, "The participant episode history sequence number went backward."})
			continue
		}
		if last != nil && event.Sequence.Cmp(last) > 0 && !event.starts() {
			violations = append(violations, Violation{index, "A new participant episode sequence must start with episode_reset or episode_restarted."})
		}
		if expected, ok := episodes[event.Sequence.String()]; ok && expected != event.EpisodeID {
			violations = append(violations, Violation{index, "The participant episode ID changed within a sequence number."})
		}
		episodes[event.Sequence.String()] = event.EpisodeID
		last = event.Sequence
	}
	return violations
}

// CheckResult compares a state with its history, which has at least one event.
// It returns an empty message if they agree.
func CheckResult(state State, history []Event) string {
	head, terminal := history[len(history)-1], state.Status == terminated
	switch {
	case state.EpisodeID != head.EpisodeID || state.Sequence.Cmp(head.Sequence) != 0:
		return "The participant episode result does not match the head of its history."
	case terminal && !head.Terminal():
		return "A terminated participant episode result needs a terminal head history event."
	case terminal && state.TerminalReason != head.TerminalReason:
		return "The participant episode terminal reason does not match the head history event."
	case !terminal && head.Terminal():
		return "A live participant episode result has a terminal head history event."
	case !follows(state, history):
		return "The participant episode result does not name the previous episode of its history."
	default:
		return ""
	}
}

// follows checks the previous episode when the history retains it.
func follows(state State, history []Event) bool {
	previous := new(big.Int).Sub(state.Sequence, big.NewInt(1))
	return !slices.ContainsFunc(history, func(event Event) bool {
		return event.Sequence.Cmp(previous) == 0 && event.EpisodeID != state.PreviousEpisodeID
	})
}
