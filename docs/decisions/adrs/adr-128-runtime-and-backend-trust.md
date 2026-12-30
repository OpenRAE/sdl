# ADR-128: Trust in runtimes and backends

## Status

accepted

## Date

2026-12-30

## Classification

Classification: FM0
Required artifacts: none
Waivers: none

## Context

A runtime writes the runtime snapshot.
The snapshot includes a copy of the view rules that the author wrote.
A snapshot alone cannot prove that this copy is correct.

Issue #2280 added budget checks that read a snapshot.
A review found that a hostile runtime can add a view rule to the snapshot.
The snapshot check then accepts a budget reference that the author kept hidden.

## Decision

The current security position of the SDL does not cover hostile runtimes or hostile backends.
The security of a runtime is the responsibility of that runtime.
The security of a backend is the responsibility of that backend.

A check that reads only a snapshot shows that the records agree with each other.
It does not show that the records are authentic.

## Consequences

A snapshot check can accept false records if they agree with each other.
A check with the compiled scenario uses the rules of the author, and not the copy in the snapshot.
The snapshot checks still refuse records that are malformed or that do not agree.
The [budget check design](../issue-2280-budget-ownership-design.md) applies this decision.
