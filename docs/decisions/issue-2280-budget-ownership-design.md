# Budget ownership, reset and visibility checks

This design covers issue #2280 and part of [SEM-223](../../specs/formal/participant-semantics/autonomous-execution.md#budget-consumption-and-exhaustion-sem-223).
The [event attribution design](issue-2268-usage-event-attribution-design.md) covers one selected event.
This design covers the budget records of a complete snapshot, and the budget references that a participant can see.
The budget event contract gets one new field, `cleared_event_refs`.
The published contracts supply the other fields.

```mermaid
flowchart LR
  Runtime[Runtime] -->|Snapshot| Admission
  Author[Scenario author] -->|View rules| Processor
  Runtime -->|Behavior history| Processor
  subgraph SDL
    Admission[Contract admission]
    Processor[Processor]
  end
  Admission -->|Admitted snapshot or fault| Consumer[Consumer]
  Processor -->|Findings| Consumer
```

## Ownership

A snapshot holds each budget balance two times: in the budget state and in the allocation of the pool.
Contract admission compares the two records.

The identity of a pool includes the owner kind and the owner reference.
The budget state gives the identity of its pool.
An allocation in another pool is a mismatch.
Thus a participant budget cannot use the counter of a tenant, a shared service or a fleet.

The allocation and the state must agree on the policy, budget, generation, reservation, current use and cumulative use.
An allocation without a budget state stays valid, because a snapshot can omit the state.
Such an allocation gives no evidence of ownership.

## Reset

A commit event stays in the history after a reset.
The cumulative use of a budget is thus not less than the total of its retained commits, unless its owner cleared the use.
A decrease needs evidence that the owner cleared each missing commit.

A runtime links a commit only to its reservation.
Thus the generation, the action or the predecessor chain cannot always show if a commit came before a reset.
The `cleared_event_refs` field of a `reconcile` event gives this evidence.
It names each commit whose use the reset clears.
An event can only name earlier events, and the links of the events must not contain a cycle.
Thus the name proves that the commit came before the reset.

Each named commit must belong to the budget of the reconciliation and to an earlier generation.
Only one reconciliation can name a commit.
A reconciliation that names a commit starts a generation, so its retained predecessor must have an earlier generation.
A reconciliation that names a commit must have evidence references.
A name of an event that the snapshot does not retain is not a fault.

| Reset field | Named commits that the reset clears |
| --- | --- |
| `run` | None. The use stays for the run. |
| `episode` | The commits of a participant-owned budget, if no action of the current episode names the operation. |
| `time_segment`, `reconciled` | All. |

For an episode reset, the history of the budget owner must be valid and must retain a reset or restart event.
A sequence number alone does not show a reset.
If the snapshot has an episode result for the owner, the result must agree with the history.
A commit that no reconciliation names stays in the total.

The field is optional in the draft event contract, so an event without it stays valid.
A runtime that clears use must name the cleared commits, or admission refuses the snapshot.

An episode reset thus cannot clear the use of a tenant, a shared service or a fleet.

Use of a windowed counter also expires at the end of its window.
The commit and the budget state record their [windows](issue-2268-usage-event-attribution-design.md#window-evidence).
The snapshot check permits the decrease only if these records show that the window of the commit ended.

A snapshot that does not retain the commits gives no evidence of a decrease.
The records do not show the release of a lease or a reservation in the same way, so this check covers cumulative use only.

## Consumption events

Each retained event must agree with its budget state on the policy, budget, owner, pool, resource, unit and meter.
If the snapshot omits the state, the events of the budget must agree with each other.
The checks of the event links do not need the state.
An event of an earlier generation is valid history.
The attribution check adds the selected event to the retained events, and then does the same checks as the snapshot check.

These events are not valid:

- An event with a later generation than its state.
- An event whose retained predecessor has a different budget or a later generation.
- A commit or a release that does not agree with its retained reservation. The operation, generation and requested amount must be equal.
- A commit with a larger amount than its reservation.
- A commit or a release that names no reservation, although the snapshot retains one for its operation.
- A chain of events that contains a cycle.
- A last event of the state with a different budget or an earlier generation.

If the snapshot does not retain a predecessor, the snapshot check does not refuse the event.
The attribution check reports the missing context.

## Backend limit

The policy gives the portable limit, and the `limit` field reports it.
The backend manifest gives the pool capacity.
The `configured_capacity` field reports that capacity separately from the portable limit.
It must equal the capacity of the pool.

The attribution check compares `limit` with the policy.
Thus a backend limit cannot replace the portable limit, and a state cannot hide a smaller capacity.
These records do not prove that a host enforces the capacity.

## Visibility

The history of a participant can name a budget state by its canonical reference.
The processor finds each such reference in the complete text of an observation.
This includes references, evidence, provenance, outcome bindings, diagnostics and descriptions.

The processor reads the view rules and the view transitions of the boundary specification.
The specification must first pass the published boundary model.
It applies each transition in its effective order, if the anchor event is not after the observation.
The processor refuses the reference unless the result is a visible disposition.
In an evidence field, the `evidence_only` disposition is also sufficient.

These conditions give no permission:

- A declaration in `observable_refs` or `evidence_refs` alone.
- An observation with no resolved boundary.
- A boundary specification that the published model refuses.
- A transition of the reference that has no integer order or no anchor in the history.
- A longer text that contains the reference. The processor treats it as a different reference.

A snapshot also records a relation, transitions and a timeline beside the specification.
The runtime supplies them, so the processor does not use them for a budget reference.
The snapshot check cannot show that the runtime recorded the specification correctly.
[ADR-128](adrs/adr-128-runtime-and-backend-trust.md) gives the responsibility for this to the runtime.
The history check with the compiled scenario uses the specification of the author.

The `resource_measurements` field of a result is accounting evidence and is not a participant view.
The processor cannot find a balance in free text that does not contain the reference.

## Faults

Admission refuses the snapshot as a contract model mismatch, without an admitted value.
If the snapshot is the context of a budget event, admission returns `contract-semantic-mismatch`.
The processor returns a history finding that gives the location of the reference.
No fault contains a balance.
The checks change no record, retrieve no reference and write no log.
The checks do not establish that the records are authentic or complete.
