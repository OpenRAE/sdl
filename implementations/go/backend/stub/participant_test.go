package stub_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func TestParticipantLifecycleMatchesPythonReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/participant-lifecycle-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []lifecycleReference
	if json.Unmarshal(raw, &cases) != nil || len(cases) != 6 {
		t.Fatal("fixture")
	}
	producer, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	if json.Unmarshal([]byte(`{"entries":{}}`), &snapshot) != nil {
		t.Fatal("snapshot")
	}
	for _, test := range cases {
		result, err := applyReferenceLifecycle(producer, test.Action, snapshot)

		if err != nil {
			t.Fatal(err)
		}
		checkLifecycleReference(t, result, test)

		snapshot = result.Snapshot
	}
}

func TestParticipantAtomicResetRollsBackCountersAndState(t *testing.T) {
	producer, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	resetter, ok := producer.(backend.CoordinatedParticipantResetRuntime)
	if !ok {
		t.Fatal("atomic reset not implemented")
	}
	var snapshot binding.RuntimeSnapshotV1
	if json.Unmarshal([]byte(`{"entries":{}}`), &snapshot) != nil {
		t.Fatal("fixture")
	}
	initialized, err := producer.Initialize(context.Background(), runtimecontract.EpisodeInitializeRequest{ParticipantAddress: "participant.behavior.a"}, snapshot)
	if err != nil || !initialized.Success {
		t.Fatal(err)
	}
	failed, err := resetter.ResetMany(context.Background(), []runtimecontract.EpisodeResetRequest{{ParticipantAddress: "participant.behavior.a", Reason: "test"}, {ParticipantAddress: "participant.behavior.missing", Reason: "test"}}, initialized.Snapshot)
	if err != nil || failed.Success {
		t.Fatal("partial batch committed", err)
	}
	originalJSON := marshalTest(t, initialized.Snapshot)
	failedJSON := marshalTest(t, failed.Snapshot)
	if string(originalJSON) != string(failedJSON) {
		t.Fatal("snapshot changed on failed batch")
	}
	next, err := producer.Reset(context.Background(), runtimecontract.EpisodeResetRequest{ParticipantAddress: "participant.behavior.a", Reason: "test"}, initialized.Snapshot)
	if err != nil || !next.Success {
		t.Fatal(err)
	}
	raw := marshalTest(t, next.Snapshot)
	var result struct {
		States map[string]struct {
			EpisodeID string `json:"episode_id"`
		} `json:"participant_episode_results"`
	}
	if json.Unmarshal(raw, &result) != nil || result.States["participant.behavior.a"].EpisodeID != "participant.behavior.a-episode-2" {
		t.Fatal("failed batch spent the episode counter")
	}
}

func TestParticipantActionHistoryMatchesPythonReference(t *testing.T) {
	raw, err := os.ReadFile("../../contract/runtime/testdata/participant-binding.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest  binding.ParticipantImplementationManifestV1 `json:"manifest"`
		Selection map[string]any                              `json:"selection"`
	}
	if json.Unmarshal(raw, &fixture) != nil {
		t.Fatal("binding fixture")
	}
	owner, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	selection, err := admission.AdmitFragment(owner, admission.ParticipantImplementationSelection, fixture.Selection, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
	if err != nil {
		t.Fatal(err)
	}
	request, err := runtimecontract.BindParticipantAction(runtimecontract.ParticipantActionInput{ParticipantAddress: "participant.behavior.agent", ActionContractAddress: "participant.action-contract.scan", ObservationBoundaryAddress: "participant.observation-boundary.agent", ActionInstanceID: "action-1", StateTransitionKind: "participant_action_admitted", ImplementationManifest: fixture.Manifest, ImplementationSelection: selection})
	if err != nil {
		t.Fatal(err)
	}
	producer, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	if json.Unmarshal([]byte(`{"entries":{}}`), &snapshot) != nil {
		t.Fatal("snapshot")
	}
	initialized, err := producer.Initialize(context.Background(), runtimecontract.EpisodeInitializeRequest{ParticipantAddress: "participant.behavior.agent"}, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	result, err := producer.AdmitAction(context.Background(), request, initialized.Snapshot)
	if err != nil || !result.Success {
		t.Fatal(result, err)
	}
	raw = marshalTest(t, result.Snapshot)
	var actual map[string]any
	if json.Unmarshal(raw, &actual) != nil {
		t.Fatal("output")
	}
	raw, err = os.ReadFile("testdata/participant-action-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected any
	if json.Unmarshal(raw, &expected) != nil {
		t.Fatal("reference")
	}
	if !cmp.Equal(actual["participant_behavior_history"], expected) {
		t.Fatalf("history differs: %+v", actual["participant_behavior_history"])
	}
}

func applyReferenceLifecycle(producer stub.ParticipantRuntime, action string, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	var result runtimecontract.ApplyResult
	var err error
	switch action {
	case "initialize":
		result, err = producer.Initialize(context.Background(), runtimecontract.EpisodeInitializeRequest{ParticipantAddress: "participant.behavior.agent"}, snapshot)
	case "reset":
		result, err = producer.Reset(context.Background(), runtimecontract.EpisodeResetRequest{ParticipantAddress: "participant.behavior.agent", Reason: "reset by operator"}, snapshot)
	case "restart":
		result, err = producer.Restart(context.Background(), runtimecontract.EpisodeRestartRequest{ParticipantAddress: "participant.behavior.agent", Reason: "restarted by operator"}, snapshot)
	case "terminate":
		result, err = producer.Terminate(context.Background(), runtimecontract.EpisodeTerminateRequest{ParticipantAddress: "participant.behavior.agent", TerminalReason: "completed", Detail: "terminated by operator"}, snapshot)
	}
	return result, err
}

type lifecycleReference struct {
	Action   string   `json:"action"`
	Success  bool     `json:"success"`
	States   any      `json:"states"`
	History  any      `json:"history"`
	Messages []string `json:"messages"`
}

func checkLifecycleReference(t *testing.T, result runtimecontract.ApplyResult, test lifecycleReference) {
	t.Helper()
	if result.Success != test.Success {
		t.Fatal(test.Action, result)
	}
	raw, err := json.Marshal(result.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if json.Unmarshal(raw, &decoded) != nil {
		t.Fatal("output")
	}
	if !cmp.Equal(decoded["participant_episode_results"], test.States) || !cmp.Equal(decoded["participant_episode_history"], test.History) {
		t.Fatalf("%s differs: %s", test.Action, raw)
	}
	messages := []string{}
	for _, finding := range result.Diagnostics {
		messages = append(messages, finding.Message)
	}
	if !cmp.Equal(messages, test.Messages) {
		t.Fatalf("%s messages %v want %v", test.Action, messages, test.Messages)
	}
}

func TestParticipantCorruptStateRefusalDoesNotExposePayload(t *testing.T) {
	producer, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	raw := []byte(`{"entries":{},"participant_episode_results":{"participant.behavior.agent":{"untrusted":"private-state-sentinel"}}}`)
	if json.Unmarshal(raw, &snapshot) != nil {
		t.Fatal("fixture")
	}
	result, err := producer.Reset(context.Background(), runtimecontract.EpisodeResetRequest{ParticipantAddress: "participant.behavior.agent"}, snapshot)
	if err != nil || result.Success || len(result.Diagnostics) != 1 {
		t.Fatal("corrupt state not refused", err)
	}
	if result.Diagnostics[0].Message != "current state is invalid" {
		t.Fatal("unsafe refusal", result.Diagnostics[0].Message)
	}
	if diff := cmp.Diff(marshalTest(t, snapshot), marshalTest(t, result.Snapshot)); diff != "" {
		t.Fatal("refusal changed predecessor", diff)
	}

	// Conflicting episode history with a sentinel in details must also refuse without leaking the sentinel.
	var histSnapshot binding.RuntimeSnapshotV1
	histRaw := []byte(`{"entries":{},"participant_episode_results":{"participant.behavior.agent":{"state_schema_version":"participant-episode-state/v1","participant_address":"participant.behavior.agent","episode_id":"ep-1","previous_episode_id":null,"sequence_number":0,"status":"running","terminal_reason":null,"initialized_at":"2026-04-11T10:00:00Z","updated_at":"2026-04-11T10:00:00Z","terminated_at":null,"last_control_action":"initialize"}},"participant_episode_history":{"participant.behavior.agent":[{"event_type":"episode_initialized","timestamp":"2026-04-11T10:00:00Z","participant_address":"participant.behavior.agent","episode_id":"ep-1","sequence_number":0,"terminal_reason":null,"control_action":"initialize","details":{"secret":"private-event-sentinel"}},{"event_type":"episode_completed","timestamp":"2026-04-11T10:01:00Z","participant_address":"participant.behavior.agent","episode_id":"ep-1","sequence_number":0,"terminal_reason":"completed","control_action":null,"details":{"secret":"private-event-sentinel"}}]}}`)
	if json.Unmarshal(histRaw, &histSnapshot) != nil {
		t.Fatal("hist fixture")
	}
	histRes, err := producer.Reset(context.Background(), runtimecontract.EpisodeResetRequest{ParticipantAddress: "participant.behavior.agent"}, histSnapshot)
	if err != nil || histRes.Success || len(histRes.Diagnostics) != 1 {
		t.Fatalf("conflicting history not refused: %+v %v", histRes, err)
	}
	if strings.Contains(histRes.Diagnostics[0].Message, "private-event-sentinel") {
		t.Fatalf("refusal leaked event detail sentinel: %s", histRes.Diagnostics[0].Message)
	}
}

func TestParticipantEpisodeInitializationIdentity(t *testing.T) {
	producer, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	const addr = "participant.behavior.agent"
	var snapshot binding.RuntimeSnapshotV1
	raw := []byte(`{"entries":{},"participant_episode_history":{"participant.behavior.agent":[{"event_type":"episode_initialized","timestamp":"2026-04-11T10:00:00Z","participant_address":"participant.behavior.agent","episode_id":"ep-0","sequence_number":0,"terminal_reason":null,"control_action":"initialize","details":{}}]}}`)
	if json.Unmarshal(raw, &snapshot) != nil {
		t.Fatal("fixture")
	}
	res, err := producer.Initialize(context.Background(), runtimecontract.EpisodeInitializeRequest{ParticipantAddress: addr}, snapshot)
	if err != nil || res.Success || len(res.Diagnostics) != 1 {
		t.Fatalf("expected refusal when initializing over retained history, got success=%v err=%v diag=%v", res.Success, err, res.Diagnostics)
	}
	if diff := cmp.Diff(marshalTest(t, snapshot), marshalTest(t, res.Snapshot)); diff != "" {
		t.Fatal("refusal mutated snapshot", diff)
	}

	explicit := "ep-explicit-0"
	okRes, err := producer.Initialize(context.Background(), runtimecontract.EpisodeInitializeRequest{ParticipantAddress: addr, EpisodeID: &explicit}, binding.RuntimeSnapshotV1{})
	if err != nil || !okRes.Success {
		t.Fatalf("explicit initialize failed: %v %v", okRes, err)
	}
}

func TestParticipantEpisodeReplacementIdentity(t *testing.T) {
	producer, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const addr = "participant.behavior.agent"
	ep1 := "ep-1"
	ep2 := "ep-2"
	ep3 := "ep-3"

	r0, err := producer.Initialize(ctx, runtimecontract.EpisodeInitializeRequest{ParticipantAddress: addr, EpisodeID: &ep1}, binding.RuntimeSnapshotV1{})
	if err != nil || !r0.Success {
		t.Fatal(r0, err)
	}
	// Terminate first attempt as completed.
	r1, err := producer.Terminate(ctx, runtimecontract.EpisodeTerminateRequest{ParticipantAddress: addr, TerminalReason: "completed", Detail: "done"}, r0.Snapshot)
	if err != nil || !r1.Success {
		t.Fatal(r1, err)
	}
	// Restart with same ID must be refused.
	reuse1, err := producer.Restart(ctx, runtimecontract.EpisodeRestartRequest{ParticipantAddress: addr, EpisodeID: &ep1, Reason: "retry"}, r1.Snapshot)
	if err != nil || reuse1.Success || len(reuse1.Diagnostics) != 1 {
		t.Fatalf("expected refusal reusing ep-1 on restart, got %+v %v", reuse1, err)
	}
	// Restart with fresh ep-2 succeeds.
	r2, err := producer.Restart(ctx, runtimecontract.EpisodeRestartRequest{ParticipantAddress: addr, EpisodeID: &ep2, Reason: "retry"}, r1.Snapshot)
	if err != nil || !r2.Success {
		t.Fatal(r2, err)
	}
	// Reset reusing earlier ep-1 must be refused.
	reuseEarlier, err := producer.Reset(ctx, runtimecontract.EpisodeResetRequest{ParticipantAddress: addr, EpisodeID: &ep1, Reason: "reset"}, r2.Snapshot)
	if err != nil || reuseEarlier.Success || len(reuseEarlier.Diagnostics) != 1 {
		t.Fatalf("expected refusal reusing earlier ep-1 on reset, got %+v %v", reuseEarlier, err)
	}
	// Reset with fresh ep-3 and terminate with timed_out so both earlier (ep-1 completed) and later (ep-3 timed_out) remain distinguishable.
	r3, err := producer.Reset(ctx, runtimecontract.EpisodeResetRequest{ParticipantAddress: addr, EpisodeID: &ep3, Reason: "reset"}, r2.Snapshot)
	if err != nil || !r3.Success {
		t.Fatal(r3, err)
	}
	r4, err := producer.Terminate(ctx, runtimecontract.EpisodeTerminateRequest{ParticipantAddress: addr, TerminalReason: "timed_out", Detail: "budget"}, r3.Snapshot)
	if err != nil || !r4.Success {
		t.Fatal(r4, err)
	}
	// Inspect the returned multi-attempt snapshot directly to verify both earlier (ep-1 completed) and later (ep-3 timed_out) remain distinguishable.
	snapHist, hasSnapHist := r4.Snapshot.ParticipantEpisodeHistory.Value()
	if !hasSnapHist {
		t.Fatal("returned snapshot missing participant_episode_history")
	}
	foundEp1Completed, foundEp3TimedOut := false, false
	for _, ev := range snapHist[addr] {
		evID, _ := ev.EpisodeId.Value()
		evType, _ := ev.EventType.Value()
		evReason, _ := ev.TerminalReason.Value()
		if evID == ep1 && evType == "episode_completed" && string(evReason) == `"completed"` {
			foundEp1Completed = true
		}
		if evID == ep3 && evType == "episode_timed_out" && string(evReason) == `"timed_out"` {
			foundEp3TimedOut = true
		}
	}
	if !foundEp1Completed || !foundEp3TimedOut {
		t.Fatalf("returned multi-attempt snapshot missing distinguishable terminal outcomes: ep1=%v ep3=%v", foundEp1Completed, foundEp3TimedOut)
	}
	// Generated ID after restoring snapshot that already used default counter name must skip occupied ID.
	freshProducer, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	occupied := addr + "-episode-1"
	s0, err := freshProducer.Initialize(ctx, runtimecontract.EpisodeInitializeRequest{ParticipantAddress: addr, EpisodeID: &occupied}, binding.RuntimeSnapshotV1{})
	if err != nil || !s0.Success {
		t.Fatal(s0, err)
	}
	s1, err := freshProducer.Reset(ctx, runtimecontract.EpisodeResetRequest{ParticipantAddress: addr, Reason: "auto"}, s0.Snapshot)
	if err != nil || !s1.Success {
		t.Fatalf("auto-generated reset failed: %+v %v", s1, err)
	}
	results, err := freshProducer.Results(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if results[addr]["episode_id"] == occupied {
		t.Fatalf("generated episode ID collided with occupied ID %q", occupied)
	}
}

func TestParticipantEpisodeTerminalEvidence(t *testing.T) {
	ctx := context.Background()
	const addr = "participant.behavior.agent"
	for _, tc := range []struct {
		name     string
		input    string
		want     string
		wantType string
	}{
		{"completed", "completed", "completed", "episode_completed"},
		{"timed_out", "timed_out", "timed_out", "episode_timed_out"},
		{"truncated", "truncated", "truncated", "episode_truncated"},
		{"interrupted", "interrupted", "interrupted", "episode_interrupted"},
		{"default_interrupted", "", "interrupted", "episode_interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			producer, err := stub.NewParticipantRuntime()
			if err != nil {
				t.Fatal(err)
			}
			r0, err := producer.Initialize(ctx, runtimecontract.EpisodeInitializeRequest{ParticipantAddress: addr}, binding.RuntimeSnapshotV1{})
			if err != nil || !r0.Success {
				t.Fatal(r0, err)
			}
			r1, err := producer.Terminate(ctx, runtimecontract.EpisodeTerminateRequest{ParticipantAddress: addr, TerminalReason: tc.input, Detail: "reason-detail"}, r0.Snapshot)
			if err != nil || !r1.Success {
				t.Fatal(r1, err)
			}
			results, err := producer.Results(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if results[addr]["status"] != "terminated" || results[addr]["terminal_reason"] != tc.want {
				t.Fatalf("got state %v, want terminated/%s", results[addr], tc.want)
			}
			hist, err := producer.History(ctx)
			if err != nil {
				t.Fatal(err)
			}
			last := hist[addr][len(hist[addr])-1]
			if last["event_type"] != tc.wantType || last["terminal_reason"] != tc.want {
				t.Fatalf("got terminal event %v, want %s/%s", last, tc.wantType, tc.want)
			}
		})
	}
}

func TestParticipantPartialSnapshotTransitions(t *testing.T) {
	ctx := context.Background()
	const addr = "participant.behavior.agent"

	// State-only snapshot at seq 1 with previous_episode_id="ep-0" and NO history.
	stateOnlyRaw := []byte(`{"entries":{},"participant_episode_results":{"participant.behavior.agent":{"state_schema_version":"participant-episode-state/v1","participant_address":"participant.behavior.agent","episode_id":"ep-1","previous_episode_id":"ep-0","sequence_number":1,"status":"running","terminal_reason":null,"initialized_at":"2026-04-11T10:00:00Z","updated_at":"2026-04-11T10:00:00Z","terminated_at":null,"last_control_action":"reset"}}}`)
	var stateOnly binding.RuntimeSnapshotV1
	if json.Unmarshal(stateOnlyRaw, &stateOnly) != nil {
		t.Fatal("fixture")
	}
	producer, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	// Reset must be refused because replacing state would discard the only reference to ep-0.
	refused, err := producer.Reset(ctx, runtimecontract.EpisodeResetRequest{ParticipantAddress: addr, Reason: "replace"}, stateOnly)
	if err != nil || refused.Success || len(refused.Diagnostics) != 1 {
		t.Fatalf("expected refusal replacing partial state-only snapshot, got %+v %v", refused, err)
	}
	// Termination preserves ep-1 and previous_episode_id="ep-0", so it succeeds.
	termRes, err := producer.Terminate(ctx, runtimecontract.EpisodeTerminateRequest{ParticipantAddress: addr, TerminalReason: "completed", Detail: "ok"}, stateOnly)
	if err != nil || !termRes.Success {
		t.Fatalf("expected terminate on partial state-only snapshot to succeed, got %+v %v", termRes, err)
	}
	// Restart on the terminated partial snapshot still lacks retained predecessor evidence, so it must be refused.
	refusedRestart, err := producer.Restart(ctx, runtimecontract.EpisodeRestartRequest{ParticipantAddress: addr, Reason: "restart"}, termRes.Snapshot)
	if err != nil || refusedRestart.Success || len(refusedRestart.Diagnostics) != 1 {
		t.Fatalf("expected refusal restarting partial snapshot without predecessor history, got %+v %v", refusedRestart, err)
	}

	// Partial snapshot whose current start event preserves details.previous_episode_id="ep-0" allows replacement.
	preservedRaw := []byte(`{"entries":{},"participant_episode_results":{"participant.behavior.agent":{"state_schema_version":"participant-episode-state/v1","participant_address":"participant.behavior.agent","episode_id":"ep-1","previous_episode_id":"ep-0","sequence_number":1,"status":"running","terminal_reason":null,"initialized_at":"2026-04-11T10:00:00Z","updated_at":"2026-04-11T10:00:00Z","terminated_at":null,"last_control_action":"reset"}},"participant_episode_history":{"participant.behavior.agent":[{"event_type":"episode_reset","timestamp":"2026-04-11T10:00:00Z","participant_address":"participant.behavior.agent","episode_id":"ep-1","sequence_number":1,"terminal_reason":null,"control_action":"reset","details":{"previous_episode_id":"ep-0"}},{"event_type":"episode_running","timestamp":"2026-04-11T10:00:00Z","participant_address":"participant.behavior.agent","episode_id":"ep-1","sequence_number":1,"terminal_reason":null,"control_action":null,"details":{}}]}}`)
	var preserved binding.RuntimeSnapshotV1
	if json.Unmarshal(preservedRaw, &preserved) != nil {
		t.Fatal("fixture")
	}
	okReset, err := producer.Reset(ctx, runtimecontract.EpisodeResetRequest{ParticipantAddress: addr, Reason: "replace"}, preserved)
	if err != nil || !okReset.Success {
		t.Fatalf("expected reset to succeed when start event preserves previous_episode_id, got %+v %v", okReset, err)
	}

	// Malformed retained event (explicit null timestamp) must be rejected by the V1 event schema gate before transition.
	malformedHistRaw := []byte(`{"entries":{},"participant_episode_results":{"participant.behavior.agent":{"state_schema_version":"participant-episode-state/v1","participant_address":"participant.behavior.agent","episode_id":"ep-0","previous_episode_id":null,"sequence_number":0,"status":"running","terminal_reason":null,"initialized_at":"2026-04-11T10:00:00Z","updated_at":"2026-04-11T10:00:00Z","terminated_at":null,"last_control_action":"initialize"}},"participant_episode_history":{"participant.behavior.agent":[{"event_type":"episode_initialized","timestamp":"2026-04-11T10:00:00Z","participant_address":"participant.behavior.agent","episode_id":"ep-0","sequence_number":0,"terminal_reason":null,"control_action":"initialize","details":{}},{"event_type":"episode_running","timestamp":null,"participant_address":"participant.behavior.agent","episode_id":"ep-0","sequence_number":0,"terminal_reason":null,"control_action":null,"details":{}}]}}`)
	var malformedHist binding.RuntimeSnapshotV1
	if json.Unmarshal(malformedHistRaw, &malformedHist) != nil {
		t.Fatal("malformed fixture")
	}
	refusedMalformed, err := producer.Reset(ctx, runtimecontract.EpisodeResetRequest{ParticipantAddress: addr, Reason: "reset"}, malformedHist)
	if err != nil || refusedMalformed.Success || len(refusedMalformed.Diagnostics) != 1 {
		t.Fatalf("expected refusal for malformed retained event (null timestamp), got %+v %v", refusedMalformed, err)
	}
	if diff := cmp.Diff(marshalTest(t, malformedHist), marshalTest(t, refusedMalformed.Snapshot)); diff != "" {
		t.Fatal("refusal mutated malformed snapshot", diff)
	}
}
