# Autonomous participant execution

This specification defines DSL-437 execution as a composition of existing
participant semantics and the shared time model. It introduces no background
actor, inject, or private clock.

<!-- vale RAES.HeadingCase = NO -->
## ACT-605 baseline behavior profile coverage

ACT-605's declarative baseline and background behavior profiles are the
versioned autonomous participant policies defined below. Ordinary user,
automation, and ambient scenario activity reuse the same participant, action,
observation, shared-time, native-execution, and evidence invariants. ACT-605
adds no separate profile root or actor kind and changes none of the v1, v2, or
v3 policy semantics.

<!-- vale RAES.HeadingCase = YES -->

## V1 authored policy

For behavior specification \(B\), autonomous policy \(P\) contains:

- a non-empty participant set \(A_P \subseteq A_B\);
- an ordered action sequence \(Q_P \subseteq Q_B\);
- observation boundary \(V_P \in V_B\);
- participant implementation reference \(I_P\);
- shared clock \(C_P\), progression policy \(G_P\), and temporal constraints
  \(T_P\);
- finite action-attempt and in-flight bounds;
- failure disposition; and
- evaluation-authority mode and references.

Every participant action and observation in \(P\) must already be admitted by
the participant and parent behavior specification. \(G_P\) and every member of
\(T_P\) use \(C_P\). Exactly one member of \(T_P\) is a cadence constraint.

Cadence starts must be non-negative. For stepped progression, its start and
period must be integer multiples of `step_ticks`; unreachable cadence points
are invalid. Externally paced policies remain valid SDL; reference-runtime
admission rejects them until its transition driver supports them.

Runtime-owned wall pacing drives `real_time` and `dilated`
policies only when the bound clock declares runtime authority. Backend,
system, and external clock authorities are never advanced by the participant
driver. Stepped and event-driven clocks advance only through shared-time
control.

## V2 activity policy

`participant-autonomous-execution/v2` preserves the same participant, action,
observation, implementation, clock, progression, authority, and native
execution boundaries. It replaces v1 cadence/order fields with:

- a non-empty work-window set \(W_P\) and optional pause-window set \(H_P\);
- inclusive positive timing bounds \([d_{min}, d_{max}]\);
- stable keyed candidates \(q_i=(action_i, weight_i, dependencies_i,
  retryClasses_i, maxRetries_i, cooldown_i)\);
- an `agent-policy` stochastic-control reference; and
- positive finite occurrence, attempt, burst, and in-flight bounds.

Every availability reference is a finite shared-time `window` on \(C_P\) that
names the governed behavior specification or every governed participant.
Eligibility at tick \(t\) is:

\[
eligibleTime(P,t) =
  (\exists [s,e) \in W_P : s \le t < e)
  \land
  \neg(\exists [s,e) \in H_P : s \le t < e)
\]

Declaration order is not semantic. For stepped progression, both timing bounds
are integer multiples of `step_ticks`. A drawn tick outside eligibility follows
the authored disposition exactly: `skip` terminates that scheduling path;
`next_opening` performs a finite forward search over declared work windows. It
never clamps, redraws, sleeps on wall time, or consults host calendar state.

## V3 scoped resource policy

`participant-autonomous-execution/v3` preserves all v2 activity semantics and
adds one required `resource_budget`. A policy declares a finite owner table,
one fairness obligation, and a complete typed demand vector containing:

- action-rate (`actions`, windowed counter);
- concurrent-action (`actions`, reservable gauge);
- storage-growth (`bytes`, growth counter);
- inference-token (`tokens`, windowed or cumulative counter);
- image-generation (`images`, windowed or cumulative counter); and
- accelerator (`accelerator_milliseconds`, lease).

Each demand binds exactly one owner, logical pool, unit, accounting mode,
meter profile, limit, reservation quantity, and reset owner. Owner kinds are participant, deployment tenant, shared service, and fleet.

Participant,
deployment-tenant, and shared-service refs resolve to their existing canonical
addresses; a resource owner grants no participant authority or cross-tenant
access. Deployment-tenant ownership must match an authorized execution target,
and shared-service ownership must match both the exact target and an explicit
tenant `uses_shared_service` edge. The optional parent relation is acyclic,
preserves resource kind, unit, accounting mode, and meter, and cannot increase
or overcommit its parent limit.

Two budget ids cannot alias one canonical pool.
Storage growth resets only through evidence-backed reconciliation. The single
participant-owned concurrent-action limit equals `max_in_flight`, so execution
service and budget readback cannot become independent authorities.

V1 and v2 limits compile into the same canonical demand representation with
`legacy_maximum` provenance. They do not acquire v3 capacity, fairness,
isolation, or runtime-accounting requirements.

## Budget consumption and exhaustion (SEM-223)

A quota limits what a participant can consume in a resource domain.
Apply the [episode model](../participant-episode-model/README.md#budget-domain)
and [ADR-097](../../../docs/decisions/adrs/adr-097-scoped-participant-resource-budgets-and-shared-service-fairness.md)
to each demand in the V3 vector.

The policy specifies demand. The backend manifest specifies pool capacity.
The runtime ledger determines availability. Native measurements and their
evidence establish actual use. A capability claim alone proves none of these.

### Scope and observation

Bind the action to its participant, policy, execution generation and applicable
episode. Identify each pool by its reference, owner kind and address, resource
kind, unit, accounting mode and meter profile. Charge shared use across all
policies that draw from that pool. Check each parent limit too.
An owner reference grants no access to another tenant.

Observe the ledger immediately before native work and after each accounting
transition. At the action observation boundary, disclose the remaining quota
or a terminal condition only if the participant view explicitly permits it.
Apply the same rule to errors, diagnostics and evidence. An undisclosed
balance stays hidden even when admission fails.

| Dimension | What the meter records at settlement | What counts against the limit |
| --- | --- | --- |
| Action rate | Actions in the declared window | Committed count in that window |
| Concurrent actions | Actions in flight | Current occupancy until completion or release |
| Storage growth | Bytes of persistent growth | Accumulated growth until verified reclamation |
| Inference tokens | Tokens under the declared tokenizer and input, output or billing basis | Committed count in the window or cumulative total |
| Image generations | Images under the declared meter | Committed count in the window or cumulative total |
| Accelerator | Allocation in accelerator milliseconds | Current use under the lease until release or reconciliation |

Keep steps, turns, scenario time, tokens and tool calls distinct.
Each requires a governed kind, unit, meter and reset basis. A tool call
counts as an action only under an explicit equivalence rule. A host watchdog
cannot measure scenario time. Do not combine counts from incompatible meters.

### Window rollover

For each V3 `windowed_counter`, use the shared clock \(C_P\) of its policy.
The origin is tick zero in the clock segment.
For width `W = window_ticks` and tick `t`, the window number is `k = floor(t / W)`.
Window `k` includes ticks in `[k * W, (k + 1) * W)`.
Neither a microstep nor the passage of host time advances the window.

At the end of the window, committed use in that window expires.
Before the next transition, set `cumulative_use` to zero for that dimension and its pool allocation.
Apply this rule once even if the clock passed several boundaries.

Before a pool bound check, apply the rule to each windowed allocation in that pool.
Use the clock and width of the policy that owns the allocation.

Keep all open reservations in `reserved`.
Charge measured use to the window that contains the commit.
A release removes only the reservation.

Rollover does not change the execution generation or permit settlement across generations.
A change of segment or generation does not prove rollover.
Use that expired before a change of segment stays expired.
Apply the reset rules below at a discontinuity.

Record the segment and window number of each transition in the `window` member of its budget event.
Record the clock address, `window_ticks` and current window number in the `window` member of the budget state.
The clock position is in `time_model_state.clocks` at that address.

A snapshot shows each windowed budget in the current window of its clock.
If one windowed budget records its window, each windowed budget in the snapshot must record it.
The clock history must contain a position in the window of each event.
An increase of the window number in one segment records rollover.
Without these members, the records show no rollover, and no committed use expires.

Retain each event of the budget. The first event has no predecessor or names `initial:` with the state reference.
The use must then equal the retained commits of the current window that the owner did not clear.

The reservations must equal the open reservations of all generations.
A reservation is open until an event settles or reconciles it.
A reconciliation of a reservation names its operation and has a later generation.
No retained event can follow the last event of the budget state.
Apply this check to each budget in the pool, and to each demand that a refusal reads.

The consumer must check each event against the snapshot after its transition.
In later snapshots, the consumer must refuse a change to an event that it checked.
A snapshot alone shows that its records agree. It does not prove that an expiry occurred.

For example, a limit of one action per ten ticks permits one commit at tick 8.
Refuse a request for another action at tick 9.
At tick 10, the same request fits if no reservation or other bound prevents it.

### Reservation and settlement

For each demand, compute `remaining = limit - used - reserved`.
Use `cumulative_use` for counters and `current_use` for gauges and leases.
For a physical pool, subtract the sum of use and reservations across its
allocations from configured capacity.

1. Reserve the complete vector atomically before dispatch. Each requested
   amount must fit its remaining allowance and all applicable pool bounds.
   If any check fails, reserve nothing and skip dispatch. A request can
   exceed a positive balance without exhausting it.
2. Settle each reservation once under the stable operation identity.
   Commit only a complete, bounded measurement vector with matching operation,
   generation, resource, unit, meter and evidence. Each measured amount must
   be at most the amount reserved for that dimension. Remove the reservation,
   charge measured use and return any unused balance. Repeat reservations
   can consume the remaining balance.
3. On failure, cancellation, timeout, stale generation, invalid evidence or
   teardown, release or reconcile the reservation exactly once. Release
   removes the hold without a new charge. Reconcile uncertain use against
   evidence before making that capacity available again.

Append each transition in order with its predecessor, operation, generation,
budget state, owner, pool, quantity, meter, disposition and evidence.
Reject stale, future and cross-generation events. A retry must neither
duplicate a charge nor release another operation's reservation.

For example, a token limit of 100 with 60 committed and 30 reserved leaves 10.
A measured commit of 20 replaces the hold of 30. The next action can request
up to 20 tokens if the pool permits it.

### Exhaustion and reset

A dimension is exhausted when its remaining allowance is zero or less.
A release can restore availability. A negative balance violates the bound.
Use the SEM-211 `resource` precondition and `exhausted` constraint state.
Record the applicable disposition explicitly. A `resource_exhausted` failure
alone cannot end an episode or change workflow state.

Only an explicit SEM-222 terminal transition with evidence linking the
exhausted dimension to the applicable condition can truncate or interrupt
the episode. Keep completion, timeout, truncation and interruption distinct.
A reinforcement learning or game signal requires a closure record that maps
the signal to the terminal reason.

Before advancing generation, drain or reconcile outstanding reservations.
Append the new episode generation and retain prior history. An episode or
segment reset clears only allowances that name that reset owner. Preserve
tenant, shared-service and fleet use.

Record each cleared commit in `cleared_event_refs` of the `reconcile` event
that starts the new generation. Name only commits of that budget from earlier
generations. Give the evidence of the reset. Use that no event names as
cleared stays in the total.

Only the responsible owner can release
a lease or reconcile an outstanding hold. Mark unresolved leases as such.
Storage growth requires evidence of reclamation. Windowed allowances reset
only at their declared clock boundary.

### Shortage policies

A behavior specification with V3 can include `budget_shortage_policy`.
The policy selects a response to a shortage of one dispatch.
It changes no limit, reservation, measured use or result.
Without a policy, the rules above apply without change.
The [section contract](../../sdl/sections.md#budget-shortage-policies) defines its members.

A policy has named definitions. Each definition selects one trigger:

- `on_refusal` applies when admission refuses the vector before invocation.
  It can apply while a balance is positive. A refusal changes no balance.
- `on_exhaustion` applies when a measured commit moves committed use from below the limit to the limit.
  A reservation that holds the last unit does not apply this trigger.
  Gauges and leases have no committed total, so they do not have this trigger.

Each candidate has at most one effective definition.
A selection for the candidate replaces the selection for the autonomous execution or the default.
The replacement is complete. The definitions do not merge.

At one decision point, form the set of all dimensions that block the dispatch, with their ancestors.
Then select one response:

1. For one blocker, use its `single` response. If it has none, refuse.
2. For two or more blockers, use the rule in `sets` with exactly the same members.
3. If no rule has the same members, use `otherwise`.
4. If there is no `otherwise`, refuse.

A rule for a subset never applies. The order of the blockers has no effect.

| Response | Effect |
| --- | --- |
| `refuse` | Stop the dispatch, or new admission of the affected work after exhaustion. The episode stays open. |
| Wait | Delay for a finite number of ticks on the policy clock. At the deadline, apply the final response in `then`. On a stepped clock, the duration is a multiple of the step. |
| Truncation request | Request evaluation of a named truncation condition of the episode policy. The request does not close the episode. |

No response is a success. A response never supplies a failure class.
An invoked action reports its actual SEM-211 result, and `resource_exhausted` only if its contract declares it.
A refused dispatch has no result.

One backend offer must cover the complete selected policy of a specification and its requested evidence contracts.
Do not combine offers. No offer can claim a truncation request, so planning refuses a policy that selects one.

The budget event of the first sorted blocker carries the decision in `shortage`.
It records the policy digest, definition, candidate, trigger, blockers and response, but no balance.
Use `reject` for a final response before invocation, `throttle` for a wait and `commit` for exhaustion.

A check of this event needs the compiled plan, the allowance policy, the snapshot and the observed blockers from the consumer.
It recomputes the response. The event cannot supply its own observation.
A refused dispatch needs an observed refusal. Without one, the check has no result for the event.
The requested amount equals the reservation, and each measured use of the operation cannot exceed its own reservation.

### Rule and test coverage

The table distinguishes checks on individual records from checks across
operations. “None” means no direct check or test was identified for that rule.
The Go tests below use these names for their recorded cases.

- [Admission](../../../implementations/go/contract/admission/) runs
  `TestResourceBudgetModelReferenceVerdicts` for policy, state and event cases.
  Their positive cases use `participant-resource-budget-<type>-v1-reference`.
- The same package runs `TestResourceProfileReferenceVerdicts` for manifest
  cases and `TestResourcePoolLedgerMatchesIndependentPython` for pool cases.
- [Processor](../../../implementations/go/processor/) tests exercise compilation
  and configured support. [Runtime state](../../../implementations/go/internal/contract/runtimestate/)
  uses `TestRecordedVectors` for episode and closure cases.
- `TestResourceLedger` tests in the admission package check the budget records of a complete snapshot.
- [Behavior](../../../implementations/go/internal/contract/behavior/) holds the record rules
  that admission and the processor share. It runs `TestResultRules`.

| Rule | Contract | Go check or gap | Positive test | Negative test |
| --- | --- | --- | --- | --- |
| Demand and owner (EBM-01, EBM-04) | `participantAutonomous.ResourceDemands` | `participantBudget` projects legacy and authored limits | `TestParticipantBudgetKeepsExactLimitsAndOwnerIdentity` | Same test rejects an unresolved owner |
| Owner graph and dimensions (EBM-03, EBM-05) | `participant-resource-budget-policy-v1` | `resourcePolicy`, `resourceQuantity` | Policy reference | `foreign-owner`, `unknown-parent`, `missing-vector`, `bad-unit`, `bad-accounting` |
| Policy conversion (EBM-04) | Flat compiler demands and nested policy demands | None identified for conversion between these representations | None | None |
| Distinct interaction meters (EBM-05) | Governed resource profiles | None for substitution across all five interaction dimensions | None | None |
| Configured pools and isolation (EBM-09) | `backend-manifest-v2` | `resourceCapabilities`, `resourceCrossRange` | `native-complete` | `duplicate-pool`, `cross-range-unpartitioned` |
| Reset profile and aggregate limits (EBM-03, EBM-09) | Manifest and policy | `participantResourceSupportGaps` | `TestResourceSupportChecksChosenResetAgainstPinnedSemantics` | Same test changes reset. `TestResourceSupportAggregatesCompetingPolicyLimits` exceeds capacity |
| Reservation bounds | `participant-resource-budget-state-v1` | `resourceState` checks reserved plus current use against both bounds | State reference | `state-excess-reservation`, `state-excess-usage` |
| Pool consumption | `ParticipantResourcePoolStateModel` | `resourcePoolState` sums reservations and mode-specific use | Each of the six kinds has a `reference` case | Counters reject `allocation-cumulative_use` overflow. Gauges and leases reject `allocation-current_use` overflow |
| Observation and measurement request | `ParticipantActionInput` | `participantTemporalValid` checks the observation point and distinct budget references | `TestParticipantFragmentProfilesAndTemporalJoins` | Same test rejects a different observation point and a duplicate budget reference |
| Measurement requirements | `FlowActionRequest` | `flowActionExecution` and `flowMeasurementRequirement` check identity, reservation bounds and units | `TestFlowActionAdmissionChecksManifestExposureAndExecution` accepts actions for action rate | Same test rejects tokens for action rate |
| Result identity | `behavior.Result` | `Result.Valid` checks budget state references | `TestResultRules` accepts distinct references | Same test rejects empty and duplicate references |
| Settlement record (EBM-08) | `participant-resource-budget-event-v1` | `resourceEvent` checks state reference, disposition, presence of a commit measurement and cleared events | Event reference | `event-foreign-id`, `event-wrong-disposition`, `commit-without-measurement`, `TestResourceEventClearedEvents` |
| Event attribution (EBM-03, EBM-08) | Budget event with its policy, snapshot and selected action | `checkResourceAttribution` checks one event. It covers the budget, pool, operation, predecessor, generation, action and episode | `TestResourceEventSharedUse` accepts shared use by two participants | `TestResourceEventBudgetAttribution`, `TestResourceEventPredecessor`, `TestResourceEventGeneration`, `TestResourceEventEpisodeAttribution` |
| Budget owners and pools (EBM-03, EBM-09) | Budget states and pool allocations of a snapshot | `resourceLedger` checks that each allocation is in the pool of the budget owner and has the balances of its state. An allocation without a state is not checked | `TestResourceLedgerOwners/control` accepts four owners | `TestResourceLedgerOwners/shared-counter-as-participant`, `second-pool`, `allocation-cumulative-use` |
| Use across a reset (EBM-03) | Budget states, retained commits and episode history of a snapshot | `resourceLedger` refuses a loss of committed use without evidence that the owner cleared it. The evidence is the name of the commit in `cleared_event_refs`. The use of a windowed counter also expires if the commit and the budget state record that its window ended | `TestResourceLedgerReset/time_segment/reconciled-named`, `TestResourceLedgerEpisodeReset/control`, `TestResourceLedgerClearedEvents/control` | `TestResourceLedgerReset/episode-shared-service/reconciled-named`, `run/reconciled-named`, `TestResourceLedgerEpisodeReset/current-episode`, `TestResourceLedgerEpisodeReset/running-only`, `TestResourceLedgerClearedEvents/commit-after-reconciliation`, `concurrent-unnamed`, `TestResourceEventClearing/cleared-two-times` |
| Stale and future events (EBM-08) | Retained budget events of a snapshot | `resourceLedger` checks the budget identity, the generation, the event links, the last event and the single settlement of each reservation. The link checks do not need the budget state | `TestResourceLedgerEvents/control` accepts earlier history | `TestResourceLedgerEvents/future`, `backward-link`, `stale-commit`, `other-operation`, `stale-last-event`, `without-state/stale-commit` |
| Backend limit (EBM-09) | `limit` and `configured_capacity` of the budget state | `checkResourceAttribution` compares `limit` with the policy. `resourceLedger` compares `configured_capacity` with the pool | `TestResourceLedgerBackendLimit/control` accepts a disclosed capacity below the policy limit | `TestResourceLedgerBackendLimit/backend-as-portable`, `undisclosed-capacity` |
| Window rollover (EBM-08) | `window` of the budget event and budget state | `resourceLedger` compares the recorded windows with the snapshot clock and the use with the commits of the current window. `checkWindow` compares the width and clock with the policy and proves the balances of the pool. `CheckBudgetShortage` compares each budget that records a window with the compiled model | `TestResourceWindowBoundary` admits the refused attempt after rollover. `TestResourceWindowOpenReservation` settles a reservation from the previous window. `TestBudgetWindowRetry`, `TestBudgetWindowOpenReservation`, `TestBudgetWindowRefusalDemands`, `TestBudgetWindowSharedPool` and `TestBudgetWindowPeerTerms` use the conformance checker | The same tests reject early expiry and a dropped reservation. `TestResourceWindowSnapshot`, `TestResourceWindowEvidence`, `TestResourceWindowRetry`, `TestResourceWindowDiscontinuity`, `TestResourceWindowGenerationHold`, `TestResourceWindowDispatch`, `TestResourceWindowPool` |
| Atomic reserve, measured commit, release and reconcile (EBM-08, EBM-09) | Budget events and pool allocations | None for the complete operation, including interrupted retries and native evidence | None | None |
| Repeated consumption and exhaustion (EBM-06) | Budget state and events | None for successive balances, refusal without mutation or restored availability, except the window rollover check | None | None |
| Order and reset (EBM-03, EBM-08) | Event predecessor and generation, pool state | None for the order of the complete budget history, except the window rollover check. None for preservation across a reset of leases, or of reservations on a budget without a window | None | None |
| Shortage policy (EBM-06) | `budget_shortage_policy` in the authoring input | `checkBudgetShortages` checks selections, dimensions, triggers, clock and truncation condition | `TestShortageAuthorAcceptsCompletePolicies` | `TestShortageAuthorRefusesInvalidPolicies` |
| Joint shortage support (EBM-09) | `budget_shortage_policies` in `backend-manifest-v2` | `shortageOffers` checks each offer. `shortageCapabilityGaps` matches one offer | `TestShortageSupportNeedsOneCompleteOffer` | `TestShortageSupportNeverCombinesOffers`, `TestShortagePlanningMatchesTheCompletePolicy` |
| Shortage decision and failure class (EBM-06, EBM-08) | Budget event with the compiled plan and the consumer's observation | `CheckBudgetShortage` checks one event. It does not check later delivery | `TestShortageEvidenceShowsTheCrossing` | `TestShortageEvidenceNeedsEveryProvenBlocker`, `TestShortageFailureFollowsTheActionContract` |
| Episode history (EBM-02, EBM-08) | Episode state and history | `EpisodeFindings` checks consistency | `episode/large-consistent` | `episode/large-head-mismatch`, `episode/large-backward` |
| Signal mapping (EBM-10) | `participant-episode-closure-record/v1` | `ClosureFindings` checks evidence and terminal correspondence | None identified for a populated record | `family/closure-evidence-empty`, `family/closure-reason-mismatch` |
| Exhaustion as a terminal condition (EBM-06) | Budget event and episode history | None for the causal link to termination | None | None |
| Budget reference visibility (EBM-07) | Observation boundary and participant behavior history | `budgetVisibilityViolations` refuses a budget state reference in an observation unless the authored rules and transitions permit it at that time. A snapshot check uses the copy of the rules in the snapshot, and cannot show that the copy is authentic ([ADR-128](../../../docs/decisions/adrs/adr-128-runtime-and-backend-trust.md)) | `TestParticipantBudgetReferenceNeedsViewRule` and `TestParticipantBudgetReferenceFollowsViewTransition` accept an authored view | The same tests refuse a reference without a view rule. `TestParticipantBudgetSnapshotViewNeedsAuthoredRule` refuses a view that only the snapshot adds. `TestParticipantBudgetSnapshotReplaysAuthoredView` refuses an omitted concealment, an early disclosure and an invalid specification |
| Balance visibility (EBM-07) | Free text in observations, errors and diagnostics | None for a balance in free text without a budget state reference | None | None |

<!-- vale RAES.HeadingCase = NO -->
## Bounded action guarantees (ACT-614)

An action temporal contract opts into `participant-shared-time/v1` through
`shared_time_binding`. Legacy temporal descriptions retain their meaning;
cadence, waiting and cooldown never imply a deadline or continuous dwell.
The binding selects a declared clock and a constraint naming that action.
The selected event must appear in the action's declared event points. An
autonomous policy and its bound actions use the same shared clock.

<!-- vale RAES.HeadingCase = YES -->

- A deadline selects `start`, `end` (completion), `observed`, or `effective`.
  The selected event coordinate must be at or before the inclusive deadline.
  Submission after that bound is rejected before native dispatch. Submission
  before it does not prove completion or effects occurred on time.
- Dwell selects an action precondition, observation boundary and nonempty
  half-open window `[start, end)`. Before dispatch, evidence must cover that
  entire interval continuously with the condition true. Samples, gaps,
  overlapping coverage and intervals crossing a pause are insufficient.
  The boundary must belong to the behavior and each bound participant, and
  match the autonomous policy's observation boundary. Condition support must
  be observable there; condition evidence must be declared there.

Coordinates are ordered by segment, tick, then microstep. Authored bounds are
relative to the current shared-clock segment. Each attempt binds its action,
participant, episode, segment, execution generation and clock-history cut.
Reset/replay creates a new attempt identity and requires new evidence; stale
completions cannot commit into the new generation. Pause stops admission and
does not certify continuous dwell while the clock is frozen.

Compilation hashes the resolved guarantee, clock, time domain and constraint;
dwell also covers its condition and observation declaration. One manifest
execution offer must cover the action/target/implementation combination,
requested limits and all its temporal digests. Unrelated offers cannot be
combined to infer support. Empty, partial and rich support declarations are
valid; insufficiency rejects only the requested pairing.

Runtime assessments are `met`, `missed` or `indeterminate`, separate from
native action status and effects. Missing, mismatched or insufficient proof
cannot produce `met`. An unsatisfied guarantee stops automatic retries; it
does not establish cancellation or rollback. A failed guarantee after a
shared-time advance does not erase that advance or committed native history.
Durable and API readback validate context continuity, clock cuts and evidence
against the assessment. Reference tests establish protocol behavior, not
native application fidelity or continuous-monitoring implementation.

Every proof must match an exact runtime-issued context and its authorized
observation boundary. Duplicate or foreign proofs and unauthorized evidence
references fail protocol validation before history commit. Backend callbacks
receive detached request graphs; they cannot alter the runtime's validation
authority. Manual admission uses compiled temporal requirements, not backend
capability claims, to prevent bypass of the reference temporal driver.

A pre-dispatch rejection records a temporal applicability precondition
`shared-time:<temporal_id>` and `precondition_unsatisfied`; it reports no
native effects. Its assessment explicitly records `not_dispatched`.

The reference execution path supports these bindings through autonomous
v1/v2/v3 policies. It rejects unbound manual execution at runtime admission;
this is not an SDL restriction or a required backend architecture.

## Non-evaluated authority invariant

When `evaluation_authority.mode = none`:

\[
\forall a \in A_P : role(a) = green
\]

and \(B\) has no outcome-interpretation or authority-scope refs, no objective
names \(a\) as its actor.
The authority record has no objective, proof,
score, or receipt refs. This is a semantic rejection condition, not guidance.

## Deterministic selection

For the v1 `ordered_cycle` strategy, scheduler state for participant \(a\) is:

\[
S_{P,a} = (digest(P,T), episode, segment, nextTick, nextAction, attempted, succeeded, failed, state)
\]

At a due tick, the selected action is:

\[
Q_P[attempted \bmod |Q_P|]
\]

The scheduler makes no random draw. A stochastic participant implementation is
run apparatus and must use the existing random-stream control and experiment
apparatus contracts; it does not change this selection relation.
The digest covers the resolved clock, time domain, progression policy, and
temporal constraints, not only their addresses.

For v2, let \(E(S,t)\) be candidate ids whose dependencies are present in the
typed completed-candidate set and whose cooldown is not later than \(t\).
Candidate ids are sorted canonically before compilation. With exact positive
integer weights and an addressed bounded draw:

\[
r \in [0,\sum_{i \in E} weight_i - 1]
\]

the selected candidate is the first canonical prefix interval containing
\(r\). Dependency filtering precedes the draw. An empty set follows the
authored `complete` or `wait` disposition and never falls back to all
candidates. Timing, selection, and burst-size draws use the immutable
`blake3-xof-participant-v1` profile and the closed address:

\[
(namespace, policyAddress, participantAddress, segment,
 occurrenceOrdinal, purpose, localCoordinate)
\]

Retries retain the occurrence ordinal, selected candidate, timing tick, and
selection draw. Retry number, worker identity, call order, wall time, and
backend availability are not stream coordinates. Activity draws are within-run
policy execution and are separate from scenario-family variation and trial
compilation.

## Execution and evidence

Compilation derives an exact relation

\[
R_P \subseteq Q_P \times Targets \times Implementations
\]

from each action contract's effect and precondition support references. A
backend execution binding must cover each required tuple in \(R_P\). Declaring
all actions and all targets separately does not establish the Cartesian
product and is insufficient for admission.

An action may commit only in this order:

1. resolve the run-selected participant implementation;
2. require its manifest reference to equal \(I_P\);
3. bind the participant, action, observation boundary, and every temporal
   constraint;
4. invoke the backend-native participant action;
5. require a typed native outcome distinct from control-operation success;
6. append action, state-transition, and observation events; and
7. update typed scheduler readback.

V3 inserts an atomic reservation of the complete resource vector before step
4. Physical capacity is owned by one canonical pool ledger shared across
policies. An exactly-once commit occurs only after the native result supplies
the complete matching operation, generation, resource, unit and meter
measurement vector with evidence. Protocol failure or an absent or untrusted vector releases or rolls back the reservation.

If any dimension or ancestor pool cannot reserve, no dimension reserves and
the native action is not invoked. Stable action identity makes reservation and
settlement idempotent. Every throttle, reservation, commit, release, or reset
reconciliation is a typed, generation-fenced event; metadata and log text are
not authoritative accounting.

The scheduler applies these checks to every participant-runtime implementation,
not only implementations derived from the reference base class. A result is
invalid when it has the wrong type, is absent or non-terminal, or is bound to
another episode. It is also invalid when it reports an observation point outside
the bound temporal contexts or lacks the matching terminal history event.

The scheduler commits neither the native snapshot nor the portable behavior history
of an invalid result. The failed attempt is recorded only in scheduler
accounting so the same action instance cannot be replayed. If native execution
reports a valid terminal failure, no successful behavior history is fabricated.

The current action must append exactly the ordered attempted, transition, and terminal observation events.
The attempted event's actor provenance must
match the selected participant implementation.
`stop` marks the scheduler failed; `continue` advances the bounded attempt
counter and cadence.

Every autonomous action request carries the resolved native target addresses,
execution-service scope, and execution generation. The runtime checks that the
service is running, ready, accepting work, and still at that generation before
calling the native adapter. It checks the generation again on the returned
snapshot before committing history. A stale work item or completion is
rejected without committing native state.

When at least two participants are due and the admitted policy and backend
limits permit it, native calls execute concurrently against one immutable
predecessor. Results commit one at a time. For every changed portable map
entry, the commit requires the current value to equal either the predecessor or the incoming value.
Otherwise it reports a concurrent-commit conflict.
Scheduler attempt/in-flight counters are reserved before dispatch and settled
after each serialized commit.

For v2, a retry is admitted only when two conditions hold.
The typed terminal failure class is in the selected candidate's declared retry set.
The per-occurrence retry and
global attempt bounds both remain. Each retry has a distinct attempt id and
names its predecessor. Protocol-invalid or indeterminate work is not retried.

A terminal occurrence updates dependency completion and cooldown state before
the next selection. A burst performs at most `max_burst_size` serialized
occurrences at one due tick; each remains a distinct occurrence and action
attempt.

Every committed v2 behavior-history event carries safe occurrence provenance:

- policy and profile;
- occurrence and attempt identity;
- predecessor and dependency ids;
- candidate, timing tick and disposition, and burst position;
- terminal outcome; and
- the safe control, profile and address identity.

It never carries root entropy,
derived keys, raw blocks, or backend-private objects.

## Invocation tool actions

`participant-invocation-tool-actions/v1` composes participant tool actions
with one active autonomous invocation \(o\). The invocation keeps the ordered
three-event rule above. A tool action \(c\) is a distinct action of the same
participant with its own identity, admission and typed outcome.

Compilation derives, for policy \(P\) with behavior specification \(B\):

\[
T_P = \{(f, q, V_f, A_f \cap A_P, targets(q), bound(q))\}
\]

for each authored affordance \(f\) of \(B\) and each action \(q\) of \(f\).
\(V_f\) is the affordance observation-boundary set. \(targets(q)\) uses the
same effect and precondition derivation as \(R_P\). \(bound(q)\) is true when
\(q\) has a shared-time binding. The policy digest covers non-empty \(T_P\).

A request \(r\) for \(c\) inside \(o\) is admitted only if:

- the port of \(o\) is open;
- participant, live episode, implementation reference, outer action instance,
  execution scope and generation of \(r\) equal those of \(o\);
- exactly one member of \(T_P\) has the affordance and action of \(r\) and
  includes its participant, with \(bound(q)\) false;
- the observation boundary of \(r\) is in \(V_f\), and its targets form a
  non-empty subset of \(targets(q)\);
- exactly one manifest execution-binding offer has \(q\) and the selected
  implementation and covers every target of \(r\);
- \(P\) is not a v3 policy, and no participant-crossing policy is installed;
- the enclosing operation is live, the engine and run admit effects, and the
  run holds no unresolved indeterminate operation;
- the selected store retains the accepted child record; and
- the admitted and dispatched counts of \(o\) are below the declared limits.

A refusal has a fixed code, causes no native call and adds no history. A tool
call identity is stable within \(o\). The runtime-issued action identity is a
digest of the outer action, episode, execution generation and tool call
identity. An identical replay returns the retained
decision. A different request under the same identity is refused.

The port is inactive while the backend attaches it and refuses every operation.
The scheduler activates it only as the outer dispatch begins. Each admitted
action follows:

```text
admitted --dispatch--> dispatched --complete--> completed
admitted --cancel|close--> withheld
dispatched --report_unknown|close--> indeterminate
```

Dispatch is a one-use grant, and effects start only after it. A completion
carries a terminal typed outcome bound to the participant, episode, action
instance and action contract. It must also pass the canonical binding
validation for the exposure policy, compiled boundary evidence and observation
point.

After dispatch, a cancel request is refused, because it does not prove
that effects stopped. The first unknown effect fences the port: later
admissions and grants refuse, and accepted work can still settle. The scheduler
then dispatches no further outer invocation in the pass.

A grant also rechecks the live-authority condition above. A grant whose authored interaction
footprint conflicts with an active hosted action or another invocation's outer
action is refused under the scheduler's conflict rule.

The unknown-effect fence is set before its settlement write and applies to every port in the pass. Closure happens before the scheduler
validates the outer result. Closure and admission are serialized.

The scheduler commits every settled tool action on every outer terminal path.
This includes valid, protocol-invalid, raised and cancelled outer results. Each
tool action appends one ordered triple.

Every event carries `invocation_tool_context` with the version, outer action instance and contract,
affordance, tool call identity, admission ordinal, settlement, scope and
generation. Triples follow admission order, immediately before the outer
triple, or at the end of the participant history when the outer triple did
not commit. Predecessor and peer histories stay unchanged.

A withheld action records status `withheld`. An indeterminate action records status `unknown` and
observation status `orphaned_action`. It also marks the participant scheduler
`failed`.

A changed generation or episode commits no tool history. Unknown
effects are never replayed.

Each tool action is also a child operation record of the enclosing due
operation. The store retains the accepted claim before the decision, the
running state before the grant, and the terminal state before the settlement
answer. A failed write refuses the operation. After a restart, an accepted
record becomes cancelled and a running record becomes indeterminate. Tool
history commits atomically with the enclosing due operation.

## Lifecycle

One execution-service scope owns each autonomous policy. Its portable state
separates desired/observed lifecycle, generation, health, readiness, work
admission, finite capacity, reservation/in-flight counters, quiescence,
resource release, shared-time provenance, and evidence. Legal control
transitions are:

```text
stopped --start--> running --pause--> paused --resume--> running
running|paused --drain(timeout)--> quiescent
quiescent --reset(generation+1)--> running
quiescent --teardown--> terminated
```

Drain rejects new work and succeeds only after reserved and in-flight work are
zero within its finite timeout. Teardown is idempotent after termination.
Every transition publishes an operation reference and evidence reference.
Portable fields are readback, not an implementation of these operations.
The backend owns the native transition, scheduler/shared-time coordination,
bounded wait, and resource release. The control boundary rejects nominal
success unless the backend returns the action-specific observed state, a
changed operation reference, and new evidence.

Pause changes non-terminal scheduler states on the governed clock to `paused`;
resume returns them to `running`. Reset begins a new shared-time segment,
resets each bound participant episode, and restores the initial cadence,
action index, and counters.

Reapplying an unchanged plan preserves state.
Reapplying a materially changed policy at the same address fails before
mutation. A participant belongs to at most one autonomous execution policy.

Clock transitions that would cross a due cadence without executing it fail before clock mutation. Reset-capable autonomous policies require the backend
manifest to advertise `supports_coordinated_participant_reset`. Runtime
registration then requires the time authority's `ResetWithParticipants`
operation and the participant runtime's atomic `ResetMany` operation through
capability-specific runtime protocols.

Together they form one backend transaction.
The implementation must prepare all clock and episode changes before commit and return one coherent snapshot on success.
It must leave no externally
observable mutation on failure.

Scheduler counters are updated locally only after that transaction succeeds. A copied
predecessor snapshot is not treated as rollback of backend side effects.
Participant runtimes with additional native reset state must supply their own
atomic batch implementation rather than inherit the reference in-memory
transaction.

Durable and conformance validation require scheduler segment/lifecycle and
episode identity to agree with the bound shared clock and live episode.
V2 reset also clears occurrence, retry, dependency, cooldown, and burst
continuation, then derives the next timing and burst values under the new
shared-time segment.

The segment is part of every activity address, so reset
generations cannot alias prior draws. Participant/service state changes remain
owned by native action results and existing episode/reset contracts; scheduler
timestamps alone make no causal or rollback claim.

The service readback binds the policy, execution relation, and admitted
shared-time declaration by digest and names its scheduler states. Shared-clock
pause/resume changes both scheduler and execution-service readiness. A
shared-clock reset advances the execution generation. Loss of runtime wall
pacing marks the service degraded, not ready, and paused.
It appends an explicit pacing-deviation evidence reference.
It is never silently treated as
successful timing.

V3 reset reconciles outstanding reservations before advancing the execution
generation. A `time_segment` boundary clears only dimensions owned by that
boundary. Tenant, shared-service, fleet, and persistent storage use survive
participant or segment reset unless their own declared reset/reconciliation
rule applies. Execution-service resource refs name the authoritative budget
states; its concurrency capacity, reservation, and in-flight projection must
equal the referenced concurrent-action state.

## Backend admission

Let backend capability \(K\) declare supported strategies and finite maxima.
Admission requires:

\[
|A_P| \le K.participants
\]

\[
P.maxAttempts \le K.actionAttempts
\]

\[
P.maxInFlight \le K.inFlight
\]

and \(P.strategy \in K.strategies\). This establishes only that the backend
claims it can attempt realization. Admission also requires:

\[
Q_P \subseteq K.actions
\]

\[
V_P \in K.observationBoundaries
\]

\[
targets(Q_P) \subseteq K.targets
\]

\[
R_P \subseteq K.executionBindings
\]

and every parent behavior feature required by \(P\) must be in the backend
feature set. A reset-capable policy additionally requires the coordinated
participant-reset capability and runtime method. Runtime state, typed native
action outcome, history, and backend evidence establish what occurred.

Autonomous admission does not require native lifecycle controls or concurrency.
Require concurrency only when the policy requests more than one in-flight
action. Each lifecycle request requires that exact claimed operation.
Conditional conformance exercises only claimed capabilities, with valid
preconditions supplied independently for partial control sets. Claims without
the corresponding typed outcomes and evidence fail conformance.

V2 additionally requires exact admission of:

- `participant-autonomous-execution/v2`;
- work windows, weighted selection, occurrence provenance, and any additional
  activity features actually requested (variation, dependencies, retries,
  cooldowns, or bursts);
- `weighted`;
- `blake3-xof-participant-v1`;
- shared-time `window`; and
- occurrence, retry-per-occurrence, and burst-size maxima.

Missing or differently named support fails admission; no compatible-profile,
transform, or strategy fallback is inferred.

V3 additionally requires exact, all-or-nothing admission of:

- the complete six-kind demand vector and owner/parent graph;
- bounded or exact backend support for every owner, kind, accounting mode,
  reset mode, and fairness policy;
- one configuration-bound pool entry matching each demand's canonical owner,
  pool, kind, unit, accounting mode, and meter;
- configured capacity at least equal to the admitted limit;
- tenant-partitioned isolation for every declared cross-range pool; and
- the budget state and event realization contracts.

Manifest support, configured capacity, and measured realization are distinct
authorities. A capability declaration is not utilization evidence; a runtime
sample cannot enlarge configured capacity. Fairness is explicit and
role-independent: priority class, weight, protected posture, borrowing,
reclaim, queue bound, and starvation bound are admitted as one obligation.
Backends may not infer priority from participant color or evaluation
authority.

## Nonclaims

This contract does not prove participant intelligence, human realism, service
fidelity, throughput, causal attribution, evaluator correctness, or
golden-range equivalence. Those claims require their existing OpenRAE evidence and
conformance surfaces.

## Delivery status

The reference implementation covers:

- authored validation and canonical compilation;
- exact fail-closed capability admission;
- RuntimeManager-driven shared-clock execution;
- native binding and typed action outcomes;
- policy identity and lifecycle;
- automatic real-time and dilated cadence driving;
- transactional backend clock and participant reset admission and invocation;
- durable, API and conformance cross-surface scheduler state; and
- focused race and negative cases.

The wall driver re-reads clock state after waits, remains
owned until its thread exits, and records unexpected termination. Externally paced autonomous
execution remains rejected because no portable transition-notification
contract is yet governed. This establishes the portable protocol behavior only.

A
production backend still must prove that its selected participant
implementation, native adapter, targets, evidence, and readback faithfully
materialize a scenario.

The [SEM-223 coverage table](#rule-and-test-coverage) identifies the V3
checks for demand, configured capacity and accounting records. It lists
the runtime transitions that still lack direct evidence.

Invocation tool actions cover the compiled relation, the capability claim and registration, and port admission and refusal.
They also cover one-use dispatch, closure, serial and concurrent settlement, and
history-view projection. No conformance probe family exercises them yet.

Delivery-owned tool invocations use the separate
[delivery-tool contract](delivery-tool-actions.md). They require no autonomous
policy or synthetic outer action.
