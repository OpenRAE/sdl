---
id: API-418
title: "Participant Budget And Usage Contracts"
status: ACTIVE
type: INTERFACE
priority: MUST
created_at: 2026-04-05T01:39:34.343447Z
updated_at: 2026-04-05T01:39:34.343447Z
---

# API-418 — Participant Budget And Usage Contracts

## Statement

The ecosystem shall define plain-data contracts for participant budgets, quotas, usage accounting, and limit-triggered status or outcome reporting.

## Rationale

Primary-source refresh shows that participant budgets and quota consumption need portable reporting surfaces if runs and benchmarks are to remain comparable.

## Traceability

- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-resource-budget-event-v1.json` (participant-resource-budget-event-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-resource-budget-policy-v1.json` (participant-resource-budget-policy-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-resource-budget-state-v1.json` (participant-resource-budget-state-v1 published schema)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-resource-pool-capacity-v1.json` (participant-resource-pool-capacity-v1 published schema)
- IMPLEMENTS → GITHUB_ISSUE `2268` (Check which budget and episode a usage event belongs to)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/admission.go` (validation entry point)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/context.go` (consumer context)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/resource_attribution.go` (budget, pool, operation and predecessor checks)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/resource_attribution_use.go` (participant action and episode checks)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/resource_models.go` (budget, state, event and measurement rules)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/event_model.go` (behavior record rules)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/temporal_history.go` (action attempt rules)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_action_results.go` (action result checks)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_types.go` (behavior record checks)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/base/pyrepr/value.go` (exact non-negative integer rule)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/behavior/behavior.go` (shared behavior record rules)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/behavior/result.go` (shared action result rules)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/behavior/details.go` (shared observation detail rules)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/behavior/interpretation.go` (shared interaction, attribution and outcome rules)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history.go` (participant history checks)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_grounding.go` (outcome grounding checks)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_visibility.go` (visibility checks)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_outcome_results.go` (outcome rule checks)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_decision_exposure.go` (decision exposure checks)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_decision_surface.go` (decision surface checks)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/episode/episode.go` (shared episode rules)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/closure.go` (episode closure checks)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/episode.go` (episode record checks)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/episode_snapshot.go` (episode snapshot checks)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-2268-usage-event-attribution-design.md` (attribution design)
- TESTS → TEST `implementations/go/contract/admission/resource_attribution_test.go` (attribution tests)
- TESTS → TEST `implementations/go/internal/contract/behavior/behavior_test.go` (behavior record tests)
- TESTS → TEST `implementations/go/processor/participant_history_admission_test.go` (admission and processor agreement tests)
- TESTS → TEST `implementations/go/processor/participant_decision_exposure_test.go` (observed result tests)
- TESTS → TEST `implementations/go/processor/participant_history_resources_test.go` (participant history tests)
- TESTS → TEST `implementations/go/internal/base/pyrepr/value_test.go` (exact integer tests)
- TESTS → TEST `implementations/go/internal/contract/episode/episode_test.go` (episode rule tests)
- TESTS → TEST `implementations/tooling/go/internal/verification/secret_exceptions_test.go` (scan boundaries of the architecture record)
