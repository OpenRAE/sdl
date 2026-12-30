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
		if msg := checkSequenceTerminal(event, seq, terminatedSeq); msg != "" {
			violations = append(violations, Violation{index, msg})
		}
		if msg := checkSequenceStartAction(event, seq, startActionSeq); msg != "" {
			violations = append(violations, Violation{index, msg})
		}
		last = event.Sequence
	}
	return violations
}

func checkSequenceTerminal(event Event, seq string, terminatedSeq map[string]string) string {
	prevReason, already := terminatedSeq[seq]
	switch {
	case event.Terminal() && already && prevReason != event.TerminalReason:
		return "The participant episode history has conflicting terminal reasons."
	case event.Terminal() && already:
		return "The participant episode history has duplicate terminal events."
	case event.Terminal():
		terminatedSeq[seq] = event.TerminalReason
	case already:
		return "The participant episode history cannot continue after a terminal event in the same sequence."
	}
	return ""
}

func checkSequenceStartAction(event Event, seq string, startActionSeq map[string]string) string {
	if event.ControlAction == "" {
		return ""
	}
	if prevAction, exists := startActionSeq[seq]; exists && prevAction != event.ControlAction {
		return "The participant episode history has conflicting start actions in the same sequence."
	}
	startActionSeq[seq] = event.ControlAction
	return ""
}

type lineageIndex struct {
	seqOrd           map[string]int
	seqToID          map[string]string
	allIDToOrd       map[string]int
	predFirstSuccOrd map[string]int
}

func buildLineageIndex(events []Event) lineageIndex {
	idx := lineageIndex{
		seqOrd:           map[string]int{},
		seqToID:          map[string]string{},
		allIDToOrd:       map[string]int{},
		predFirstSuccOrd: map[string]int{},
	}
	var last *big.Int
	ord := -1
	for _, event := range events {
		if last != nil && event.Sequence.Cmp(last) < 0 {
			continue
		}
		seq := event.Sequence.String()
		if last == nil || event.Sequence.Cmp(last) > 0 {
			ord++
			idx.seqOrd[seq] = ord
			idx.seqToID[seq] = event.EpisodeID
		}
		last = event.Sequence
		if _, exists := idx.allIDToOrd[event.EpisodeID]; !exists {
			idx.allIDToOrd[event.EpisodeID] = ord
		}
		if event.starts() && event.PreviousEpisodeID != "" {
			if _, exists := idx.predFirstSuccOrd[event.PreviousEpisodeID]; !exists {
				idx.predFirstSuccOrd[event.PreviousEpisodeID] = ord
			}
		}
	}
	return idx
}

// CheckLineage checks cross-sequence episode identity and predecessor lineage
// rules in linear time, including rejecting reused episode IDs, self or
// conflicting predecessor details, forward predecessor references, and
// predecessors that skip a retained intervening attempt (whether the
// predecessor is known from its own event or from an earlier reset/restart).
func CheckLineage(events []Event) []Violation {
	idx := buildLineageIndex(events)
	violations := []Violation{}
	seenIDToSeq := map[string]*big.Int{}
	seenDetailPrev := map[string]string{}
	predFirstSuccOrd := map[string]int{}
	var last *big.Int
	for index, event := range events {
		if last != nil && event.Sequence.Cmp(last) < 0 {
			continue
		}
		last = event.Sequence
		seq := event.Sequence.String()
		curOrd := idx.seqOrd[seq]
		if prevSeq, reused := seenIDToSeq[event.EpisodeID]; reused && prevSeq.Cmp(event.Sequence) != 0 {
			violations = append(violations, Violation{index, "The participant episode ID was reused across sequence numbers."})
		} else if !reused {
			seenIDToSeq[event.EpisodeID] = event.Sequence
		}
		if firstSucc, knownPred := predFirstSuccOrd[event.EpisodeID]; knownPred && curOrd >= firstSucc {
			violations = append(violations, Violation{index, "The participant episode ID conflicts with an earlier predecessor reference."})
		}
		if event.PreviousEpisodeID != "" && event.starts() {
			violations = append(violations, checkEventPredecessor(index, event, seq, curOrd, idx, seenDetailPrev, predFirstSuccOrd)...)
		}
	}
	return violations
}

func checkEventPredecessor(index int, event Event, seq string, curOrd int, idx lineageIndex, seenDetailPrev map[string]string, predFirstSuccOrd map[string]int) []Violation {
	violations := []Violation{}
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
	if expectedPrev, ok := idx.seqToID[prevSeqNum.String()]; ok && expectedPrev != prevID {
		violations = append(violations, Violation{index, "The participant episode history event previous_episode_id does not match the preceding retained episode."})
	}
	if msg := checkPredecessorOrder(prevID, curOrd, idx.allIDToOrd, predFirstSuccOrd); msg != "" {
		violations = append(violations, Violation{index, msg})
	}
	if _, exists := predFirstSuccOrd[prevID]; !exists {
		predFirstSuccOrd[prevID] = curOrd
	}
	return violations
}

func checkPredecessorOrder(prevID string, curOrd int, allIDToOrd, predFirstSuccOrd map[string]int) string {
	if knownOrd, ok := allIDToOrd[prevID]; ok {
		if knownOrd >= curOrd {
			return "The participant episode history event previous_episode_id conflicts with sequence order."
		}
		if curOrd > knownOrd+1 {
			return "The participant episode history event previous_episode_id skips a retained intervening episode."
		}
		return ""
	}
	if firstSucc, ok := predFirstSuccOrd[prevID]; ok && firstSucc < curOrd {
		return "The participant episode history event previous_episode_id skips a retained intervening episode."
	}
	return ""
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
	idx := buildLineageIndex(history)
	stateOrd, hasStateOrd := idx.seqOrd[state.Sequence.String()]
	if !hasStateOrd {
		return true
	}
	if prevOrd, ok := idx.allIDToOrd[state.PreviousEpisodeID]; ok {
		return prevOrd < stateOrd && stateOrd == prevOrd+1
	}
	if firstSucc, ok := idx.predFirstSuccOrd[state.PreviousEpisodeID]; ok {
		return firstSucc >= stateOrd
	}
	return true
}
