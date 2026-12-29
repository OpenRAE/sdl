# Budget shortage policies

An author can need enough tokens to finish a conversation before the first turn starts.
Another author can accept a partial conversation and stop before the first turn that costs too much.
The same token limit serves both experiments.
The difference lies in which work needs a reservation and when the author wants a response.

This [#2278](https://github.com/OpenRAE/sdl/issues/2278) proposal separates those decisions.
It describes existing behavior at [90bfdd1d1e](https://github.com/OpenRAE/sdl/tree/90bfdd1d1e80a62637f054730a93ef0d99b98894).
Only the sections on existing behavior and precedents describe available interfaces.
The proposal changes no schema, runtime or accepted decision.

## Existing behavior

### A shipped policy

Consider the [v3 autonomous execution policy](../../../specs/formal/participant-semantics/autonomous-execution.md).
A weighted draw selects a candidate.
Suppose its complete reservation needs 40 inference tokens and the shared parent has 39 available.
Even if the participant has 80, the scheduler reserves nothing and does not invoke the action.

With 40 available at the parent and enough of every other resource, it can reserve the vector.
A trusted matching result then permits settlement.
A missing measurement vector requires release or rollback of the reservation.

This example uses the existing admission rule.
The [authoring schema](../../../contracts/schemas/sdl/sdl-authoring-input-v1.json) gives only v3 a required `resource_budget`.
Its six dimensions cover action rate, concurrent actions, storage growth, inference tokens, images and accelerator time.

V1 has `action_order`. V2 and v3 use weighted candidates.
Sorting candidates for a reproducible draw gives no execution order.
The [processor](../../../implementations/go/processor/participant_execution.go) retains the selection strategy and demand identities.

### Defaults, scopes and support

[ExecutionPolicy](../../../specs/sdl/execution-recovery.md) supplies a useful rule for overrides.
For example, a module can set a default response of `terminate`.
A complete policy at `/workflows/setup/steps/install` can select `hold` instead.

The [resolver](../../../implementations/go/contract/admission/execution_policy_resolution.go) prefers the longest matching namespace, then the nearest enclosing pointer.
It uses the default if no scope matches.
It never merges fields. Imported defaults stay with their modules.

A call preserves the callee's policy. A node binding can override its template.

The supported scopes include declarations, node bindings and workflow steps.
They exclude participant budget scopes.
The six failure classes cover delivery, backend refusal, operation, intentional fault, continuity and invalid evidence.
None identifies budget shortage. A recovery time limit cannot reserve a resource vector.

The [participant capability validator](../../../implementations/go/contract/admission/participant_runtime_capabilities.go) checks feature vocabulary and versioned claims.
For example, invocation tool support depends on the profile and its related bindings.
This supplies a precedent for checking combinations.

[Profile selections](../../../specs/sdl/profile-selections.md) resolve a private resource coordinate to `participant-resource-measure/v1`.
[Admission](../../../implementations/go/contract/admission/resource_profile.go) checks the pinned definition and semantic contract.
It binds the unit, accounting mode, exact meter reference and reset mode.
It requires execution and typed reporting support.
The [processor](../../../implementations/go/processor/participant_support_resources.go) checks the actual demand's reset mode again.

## What the precedents establish

The [lineage](../../explain/sdl/lineage.md) and [design precedents](../../explain/sdl/precedents.md) separate participant behavior, observations and workflow decisions.
The [revision ledger](../../../contracts/provenance/sdl-lineage-ledger-v2.json) controls source identity under [ADR-080](../../decisions/adrs/adr-080-revision-pinned-sdl-lineage-and-provenance-ledger.md).
These comparisons explain the proposal. They add no lineage claims.

| Source and locator | Relevant behavior | Consequence for this design |
| --- | --- | --- |
| [Kubernetes ResourceQuota](https://github.com/kubernetes/website/blob/e3addf54d95cd6bfbeffc5a84e7b1bda2a21dc5a/content/en/docs/concepts/policy/resource-quotas.md), introduction | Admission can reject a request that exceeds quota. | Refusal concerns the request. Episode closure needs its own rule. |
| [Kueue ClusterQueue](https://github.com/kubernetes-sigs/kueue/blob/e2004ca27b7525308157862333fe64e4d65c114d/site/content/en/docs/concepts/cluster_queue.md), cohorts and borrowing | Queues can share unused quota under borrowing limits. | A local balance alone cannot guarantee admission. Preserve shared limits. |
| [Ghodsi et al., 2011](https://www.usenix.org/legacy/events/nsdi11/tech/full_papers/Ghodsi.pdf), section 4, ledger entry `ghodsi-drf-2011` | Dominant resource fairness uses the largest proportional demand across resources. | Allocation fairness and the author's response to refusal answer different questions. Keep units separate. |
| [Related work](../related-work-comparison/index.md), [frozen extraction](../related-work-comparison/extraction-snapshot-2026-07-13.json), CybORG expressive breadth and ACES participant coverage | CybORG integrates actions, observations and episodes. The ACES assessment identifies incomplete budget coverage. | Neither observation establishes a portable shortage policy. The snapshot predates this design. |
| Same extraction, VSDL validation and scenario generation | VSDL translates constraints into an SMT problem to find a satisfying model. | Finding one feasible execution cannot guarantee funding for future random choices. |
| [Pardo et al., 2018](https://arxiv.org/abs/1712.00378), sections 3 and 4, and [Gymnasium TimeLimit](https://gymnasium.farama.org/api/wrappers/misc_wrappers/#gymnasium.wrappers.TimeLimit) | A task horizon and a training cutoff have different learning consequences. The wrapper signals truncation separately from termination. | Preserve the reason for stopping. A limit alone cannot establish task completion. |
| [PostgreSQL transactions](https://www.postgresql.org/docs/current/tutorial-transactions.html), rollback and savepoints | A transaction can discard changes under database control. | A reservation cannot retract an external message or restore consumed tokens. |

## Proposed author contract

Follow [design intent](../language-extensibility/design-intent.md) and [ADR-105](../../decisions/adrs/adr-105-recursive-partial-description-semantics.md).
An author can leave implementation choices open.
Every realization must satisfy explicit constraints, including exact siblings of open fields.
An optional absent object imposes no presence requirement. If present, it must meet its constraints.
Separate operating state from requested measurements, retention and export.

### Define and select a policy

Add an optional versioned policy document to the participant behavior specification.
Use the existing budget owners and demand references.
Give each definition a module-local name and revision.
Bind a default or a complete replacement to a resolved work scope.

Use the lexical resolution rule above within this new document.
Resolve imports and aliases before checking duplicate scopes.
A replacement selects a response. It cannot relax a parent pool limit or an enclosing reservation guarantee.

A definition selects a span, admission mode, trigger and response rules.
An author can combine existing operations without adding executable code.
A new operation needs a published semantic version, validation rules and portable conformance cases.

A private measure changes what the system counts. It defines no response.
Keep all `participant-resource-measure/v1` admission checks in the joint capability check.
A backend cannot substitute its local quota for an authored measure.

Extend `capabilities.participant_runtime` with versioned support for complete combinations.
Match the resolved span kind, admission mode, meters, pool topology, trigger, response, clock and any requested evidence together.
A list of separately supported features cannot establish that they work together.

A backend can accept a new named composition through its supported primitives.
It must recognize the exact semantics of an extension.
Reject an unsupported binding before execution. Never silently select a weaker policy.

### Define the work and the guarantee

Identify a span by a named entry, its matching exits and the participating operation bindings.
Use a fresh instance for each entry, qualified by participant, execution generation and invocation.
Include the episode identity and sequence when applicable.
Keep the execution generation distinct from the episode sequence.

A span can cover one attempt, several calls, a branch, a loop or parallel work.
The author can mark boundaries inside a larger workflow.
Require a unique owner for each charge and a defined exit on every path, including cancellation.

Allow disjoint spans and nesting.
Deduct child reservations from the enclosing allocation exactly once.
A child cannot promise more than its parent holds.
Reject crossing spans with ambiguous ownership. Split them into disjoint regions or declare one enclosing span.

Close admission on cancellation. Settle completed work, reconcile outstanding attempts and release unused capacity once.
Do not reuse a stale reservation after reset.

Choose which property must hold across the span.

- **Budget assurance** reserves enough capacity before entry. It cannot guarantee success, isolation or a deadline.
- **Atomic effects** require a common transaction boundary with an explicit commit point and rollback for every effect.
  Reject this guarantee if any participant can expose an irreversible effect before commit.
- **Compensation** runs declared corrective actions in the specified order.
  Include their costs and failure paths in the bound. Report incomplete compensation.
  Compensation cannot promise reversal of prior observations.

An author can require compatible guarantees together. Admission must check their joint support.

### Reserve before entry

First bind any choices that the author delegates to the backend.
One permitted realization suffices for those choices.
For that realization, bound every path still possible under authored decisions, weighted draws, retries and concurrency.
Never resample to find a cheaper path.

Look ahead through the bounded work graph or use an enforceable upper bound.
At each reachable point, add committed use to all outstanding reservations, including the proposed dispatch.
Take the peak for each counter across all paths and concurrent attempts.
Repeat the calculation for each shared ancestor, counting each charge once.
Exclude the enclosing hold from this calculation of its own size.

Count concurrent peaks for gauges and overlapping leases.
Include storage that persists after exit until reconciliation.

Check each affected window and lease interval against the governing clock.
Require a guarantee through each rollover and renewal, or reject whole-span support.
An estimate or an expected value cannot establish sufficiency.

Reserve the vector in one decision across the canonical pools and their ancestors.
Account for outstanding holds, shared ancestors, protected capacity and fairness before granting it.
Serialize competing decisions against the same state.
On failure leave no partial hold.

On success allocate each dispatch from the hold and preserve the existing vector checks.
If no finite bound exists, reject a demand for assurance. If capacity is temporarily short, apply the response.

### Start one dispatch at a time

With per-dispatch admission, reserve only the next complete vector.
A later refusal preserves committed effects and costs.
Leave dependent work ineligible until its prerequisites succeed.
A refusal before invocation consumes no new action attempt or retry under this proposal.

Keep the selected candidate fixed during a wait.
An invoked attempt counts under its existing limits. Reconcile uncertain effects before any retry.
Never multiply retry allowances across layers.

### Decide when to respond

| Event | Decision |
| --- | --- |
| A request exceeds available capacity | Evaluate `on_refusal` once for this request, even if the balance is positive. |
| A reservation holds the last unit | Availability reaches zero. A competing request can fail. No committed exhaustion has occurred. |
| Settlement consumes the last unit of a finite allowance | Evaluate `on_exhaustion` on the transition into exhaustion. Preserve the successful result. Apply the response to subsequent work. |
| Settlement costs less than the hold, or the owner releases a hold | Return unused capacity. Recheck waiting work under fairness. A release cannot erase committed usage. |
| Authorized reconciliation or rollover restores capacity | Reopen the affected allowance. A later transition can trigger exhaustion again. |

The [episode model](../../../specs/formal/participant-episode-model/README.md) calls zero remaining capacity `EXHAUSTED` even when T7 holds the last unit.
The proposed `on_exhaustion` trigger requires committed usage alone to reach the limit at T8.
For example, reserving 40 and settling 30 against a 40-token allowance restores 10 without triggering it.

Use operation, span, generation, trigger and accounting transition identity to suppress duplicate delivery.
A gauge at capacity blocks admission until release. It has no cumulative exhaustion trigger.
A measure without a defined exhaustion transition cannot select that trigger.

### Resolve simultaneous blockers

Evaluate all relevant demands and ancestors against one consistent state.
For one blocker use its applicable response.
For several, use an exact set rule first.
Otherwise refuse the affected request and keep the episode open, even if individual rules differ.

For simultaneous exhaustion the same default stops new admission for the affected work while exhausted.
Neither default rewrites a completed action.
The author can replace the multiple-blocker default with a complete response.
Reject duplicate matches after canonicalization. Never choose by callback order.

A wait needs a clock, a finite deadline and a final response.
Recheck the entire vector on a capacity change before the deadline.
At the deadline apply the final response once.
A policy cannot force borrowing, evict another holder or bypass a protected allocation.

### Author-defined example

This illustrative notation defines a new composition. Current SDL parsers do not accept it.
Assume the named span covers two serialized turns, each with at most two attempts.
Every eligible candidate has an enforceable maximum of 300 tokens per attempt, including input and output.

Each dispatch reserves 300 tokens and settles before the next reservation.
The span stays within one accounting window.
The author permits a delay of 20 ticks on the scenario clock.

```yaml
definitions:
  finish_pair:
    revision: 1
    span: pair
    admission: reserve_span
    trigger: on_refusal
    single:
      tokens: refuse
      images: refuse
    sets:
      - blockers: [tokens, images]
        response: {wait: 20, clock: scenario, then: refuse}
    otherwise: refuse
default: {name: finish_pair, revision: 1}
```

Here `tokens` and `images` reference two existing demands.
The four possible attempts need at most 1,200 tokens.
If each dispatch instead reserves 500 tokens, the fourth can require 900 committed tokens plus a hold of 500.
The peak then reaches 1,400 tokens even though total consumption cannot exceed 1,200.

Each row gives the capacity required before dispatch.
Each previous attempt consumed 300 tokens and released any unused reservation.

| Turn | Attempt | Committed tokens | With a 300-token hold | With a 500-token hold |
| --- | --- | --- | --- | --- |
| 1 | 1 | 0 | 300 | 500 |
| 1 | 2 | 300 | 600 | 800 |
| 2 | 1 | 600 | 900 | 1,100 |
| 2 | 2 | 900 | 1,200 | 1,400 |

Return to the 300-token reservation.
The backend must also bound and reserve the other five dimensions.
With 1,199 tokens and sufficient other capacity, refuse entry.

With both named demands short at tick 7, wait until tick 27 at most.
If both recover at tick 12, recheck everything before entry.
An additional blocking ancestor selects `otherwise`.
A separate scope outside this span could select per-dispatch admission.
Each dispatch in the span must satisfy the enclosing guarantee.

### Report refusal and closure

Use this flow for each decision.

```text
author constraints + backend claims -> validated plan -> scheduler
scheduler -> pool ledger -> refusal or reservation
reservation -> dispatch -> measured settlement or release -> pool ledger
refusal or committed exhaustion -> policy response -> episode authority
ledger + action results + episode history -> authorized evidence view
```

A refusal before dispatch produces a budget disposition linked to the request.
There is no action result to invent.
The [participant semantics](../../../specs/formal/participant-semantics/README.md) distinguish a `resource` precondition and an `exhausted` constraint state from an action failure.

For an invoked action, apply SEM-211 and the [result check](../../../implementations/go/processor/participant_action_results.go).
Report `resource_exhausted` only if the contract declares it and the observed failure supports it.
Otherwise use a truthful declared mapping if one exists.
Without one, report a conformance failure. Never fabricate a generic result.

A shortage cannot author an interruption.
[Episode policies](../../explain/sdl/participant-episode-policies.md) reserve `interrupted` for an external event.
Interpret [T11](../../../specs/formal/participant-episode-model/README.md) as allowing T6 only with independent external evidence.
Remove the direct shortage-to-T6 option when revising that model.

For authored truncation, bind a named truncation condition to an assertion over the evidenced shortage and require its evidence.
The existing condition accepts assertion and evidence references. The proposed binding must supply the fact that the assertion evaluates.
Only the episode authority can record T5 after the condition holds.
If completion or timeout also holds, require an explicit resolution policy for competing reasons.

There is no default priority. Reject an unresolved tie.

Keep the full blocker set inside the authorized decision boundary.
Bind the response to the effective policy revision and accounting identities.
Expose only permitted facts. Counts, timing and response differences can reveal hidden pool state.
Reject a binding if its observable behavior would disclose forbidden information.
Do not retain raw balances merely to implement a response.

### Reject contradictions at the earliest reliable point

| Check | Examples and action |
| --- | --- |
| Author validation | Reject duplicate rules, unbounded waits, authored interruption, conflicting guarantees and an exhaustion response that would undo an already committed success. |
| Instantiation | Resolve aliases, optional objects and paths. Reject missing required owners, inconsistent units, crossing spans and a proven bound above a hard limit. |
| Backend admission | Reject unsupported combinations, unverifiable bounds, unavailable evidence or irreversible effects under a rollback requirement. An unknown bound does not prove a logical contradiction. |
| Runtime | Treat contention as a shortage. Reject stale generations, duplicate charges, false measurements and unsupported terminal reasons as invalid evidence. |

### Compatibility and delivery

Without a policy, apply no new default, capability requirement, measurement request or episode condition.
Keep v1 ordered selection and v2 weighted selection with their legacy maximum projections.
Keep v3 weighted selection, atomic vector admission, accounting and existing refusal behavior.
A default inside a new document applies only to its declared work.
Compare plans, draws, results and histories with unchanged fixtures for all three profiles.

[Parent #306](https://github.com/OpenRAE/sdl/issues/306) divides delivery as follows.

| Issue | Responsibility | Prerequisites |
| --- | --- | --- |
| [#2279](https://github.com/OpenRAE/sdl/issues/2279) | Consumption, exhaustion and reset semantics | Existing episode model |
| [#1526](https://github.com/OpenRAE/sdl/issues/1526) and [#2280](https://github.com/OpenRAE/sdl/issues/2280) | Window rollover and ownership checks respectively | #2279 |
| [#1524](https://github.com/OpenRAE/sdl/issues/1524) | Base policy, validation, compilation, SEM-211 checks and SEM-223 rules | #2278 and #2279 |
| [#2281](https://github.com/OpenRAE/sdl/issues/2281) | Span guarantees and joint capability admission | #1524 and #1526 |
| [#2282](https://github.com/OpenRAE/sdl/issues/2282) | Refusal and episode outcome conformance | #1524 |

[#2268](https://github.com/OpenRAE/sdl/issues/2268) covers usage attribution.
[#2269](https://github.com/OpenRAE/sdl/issues/2269) connects consumer evidence.
[#310](https://github.com/OpenRAE/sdl/issues/310) covers other participant kinds.
[Runtime #49](https://github.com/OpenRAE/runtime/issues/49) tracks runtime behavior separately.
