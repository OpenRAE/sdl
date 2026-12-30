package runtimestate

import (
	"encoding/json"
	"testing"
)

func mustMarshalJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func makeEpisodeEvent(participant, eventType, episodeID string, seq string, controlAction, terminalReason any, details map[string]any) map[string]any {
	if details == nil {
		details = map[string]any{}
	}
	return map[string]any{
		"event_type":          eventType,
		"timestamp":           "2026-04-11T10:00:00Z",
		"participant_address": participant,
		"episode_id":          episodeID,
		"sequence_number":     json.Number(seq),
		"control_action":      controlAction,
		"terminal_reason":     terminalReason,
		"details":             details,
	}
}

func makeEpisodeState(participant, episodeID string, previous any, seq, status string, terminalReason, terminatedAt any, lastAction string) map[string]any {
	return map[string]any{
		"state_schema_version": "participant-episode-state/v1",
		"participant_address":  participant,
		"episode_id":           episodeID,
		"previous_episode_id":  previous,
		"sequence_number":      json.Number(seq),
		"status":               status,
		"terminal_reason":      terminalReason,
		"initialized_at":       "2026-04-11T10:00:00Z",
		"updated_at":           "2026-04-11T10:01:00Z",
		"terminated_at":        terminatedAt,
		"last_control_action":  lastAction,
	}
}

func TestEpisodeLineageIdentity(t *testing.T) {
	t.Parallel()
	const p1 = "participant.behavior.alpha"
	const p2 = "participant.behavior.beta"

	t.Run("rejects episode ID reused across sequences", func(t *testing.T) {
		doc := map[string]any{
			"participant_episode_results": map[string]any{
				p1: makeEpisodeState(p1, "ep-1", "ep-2", "2", "running", nil, nil, "reset"),
			},
			"participant_episode_history": map[string]any{
				p1: []any{
					makeEpisodeEvent(p1, "episode_initialized", "ep-1", "0", "initialize", nil, nil),
					makeEpisodeEvent(p1, "episode_reset", "ep-2", "1", "reset", nil, map[string]any{"previous_episode_id": "ep-1"}),
					makeEpisodeEvent(p1, "episode_reset", "ep-1", "2", "reset", nil, map[string]any{"previous_episode_id": "ep-2"}),
				},
			},
		}
		snap, err := ParseSnapshot(mustMarshalJSON(t, doc))
		if err != nil {
			t.Fatal(err)
		}
		if findings := snap.EpisodeFindings(); len(findings) == 0 {
			t.Fatal("expected finding for reused episode ID across sequences")
		}
	})

	t.Run("allows same episode ID in distinct participants", func(t *testing.T) {
		doc := map[string]any{
			"participant_episode_results": map[string]any{
				p1: makeEpisodeState(p1, "ep-1", nil, "0", "running", nil, nil, "initialize"),
				p2: makeEpisodeState(p2, "ep-1", nil, "0", "running", nil, nil, "initialize"),
			},
			"participant_episode_history": map[string]any{
				p1: []any{
					makeEpisodeEvent(p1, "episode_initialized", "ep-1", "0", "initialize", nil, nil),
					makeEpisodeEvent(p1, "episode_running", "ep-1", "0", nil, nil, nil),
				},
				p2: []any{
					makeEpisodeEvent(p2, "episode_initialized", "ep-1", "0", "initialize", nil, nil),
					makeEpisodeEvent(p2, "episode_running", "ep-1", "0", nil, nil, nil),
				},
			},
		}
		snap, err := ParseSnapshot(mustMarshalJSON(t, doc))
		if err != nil {
			t.Fatal(err)
		}
		if findings := snap.EpisodeFindings(); len(findings) != 0 {
			t.Fatalf("unexpected findings for independent participants: %v", findings)
		}
	})

	t.Run("rejects foreign participant address in history", func(t *testing.T) {
		doc := map[string]any{
			"participant_episode_history": map[string]any{
				p1: []any{
					makeEpisodeEvent(p2, "episode_initialized", "ep-1", "0", "initialize", nil, nil),
				},
			},
		}
		snap, err := ParseSnapshot(mustMarshalJSON(t, doc))
		if err != nil {
			t.Fatal(err)
		}
		if findings := snap.EpisodeFindings(); len(findings) == 0 {
			t.Fatal("expected finding for foreign participant event")
		}
	})
}

func assertSnapshotHasFindings(t *testing.T, doc map[string]any, reason string) {
	t.Helper()
	snap, err := ParseSnapshot(mustMarshalJSON(t, doc))
	if err != nil {
		t.Fatal(err)
	}
	if findings := snap.EpisodeFindings(); len(findings) == 0 {
		t.Fatalf("expected finding for %s", reason)
	}
}

func assertLineageAndSnapshotReject(t *testing.T, participant string, events []map[string]any, reason string) {
	t.Helper()
	rawEvents := make([][]byte, len(events))
	anyEvents := make([]any, len(events))
	for i, ev := range events {
		rawEvents[i] = mustMarshalJSON(t, ev)
		anyEvents[i] = ev
	}
	if known, findings := CheckEpisodeLineage(participant, nil, rawEvents, false); len(findings) == 0 || known != nil {
		t.Fatalf("expected CheckEpisodeLineage finding for %s, got known=%v findings=%v", reason, known, findings)
	}
	assertSnapshotHasFindings(t, map[string]any{
		"participant_episode_history": map[string]any{participant: anyEvents},
	}, reason)
}

func assertLineageKnown(t *testing.T, known map[string]string, findings []Finding, ids ...string) {
	t.Helper()
	if len(findings) != 0 {
		t.Fatalf("unexpected findings: %v", findings)
	}
	for _, id := range ids {
		if _, ok := known[id]; !ok {
			t.Fatalf("expected %s reserved in known map", id)
		}
	}
}

func TestEpisodeLineageTerminalConflicts(t *testing.T) {
	t.Parallel()
	const p1 = "participant.behavior.alpha"

	for _, tc := range []struct {
		name string
		doc  map[string]any
	}{
		{
			name: "rejects conflicting terminal reasons in same sequence",
			doc: map[string]any{
				"participant_episode_results": map[string]any{
					p1: makeEpisodeState(p1, "ep-1", nil, "0", "terminated", "timed_out", "2026-04-11T10:02:00Z", "initialize"),
				},
				"participant_episode_history": map[string]any{
					p1: []any{
						makeEpisodeEvent(p1, "episode_initialized", "ep-1", "0", "initialize", nil, nil),
						makeEpisodeEvent(p1, "episode_completed", "ep-1", "0", nil, "completed", nil),
						makeEpisodeEvent(p1, "episode_timed_out", "ep-1", "0", nil, "timed_out", nil),
					},
				},
			},
		},
		{
			name: "rejects running after terminal event in same sequence",
			doc: map[string]any{
				"participant_episode_results": map[string]any{
					p1: makeEpisodeState(p1, "ep-1", nil, "0", "running", nil, nil, "initialize"),
				},
				"participant_episode_history": map[string]any{
					p1: []any{
						makeEpisodeEvent(p1, "episode_initialized", "ep-1", "0", "initialize", nil, nil),
						makeEpisodeEvent(p1, "episode_completed", "ep-1", "0", nil, "completed", nil),
						makeEpisodeEvent(p1, "episode_running", "ep-1", "0", nil, nil, nil),
					},
				},
			},
		},
		{
			name: "rejects state last_control_action disagreeing with retained start event",
			doc: map[string]any{
				"participant_episode_results": map[string]any{
					p1: makeEpisodeState(p1, "ep-2", "ep-1", "1", "running", nil, nil, "restart"),
				},
				"participant_episode_history": map[string]any{
					p1: []any{
						makeEpisodeEvent(p1, "episode_initialized", "ep-1", "0", "initialize", nil, nil),
						makeEpisodeEvent(p1, "episode_reset", "ep-2", "1", "reset", nil, map[string]any{"previous_episode_id": "ep-1"}),
						makeEpisodeEvent(p1, "episode_running", "ep-2", "1", nil, nil, nil),
					},
				},
			},
		},
		{
			name: "rejects malformed details previous_episode_id on reset",
			doc: map[string]any{
				"participant_episode_results": map[string]any{
					p1: makeEpisodeState(p1, "ep-2", "ep-1", "1", "running", nil, nil, "reset"),
				},
				"participant_episode_history": map[string]any{
					p1: []any{
						makeEpisodeEvent(p1, "episode_initialized", "ep-1", "0", "initialize", nil, nil),
						makeEpisodeEvent(p1, "episode_reset", "ep-2", "1", "reset", nil, map[string]any{"previous_episode_id": ""}),
						makeEpisodeEvent(p1, "episode_running", "ep-2", "1", nil, nil, nil),
					},
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertSnapshotHasFindings(t, tc.doc, tc.name)
		})
	}

	t.Run("state-only termination does not fabricate history terminal evidence", func(t *testing.T) {
		state := mustMarshalJSON(t, makeEpisodeState(p1, "ep-1", nil, "0", "terminated", "completed", "2026-04-11T10:02:00Z", "initialize"))
		known, findings := CheckEpisodeLineage(p1, state, nil, false)
		assertLineageKnown(t, known, findings, "ep-1")
		if known["ep-1"] != "" {
			t.Fatalf("expected empty history-backed terminal reason, got %q", known["ep-1"])
		}
	})

	t.Run("rejects conflicting previous_episode_id details in same sequence", func(t *testing.T) {
		assertLineageAndSnapshotReject(t, p1, []map[string]any{
			makeEpisodeEvent(p1, "episode_reset", "ep-1", "1", "reset", nil, map[string]any{"previous_episode_id": "ep-0"}),
			makeEpisodeEvent(p1, "episode_reset", "ep-1", "1", "reset", nil, map[string]any{"previous_episode_id": "other-predecessor"}),
		}, "conflicting previous_episode_id details in same sequence")
	})

	t.Run("rejects earlier event naming a later retained episode as predecessor", func(t *testing.T) {
		assertLineageAndSnapshotReject(t, p1, []map[string]any{
			makeEpisodeEvent(p1, "episode_reset", "ep-1", "1", "reset", nil, map[string]any{"previous_episode_id": "future"}),
			makeEpisodeEvent(p1, "episode_reset", "future", "2", "reset", nil, map[string]any{"previous_episode_id": "ep-1"}),
		}, "forward predecessor reference")
	})

	t.Run("rejects predecessor skipping a retained intervening attempt across a sequence gap", func(t *testing.T) {
		checkSkippedInterveningPredecessor(t, p1)
	})

	t.Run("rejects predecessor known only via earlier reset detail when intervening attempt exists", func(t *testing.T) {
		checkAbsentInterveningPredecessor(t, p1)
	})
}

func checkSkippedInterveningPredecessor(t *testing.T, p1 string) {
	t.Helper()
	stateC := mustMarshalJSON(t, makeEpisodeState(p1, "ep-c", "ep-a", "3", "running", nil, nil, "reset"))
	histWithDetail := [][]byte{
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_initialized", "ep-a", "0", "initialize", nil, nil)),
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-b", "1", "reset", nil, map[string]any{"previous_episode_id": "ep-a"})),
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-c", "3", "reset", nil, map[string]any{"previous_episode_id": "ep-a"})),
	}
	if known, findings := CheckEpisodeLineage(p1, stateC, histWithDetail, true); len(findings) == 0 || known != nil {
		t.Fatalf("expected finding when reset detail and state skip intervening ep-b, got known=%v findings=%v", known, findings)
	}
	histStateOnlyPrev := [][]byte{
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_initialized", "ep-a", "0", "initialize", nil, nil)),
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-b", "1", "reset", nil, nil)),
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-c", "3", "reset", nil, nil)),
	}
	if known, findings := CheckEpisodeLineage(p1, stateC, histStateOnlyPrev, false); len(findings) == 0 || known != nil {
		t.Fatalf("expected finding when state previous_episode_id skips intervening ep-b, got known=%v findings=%v", known, findings)
	}
	assertSnapshotHasFindings(t, map[string]any{
		"participant_episode_results": map[string]any{
			p1: makeEpisodeState(p1, "ep-c", "ep-a", "3", "running", nil, nil, "reset"),
		},
		"participant_episode_history": map[string]any{
			p1: []any{
				makeEpisodeEvent(p1, "episode_initialized", "ep-a", "0", "initialize", nil, nil),
				makeEpisodeEvent(p1, "episode_reset", "ep-b", "1", "reset", nil, nil),
				makeEpisodeEvent(p1, "episode_reset", "ep-c", "3", "reset", nil, map[string]any{"previous_episode_id": "ep-a"}),
			},
		},
	}, "skipped intervening predecessor")
}

func checkAbsentInterveningPredecessor(t *testing.T, p1 string) {
	t.Helper()
	stateC := mustMarshalJSON(t, makeEpisodeState(p1, "ep-c", "ep-a", "3", "running", nil, nil, "reset"))
	histDetail := [][]byte{
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-b", "1", "reset", nil, map[string]any{"previous_episode_id": "ep-a"})),
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-c", "3", "reset", nil, map[string]any{"previous_episode_id": "ep-a"})),
	}
	if known, findings := CheckEpisodeLineage(p1, stateC, histDetail, true); len(findings) == 0 || known != nil {
		t.Fatalf("expected finding when reset detail skips ep-b via absent predecessor ep-a, got known=%v findings=%v", known, findings)
	}
	histStateOnly := [][]byte{
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-b", "1", "reset", nil, map[string]any{"previous_episode_id": "ep-a"})),
		mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-c", "3", "reset", nil, nil)),
	}
	if known, findings := CheckEpisodeLineage(p1, stateC, histStateOnly, false); len(findings) == 0 || known != nil {
		t.Fatalf("expected finding when state previous_episode_id skips ep-b via absent predecessor ep-a, got known=%v findings=%v", known, findings)
	}
}

func TestEpisodeLineagePartialSnapshot(t *testing.T) {
	t.Parallel()
	const p1 = "participant.behavior.alpha"

	stateSeq1 := mustMarshalJSON(t, makeEpisodeState(p1, "ep-1", "ep-0", "1", "running", nil, nil, "reset"))
	stateSeq0 := mustMarshalJSON(t, makeEpisodeState(p1, "ep-0", nil, "0", "running", nil, nil, "initialize"))

	t.Run("reading state-only snapshot at seq 1 succeeds and reserves ep-0 and ep-1", func(t *testing.T) {
		known, findings := CheckEpisodeLineage(p1, stateSeq1, nil, false)
		assertLineageKnown(t, known, findings, "ep-0", "ep-1")
	})

	t.Run("replacing state-only snapshot at seq 1 is refused", func(t *testing.T) {
		if known, findings := CheckEpisodeLineage(p1, stateSeq1, nil, true); len(findings) == 0 || known != nil {
			t.Fatalf("expected refusal replacing partial seq-1 snapshot, got known=%v findings=%v", known, findings)
		}
	})

	t.Run("replacing state-only initial snapshot at seq 0 is allowed", func(t *testing.T) {
		known, findings := CheckEpisodeLineage(p1, stateSeq0, nil, true)
		assertLineageKnown(t, known, findings, "ep-0")
	})

	t.Run("replacing partial snapshot with matching start event details.previous_episode_id is allowed", func(t *testing.T) {
		hist := [][]byte{
			mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-1", "1", "reset", nil, map[string]any{"previous_episode_id": "ep-0"})),
			mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_running", "ep-1", "1", nil, nil, nil)),
		}
		known, findings := CheckEpisodeLineage(p1, stateSeq1, hist, true)
		assertLineageKnown(t, known, findings, "ep-0")
	})

	t.Run("replacing snapshot with retained predecessor event and sequence gap is allowed", func(t *testing.T) {
		stateGap := mustMarshalJSON(t, makeEpisodeState(p1, "ep-big", "ep-0", "9223372036854775809", "running", nil, nil, "reset"))
		hist := [][]byte{
			mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_initialized", "ep-0", "0", "initialize", nil, nil)),
			mustMarshalJSON(t, makeEpisodeEvent(p1, "episode_reset", "ep-big", "9223372036854775809", "reset", nil, nil)),
		}
		known, findings := CheckEpisodeLineage(p1, stateGap, hist, true)
		assertLineageKnown(t, known, findings, "ep-0")
	})
}
