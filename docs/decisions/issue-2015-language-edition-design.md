# SDL language edition

This design covers issue #2015 at `ecf81f7edf2d2170a4af147c49b3661c3c7c1512`.

## Selection

Use one root field, `edition`. Accept the exact string
`raes-progressive-semantics/v2` to select the
[recursive contract](../../specs/evolution/progressive-semantics.md).
Reject all other values before normalization, including explicit `null` in source.
Keep the nullable schema default `null` to match `semantic_revision` and catalog parity.
Keep the existing rules for sources that omit the field. Never advance their interpretation automatically.

Treat `semantic_revision` as the old spelling for source input. Refuse both
keys together in source and in portable schema admission. Keep revision names in provenance and migration reports.

Keep the scenario version and its default `*` separate from language selection.
Keep module and package constraints unchanged.
Dispatch semantic validation on the resolved edition so unsupported selections fail before semantic checks.
Extend the embedded scenario schema in `scenario-satisfiability-evidence-v2.json` with `edition`.

## Data flow and checks

```mermaid
flowchart LR
    A[Source and imports] --> B[Bounded source decoder]
    B --> C[Edition check per document]
    P[Caller revision and digest] --> C
    C --> D[Authoring and composition]
    D --> E[Progressive validation and binding]
    E --> F[Canonical output and snapshot]
    G[Supplied snapshot] --> H[Schema and identity checks]
    H --> E
```

Use the existing source, authoring and public SDL packages.
Check the original keys before default insertion. Use the same selection
for the editor, formatter and migration reader. Require the same selector
and value on each import edge. Keep the digest check on the original bytes.
Refuse a conflict without returning a scenario or echoing input values.

Preserve the authored key through formatting, comparison and instantiation.
Include it in the canonical payload. Omit absent fields from existing payloads.
Keep the [snapshot checks](adrs/adr-078-closed-sdl-phase-contracts-and-portable-derivation-evidence.md)
and [import limits](adrs/adr-119-consumer-parse-of-supplied-sdl-sources.md).
An edition gives no authority to load a file or run a scenario.

Older closed readers can reject the new key. Test old untagged inputs and
old revision tags against the existing reference bytes. Test explicit edition
selection with the version-aware reader and a recursive constraint.
Reject unknown editions, mixed imports, stale digests and altered snapshots.
