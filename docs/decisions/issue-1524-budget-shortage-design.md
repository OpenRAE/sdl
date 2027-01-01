# Budget shortage policies for one dispatch

This is the design for #1524. Its base is `0c65be6446`.
The [author contract](../research/budget-shortage-policies/index.md) separates refusal before invocation from exhaustion after settlement.
The [accounting rules](../../specs/formal/participant-semantics/autonomous-execution.md#budget-consumption-and-exhaustion-sem-223) determine available capacity.

Only autonomous V3 has authored demands for the complete vector.
A policy selects a response for that work.
It grants no authority to change a limit, borrow capacity, repeat an effect or close an episode.

## Author contract

The optional field is `behavior_specifications.<id>.budget_shortage_policy`.
Its schema is [ParticipantBehaviorSpecification](../../contracts/schemas/sdl/sdl-authoring-input-v1.json) in `$defs`.
It requires a sibling `autonomous_execution` with profile `participant-autonomous-execution/v3`.
Omission preserves all existing profiles.

Both examples show the complete new field inside the
[participant-behavior declaration](../../implementations/go/processor/testdata/participant-resource-profile.json).
The first selects the standard refusal response.

```yaml
budget_shortage_policy:
  schema_version: participant-budget-shortage/v1
  definitions:
    stop:
      revision: 1
      span: dispatch
      admission: per_dispatch
      trigger: on_refusal
      otherwise: refuse
  default: {name: stop, revision: 1}
```

The second replaces the exhaustion policy for one candidate.
This candidate is the only one in the fixture.
An additional candidate would inherit the exhaustion policy.
That candidate waits only if exactly two specified demands block admission.

```yaml
budget_shortage_policy:
  schema_version: participant-budget-shortage/v1
  definitions:
    spent:
      revision: 2
      span: dispatch
      admission: per_dispatch
      trigger: on_exhaustion
      single: {tokens: refuse}
    pause:
      revision: 1
      span: dispatch
      admission: per_dispatch
      trigger: on_refusal
      single: {tokens: refuse, images: refuse}
      sets:
        - blockers: [tokens, images]
          response: {wait: 20, clock: scenario-clock, then: refuse}
      otherwise: refuse
  default: {name: spent, revision: 2}
  scopes:
    - scope: /autonomous_execution/action_candidates/portal_login
      policy: {name: pause, revision: 1}
```

All new records are closed. All members are required unless marked optional.
There are no null values or schema defaults.
Names, IDs and references use author vocabulary.
Operations and versions form closed sets. New operations require new semantics and conformance cases.

| Member | Type and purpose |
| --- | --- |
| `schema_version` | Constant string `participant-budget-shortage/v1` selects these rules. |
| `definitions` | Map of 1 to 256 local names to complete definitions. One revision per name prevents ambiguous selection. |
| `default`, `scopes` | Optional selection and optional array of 1 to 256 replacements. At least one must exist. |
| Selection | `name` identifies a definition. Integer `revision` must equal its revision. |
| Replacement | String `scope` identifies the work. Selection `policy` replaces the complete definition. |
| `revision` | Integer from 1 through 9007199254740991 identifies the authored revision. |
| `span`, `admission` | Constant strings `dispatch` and `per_dispatch` exclude stronger guarantees. |
| `trigger` | String `on_refusal` or `on_exhaustion` selects one accounting event. |
| `single` | Optional map of 1 to 4096 demand IDs to responses for individual blockers. |
| `sets` | Optional array of 1 to 256 rules. Each has `blockers` and `response`. |
| `blockers` | Array of 2 to 4096 different demand IDs. A rule requires an exact set. |
| `otherwise` | Optional response for multiple blockers without an exact rule. |
| Final response | String `refuse` or object `{truncate: condition_id, assertion_ref: assertion_id}`. The latter requests evaluation of a named truncation condition. |
| Wait response | Object with integer `wait` from 1 through 1000000000 ticks, clock reference `clock` and final response `then`. |

Each response is a final response or a wait.
Names and local IDs use `[a-z0-9][a-z0-9_-]{0,63}` for the entire string.
Clock and assertion references use the existing declaration names and qualified reference grammar.
Scope strings have at most 4096 characters.

A wait must be a multiple of the tick step of a stepped clock.
Each governed candidate ID and each demand ID must follow the same ID rule, because the decision records them.
Numbers require integer literals. A policy accepts no expressions, variable references or variable keys.

The existing source and document limits also apply.

## Work and imports

A scope is a canonical [JSON Pointer](https://www.rfc-editor.org/rfc/rfc6901) from the containing behavior specification.
The only explicit scopes are `/autonomous_execution` and `/autonomous_execution/action_candidates/<id>`.
The default covers that specification only. A candidate ID identifies the draw even when two candidates call the same action.
Workflow steps, tools, resource owners, map positions and individual meters are not work scopes.

The defining module owns the specification and its definitions.
The qualified specification name supplies the namespace. The author cannot set a different namespace.
Composition moves the document with the declaration, including private renames and repeated imports.

It rewrites clock and assertion references through the symbol map.
Existing rules rewrite the action, owner and episode references.
Relative pointers, local selections, condition IDs and dimension keys remain local.

Resolve aliases before duplicate detection.
Index by the final specification address and pointer tokens.
Select the longest defining namespace, then the nearest enclosing pointer, then the local default.
An explicit autonomous scope covers the same work as the default. Reject both together.

Without a match, retain the original behavior.
No caller or sibling default enters an imported specification.
This limits [lexical replacement](../../specs/sdl/execution-recovery.md) to work with an actual demand vector.

## Decision model

This FM3 model refines T7 through T10 of the [episode model](../../specs/formal/participant-episode-model/README.md).
The operation, participant, generation and invocation identify one dispatch.
Include the episode ID and sequence when applicable. The sequence is separate from the execution generation.

| State and input | Next state and effect |
| --- | --- |
| Selected, complete vector fits | T7 holds every demand and applicable ancestor once. Invocation can start. |
| Selected, any demand exceeds availability | T10 leaves all balances unchanged. Evaluate `on_refusal` once, even with positive remaining capacity. |
| Held, remaining zero | Other work can fail admission. The hold causes no committed exhaustion. |
| Invoked, valid settlement | T8 replaces each hold with measured use. Preserve the result and earlier effects. |
| Invoked, failure or cancellation | T9 releases or reconciles each outstanding hold once. Uncertain effects require reconciliation before retry. |
| Waiting, capacity changes before the deadline | Recheck the whole vector under fairness for the same candidate. Keep the original deadline if blocked. |
| Waiting, deadline reached | Apply `then` once. A capacity change at the deadline cannot extend the wait. |
| Waiting, cancellation or generation change | Cancel the wait. No stale work can start. |
| Exhausted, authorized restoration | Allow a new admission check. A later crossing can cause another response. |

For each counter, remaining capacity is the limit minus committed use and holds.
Gauges and leases use current occupancy instead of committed use.
Physical pools include all allocations.
Negative capacity is invalid.

Only a measured commit with `before < limit` and `after = limit` triggers `on_exhaustion`.
Windowed, cumulative and growth counters have this transition. Gauges and leases do not.
A private measure needs the same defined counter semantics.

A hold of 40 against 40 leaves zero available.
Settlement of 30 restores 10 without an exhaustion response.
Settlement of 40 triggers the response for subsequent work.
Release cannot remove committed use.
Preserve the existing clock, reset, reclamation and lease authorities.

Form one set of all blocking dimensions and ancestors at the same decision point.
For exhaustion, include only simultaneous committed crossings.
Each ID refers to one `resource_budget.dimensions` entry.
Resolve each to the canonical budget state and pool. Count a shared ancestor once.
Reject duplicate members and equal rule sets after resolution, including permutations.

For one blocker, use its `single` response or `refuse`.
For several, use the exact set, then `otherwise`, then `refuse`.
A subset never wins. Callback order has no effect.

With refusal, the request stops and the episode stays open.
With exhaustion, new admission for affected work stops while exhausted and the episode stays open.
A different trigger retains the existing accounting behavior.

A wait delays the request or subsequent admission, according to the trigger.
Its deadline is the decision tick plus the duration on the resolved clock.
Never draw again or spend an attempt or retry before invocation.
Dependencies still require success.
Deduplicate by operation, dispatch instance, generation, trigger and accounting transition.

A truncation request names a condition whose assertion must evaluate the evidenced shortage.
The SDL checks the condition, the assertion and the required evidence.
#2282 owns the evidence that connects the shortage to T5 and the choice between competing reasons.
Until then no backend offer can claim this response, so planning refuses a selected truncation.
Only the episode authority can record T5. T6 requires independent external evidence.

## Compiled policy and support

The participant plan is in `CompiledScenario.ParticipantResources`.
The behavior resource retains the source in `spec`.
Its `autonomous_execution.budget_shortage_policy` contains the version, normalized definitions and effective selections.
The fields are `schema_version`, `definitions`, `selections` and `policy_digest`.
Each item in `selections` contains `candidate_id`, `governing_scope`, `name` and `revision`.
Use the empty pointer for a default.

Resolve clocks, assertions and conditions to their existing owners.
Use budget IDs with the enclosing policy address to resolve state references.
Store each definition once. Sort selections by candidate ID and rules by sorted blocker tuples.
Keep the source order of unrelated lists.

The policy participates in the existing compiled content and `digest(P,T)` commitments with resolved time semantics.
Use `digest.SHA256` on `canonjson.Sorted` bytes with ASCII mode off for the decision's policy digest.
Its input is the normalized shortage document, including selections, without the digest itself.
This identifies the rules even if an author reuses a revision.
Keep the allowance digest and service digest distinct.
No policy means no new bytes, digest input, draw, demand, measurement, evidence, capability or history entry.

The optional manifest member is `capabilities.participant_runtime.budget_shortage_policies`.
It is an array of 1 to 256 unique closed offers.
One offer must cover every definition that a candidate of one specification selects.
Validation still checks a definition that no candidate selects.
Every combination within that offer is a joint promise.

| Required offer member | Meaning |
| --- | --- |
| `schema_version`, `span`, `admission` | Same constants as the author contract. |
| `pools` | Array of 1 to 4096 rows for the exact demand graph. Each row identifies a configured pool and its reset mode. |
| `triggers` | Nonempty unique subset of the two trigger strings. |
| `responses` | Nonempty unique subset of `refuse` and `wait`. Include implicit responses and wait exits. |
| `clock_address` | Compiled autonomous clock address for this offer. |
| `evidence_contract_ids` | Unique contract IDs for the budget event and all required reports. |

A pool row has `pool_ref`, `resource_kind`, `meter_profile_ref` and `reset`.
These use the existing configured pool and demand types.
The first three fields select a unique configured pool.
Optional `parent` uses the same three fields to identify its parent. Absence means a root.

Check the exact owner, unit, mode, meter, reset, parent edges, limits, isolation and fairness against existing resource admission.
Check each private coordinate and its actual reset through [profile admission](../../specs/sdl/profile-selections.md).
A provider cannot replace a private meter with a quota.

An offer with `wait` requires `max_wait_ticks` in the duration range. Other offers omit it.
The bound must cover every requested wait.
Match the clock and its progression through time admission.

One offer must name each contract in the `evidence_contract_refs` of the specification.
It must also name `participant-resource-budget-event-v1`, which carries the decision.

Support for primitive operations covers new names. No union across offers is valid.

## Evidence for one decision

The [V1 budget event](../../contracts/schemas/participant-runtime/participant-resource-budget-event-v1.json) already identifies the allowance, operation, transition, generation, meter and evidence.
It cannot identify the selected rule.
The optional closed object `shortage` supplies the missing evidence.
It is mandatory for a selected trigger at an independently established decision.
It is absent for all other events.

| Required member | Purpose |
| --- | --- |
| `schema_version`, `name`, `revision` | Version and selection from the effective policy. |
| `policy_digest` | Lowercase `sha256:` digest of the normalized shortage document. |
| `candidate_id` | Local ID of the selected candidate. The compiled plan supplies its action and governing scope. |
| `trigger` | Identifies refusal or a committed crossing. |
| `blockers` | Sorted array of 1 to 4096 distinct local budget IDs, including the event budget. |
| `response` | Complete selected response in the author format with resolved references. |

For one decision, use the event for the first sorted blocker as the carrier.
Other dimension events do not deliver the response again.
Before invocation, use `reject/rejected` for either final response and `throttle/throttled` for a wait.
Neither permits a measurement or action result.

A crossing requires `commit/committed` with the actual measurement, including when the response delays later work.
Require nonempty event evidence references. No raw balances enter the new record.
The recorded wait includes its exit rule. This check makes no claim about later delivery.

The consumer calls `conformance.Checker.CheckContract` for `participant-resource-budget-event-v1`.
Trusted context supplies the compiled model, allowance policy, snapshot and selected dispatch independently.
The snapshot is the state cut of the decision.
The context supplies the candidate, trigger and complete blocker set from an authorized observation at that cut.

An empty trigger states that the consumer observed no decision. The event must then have no `shortage` member.
An event of a refused dispatch always needs the observed refusal, also without a policy.
The existing use record identifies the operation, participant, episode and any invoked action.
A producer cannot use the event as its own observation.

The [attribution checks](issue-2268-usage-event-attribution-design.md) establish the allowance, allocation, service, operation and predecessor.
Compare any retained copy including `shortage`.

For a refusal, the consumer sets `Refused` in the use record.
Require an empty action instance, no measured use, and no invocation or result for that operation.
Check participant ownership and the selected episode without requiring an action.
Keep the existing participant use and measurement checks for invoked work.
Do not change the general owner-only exception.

The processor binds the candidate to the compiled action and compares the policy address and all referenced demands.
It recomputes the response from the independent set and compares every decision field.
The snapshot limits what the observation can claim.

For a refusal, the set must include each demand that the snapshot proves short.
Before a state can prove or exclude a blocker, `ResourceBudgetPools` compares its owner, pool, reset, limit, measure and meter with the demand.
It also requires the share of that state in its own pool.
Without a state, the demand still identifies its pool, so a full pool proves a blocker.
A pool share without its state is missing evidence.

A demand is short if its reservation does not fit its limit or its pool capacity.
Other members can depend on fairness or protected capacity, which only the consumer observes.
For an exhaustion, committed use must equal the limit for each member, and the event must show the crossing.
A held last unit proves no crossing.

The requested amount must equal the compiled reservation, and measured use cannot exceed it.
This applies also when the snapshot retains no reservation event.
Each measurement of the operation in the action result must fit the reservation of its own demand.
A measurement of an exhausted member must be more than zero.

Apply [SEM-211](../../specs/formal/participant-semantics/README.md#sem-211---preconditions-effects-and-failure-semantics) to the actual result of an invocation.
Read each result of the selected action from the snapshot.
Require a valid result that agrees with its compiled action contract.
The context supplies the failure class that the consumer observed, after any declared backend mapping.

The reported class must equal the observed class. An unsupported `resource_exhausted` is therefore invalid.
A reported success is invalid if the consumer observed a failure.
Apply this rule to each event of an invoked action, with or without a shortage decision.
A result for a refused dispatch is invalid even if its failure class is declared.

## Validation and diagnostics

The diagnostic identifies the stage and safe field location.
Keep values, observations and private pool data out of messages.

| Earliest boundary | Refusal and diagnostic |
| --- | --- |
| Source and author model | Duplicate keys, variables, null, unknown fields or operations, invalid versions, ranges, lists and incomplete records fail source or schema checks. Map keys that are not portable IDs fail the schema checks. Use `sdl.model.invalid` for model errors. |
| Author model | `sdl.model.invalid` at the member for a span other than `dispatch`, an admission mode other than `per_dispatch`, atomic effects or compensation, even in unused definitions. Reject interruption, nested waits, missing exits and responses that erase success. |
| Author semantics | `sdl.semantic` for missing V3, unknown definitions or revisions, invalid scopes, repeated rules, unresolved dimensions and exhaustion rules for gauges or leases. |
| Instantiation | Repeat model checks after composition. Reject missing candidates, foreign owners, pool collisions, duplicate scopes, inconsistent units, invalid parents and impossible bounds. Use `sdl.semantic` or the existing model fault. |
| Instantiation | Require the clock of the autonomous policy, a finite and reachable duration and an existing assertion in the named truncation condition. Reject contradictions with `sdl.semantic`. |
| Manifest | Reject malformed offers, duplicates, invalid graphs, absent V3 support and missing configured pools with schema errors or `contract-semantic-mismatch`. |
| Planning | `participant.autonomous-execution-unsupported` for absent joint support, insufficient wait bounds, incompatible meters, missing evidence contracts or a selected truncation. No weaker plan is executable. |
| Event | Schema or `contract-semantic-mismatch` for an invalid transition, measurement, local decision shape or retained copy. |
| Portable check | `conformance.semantic-context-required` for missing independent facts. Use `conformance.semantic-invalid` for conflicting identity, trigger, set, response, result or failure evidence. Keep schema faults distinct. |

## Data and protection

The author and backend supply separate inputs.
The consumer selects the plan and accounting facts independently of the event producer.

```mermaid
flowchart LR
  A[Author and imported modules] -->|SDL bytes| V
  B[Backend operator] -->|Manifest and configured profiles| M
  subgraph Core[SDL validation boundary]
    V[Validate and resolve] -->|Bound work| C[Compile]
    C -->|Participant model| M[Match one offer]
    M -->|Admitted model| P[(Consumer plan)]
  end
  subgraph Owner[Authorized run boundary]
    P -->|Effective selection| R[External runtime]
    R -->|Accounting transitions| L[(Ledger and snapshot)]
    L -->|Selected facts| U[Run owner]
  end
  subgraph Check[Portable verification boundary]
    E[Validate event and attribution] -->|Bound decision| D[Compare policy and result]
  end
  X[Event producer] -->|Untrusted event| E
  U -->|Allowance and snapshot| E
  U -->|Independent dispatch observation| D
  P -->|Compiled contract| D
  D -->|Value-free verdict| U
```

| Asset and threat | Control and verification |
| --- | --- |
| Author intent, hostile keys or path and flag injection | Closed data, bounded parser and local pointers. `TestShortageAuthor` and `TestShortageImports` compare valid input with hostile declarations. |
| Shared capacity, foreign pools or weaker support | Resolve actual owners and require one offer. `TestShortageSupport` compares a complete offer with split and foreign offers. |
| Decision integrity, reordered callbacks or stale replay | Canonical sets and generation checks. `TestShortageDecision` checks permutations. `TestShortageEvidence` checks the last hold, stale state and repeated blockers. |
| Result integrity, invented failures or attempts | Compiled action and independent invocation. `TestShortageFailure` pairs valid invocation with undeclared failure and fabricated refusal results. |
| Confidentiality, hidden balances | No balance in the record and value-free diagnostics. `TestShortageDisclosure` checks both. #2280 owns the view rules for hidden budgets. |
| Retained data, accidental defaults or lost fields | Omission and round trips. `TestShortageCompatibility` and `TestShortageEventAttribution` check omission and retained copies. |

No credential, path, shell, service or storage interface is added.
Repeated checks cannot change accounting state.
Live retry, delivery, ledger serialization and readiness belong to OpenRAE/runtime#49.
A dishonest observer can still supply false facts.
One event cannot establish complete history, exactly-once delivery or episode closure.

## Compatibility and authority

The seven behavior hosts are the authoring input, instantiated scenario, materialized scenario, both instantiated snapshots and both satisfiability evidence versions.
The manifest carries only offers.
The event, runtime snapshot and trial outcome carry the same decision shape.

All eleven schemas are draft. Each adds an optional property under [ADR-061](adrs/adr-061-published-schema-evolution-policy.md).
Old closed readers can reject the new fields. Producers need compatible readers before use.
No publication identity changes.

Provisioning, orchestration, evaluation and trial plans do not define the autonomous participant payload.
They need no new policy field.
The resource budget policy still defines allowances only.
Behavior history and episode closure keep their existing meanings.

No new scheduler, resource dimension, dependency layer, enforcement gate or ADR is necessary.
The [Go architecture](../develop/go-architecture.md) retains its deployment boundaries.
[ADR-105](adrs/adr-105-recursive-partial-description-semantics.md) keeps implementation choices separate from authored constraints and capture requests.

## Open questions

The [proposal](../research/budget-shortage-policies/index.md) gives illustrative syntax.
These recommendations specify the choices in this design.

- Which work can select a policy? Use one V3 specification and its candidates. Each has an existing vector and dispatch identity.
- Can two definitions share a name? Use one revision per local name and exact revision references. This keeps the illustrated map form.
- What happens for an unlisted single blocker? Refuse. Reserve `otherwise` for multiple blockers so it cannot change a single rule.
- Which responses are sufficient? Use refusal, bounded wait and a request to evaluate truncation. Planning refuses truncation until #2282 defines its evidence.
- Which event carries several blockers? Use the first canonical ID only to select the carrier. The complete set determines the response.
- How much evidence is necessary? Keep the decision on the event and the independent observation with the consumer. This limits disclosure.
