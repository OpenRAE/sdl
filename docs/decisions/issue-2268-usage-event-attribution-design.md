# Budget event attribution

This design covers [API-418](../requirements/API-418/requirement.md) and issue #2268.
The [contract admission package](../develop/go-architecture.md) checks one V1 event against records from one run.
The budget owner supplies the allowance.
The participant performs the action.
Several participants can use the same allowance.

## Consumer boundary

The consumer calls `admission.Validator.Validate` for `participant-resource-budget-event-v1`.
With a nil context, the result covers only the event.
The portable check also gives no proof of attribution.
For attribution, the consumer supplies a `ResourceBudgetContext`.

```go
type ResourceBudgetContext interface {
    ResourceBudgetPolicy() []byte
    RuntimeSnapshot() []byte
    ResourceBudgetUse() ResourceBudgetUse
}

type ResourceBudgetUse struct {
    OperationID, ParticipantAddress, EpisodeID, ActionInstanceID string
    Refused bool
}
```

The consumer selects the policy, snapshot and expected identities independently of the event.
Another non-nil context cannot establish attribution.

The operation is mandatory.
Participant use requires the participant address, episode ID and action instance ID together.
An operation without participant use omits all three.
That result establishes only the budget owner.

`Refused` states that the consumer observed a refused or delayed dispatch.
Such a use has a participant address and an episode ID, but no action instance ID.
It accepts only a `reject` or `throttle` event without measured use, and the snapshot must have no action for the operation.
Without this observation, participant use needs an action.

The validator reports missing evidence when the snapshot binds that operation to an action.
It also does so when a participant owns the budget, unless the event is a reconciliation.
A reconciliation changes the budget and has no action.

```mermaid
flowchart LR
  Producer[Event producer] -->|Untrusted V1 event| Read
  Records[(Consumer records)] -->|Policy and snapshot at the selected point| Consumer[Run owner]
  Consumer -->|Trusted selection and bounded document inputs| Read
  subgraph SDL contract admission
    Read[Check schemas and models] -->|Event, demand, state and allocation| Budget[Check allowance]
    Read -->|Action, measurements and history| Use[Check use]
    Budget -->|Owner, operation, meter and generation| Use
  end
  Use -->|Admitted event or fault| Consumer
  Read -->|Input fault| Consumer
  Budget -->|Missing evidence or conflict| Consumer
```

## Allowance and operation

The validator checks both context documents with the existing input limits and model rules.
The policy address and budget ID select one demand.
The canonical state reference selects the snapshot state.
The demand and state must agree on owner kind, owner reference, pool, limit, reset mode and accounting mode.

The event must match all corresponding fields.
Resource kind, unit and meter profile must agree across the records.
The comparison includes all fields of a private resource kind.

The state determines the canonical pool identity.
The pool allocation must name the same policy, budget and state.
The event execution generation must equal the state and allocation generations.
The same check applies to each execution service that lists this state.

The service must name the same policy address.
The observed generation can lag.
The service policy digest also covers the time model, so it is not compared with the budget policy digest.

The event operation must match the selected operation.
A retained copy with the same event ID must agree with the event.

The history is available when the snapshot retains an event for the budget state.
The retained events cannot contain a cycle of predecessors.

The predecessor of a commit or a release is its reservation.
The reservation must match the operation, generation, requested amount, owner, pool, resource, unit and meter.
If the history retains the reservation, the event must name it.
If the history is available but does not retain a reservation for the event, the link is unverified.
The measured amount cannot exceed the reservation.

The predecessor of another transition is the previous event of the budget.
It can belong to another operation or an earlier generation.
The first transition has no retained predecessor.
An absent record is a fault only if the history has another event without a retained predecessor.
In that case, the link is unverified.

Without history, the check covers attribution only.

Other operations can share a budget.
The last event in the state need not be the selected event.

## Participant and episode

In the behavior history, each record must agree with its participant key and its result.
All records and results of the action must give the same participant, episode, action instance and action contract.
This rule also applies to a record that does not name the operation.
If a record omits its action contract, the action is not established.

A participant owner must match that participant.
A tenant, shared service or fleet keeps its own owner reference across an episode reset.

An execution attempt can bind the operation through `operation_ref`.
A result can bind it through `resource_measurements`.
An action has one attempt, and that attempt cannot name another operation.
The `internal/contract/behavior` package owns each rule for one record or one action that needs no compiled scenario.
These rules cover the action result, interaction, details, attribution, outcome and temporal context of a record.
Admission and the processor use the same rules.

The processor owns the rules that compare several actions or need a compiled scenario.
These rules cover joint order, compiled contracts and visibility.
A test gives the same histories to admission and to the processor, and both must give the same result.

A commit requires an ended action. An action can end in two ways:

- A completed action has an attempt, one state transition and one terminal observation with the same state digest.
- An indeterminate action has an attempt and one `orphaned_action` observation.
  Its effect is unknown, so the history rules do not require a state transition or a digest.
  It can still use budget.

An unfinished action can hold a reservation.

Without the attempt, the action is not established.

Every record that names the operation must identify the same action.
Two actions for one operation cannot establish participant use.

A result has one measurement for each budget state.
A commit requires a measurement for the state in the selected result.
Each such measurement must match the operation, generation, resource, unit, meter and amount.
The event must contain its evidence references.
The event can contain more references, because one commit covers all measured resources.
Event IDs and free text supply no identity evidence.

The participant episode history at the selected point determines the current episode.
The `internal/contract/episode` package owns the state, event, sequence and result rules.
Admission, the runtime-state checks and the processor use the same rules.
A sequence number must be an integer without a fraction or an exponent.
A new sequence must start with a reset or restart, and each sequence has one episode ID.
If two sequences use the current episode ID, the action does not identify its episode.

An episode result, if present, must agree with the history head.
It must name the previous episode that the history retains.
The execution generation and the episode sequence have separate meanings.
An earlier action needs records from its own episode.

## Window evidence

[SEM-223](../../specs/formal/participant-semantics/autonomous-execution.md#window-rollover) defines when the use of a windowed budget expires.
Two optional members record this fact in the draft contracts:

| Record | Member | Content |
| --- | --- | --- |
| Budget event | `window` | Clock segment and window number of the transition |
| Budget state | `window` | Clock address, `window_ticks` and current window number |

A record without these members stays valid.
Without them, no use expires, and each retained commit that the owner did not clear stays in the total.

An earlier version of this design compared two snapshots and added no member.
That comparison cannot show the window of a commit, so it had to infer each expiry.
The window in the event removes that inference, and one snapshot is sufficient.

```mermaid
flowchart LR
  Store[(Run records)] -->|Snapshot and policy| Consumer[Consumer]
  Producer[Producer] -->|Untrusted event| B
  Consumer -->|Snapshot, policy, clock and expected use| A
  subgraph Admission boundary
    A[Snapshot check] -->|Windows and retained events| B[Event attribution]
    B -->|Bound event and pool| C[Proof of the pool balances]
  end
  A -->|Conflict in the records| Consumer
  B -->|Missing or conflicting evidence| Consumer
  C -->|Admitted event or fault| Consumer
```

The snapshot check needs no context. It refuses these records:

- a budget window that is not the current window of its clock
- a mixture of windowed budgets with and without a recorded window
- an event in a window without a position in the clock history, or in an earlier window than its predecessor
- a last event that a retained event follows
- less use than the retained commits of the current window
- fewer reservations than the open reservations
- use and reservations above the limit.

A commit leaves the total only if the clock history shows a later window in the segment of the commit.
Use that expired before a change of segment thus stays expired.
A reservation stays open until an event settles it or a reconciliation of its operation has a later generation.
A second settlement of a reservation is a conflict for each accounting mode.
So is a second reservation for one operation and generation.

The snapshot does not contain the policy, so attribution compares `window_ticks` with the demand.
The context also supplies `ResourceBudgetClock(policyAddress string) string`, and attribution compares it with the clock of the state.
The additional method leaves the `ResourceBudgetContext` interface unchanged.
The event must be the last event of its budget and must record the current window.

Attribution then proves the balances of each budget in the pool.
The snapshot must retain each event of these budgets, back to `initial:` with the state reference.
The use must equal the commits of the current window, and the reservations must equal the open reservations.
Missing events make the context insufficient. Other balances are a conflict.
A reconciliation with measured use can set a total that no commit shows, so it also makes the context insufficient.

`ResourceBudgetPools` applies the same proof to the pool of each demand.
A refusal can thus depend only on current balances.
`CheckBudgetShortage` gets the clock from the compiled policy.
It compares the clock and accounting terms of each budget that records a window with the compiled model.

A reservation and its release can occur before dispatch, so the snapshot can have no action for the operation.
The consumer then selects the participant, episode and action, and the check compares the owner and the current episode.
The request of a participant must equal the reservation of the demand.
A refusal follows the [rule for a refused dispatch](issue-1524-budget-shortage-design.md#evidence-for-one-decision).
A commit needs its action and measurement for each owner kind.

Each event is checked against the current window when it is the last event of its budget.
A snapshot alone cannot prove that an earlier event recorded the correct window.
The consumer must thus attribute each event of a budget when it occurs.
It must also refuse a later snapshot that changes an attributed event.
The producer also writes the measured amounts and the clock history, so the same responsibility protects them.

Direct attribution binds only the selected policy. `CheckBudgetShortage` binds the policy of each budget.

## Failure and protection

Missing or ambiguous evidence gives `contract-semantic-context-required`.
Conflicting records give `contract-semantic-mismatch`.
Invalid documents retain their existing input checks.
No failure returns an admitted value.

The validator does not log payloads, retrieve references or change counters.
It cannot prove that the consumer selected authentic records or the latest snapshot.
The runtime owns those guarantees and live accounting.

This design uses the [episode rules](adrs/adr-013-participant-episode-lifecycle-boundaries.md)
and the [behavior history rules](adrs/adr-054-participant-runtime-observable-lifecycle.md).
It follows the [proposed budget design](adrs/adr-097-scoped-participant-resource-budgets-and-shared-service-fairness.md).
The existing V1 records supply the links for these checks.

<!-- go-api implementations/go/internal/contract/episode 5d108e277c63776f1b473d8f4bf9e892fb843fb1c80443bac3d87a202d71b8ff -->

<!-- go-api implementations/go/internal/contract/behavior a3a92ad35d2ad3893d32387d00cc2af0f05ae5eaf66aece76539e4942e9699f8 -->
