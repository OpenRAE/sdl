---
id: API-417
title: "Participant Episode And Reset Contracts"
status: ACTIVE
type: INTERFACE
priority: MUST
created_at: 2026-04-05T01:39:34.231481Z
updated_at: 2026-12-30T02:35:00Z
---

# API-417 — Participant Episode And Reset Contracts

## Statement

The ecosystem shall define plain-data contracts for participant episode initialization, reset, completion, truncation, timeout, interruption, and restart observation.

## Rationale

Primary-source refresh shows that episode lifecycle handling needs portable external contracts rather than backend-local conventions.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `311` (Verify the Go episode and reset contracts against API-417)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/participant-episode-history-event-stream-v1.json` (participant-episode-history-event-stream-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/participant-episode-state-envelope-v1.json` (participant-episode-state-envelope-v1 published schema)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/runtime/types.go` (Go episode initialize, reset, restart, and terminate request types)
- IMPLEMENTS → CODE_FILE `implementations/go/backend/roles.go` (ParticipantRuntime and coordinated reset interfaces)
- IMPLEMENTS → CODE_FILE `implementations/go/backend/stub/participant.go` (Stub participant episode transitions and lineage validation)
- IMPLEMENTS → CODE_FILE `implementations/go/backend/stub/participant_reset.go` (Coordinated ResetMany with atomic rollback)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/resource_attribution.go` (Admission resource attribution episode validation cache)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/resource_attribution_use.go` (Admission episode lineage and terminal evidence checks)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/episode/episode.go` (Episode state, event, sequence, and result rules)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/episode.go` (Episode state and event decoding with optional details.previous_episode_id)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/episode_snapshot.go` (Shared CheckEpisodeLineage validator and snapshot findings)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history.go` (Participant behavior history checks using episode grounding)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_grounding.go` (Participant-scoped episode lineage grounding)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_snapshot.go` (Snapshot behavior and episode history reconciliation)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_decision_anchor.go` (V2 decision readiness anchor episode lineage validation)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_decision_surface.go` (V2 decision history episode validation)
- TESTS → TEST `implementations/go/internal/contract/episode/episode_test.go` (Terminal reason, state, sequence, and head rules tests)
- TESTS → TEST `implementations/go/internal/contract/runtimestate/episode_lineage_test.go` (Shared episode lineage, partial snapshot, and terminal conflict tests)
- TESTS → TEST `implementations/go/internal/contract/runtimestate/vectors_test.go` (Recorded episode snapshot vectors including large sequence gaps)
- TESTS → TEST `implementations/go/backend/stub/participant_test.go` (Lifecycle, initialization, replacement, terminal reason, partial snapshot, and redaction tests)
- TESTS → TEST `implementations/go/backend/stub/state_boundaries_test.go` (Coordinated reset lineage rollback and cancellation retry tests)
- TESTS → TEST `implementations/go/processor/participant_history_admission_test.go` (Consumer grounding lineage, four terminal reasons, and admission agreement tests)
- TESTS → TEST `implementations/go/processor/participant_decision_surface_test.go` (V2 decision history conflicting episode rejection test)
- TESTS → TEST `implementations/go/conformance/semantics_test.go` (Snapshot consumer lineage and recorded semantic vector tests)
