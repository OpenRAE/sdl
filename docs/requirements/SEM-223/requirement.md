---
id: SEM-223
title: "Participant Budget, Quota, And Exhaustion Semantics"
status: DRAFT
type: FUNCTIONAL
priority: MUST
created_at: 2026-04-05T01:39:33.596128Z
updated_at: 2026-04-05T01:39:33.596128Z
---

# SEM-223 — Participant Budget, Quota, And Exhaustion Semantics

## Statement

The ecosystem shall define explicit semantics for participant budgets, quotas, resource consumption, exhaustion, and limit-triggered effects or termination.

## Rationale

Primary-source refresh shows that budgeted interaction is not just metadata; it affects what participants may do and how benchmark outcomes are interpreted.

## Traceability

- DOCUMENTS → SPEC `specs/formal/participant-episode-model/README.md` (Participant episode + budget model formal design (issue #122))
- DOCUMENTS → SPEC `specs/formal/participant-semantics/autonomous-execution.md` (Budget rules, issue #2279)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-2280-budget-ownership-design.md` (budget check design)
- DOCUMENTS → ADR `docs/decisions/adrs/adr-128-runtime-and-backend-trust.md` (Trust in runtimes and backends)
- DOCUMENTS → GITHUB_ISSUE `2280` (Verify budget ownership, reset and visibility rules)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/resource_attribution.go` (budget limit check)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/resource_attribution_use.go` (episode history check)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/resource_ledger.go` (budget record checks)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/resource_models.go` (budget event check)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/binding/participant-resource-budget-event-v1_generated.go` (event binding)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/binding/runtime-snapshot-v1_generated.go` (snapshot binding)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/snapshot_models.go` (snapshot checks)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_budget_visibility.go` (budget view check)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history.go` (history input)
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_visibility.go` (view checks)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/verification/testdata/parity/amended_schemas.go` (snapshot schema digest)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/verification/testdata/parity/publication_comparison.go` (recorded report comparison)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/verification/testdata/parity/retired_names.go` (recorded value replacement)
- TESTS → TEST `implementations/go/contract/admission/resource_attribution_test.go` (shared use tests)
- TESTS → TEST `implementations/go/contract/admission/resource_ledger_test.go` (budget record tests)
- TESTS → TEST `implementations/go/processor/participant_budget_visibility_test.go` (budget view tests)
- TESTS → TEST `implementations/tooling/go/internal/verification/testdata/parity/amended_schemas_test.go` (schema digest tests)
