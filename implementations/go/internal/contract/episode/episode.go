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
	PreviousEpisodeID                              string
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
// sequence starts with a reset or restart, that an episode keeps its ID within
// a sequence, and that terminal and start-action events do not conflict within
// a sequence.
func CheckSequence(events []Event) []Violation {
	violations := []Violation{}
	var last *big.Int
	episodes := map[string]string{}
	terminatedSeq := map[string]string{}
	startActionSeq := map[string]string{}
	for index, event := range events {
		if last != nil && event.Sequence.Cmp(last) < 0 {
			violations = append(violations, Violation{index, "The participant episode history sequence number went backward."})
			continue
		}
		if last != nil && event.Sequence.Cmp(last) > 0 && !event.starts() {
			violations = append(violations, Violation{index, "A new participant episode sequence must start with episode_reset or episode_restarted."})
		}
		seq := event.Sequence.String()
		if expected, ok := episodes[seq]; ok && expected != event.EpisodeID {
			violations = append(violations, Violation{index, "The participant episode ID changed within a sequence number."})
		}
		episodes[seq] = event.EpisodeID
		if event.Terminal() {
			if prevReason, already := terminatedSeq[seq]; already {
				if prevReason != event.TerminalReason {
					violations = append(violations, Violation{index, "The participant episode history has conflicting terminal reasons."})
				} else {
					violations = append(violations, Violation{index, "The participant episode history has duplicate terminal events."})
				}
			} else {
				terminatedSeq[seq] = event.TerminalReason
			}
		} else if terminatedSeq[seq] != "" {
			violations = append(violations, Violation{index, "The participant episode history cannot continue after a terminal event in the same sequence."})
		}
		if event.ControlAction != "" {
			if prevAction, exists := startActionSeq[seq]; exists && prevAction != event.ControlAction {
				violations = append(violations, Violation{index, "The participant episode history has conflicting start actions in the same sequence."})
			} else {
				startActionSeq[seq] = event.ControlAction
			}
		}
		last = event.Sequence
	}
	return violations
}

// CheckLineage checks cross-sequence episode identity and predecessor lineage
// rules in linear time, including rejecting reused episode IDs, self or
// conflicting predecessor details, forward predecessor references, and
// predecessors that skip a retained intervening attempt (whether the
// predecessor is known from its own event or from an earlier reset/restart).
func CheckLineage(events []Event) []Violation {
	violations := []Violation{}
	seqOrd := map[string]int{}
	seqToID := map[string]string{}
	allIDToOrd := map[string]int{}
	var preLast *big.Int
	ord := -1
	for _, event := range events {
		if preLast != nil && event.Sequence.Cmp(preLast) < 0 {
			continue
		}
		if preLast == nil || event.Sequence.Cmp(preLast) > 0 {
			ord++
			seqOrd[event.Sequence.String()] = ord
			seqToID[event.Sequence.String()] = event.EpisodeID
		}
		preLast = event.Sequence
		if _, exists := allIDToOrd[event.EpisodeID]; !exists {
			allIDToOrd[event.EpisodeID] = ord
		}
	}

	seenIDToSeq := map[string]*big.Int{}
	seenDetailPrev := map[string]string{}
	// predFirstSuccOrd maps a predecessor ID (from details.previous_episode_id)
	// to the earliest sequence ordinal that named it as its predecessor.
	predFirstSuccOrd := map[string]int{}
	var last *big.Int
	for index, event := range events {
		if last != nil && event.Sequence.Cmp(last) < 0 {
			continue
		}
		last = event.Sequence
		seq := event.Sequence.String()
		curOrd := seqOrd[seq]
		if prevSeq, reused := seenIDToSeq[event.EpisodeID]; reused && prevSeq.Cmp(event.Sequence) != 0 {
			violations = append(violations, Violation{index, "The participant episode ID was reused across sequence numbers."})
		} else if !reused {
			seenIDToSeq[event.EpisodeID] = event.Sequence
		}
		if firstSucc, knownPred := predFirstSuccOrd[event.EpisodeID]; knownPred && curOrd >= firstSucc {
			violations = append(violations, Violation{index, "The participant episode ID conflicts with an earlier predecessor reference."})
		}
		if event.PreviousEpisodeID == "" || !event.starts() {
			continue
		}
		prevID := event.PreviousEpisodeID
		if prevID == event.EpisodeID {
			violations = append(violations, Violation{index, "The participant episode history event cannot name itself as previous_episode_id."})
		}
		if prevDetail, exists := seenDetailPrev[seq]; exists && prevDetail != prevID {
			violations = append(violations, Violation{index, "The participant episode history has conflicting previous_episode_id details in the same sequence."})
		} else if !exists {
			seenDetailPrev[seq] = prevID
		}
		prevSeqNum := new(big.Int).Sub(event.Sequence, big.NewInt(1))
		if expectedPrev, ok := seqToID[prevSeqNum.String()]; ok && expectedPrev != prevID {
			violations = append(violations, Violation{index, "The participant episode history event previous_episode_id does not match the preceding retained episode."})
		}
		if knownOrd, ok := allIDToOrd[prevID]; ok {
			if knownOrd >= curOrd {
				violations = append(violations, Violation{index, "The participant episode history event previous_episode_id conflicts with sequence order."})
			} else if curOrd > knownOrd+1 {
				violations = append(violations, Violation{index, "The participant episode history event previous_episode_id skips a retained intervening episode."})
			}
		} else if firstSucc, ok := predFirstSuccOrd[prevID]; ok && firstSucc < curOrd {
			violations = append(violations, Violation{index, "The participant episode history event previous_episode_id skips a retained intervening episode."})
		}
		if _, exists := predFirstSuccOrd[prevID]; !exists {
			predFirstSuccOrd[prevID] = curOrd
		}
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
	}
	for _, event := range history {
		if event.Sequence.Cmp(state.Sequence) != 0 {
			continue
		}
		if event.ControlAction != "" && state.LastAction != "" && event.ControlAction != state.LastAction {
			return "The participant episode result last_control_action does not match its retained start event."
		}
		if event.starts() && event.PreviousEpisodeID != "" && state.PreviousEpisodeID != "" && event.PreviousEpisodeID != state.PreviousEpisodeID {
			return "The participant episode result previous_episode_id does not match its retained start event."
		}
	}
	return ""
}

// follows checks the previous episode when the history retains it, including
// rejecting a predecessor that skips an intervening retained attempt (whether
// the predecessor is known from its own event or an earlier reset/restart).
func follows(state State, history []Event) bool {
	previous := new(big.Int).Sub(state.Sequence, big.NewInt(1))
	if slices.ContainsFunc(history, func(event Event) bool {
		return event.Sequence.Cmp(previous) == 0 && event.EpisodeID != state.PreviousEpisodeID
	}) {
		return false
	}
	if state.PreviousEpisodeID == "" {
		return true
	}
	seqOrd := map[string]int{}
	idToOrd := map[string]int{}
	predFirstSuccOrd := map[string]int{}
	var last *big.Int
	ord := -1
	for _, event := range history {
		if last != nil && event.Sequence.Cmp(last) < 0 {
			continue
		}
		if last == nil || event.Sequence.Cmp(last) > 0 {
			ord++
			seqOrd[event.Sequence.String()] = ord
		}
		last = event.Sequence
		if _, exists := idToOrd[event.EpisodeID]; !exists {
			idToOrd[event.EpisodeID] = ord
		}
		if event.starts() && event.PreviousEpisodeID != "" {
			if _, exists := predFirstSuccOrd[event.PreviousEpisodeID]; !exists {
				predFirstSuccOrd[event.PreviousEpisodeID] = ord
			}
		}
	}
	stateOrd, hasStateOrd := seqOrd[state.Sequence.String()]
	if !hasStateOrd {
		return true
	}
	if prevOrd, ok := idToOrd[state.PreviousEpisodeID]; ok {
		return prevOrd < stateOrd && stateOrd == prevOrd+1
	}
	if firstSucc, ok := predFirstSuccOrd[state.PreviousEpisodeID]; ok {
		return firstSucc >= stateOrd
	}
	return true
}
