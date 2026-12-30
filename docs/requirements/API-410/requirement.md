---
id: API-410
title: "Shared Operational State And Derived Context Contracts"
status: ACTIVE
type: INTERFACE
priority: SHOULD
wave: 3
created_at: 2026-04-03T06:16:04.699562Z
updated_at: 2026-12-30T00:00:00Z
---

# `API-410` shared operational state and derived context contracts

## Statement

The ecosystem shall define plain-data contracts for shared operational state and derived participant-relevant context views.

## Rationale

Requirement inventory expansion. Shared state and derived context must be portable if they are visible outside a backend.

## Clause verification

- Shared operational state: `participant-shared-state-record-v1` (RUN-307)
  carries these fields:
  - address, scope, kind, and revision or digest
  - predecessor revisions and conflict policy
  - visibility basis, provenance, and evidence
  - read and write accesses with revision markers

  The published schema requires the revision or digest markers.
  `runtime-snapshot-v1` holds current and historical records.
  Snapshot checks reject mismatched addresses and unresolved behavior references.
  Without an unsupported disclosure, the conflict class must match the access sets.
  An unsupported disclosure permits a different class and excludes an exact concurrency claim.
- Derived context: `participant-context-view-v1` (API-408, SEM-214) carries
  these fields:
  - participant-local scope, audience, and observation point
  - source layers with a freshness basis, and the transformation
  - evidence and provenance
  - comparability with backend disclosures, and semantic limitations
  - visibility projection and redaction policy
- Composition: the view in the reference example cites the snapshot that holds
  a shared-state revision. The test checks this example. No validator checks
  the citation in general. An ACT-604 information-state record joins a
  shared-state source and a context-view source only when both conditions are
  true:
  - Identity, relation, participant, episode, visibility projection, and
    redaction policy agree.
  - For a `sequence_prefix` cut, the shared-state sequence number does not exceed `anchor_order`.
- SDL validation: `CheckPortable` checks the record and view separately.
  The information state requires `Validate` with trusted sources.
  Admission compares each source coordinate with the participant, episode,
  audience, projection, redaction policy, policy revisions and state cut.
  The example uses the `observation_only` guarantee.
  The conformance registry includes shared-state records and excludes context views.
- SDL consumers: participant history retains shared-state references.
  Control-context admission checks the view against the decision surface
  and the transformation rule.
- Limits: no validator resolves the references of a view against recorded
  shared-state revisions. The information-state join admits a superseded or
  unpinned shared-state revision. Contract presence does not show that a
  backend can compute a given view. The composition reference note lists each
  limit.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `253` (Reconcile shared-state and derived-context contracts)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-shared-state-record-v1.json` (Shared-state record with revision, predecessor, conflict, visibility, and access fields)
- IMPLEMENTS → SPEC `contracts/schemas/snapshots/runtime-snapshot-v1.json` (Current and historical shared-state records)
- IMPLEMENTS → SPEC `contracts/schemas/control-plane/participant-context-view-v1.json` (Derived context view with source, freshness, comparability, evidence, and limitation fields)
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-information-state-record-v1.json` (Typed shared-state and context-view information-state sources)
- IMPLEMENTS → SPEC `contracts/fixtures/participant-runtime/participant-shared-state-record-v1/valid/serialized-service-state-commit.json` (Published shared-state revision used by the composition example)
- IMPLEMENTS → SPEC `contracts/fixtures/control-plane/participant-context-view-v1/valid/network-posture-context.json` (Published positive context-view fixture)
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/shared.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/contract/runtimestate/concurrency.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_local.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/control_context_record.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/participant_model_bindings.go`
- IMPLEMENTS → CODE_FILE `implementations/go/processor/participant_history_resources.go`
- IMPLEMENTS → SPEC `contracts/schemas/participant-runtime/participant-joint-action-record-v1.json` (Conflict declarations)
- IMPLEMENTS → SPEC `contracts/fixtures/participant-runtime/participant-joint-action-record-v1/valid/serialized-red-blue-shared-state.json` (Serialized read and write conflict)
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/admission.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/runtime/snapshot_results.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/information_context.go`
- IMPLEMENTS → CODE_FILE `implementations/go/contract/admission/information_sources.go`
- DOCUMENTS → SPEC `specs/formal/runtime-contracts/participant-backend-contracts.md` (API-406 and API-408 contract definitions)
- DOCUMENTS → SPEC `specs/formal/participant-semantics/README.md` (SEM-214 and SEM-216 view semantics)
- DOCUMENTS → DOCUMENTATION `docs/explain/reference/shared-state-context-composition.md` (Composition example, binding map, and limits)
- TESTS → TEST `implementations/go/contract/admission/control_context_test.go`
- TESTS → TEST `implementations/go/internal/contract/runtimestate/vectors_test.go`
- TESTS → TEST `implementations/go/contract/admission/participant_local_test.go`
- TESTS → TEST `implementations/go/contract/admission/information_context_test.go`
- TESTS → TEST `implementations/go/contract/admission/information_reference_test.go`
- TESTS → TEST `implementations/go/contract/admission/shared_state_context_test.go`
- TESTS → TEST `implementations/go/conformance/contract_test.go`
