package stub

import (
	"context"
	"encoding/json"
	"maps"
	"math/big"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
	"github.com/OpenRAE/rae/implementations/go/internal/base/timestamp"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/runtimestate"
)

type participant struct {
	*component

	counters map[string]*big.Int
}
type episodeCommand struct {
	action, address string
	episode         *string
	reason, detail  string
}

// NewParticipantRuntime constructs the inert participant lifecycle double.
func NewParticipantRuntime() (ParticipantRuntime, error) { //nolint:ireturn // The declared public API returns the portable role interface.
	return NewParticipantRuntimeWithConfiguration(Configuration{})
}

// NewParticipantRuntimeWithConfiguration injects the participant wall clock.
func NewParticipantRuntimeWithConfiguration(c Configuration) (ParticipantRuntime, error) { //nolint:ireturn // The declared public API returns the portable role interface.
	return &participant{component: newComponent("participant_episode", c.Clock), counters: map[string]*big.Int{}}, nil
}
func (p *participant) Initialize(ctx context.Context, r runtimecontract.EpisodeInitializeRequest, s binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return p.transition(ctx, episodeCommand{action: termInitialize, address: r.ParticipantAddress, episode: r.EpisodeID}, s)
}
func (p *participant) Reset(ctx context.Context, r runtimecontract.EpisodeResetRequest, s binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return p.transition(ctx, episodeCommand{action: termReset, address: r.ParticipantAddress, episode: r.EpisodeID, reason: r.Reason}, s)
}
func (p *participant) Restart(ctx context.Context, r runtimecontract.EpisodeRestartRequest, s binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return p.transition(ctx, episodeCommand{action: termRestart, address: r.ParticipantAddress, episode: r.EpisodeID, reason: r.Reason}, s)
}
func (p *participant) Terminate(ctx context.Context, r runtimecontract.EpisodeTerminateRequest, s binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return p.transition(ctx, episodeCommand{action: termTerminate, address: r.ParticipantAddress, reason: r.TerminalReason, detail: r.Detail}, s)
}
func (p *participant) transition(ctx context.Context, command episodeCommand, previous binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	if err := callReady(ctx); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	snapshot, err := snapshotObject(previous)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	p.mutex.Lock()
	defer p.mutex.Unlock()
	counters := maps.Clone(p.counters)
	success, message, err := p.episodeChange(command, snapshot, counters)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if !success {
		return participantRefusal(previous, command.address, message), nil
	}
	output, err := snapshotResult(snapshot)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	results := map[string]map[string]any{}
	history := map[string][]map[string]any{}
	if copyJSON(snapshot["participant_episode_results"], &results) != nil || copyJSON(snapshot["participant_episode_history"], &history) != nil {
		return runtimecontract.ApplyResult{}, invalid()
	}
	if err := callReady(ctx); err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	p.counters = counters
	p.results = results
	p.history = history
	return runtimecontract.ApplyResult{Success: true, Snapshot: output, ChangedAddresses: []string{command.address}}, nil
}
func participantRefusal(snapshot binding.RuntimeSnapshotV1, address, message string) runtimecontract.ApplyResult {
	if address == "" {
		address = "runtime.participant-runtime"
	}
	return runtimecontract.ApplyResult{Success: false, Snapshot: snapshot, Diagnostics: []diagnostic.Diagnostic{{Code: "runtime.participant-runtime.rejected", Severity: termError, Domain: termRuntime, Address: address, Message: message}}}
}
func (p *participant) episodeChange(command episodeCommand, snapshot map[string]any, counters map[string]*big.Int) (bool, string, error) {
	address, action := command.address, command.action
	if address == "" {
		return false, "participant_address must be non-empty", nil
	}
	results := table(snapshot, "participant_episode_results")
	history := table(snapshot, "participant_episode_history")
	current := object(results, address)
	existingHistory := array(history[address])
	if message := episodePrecondition(action, address, current, len(existingHistory)); message != "" {
		return false, message, nil
	}
	known, refusal, err := validateIncomingEpisodeLineage(address, current, existingHistory, action == termReset || action == termRestart)
	if err != nil || refusal != "" {
		return false, refusal, err
	}
	now := timestamp.Format(clock.Read(p.clock))
	state, events, refusal, err := deriveEpisodeTransition(command, current, counters, known, now)
	if err != nil || refusal != "" {
		return false, refusal, err
	}
	proposedHistory := events
	if action != termInitialize {
		proposedHistory = append(append([]any(nil), existingHistory...), events...)
	}
	refusal, err = validateProposedEpisodeLineage(address, state, proposedHistory)
	if err != nil || refusal != "" {
		return false, refusal, err
	}
	results[address] = state
	history[address] = proposedHistory
	return true, "", nil
}

func validateIncomingEpisodeLineage(address string, current map[string]any, existingHistory []any, replacing bool) (map[string]string, string, error) {
	currentStateBytes, err := marshalOptionalMap(current)
	if err != nil {
		return nil, "", invalid()
	}
	existingHistoryRaw, err := marshalHistorySlice(existingHistory)
	if err != nil {
		return nil, "", invalid()
	}
	if len(existingHistoryRaw) > 0 && !validEpisodeHistory(existingHistoryRaw) {
		return nil, "retained episode history is invalid", nil
	}
	known, findings := runtimestate.CheckEpisodeLineage(address, currentStateBytes, existingHistoryRaw, replacing)
	if len(findings) > 0 {
		return nil, findings[0].Message, nil
	}
	return known, "", nil
}

func deriveEpisodeTransition(command episodeCommand, current map[string]any, counters map[string]*big.Int, known map[string]string, now string) (map[string]any, []any, string, error) {
	if command.action == termTerminate {
		state, events, err := terminatedEpisode(command, current, now)
		return state, events, "", err
	}
	return runningEpisode(command, current, counters, known, now)
}

func validateProposedEpisodeLineage(address string, state map[string]any, proposedHistory []any) (string, error) {
	if !validEpisode(state) {
		return "", invalid()
	}
	proposedStateBytes, err := json.Marshal(state)
	if err != nil {
		return "", invalid()
	}
	proposedHistoryRaw, err := marshalHistorySlice(proposedHistory)
	if err != nil {
		return "", invalid()
	}
	if _, findings := runtimestate.CheckEpisodeLineage(address, proposedStateBytes, proposedHistoryRaw, false); len(findings) > 0 {
		return findings[0].Message, nil
	}
	return "", nil
}

func marshalOptionalMap(value map[string]any) ([]byte, error) {
	if value == nil {
		return nil, nil
	}
	return json.Marshal(value)
}

func marshalHistorySlice(items []any) ([][]byte, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([][]byte, 0, len(items))
	for _, item := range items {
		raw, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		out = append(out, raw)
	}
	return out, nil
}
func validEpisode(state map[string]any) bool {
	owner, err := schemas()
	if err != nil {
		return false
	}
	raw, err := json.Marshal(state)
	return err == nil && owner.CheckPortable("participant-episode-state-envelope-v1", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}) == nil
}

func validEpisodeHistory(items [][]byte) bool {
	owner, err := schemas()
	if err != nil {
		return false
	}
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	for _, raw := range items {
		if owner.CheckModelFragment("runtime-snapshot-v1", "#/$defs/ParticipantEpisodeHistoryEventModel", raw, limits) != nil {
			return false
		}
	}
	return true
}
func episodeEvent(kind string, state map[string]any, now string) map[string]any {
	return map[string]any{termEventType: kind, termTimestamp: now, termParticipantAddress: state[termParticipantAddress], termEpisodeID: state[termEpisodeID], "sequence_number": state["sequence_number"], termTerminalReason: nil, "control_action": nil, termDetails: map[string]any{}}
}
func (p *participant) Status(ctx context.Context) (map[string]any, error) {
	if err := callReady(ctx); err != nil {
		return nil, err
	}
	p.mutex.Lock()
	defer p.mutex.Unlock()
	running := 0
	for _, state := range p.results {
		if text(state, termStatus) == termRunning {
			running++
		}
	}
	return map[string]any{"participants": len(p.results), termRunning: running}, nil
}

func episodePrecondition(action, address string, current map[string]any, historyLen int) string {
	quoted := pyrepr.Quote(address)
	if action == termInitialize && current != nil {
		return "participant " + quoted + " already has a live episode; use reset or restart"
	}
	if action == termInitialize {
		if historyLen > 0 {
			return "cannot initialize participant " + quoted + ": retained episode history already exists"
		}
		return ""
	}

	if current == nil {
		return "cannot " + action + " participant " + quoted + ": no live episode"
	}
	if !validEpisode(current) {
		return "current state is invalid"
	}
	terminal := text(current, termStatus) == termTerminated
	if action == termReset && terminal {
		return "cannot reset terminated participant " + quoted + "; use restart"
	}
	if action == termRestart && !terminal {
		return "cannot restart non-terminated participant " + quoted + "; use reset"
	}
	if action == termTerminate && terminal {
		return "participant " + quoted + " is already terminated"
	}
	return ""
}
func terminatedEpisode(command episodeCommand, current map[string]any, now string) (map[string]any, []any, error) {
	if command.reason == "" {
		command.reason = "interrupted"
	}
	switch command.reason {
	case "completed", "timed_out", "truncated", "interrupted":
	default:
		return nil, nil, invalid()
	}
	state := maps.Clone(current)
	state[termStatus] = termTerminated
	state[termTerminalReason] = command.reason
	state["terminated_at"] = now
	state[termUpdatedAt] = now
	event := episodeEvent("episode_"+command.reason, state, now)
	event[termTerminalReason] = command.reason
	event[termDetails] = map[string]any{termDetail: command.detail}
	events := []any{event}
	return state, events, nil
}
func runningEpisode(command episodeCommand, current map[string]any, counters map[string]*big.Int, known map[string]string, now string) (map[string]any, []any, string, error) {
	address, action := command.address, command.action
	id, refusal := selectEpisodeID(address, command.episode, counters, known)
	if refusal != "" {
		return nil, nil, refusal, nil
	}
	sequence, predecessor, err := nextEpisodeSequence(current)
	if err != nil {
		return nil, nil, "", err
	}
	state := map[string]any{termStateSchemaVersion: "participant-episode-state/v1", termParticipantAddress: address, termEpisodeID: id, "sequence_number": json.Number(sequence.String()), termStatus: termRunning, termTerminalReason: nil, "initialized_at": now, termUpdatedAt: now, "terminated_at": nil, "last_control_action": action, "previous_episode_id": predecessor}
	eventType := map[string]string{termInitialize: "episode_initialized", termReset: "episode_reset", termRestart: "episode_restarted"}[action]
	event := episodeEvent(eventType, state, now)
	event["control_action"] = action
	if current != nil {
		event[termDetails] = map[string]any{"previous_episode_id": predecessor, "reason": command.reason}
	}
	events := []any{event, episodeEvent("episode_running", state, now)}
	return state, events, "", nil
}

func selectEpisodeID(address string, explicit *string, counters map[string]*big.Int, known map[string]string) (string, string) {
	if explicit != nil && *explicit != "" {
		if _, occupied := known[*explicit]; occupied {
			return "", "episode_id is already used by a retained episode"
		}
		return *explicit, ""
	}
	next := new(big.Int).SetInt64(1)
	if old := counters[address]; old != nil {
		next.Add(old, next)
	}
	for {
		candidate := address + "-episode-" + next.String()
		if _, occupied := known[candidate]; !occupied {
			counters[address] = next
			return candidate, ""
		}
		next = new(big.Int).Add(next, big.NewInt(1))
	}
}

func nextEpisodeSequence(current map[string]any) (*big.Int, any, error) {
	sequence := new(big.Int)
	if current == nil {
		return sequence, nil, nil
	}
	sequenceNumber, typed := current["sequence_number"].(json.Number)
	if !typed {
		return nil, nil, invalid()
	}
	number, ok := new(big.Int).SetString(string(sequenceNumber), 10)
	if !ok {
		return nil, nil, invalid()
	}
	sequence.Add(number, big.NewInt(1))
	return sequence, current[termEpisodeID], nil
}
