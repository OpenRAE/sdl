# Scenario-family variation points

Use `variation_points` when one SDL document should describe a finite family of
valid scenarios. A point declares what may vary and where; a later experiment
declares how trials choose among those possibilities.

The normative contract is the
{download}`bounded variation-point specification <../../../specs/sdl/variation-points.md>`.

## A small family

```yaml
name: payload-family

variables:
  payload_path:
    type: string
    allowed_values: [/opt/payload-a, /opt/payload-b]

nodes:
  primary: {type: compute, resources: {ram: 1 GiB, cpu: 1}}
  secondary: {type: compute, resources: {ram: 1 GiB, cpu: 1}}

content:
  payload: {type: file, target: primary, path: '${payload_path}'}

variation_points:
  payload-path:
    kind: parameter
    target: {kind: variable, variable: payload_path}
    domain: {kind: enum, values: [/opt/payload-a, /opt/payload-b]}

  payload-host:
    kind: alternative
    target: {kind: reference, owner: payload, slot: content.target}
    alternatives:
      primary-host: {reference: primary}
      secondary-host: {reference: secondary}
```

This document declares two independent points. It does not select a path or
host, and the selected values do not become declaration identifiers.

## Choosing a kind

- `parameter` varies an existing typed SDL variable over an exact, enum,
  Boolean, or bounded numeric domain.
- `governed-reference` varies one typed reference over a finite set under a
  named authority.
- `alternative` chooses exactly one named referenced semantic object.
- `subset` chooses a cardinality-bounded set of named members.
- `order` orders stable member ids subject to precedence and fixed-position
  constraints.
- `logical-timing` varies an admitted logical timing field with an explicit
  unit.

Targets use a closed `slot` vocabulary. They are not JSON pointers or patches;
the slot determines both the owner type and the permitted candidate type.

## Constraints

Alternative, subset, and order members can declare `requires` and `excludes`
relations:

```yaml
requires:
  - point: deployment-mode
    members: [isolated]
```

Relations are checked after module composition, so imported point references
are namespaced consistently. Subset bounds, order precedence, and fixed
positions are validated before trial planning. Admission also proves that the
whole constraint set has a satisfying selection and that every named member can
participate in one. Empty integer intervals and impossible combinations fail at
authoring time rather than surfacing during trial allocation.

The reference validator bounds its satisfiability search to 100,000 SAT calls
and conflicts and fails closed when that deterministic budget is exhausted.

Member admission checks that each member yields an admissible scenario. It runs
only when the earlier semantic checks pass. A scenario with earlier errors
reports those errors first. Its members are checked after the author fixes
them.

## Phase behavior

`variation_points` exists only in authored and expanded SDL. Module composition
qualifies point ids, target refs, relation refs, and parameter-owned variables.
An empty registry preserves the canonical bytes and digest of an ordinary SDL
document.

## Select a complete family member

Select one member of a family with the Go library. The result is an
`InstantiatedScenario`, which contains no variation points.

Save the document in [A small family](#a-small-family) as
`payload-family.sdl.yaml`. Then supply one outcome for each variation point:

```go
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func main() {
	selected, err := selectMember("payload-family.sdl.yaml", map[string]any{
		"payload-path": map[string]any{"kind": "literal", "value": "/opt/payload-b"},
		"payload-host": map[string]any{"kind": "member", "member_id": "secondary-host"},
	})
	if err != nil {
		log.Fatal(err)
	}
	content := selected.Document()["content"].(map[string]any)
	payload := content["payload"].(map[string]any)
	fmt.Println(payload["target"], payload["path"])
}

func selectMember(name string, outcomes map[string]any) (sdl.InstantiatedScenario, error) {
	scenario, err := sdl.ParseFile(os.DirFS("."), name, sdl.DefaultParseOptions())
	if err != nil {
		return nil, err
	}
	family, err := sdl.AdmitFamily(scenario)
	if err != nil {
		return nil, err
	}
	validator, err := admission.New()
	if err != nil {
		return nil, err
	}
	limits := ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}
	recorded, err := admission.AdmitFragment(validator, admission.RealizationValue, outcomes, limits)
	if err != nil {
		return nil, err
	}
	return sdl.Select(family, recorded, nil)
}
```

The program prints the selected host and path:

```text
secondary /opt/payload-b
```

`sdl.Select` makes no choice for you. It returns an error when an outcome is
missing, unknown, or outside its domain. It also refuses outcomes that break a
`requires` or `excludes` relation. It applies the outcomes, instantiates the
scenario, and validates the complete result.

The [selection tests](../../../implementations/go/internal/sdl/authoring/selection_test.go)
show accepted outcomes and the refused selections.

### Why direct instantiation fails

`sdl.Instantiate` returns an error for a family with variation points. A value
in `parameters` does not resolve a point. This refusal prevents variable
defaults or declaration order from becoming accidental selection policy. Call
`sdl.Select` instead.

### Allocate selections to trials

Selection gives one scenario. An experiment separately declares how its trials
use the variation points. The
[variation selection example](../../../examples/experiments/techvault-variation-selection.exp.yaml)
fixes the payload path and enumerates the payload hosts across two runs. It
applies to a different family, and the file alone produces no trial entries.
