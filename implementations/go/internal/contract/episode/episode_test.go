package episode

import (
	"math/big"
	"testing"
)

func event(kind, id, reason, action string, sequence int64) Event {
	return Event{Type: kind, Timestamp: "t", ParticipantAddress: "p", EpisodeID: id, TerminalReason: reason, ControlAction: action, Sequence: big.NewInt(sequence)}
}

func TestEventRules(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		event Event
		want  bool
	}{
		"initialized":          {event(initialized, "a", "", initialize, 0), true},
		"running":              {event("episode_running", "a", "", "", 1), true},
		"reset":                {event(reset, "b", "", "reset", 1), true},
		"completed":            {event("episode_completed", "a", "completed", "", 0), true},
		"initialized later":    {event(initialized, "a", "", initialize, 1), false},
		"reset at first":       {event(reset, "a", "", "reset", 0), false},
		"reset without action": {event(reset, "b", "", "", 1), false},
		"unknown type":         {event("episode_paused", "a", "", "", 0), false},
		"negative sequence":    {event("episode_running", "a", "", "", -1), false},
		"no episode":           {event("episode_running", "", "", "", 0), false},
		"wrong reason":         {event("episode_completed", "a", "timed_out", "", 0), false},
	} {
		if got := c.event.Valid(); got != c.want {
			t.Errorf("%s: valid = %v, want %v", name, got, c.want)
		}
	}
}

func TestTerminalEventsNameTheirReason(t *testing.T) {
	t.Parallel()
	for kind, reason := range map[string]string{"episode_completed": "completed", "episode_timed_out": "timed_out", "episode_truncated": "truncated", "episode_interrupted": "interrupted"} {
		if ended := event(kind, "a", reason, "", 0); !ended.Valid() || !ended.Terminal() {
			t.Errorf("%s does not end an episode with %s", kind, reason)
		}
	}
	if event("episode_running", "a", "", "", 0).Terminal() {
		t.Error("a running episode is terminal")
	}
}

func TestStateRules(t *testing.T) {
	t.Parallel()
	first := State{ParticipantAddress: "p", InitializedAt: "t", UpdatedAt: "t", EpisodeID: "a", Status: "running", LastAction: initialize, Sequence: big.NewInt(0)}
	later := State{ParticipantAddress: "p", InitializedAt: "t", UpdatedAt: "t", EpisodeID: "b", PreviousEpisodeID: "a", Status: "running", LastAction: "reset", Sequence: big.NewInt(1)}
	ended := State{ParticipantAddress: "p", InitializedAt: "t", UpdatedAt: "t", EpisodeID: "a", Status: terminated, TerminalReason: "completed", LastAction: initialize, TerminatedAt: "t", Sequence: big.NewInt(0)}
	for name, c := range map[string]struct {
		state  State
		change func(*State)
		want   bool
	}{
		"first":                   {first, func(*State) {}, true},
		"later":                   {later, func(*State) {}, true},
		"ended":                   {ended, func(*State) {}, true},
		"first with previous":     {first, func(s *State) { s.PreviousEpisodeID = "z" }, false},
		"later without previous":  {later, func(s *State) { s.PreviousEpisodeID = "" }, false},
		"later with own previous": {later, func(s *State) { s.PreviousEpisodeID = "b" }, false},
		"later initialized":       {later, func(s *State) { s.LastAction = initialize }, false},
		"unknown status":          {first, func(s *State) { s.Status = "paused" }, false},
		"unknown reason":          {ended, func(s *State) { s.TerminalReason = "other" }, false},
		"unknown action":          {later, func(s *State) { s.LastAction = "other" }, false},
		"negative sequence":       {later, func(s *State) { s.Sequence = big.NewInt(-1) }, false},
		"no update time":          {first, func(s *State) { s.UpdatedAt = "" }, false},
		"ended without reason":    {ended, func(s *State) { s.TerminalReason = "" }, false},
		"ended without time":      {ended, func(s *State) { s.TerminatedAt = "" }, false},
	} {
		c.change(&c.state)
		if got := c.state.Valid(); got != c.want {
			t.Errorf("%s: valid = %v, want %v", name, got, c.want)
		}
	}
}

func TestSequenceAndHeadRules(t *testing.T) {
	t.Parallel()
	first, next := event(initialized, "a", "", initialize, 0), event(reset, "b", "", "reset", 1)
	for name, c := range map[string]struct {
		events []Event
		want   int
	}{
		"valid":         {[]Event{first, next, event("episode_running", "b", "", "", 1)}, 0},
		"backward":      {[]Event{next, first}, 1},
		"without reset": {[]Event{first, event("episode_running", "b", "", "", 1)}, 1},
		"changed ID":    {[]Event{first, event("episode_running", "b", "", "", 0)}, 1},
		"empty":         {nil, 0},
	} {
		if got := CheckSequence(c.events); len(got) != c.want {
			t.Errorf("%s: violations = %v, want %d", name, got, c.want)
		}
	}
	live := State{EpisodeID: "a", Status: "running", Sequence: big.NewInt(0)}
	ended := State{EpisodeID: "a", Status: terminated, TerminalReason: "completed", Sequence: big.NewInt(0)}
	for name, c := range map[string]struct {
		state State
		head  Event
		valid bool
	}{
		"live":         {live, first, true},
		"ended":        {ended, event("episode_completed", "a", "completed", "", 0), true},
		"other":        {live, next, false},
		"ended early":  {ended, first, false},
		"other reason": {ended, event("episode_timed_out", "a", "timed_out", "", 0), false},
		"live at end":  {live, event("episode_completed", "a", "completed", "", 0), false},
	} {
		if got := CheckResult(c.state, []Event{c.head}); (got == "") != c.valid {
			t.Errorf("%s: message = %q, want valid %v", name, got, c.valid)
		}
	}
}

func TestResultNamesThePreviousEpisode(t *testing.T) {
	t.Parallel()
	first, next := event(initialized, "a", "", initialize, 0), event(reset, "b", "", "reset", 1)
	for name, c := range map[string]struct {
		previous string
		history  []Event
		valid    bool
	}{
		"retained":     {"a", []Event{first, next}, true},
		"other":        {"z", []Event{first, next}, false},
		"not retained": {"z", []Event{next}, true},
	} {
		state := State{EpisodeID: "b", PreviousEpisodeID: c.previous, Status: "running", Sequence: big.NewInt(1)}
		if got := CheckResult(state, c.history); (got == "") != c.valid {
			t.Errorf("%s: message = %q, want valid %v", name, got, c.valid)
		}
	}
}
