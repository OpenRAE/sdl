package admission

import "math/big"

const (
	fieldWindow        = "window"
	fieldWindowNumber  = "number"
	fieldWindowSegment = "segment"
	fieldCumulativeUse = "cumulative_use"
)

// resourceBudgetClock is the optional context that names the clock of a policy. A
// budget state that records its window needs it.
type resourceBudgetClock interface {
	ResourceBudgetClock(policyAddress string) string
}

// clockWindow is one window of a clock. A segment numbers its own windows.
type clockWindow struct {
	segment, number *big.Rat
}

// eventWindow reads the window that an event records. It is nil if the event
// records no window.
func eventWindow(event any) *clockWindow {
	segment, ok := number(at(event, fieldWindow, fieldWindowSegment))
	if !ok {
		return nil
	}
	index, ok := number(at(event, fieldWindow, fieldWindowNumber))
	if !ok {
		return nil
	}
	return &clockWindow{segment, index}
}

// after reports whether the window starts after the other window.
func (w *clockWindow) after(other *clockWindow) bool {
	if order := w.segment.Cmp(other.segment); order != 0 {
		return order > 0
	}
	return w.number.Cmp(other.number) > 0
}

// windowKey identifies the window in the history of a clock.
func (w *clockWindow) windowKey() [2]string {
	return [2]string{w.segment.RatString(), w.number.RatString()}
}

// budgetWindows holds the windows of a budget that the history of its clock
// shows.
type budgetWindows struct {
	current *clockWindow
	// occupied holds each window that contains a recorded clock position.
	occupied map[[2]string]bool
	// last holds the last window of each clock segment.
	last map[string]*clockWindow
}

// expired reports whether the clock left the window in the segment of the
// window. A change of segment is a discontinuity and does not prove an expiry.
func (b *budgetWindows) expired(window *clockWindow) bool {
	last := b.last[window.segment.RatString()]
	return last != nil && last.after(window)
}

// snapshotWindows reads the windows of a budget state from the history of its
// clock. It reports false if the state does not record the current window.
func snapshotWindows(snapshot, state any) (*budgetWindows, bool) {
	window := at(state, fieldWindow)
	windows := &budgetWindows{occupied: map[[2]string]bool{}, last: map[string]*clockWindow{}}
	for _, event := range array(at(snapshot, "time_model_state", "clocks", stringAt(window, "clock_address"), "history")) {
		coordinate := coordinateView(at(event, "resulting"))
		segment, ok := number(coordinate[fieldWindowSegment])
		if !ok {
			return nil, false
		}
		index, ok := windowNumber(coordinate["tick"], at(window, "window_ticks"))
		if !ok {
			return nil, false
		}
		windows.current = &clockWindow{segment, index}
		windows.occupied[windows.current.windowKey()] = true
		windows.last[segment.RatString()] = windows.current
	}
	recorded, ok := number(at(window, fieldWindowNumber))
	return windows, ok && windows.current != nil && recorded.Cmp(windows.current.number) == 0
}

// windowNumber gives floor(tick / width). The width is positive, thus the
// Euclidean division of big.Int rounds towards negative infinity.
func windowNumber(tick, width any) (*big.Rat, bool) {
	position, ok := number(tick)
	if !ok {
		return nil, false
	}
	size, ok := number(width)
	if !ok || size.Sign() <= 0 {
		return nil, false
	}
	quotient := new(big.Rat).Quo(position, size)
	return new(big.Rat).SetInt(new(big.Int).Div(quotient.Num(), quotient.Denom())), true
}

// checkWindow checks one transition of a budget that records its window. The
// snapshot is the one after the transition. A budget state without a window
// makes no claim about an expiry.
func (a *resourceAttribution) checkWindow() error {
	if at(a.state, fieldWindow) == nil {
		if at(a.event, fieldWindow) != nil {
			return contextRequired()
		}
		return nil
	}
	id, recorded := stringAt(a.event, "event_id"), eventWindow(a.event)
	if a.clock == "" || recorded == nil || a.retained(id) == nil {
		return contextRequired()
	}
	current := a.ledger.windows[stringAt(a.state, fieldStateRef)].current
	if stringAt(a.state, fieldWindow, "clock_address") != a.clock || stringAt(a.state, "last_event_ref") != id || recorded.windowKey() != current.windowKey() {
		return invalid()
	}
	// A participant requests the declared reservation.
	if a.use.ParticipantAddress != "" && !numericEqual(at(a.event, fieldRequested), at(a.demand(), "reservation")) {
		return invalid()
	}
	if err := a.timeDeclaration(); err != nil {
		return err
	}
	pool, err := resourcePoolIdentity(a.state)
	if err != nil {
		return err
	}
	return a.ledger.provePools(map[string]bool{pool: true})
}

// timeDeclaration checks the time declaration of each execution service that
// draws on the budget state.
func (a *resourceAttribution) timeDeclaration() error {
	digest := at(a.snapshot, "time_model_state", "declaration_digest")
	for _, service := range object(at(a.snapshot, "participant_execution_services")) {
		if set(at(service, "resource_budget_state_refs"))[stringAt(a.state, fieldStateRef)] && !equal(at(service, "time_declaration_digest"), digest) {
			return invalid()
		}
	}
	return nil
}
