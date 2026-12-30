# Shared state and derived context composition

API-410 requires plain-data contracts for shared operational state and for
derived, participant-relevant context. Two published contract families meet it:

- [`participant-shared-state-record-v1`](../../../contracts/schemas/participant-runtime/participant-shared-state-record-v1.json)
  (RUN-307) reports one revision of a shared-state address.
  [`runtime-snapshot-v1`](../../../contracts/schemas/snapshots/runtime-snapshot-v1.json)
  holds the current record for each address in `shared_state_records` and
  historical records in `shared_state_history`.
- [`participant-context-view-v1`](../../../contracts/schemas/control-plane/participant-context-view-v1.json)
  (API-408, SEM-214) carries one participant-local view. It declares its
  source layers, transformation rule, freshness basis, comparability claim,
  evidence, visibility projection, and limitations.

This note derives one view from one published shared-state revision. It then
lists which validator, if any, checks each binding.

## The shared-state revision

The published fixture
[`serialized-service-state-commit.json`](../../../contracts/fixtures/participant-runtime/participant-shared-state-record-v1/valid/serialized-service-state-commit.json)
reports revision `rev8` of `hosts.web01.service.http`. The record belongs to
participant `participants.red.llm` in episode `ep-red-004`, and its
predecessor is `hosts.web01.service.http@rev7`. Its one `read_write` access
read `rev7` and wrote `rev8` in snapshot `snapshots.sim.tick88`, inside atomic
group `joint-13`. The record names `serialize` as its conflict policy,
`projections.shared-state.default.v1` as its visibility basis, and
`redaction.shared-state.v1` as its redaction policy.

## A view derived from that revision

<!-- api-410-composition-view:start -->
```json
{
  "view_id": "views.context.participants.red.llm.service-posture.tick88",
  "participant_address": "participants.red.llm",
  "episode_id": "ep-red-004",
  "generated_at": "2026-05-26T10:50:02Z",
  "source_snapshot_ref": "snapshots.sim.tick88",
  "view_ref": "views.context.service-posture.v1",
  "meaning_ref": "semantics.context.service-posture.v1",
  "participant_scope": "participant_local",
  "audience_scope": "participant_visible",
  "observation_point": "sim.tick.88",
  "derived_from_refs": ["snapshots.sim.tick88", "hosts.web01.service.http@rev8", "obs-red-87"],
  "source_layers": [
    {
      "source_id": "shared-state-snapshot",
      "source_layer": "source_snapshot",
      "ref": "snapshots.sim.tick88",
      "temporal_relation": "same_observation_point",
      "observation_point": "sim.tick.88",
      "evidence_refs": ["evidence.sim.tick88.state"],
      "provenance_refs": ["provenance.backend_realized"]
    },
    {
      "source_id": "observation-red-87",
      "source_layer": "participant_observation",
      "ref": "obs-red-87",
      "temporal_relation": "bounded_staleness",
      "observation_point": "sim.tick.87",
      "freshness_basis_ref": "freshness.one-tick.v1",
      "evidence_refs": ["obs-red-87"],
      "provenance_refs": ["provenance.backend_realized"]
    }
  ],
  "transformation": {
    "transformation_rule_ref": "rules.context.service-posture.v1",
    "description": "Summarize the committed service configuration with the participant's last observation",
    "input_source_ids": ["shared-state-snapshot", "observation-red-87"],
    "output_semantics_ref": "semantics.context.service-posture.v1"
  },
  "comparability": {
    "comparability_class": "portable_with_disclosed_weakening",
    "comparison_basis_ref": "comparability.service-posture.same-rule-and-projection.v1",
    "backend_disclosure_refs": ["backend-disclosures.tick-serialized-writes.v1"],
    "limitations": ["Comparable only for backends that serialize shared-state writes per simulation tick"]
  },
  "evidence_refs": ["evidence.sim.tick88.state", "obs-red-87"],
  "provenance_refs": ["provenance.backend_realized"],
  "semantic_limitations": ["The observation input can lag the committed revision by one tick"],
  "derivation_basis_ref": "rules.context.service-posture.v1",
  "payload_ref": "evidence.context.red.service-posture.tick88",
  "visibility_projection_ref": "projections.shared-state.default.v1",
  "marking_definition_refs": ["markings.internal.v1"],
  "redaction_policy_ref": "redaction.shared-state.v1"
}
```
<!-- api-410-composition-view:end -->

- Scope: the view is participant-local. It names the same participant and
  episode as the record.
- Derivation: the `source_snapshot` layer cites the snapshot that holds the
  revision, and `derived_from_refs` names the exact revision. No
  `source_layer` value names a shared-state record directly.
- Freshness: the snapshot layer applies at the view's observation point,
  `sim.tick.88`, which is the record's logical order. The observation from
  `sim.tick.87` is `bounded_staleness` and names its freshness basis.
- Visibility and evidence: the view applies the record's visibility basis and
  redaction policy, keeps its marking, and cites its evidence.
- Limitations: the view discloses weakened comparability with a backend
  disclosure, and its semantic limitation states the one-tick lag.

An ACT-604
[`participant-information-state-record-v1`](../../../contracts/schemas/participant-runtime/participant-information-state-record-v1.json)
record can cite both carriers as sources: the shared-state record with relation
`shared_state_projection` and the view with relation `derived`.
`admission.InformationStateContext` then requires both sources to
resolve to the record's participant, episode, visibility projection, and
redaction policy. The shared-state record must also fall inside the record's
sequence cut. Each cited ref must name the record it resolves to: a shared-state
ref names the record's `event_id` or `state_address`, and a view ref names its
`view_id` or `view_ref`.

The host supplies the source documents and their trusted coordinates.
The coordinates must agree with the information state on the audience reference,
policy revisions, participant, episode, projection, redaction policy and state cut.
The sequence limit applies to the shared record. The view has no sequence number.

[The composition tests](../../../implementations/go/contract/admission/shared_state_context_test.go)
pass the JSON above to `admission.Validator.Validate`.
They also supply both documents to the information-state validator at sequence 18.
A record at sequence 19 fails. The tests compare the revision citation and
predecessor separately.

## Where each binding is checked

Direct admission of a context view does not establish registry membership.
The public `conformance.Checker.CheckContract` registry includes shared-state records but excludes context views.
`contract/runtime.CheckSnapshotResults` requires prior bounded schema validation.
It checks shared-state findings. Snapshot conformance adds concurrency checks.

| Binding | Checked by |
| --- | --- |
| A record has a revision or digest. Each access carries the revision markers its kind needs. | The published schema through `CheckPortable` and `Validate` |
| A record matches its snapshot key, and each access names the record's address. Behavior and joint-action state references name known addresses. | The shared-state and concurrency rules in `implementations/go/internal/contract/runtimestate` |
| Without an unsupported disclosure, the joint-action conflict class must match the overlapping reads and writes. | `admission.JointActionConflict` in the joint-action model and the snapshot concurrency validator |
| View source ids are unique, transformation inputs name declared layers, and layer refs appear in `derived_from_refs` or `source_snapshot_ref`. | `contextSourceBindings` in Go admission |
| A layer with bounded staleness names its freshness basis. Weakened comparability names a backend disclosure. A participant-visible archival source needs a view rule and a redaction policy. | The published schema and the admission rules `contextMediated` and `contextPayload` |
| Shared-state and view sources agree with one information state. | `Validate` with a host-supplied `admission.InformationStateContext` |

With `unsupported_disclosure` set to `true`, the class can differ.
An exact concurrency claim then fails. For policies other than `unsupported`,
the class cannot be `none` if the accesses conflict.

The SDL participant history processor retains shared-state references.
Control-context admission checks a participant-visible view against the decision
surface, its markings and the bound transformation. These checks are separate
from the information-state source checks.

## Limits

- SDL checks the supplied documents. One snapshot cannot show whether a
  previous snapshot had different history.
- The view has no shared-state source layer. The example uses a
  `source_snapshot` layer and an untyped `address@revision` citation in
  `derived_from_refs`. The schema defines no grammar for this citation.
  Admission does not resolve the citation or `source_snapshot_ref` against
  recorded revisions.
- No validator compares a view's `observation_point`, `marking_definition_refs`,
  or `evidence_refs` with the `logical_order_ref`, `marking_definition_refs`, or
  `evidence_refs` of the shared-state record it derives from. Only the test
  checks that the example agrees.
- Standalone validation of a shared-state record does not compare its accesses
  with the record. The schema and direct admission accept an access to another
  address or a
  `write_revision` that differs from `revision`. Only the snapshot validator
  compares addresses, and no validator compares an access revision with the
  record's `revision`.
- No validator resolves `predecessor_revision_refs` against
  `shared_state_history`.
- The ACT-604 join admits any shared-state revision at or before the cut,
  including a superseded one, and a bare state-address ref that pins no
  revision. The host selects each source document through
  `InformationStateContext.InformationSources`.
- No validator resolves an access's `atomic_group_ref` against the snapshot's
  joint-action records. The concurrency validator checks only the other
  direction: each state reference in a joint-action access set must name
  a known address. A history key with an empty list can establish address
  membership without a recorded revision.
- Admission does not compare the `observation_point` of a
  `same_observation_point` layer with the view's observation point.
- Validation does not establish whether a consumer can compute a view,
  retrieve it or authorize access to it.
