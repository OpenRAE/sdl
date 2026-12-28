package authoring

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

func decodeAndValidate(t *testing.T, yamlSource string) (*Document, []diagnostic.Diagnostic, error) {
	t.Helper()
	parser, err := New(source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parser.Decode(Request{Source: []byte(yamlSource), Name: "main.yaml"})
	if err != nil {
		t.Fatalf("expected construction to succeed, got error: %v", err)
	}
	return parser.Validate(doc)
}

func requireSemanticFailure(t *testing.T, admitted *Document, err error, wantSubstrings ...string) []diagnostic.Diagnostic {
	t.Helper()
	if admitted != nil {
		t.Fatalf("expected nil admitted document on semantic failure, got non-nil")
	}
	var refusal diagnostic.Error
	if !errors.As(err, &refusal) {
		t.Fatalf("expected diagnostic.Error, got %v", err)
	}
	diags := refusal.Diagnostics()
	for _, want := range wantSubstrings {
		found := false
		for _, d := range diags {
			if strings.Contains(d.Message, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected finding containing %q, got diagnostics: %+v", want, diags)
		}
	}
	return diags
}

func TestSemanticVariableTypeMismatch(t *testing.T) {
	cases := []struct {
		name     string
		yaml     string
		wantFind string
	}{
		{
			name: "string variable in integer infra count",
			yaml: `
name: variable-types-count
variables:
  instances:
    type: string
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
infrastructure:
  web:
    count: '${instances}'
`,
			wantFind: "Variable 'instances' of type 'string' is incompatible with field 'infrastructure.web.count' of type 'integer'",
		},
		{
			name: "number variable with integral default in integer infra count",
			yaml: `
name: variable-types-number-in-int
variables:
  instances:
    type: number
    default: 2
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
infrastructure:
  web:
    count: '${instances}'
`,
			wantFind: "Variable 'instances' of type 'number' is incompatible with field 'infrastructure.web.count' of type 'integer'",
		},
		{
			name: "boolean variable in integer infra count",
			yaml: `
name: variable-types-bool-in-int
variables:
  flag:
    type: boolean
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
infrastructure:
  web:
    count: '${flag}'
`,
			wantFind: "Variable 'flag' of type 'boolean' is incompatible with field 'infrastructure.web.count' of type 'integer'",
		},
		{
			name: "string variable in condition integer interval",
			yaml: `
name: variable-types-condition
variables:
  poll:
    type: string
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
conditions:
  ready:
    command: /usr/bin/true
    interval: '${poll}'
`,
			wantFind: "Variable 'poll' of type 'string' is incompatible with field 'conditions.ready.interval' of type 'integer'",
		},
		{
			name: "integer variable in string description",
			yaml: `
name: variable-types-int-in-string
description: '${count}'
variables:
  count:
    type: integer
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
`,
			wantFind: "Variable 'count' of type 'integer' is incompatible with field 'description' of type 'string'",
		},
		{
			name: "string variable in boolean account disabled",
			yaml: `
name: variable-types-string-in-bool
variables:
  disabled_flag:
    type: string
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
accounts:
  admin:
    username: admin
    node: web
    disabled: '${disabled_flag}'
`,
			wantFind: "Variable 'disabled_flag' of type 'string' is incompatible with field 'accounts.admin.disabled' of type 'boolean'",
		},
		{
			name: "boolean variable in number script speed",
			yaml: `
name: variable-types-bool-in-number
variables:
  fast:
    type: boolean
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
scripts:
  run:
    start_time: 0
    end_time: 10
    speed: '${fast}'
    events:
      go: 5
events:
  go:
    description: start
`,
			wantFind: "Variable 'fast' of type 'boolean' is incompatible with field 'scripts.run.speed' of type 'integer or number'",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			admitted, _, err := decodeAndValidate(t, tc.yaml)
			requireSemanticFailure(t, admitted, err, tc.wantFind)
		})
	}
}

func TestSemanticVariableTypeCompatibility(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{
			name: "matching integer, string, boolean, and number types",
			yaml: `
name: variable-types-compat
description: '${desc}'
variables:
  desc:
    type: string
  instances:
    type: integer
  disabled_flag:
    type: boolean
  rate:
    type: number
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
infrastructure:
  web:
    count: '${instances}'
accounts:
  admin:
    username: admin
    node: web
    disabled: '${disabled_flag}'
scripts:
  run:
    start_time: 0
    end_time: 10
    speed: '${rate}'
    events:
      go: 5
events:
  go:
    description: start
`,
		},
		{
			name: "integer widens to number field",
			yaml: `
name: variable-types-int-to-number
variables:
  rate:
    type: integer
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
scripts:
  run:
    start_time: 0
    end_time: 10
    speed: '${rate}'
    events:
      go: 5
events:
  go:
    description: start
`,
		},
		{
			name: "nullable integer condition fields accept integer",
			yaml: `
name: variable-types-nullable-int
variables:
  poll:
    type: integer
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
conditions:
  ready:
    command: /usr/bin/true
    interval: '${poll}'
    timeout: '${poll}'
    retries: '${poll}'
    start_period: '${poll}'
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			admitted, _, err := decodeAndValidate(t, tc.yaml)
			if err != nil || admitted == nil {
				t.Fatalf("expected valid scenario to be admitted, got admitted=%v err=%v", admitted, err)
			}
			if _, err := admitted.CanonicalDigest(); err != nil {
				t.Fatalf("expected canonical digest on admitted document, got %v", err)
			}
		})
	}
}

func TestSemanticVariableInterpolation(t *testing.T) {
	t.Run("embedded scalar variables allowed in string field", testEmbeddedScalarsInString)
	t.Run("embedded interpolation rejected for integer-only destination", testEmbeddedInterpolationInInteger)
}

func testEmbeddedScalarsInString(t *testing.T) {
	yamlSource := `
name: variable-types-embed-ok
description: 'host-${label}-${idx}-${ratio}-${flag}-${label}'
variables:
  label:
    type: string
  idx:
    type: integer
  ratio:
    type: number
  flag:
    type: boolean
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
`
	admitted, _, err := decodeAndValidate(t, yamlSource)
	if err != nil || admitted == nil {
		t.Fatalf("expected embedded scalar interpolation in string field to pass, got %v", err)
	}
}

func testEmbeddedInterpolationInInteger(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{name: "prefix interpolation", value: "prefix-${n}"},
		{name: "adjacent repeated tokens", value: "${n}${n}"},
		{name: "trailing whitespace", value: "${n} "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { assertEmbeddedIntegerRejected(t, tc.value) })
	}
}

func assertEmbeddedIntegerRejected(t *testing.T, value string) {
	t.Helper()
	c := &semanticCollector{}
	m := &semanticModel{}
	leaf := semanticString{
		path:          "infrastructure.web.count",
		value:         value,
		acceptedTypes: varTypeInteger,
		typed:         true,
	}
	if variable(leaf.value) {
		t.Fatalf("expected %q to be classified as embedded interpolation, not whole placeholder", value)
	}
	for _, name := range semanticVariableNames(leaf.value) {
		m.checkVariableType(c, leaf, name, integerType, false)
	}
	want := "Variable 'n' of type 'integer' is incompatible with field 'infrastructure.web.count' of type 'integer'"
	if len(c.errors) != 1 || c.errors[0].Message != want {
		t.Fatalf("findings = %+v; want single finding %q", c.errors, want)
	}
}

func TestSemanticVariableNestedFields(t *testing.T) {
	t.Run("service port rejects string variable and accepts integer variable", func(t *testing.T) {
		bad := `
name: variable-types-service-port-bad
variables:
  p:
    type: string
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
    services:
      - name: http
        port: '${p}'
`
		admitted, _, err := decodeAndValidate(t, bad)
		requireSemanticFailure(t, admitted, err,
			"Variable 'p' of type 'string' is incompatible with field 'nodes.web.services[0].port' of type 'integer'",
		)

		good := `
name: variable-types-service-port-good
variables:
  p:
    type: integer
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
    services:
      - name: http
        port: '${p}'
`
		admitted, _, err = decodeAndValidate(t, good)
		if err != nil || admitted == nil {
			t.Fatalf("expected integer port variable to pass, got %v", err)
		}
	})

	t.Run("script events map inherits duration conversion", func(t *testing.T) {
		bad := `
name: variable-types-events-bad
variables:
  when:
    type: boolean
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
scripts:
  run:
    start_time: 0
    end_time: 60
    speed: 1
    events:
      go: '${when}'
events:
  go:
    description: start
`
		admitted, _, err := decodeAndValidate(t, bad)
		requireSemanticFailure(t, admitted, err,
			"Variable 'when' of type 'boolean' is incompatible with field 'scripts.run.events.go' of type 'integer, number, or string'",
		)

		good := `
name: variable-types-events-good
variables:
  when:
    type: string
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
scripts:
  run:
    start_time: 0
    end_time: 60
    speed: 1
    events:
      go: '${when}'
events:
  go:
    description: start
`
		admitted, _, err = decodeAndValidate(t, good)
		if err != nil || admitted == nil {
			t.Fatalf("expected string duration in script events to pass, got %v", err)
		}
	})
}

func TestSemanticVariableConversionPolicies(t *testing.T) {
	t.Run("ram accepts integer and string, rejects boolean and number", func(t *testing.T) {
		for _, varType := range []string{"integer", "string"} {
			yamlSource := `
name: variable-types-ram-ok
variables:
  mem:
    type: ` + varType + `
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: '${mem}'
`
			admitted, _, err := decodeAndValidate(t, yamlSource)
			if err != nil || admitted == nil {
				t.Fatalf("expected %s variable in resources.ram to pass, got %v", varType, err)
			}
		}
		for _, varType := range []string{"boolean", "number"} {
			yamlSource := `
name: variable-types-ram-bad
variables:
  mem:
    type: ` + varType + `
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: '${mem}'
`
			admitted, _, err := decodeAndValidate(t, yamlSource)
			requireSemanticFailure(t, admitted, err,
				"Variable 'mem' of type '"+varType+"' is incompatible with field 'nodes.web.resources.ram' of type 'integer or string'",
			)
		}
	})

	t.Run("duration accepts integer, number, and string, rejects boolean", func(t *testing.T) {
		for _, varType := range []string{"integer", "number", "string"} {
			yamlSource := `
name: variable-types-dur-ok
variables:
  start:
    type: ` + varType + `
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
scripts:
  run:
    start_time: '${start}'
    end_time: 60
    speed: 1
    events:
      go: 5
events:
  go:
    description: start
`
			admitted, _, err := decodeAndValidate(t, yamlSource)
			if err != nil || admitted == nil {
				t.Fatalf("expected %s variable in scripts.run.start_time to pass, got %v", varType, err)
			}
		}
		bad := `
name: variable-types-dur-bad
variables:
  start:
    type: boolean
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
scripts:
  run:
    start_time: '${start}'
    end_time: 60
    speed: 1
    events:
      go: 5
events:
  go:
    description: start
`
		admitted, _, err := decodeAndValidate(t, bad)
		requireSemanticFailure(t, admitted, err,
			"Variable 'start' of type 'boolean' is incompatible with field 'scripts.run.start_time' of type 'integer, number, or string'",
		)
	})
}

func TestSemanticVariableDiagnostics(t *testing.T) {
	t.Run("undefined variable reports only undefined finding and no secondary mismatch", testUndefinedVariableNoSecondaryMismatch)
	t.Run("metadata, fault category, deterministic order, and sensitive value redaction", testDiagnosticMetadataAndRedaction)
	t.Run("safeDiagnosticPath strips control characters and bounds length", testSafeDiagnosticPath)
}

func testUndefinedVariableNoSecondaryMismatch(t *testing.T) {
	yamlSource := `
name: variable-types-undefined
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
infrastructure:
  web:
    count: '${missing_var}'
`
	admitted, _, err := decodeAndValidate(t, yamlSource)
	diags := requireSemanticFailure(t, admitted, err, "Undefined variable 'missing_var' referenced at 'infrastructure.web.count'")
	for _, d := range diags {
		if strings.Contains(d.Message, "incompatible") {
			t.Fatalf("unexpected secondary type mismatch for undefined variable: %+v", diags)
		}
	}
}

func testDiagnosticMetadataAndRedaction(t *testing.T) {
	const secretDefault = "SUPER_SECRET_SENTINEL_DEFAULT_9911"
	const secretAllowed = "SUPER_SECRET_SENTINEL_ALLOWED_8822"
	yamlSource := `
name: variable-types-redaction
description: '${num_var}'
variables:
  str_var:
    type: string
    default: '` + secretDefault + `'
    allowed_values:
      - '` + secretDefault + `'
      - '` + secretAllowed + `'
  num_var:
    type: integer
    default: 7
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
infrastructure:
  web:
    count: '${str_var}'
`
	admitted, _, err := decodeAndValidate(t, yamlSource)
	if cat, ok := fault.CategoryOf(err); !ok || cat != fault.InvalidInput {
		t.Fatalf("expected fault.InvalidInput, got %v", err)
	}
	diags := requireSemanticFailure(t, admitted, err,
		"Variable 'num_var' of type 'integer' is incompatible with field 'description' of type 'string'",
		"Variable 'str_var' of type 'string' is incompatible with field 'infrastructure.web.count' of type 'integer'",
	)
	if len(diags) != 2 || !strings.Contains(diags[0].Message, "'description'") || !strings.Contains(diags[1].Message, "'infrastructure.web.count'") {
		t.Fatalf("expected 2 findings in deterministic model order, got: %+v", diags)
	}
	assertDiagnosticsMetadataAndRedaction(t, diags, secretDefault, secretAllowed)
}

func assertDiagnosticsMetadataAndRedaction(t *testing.T, diags []diagnostic.Diagnostic, secrets ...string) {
	t.Helper()
	for _, d := range diags {
		if d.Code != "sdl.semantic" || d.Severity != "error" || d.Stage != "semantic_validation" {
			t.Fatalf("unexpected diagnostic metadata: %+v", d)
		}
		for _, secret := range secrets {
			if strings.Contains(d.Message, secret) {
				t.Fatalf("sensitive variable value leaked into diagnostic: %q", d.Message)
			}
		}
	}
}

func testSafeDiagnosticPath(t *testing.T) {
	got := safeDiagnosticPath("a\x00b\nc\x1fd\x7fe")
	if got != "a?b?c?d?e" {
		t.Fatalf("safeDiagnosticPath control chars = %q; want %q", got, "a?b?c?d?e")
	}
	long := strings.Repeat("x", 300)
	truncated := safeDiagnosticPath(long)
	if len(truncated) != 259 || !strings.HasSuffix(truncated, "...") {
		t.Fatalf("safeDiagnosticPath truncation len=%d suffix=%q", len(truncated), truncated[len(truncated)-5:])
	}
}

func TestSemanticVariableSchemaBounds(t *testing.T) {
	parser, err := New(source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	w := &normalizer{parser: parser, id: authoringContract}

	cases := []struct {
		name            string
		schema          map[string]any
		wantMask        variableTypeMask
		wantConstrained bool
		wantDesc        string
	}{
		{name: "unrestricted empty schema accepts all scalar types", schema: map[string]any{}, wantMask: varTypeAll, wantConstrained: false},
		{
			name: "x-raes-variable-reference branch ignored in union",
			schema: map[string]any{
				"anyOf": []any{
					map[string]any{"type": "integer"},
					map[string]any{"type": "string", "x-raes-variable-reference": true},
				},
			},
			wantMask:        varTypeInteger,
			wantConstrained: true,
		},
		{name: "container-only schema accepts no scalar types", schema: map[string]any{"type": "object"}, wantMask: 0, wantConstrained: true, wantDesc: "non-scalar"},
		{
			name: "allOf intersects constrained branches with metadata branches",
			schema: map[string]any{
				"allOf": []any{
					map[string]any{"type": "integer"},
					map[string]any{"description": "docs only"},
				},
			},
			wantMask:        varTypeInteger,
			wantConstrained: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mask, constrained, err := schemaVariableTypes(w, tc.schema, 0)
			if err != nil || constrained != tc.wantConstrained || mask != tc.wantMask {
				t.Fatalf("got mask=%v constrained=%v err=%v; want %v, %v, nil", mask, constrained, err, tc.wantMask, tc.wantConstrained)
			}
			if tc.wantDesc != "" && mask.describe() != tc.wantDesc {
				t.Fatalf("describe() = %q; want %q", mask.describe(), tc.wantDesc)
			}
		})
	}

	t.Run("unresolved ref returns operational error", func(t *testing.T) {
		assertSchemaVariableTypesOperationalError(t, w, map[string]any{"$ref": "#/$defs/DoesNotExist"}, 0)
	})
	t.Run("depth bound returns operational error", func(t *testing.T) {
		assertSchemaVariableTypesOperationalError(t, w, map[string]any{"type": "integer"}, 16)
	})
}

func assertSchemaVariableTypesOperationalError(t *testing.T, w *normalizer, schema map[string]any, depth int) {
	t.Helper()
	_, _, err := schemaVariableTypes(w, schema, depth)
	if cat, ok := fault.CategoryOf(err); !ok || cat != fault.Operational {
		t.Fatalf("expected Operational fault, got %v", err)
	}
}

func TestSemanticVariableAtomicSequences(t *testing.T) {
	t.Run("incompatible placeholder inside atomic execution_policy.scopes is rejected", testAtomicScopeMismatch)
	t.Run("compatible placeholder inside atomic execution_policy.scopes succeeds without extra explicitness records", testAtomicScopeCompatible)
	t.Run("nine-level nested domain profile binding without placeholders passes admission", testAtomicNestedBindings)
}

func testAtomicScopeMismatch(t *testing.T) {
	yamlSource := `
name: atomic-scopes-bad
variables:
  n:
    type: integer
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
execution_policy:
  default:
    policy_id: default-policy
    response: terminate
  scopes:
    - scope: /nodes/web
      policy:
        policy_id: '${n}'
        response: terminate
`
	admitted, _, err := decodeAndValidate(t, yamlSource)
	requireSemanticFailure(t, admitted, err,
		"Variable 'n' of type 'integer' is incompatible with field 'execution_policy.scopes[0].policy.policy_id' of type 'string'",
	)
}

func testAtomicScopeCompatible(t *testing.T) {
	yamlSource := `
name: atomic-scopes-good
variables:
  pol:
    type: string
nodes:
  web:
    type: compute
    resources:
      cpu: 1
      ram: 512 MiB
execution_policy:
  default:
    policy_id: default-policy
    response: terminate
  scopes:
    - scope: /nodes/web
      policy:
        policy_id: '${pol}'
        response: terminate
`
	admitted, _, err := decodeAndValidate(t, yamlSource)
	if err != nil || admitted == nil {
		t.Fatalf("expected compatible placeholder inside atomic scopes to pass, got %v", err)
	}
	records := admitted.Explicitness()
	if _, hasParent := records["execution_policy.scopes"]; !hasParent {
		t.Fatalf("expected explicitness record for execution_policy.scopes")
	}
	for path := range records {
		if strings.HasPrefix(path, "execution_policy.scopes[") {
			t.Fatalf("unexpected child explicitness record beneath atomic sequence: %q", path)
		}
	}
}

func makeTestProfileBinding(id string, child map[string]any) map[string]any {
	children := []any{}
	if child != nil {
		children = []any{child}
	}
	return map[string]any{
		"schema_version": "domain-profile-binding/v1",
		"binding_id":     id,
		"coordinate": map[string]any{
			"namespace":         "org.openrae.standard",
			"authority":         "https://openrae.org/profiles",
			"profile_id":        "repository",
			"revision":          "1.0.0",
			"definition_digest": "sha256:aab59f13afb071f88828242ca97ed2359551ff651853369d935418d07d3be35d",
		},
		"owner": map[string]any{
			"owning_contract_id": "sdl-authoring-input-v1",
			"canonical_address":  "#/agents/a/interactive_access/terminal/channel",
			"concept_family":     "relationships",
			"lifecycle_phase":    "authoring",
			"context":            "participant-interactive-access-channel",
			"use":                "constraint",
		},
		"value": map[string]any{"name": "reference-repository"},
		"provenance": map[string]any{
			"basis":         "author-supplied",
			"source_ref":    "urn:example:binding-source",
			"evidence_refs": []any{},
		},
		"children": children,
	}
}

func testAtomicNestedBindings(t *testing.T) {
	var chain map[string]any
	for i := 9; i >= 1; i-- {
		chain = makeTestProfileBinding(fmt.Sprintf("binding-%d", i), chain)
	}
	doc := map[string]any{
		"name": "nested-atomic-bindings",
		"nodes": map[string]any{
			"n": map[string]any{
				"type":      "compute",
				"resources": map[string]any{"cpu": 1, "ram": "512 MiB"},
				"services":  []any{map[string]any{"name": "web", "port": 80}},
			},
		},
		"entities": map[string]any{"e": map[string]any{}},
		"accounts": map[string]any{"u": map[string]any{"username": "u", "node": "n"}},
		"agents": map[string]any{
			"a": map[string]any{
				"affiliations":      []any{"e"},
				"starting_accounts": []any{"u"},
				"authority_anchors": []any{"n"},
				"operating_scope":   []any{"web"},
				"interactive_access": map[string]any{
					"terminal": map[string]any{
						"target_ref":  "nodes.n",
						"account_ref": "accounts.u",
						"channel":     chain,
					},
				},
			},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	admitted, _, err := decodeAndValidate(t, string(raw))
	if err != nil || admitted == nil {
		t.Fatalf("expected 9-level nested domain profile binding to pass admission, got admitted=%v err=%v", admitted, err)
	}
}

func TestSemanticVariableImportedModules(t *testing.T) {
	parser, err := New(source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}

	t.Run("imported module coercible string default in integer cpu is rejected before binding", func(t *testing.T) {
		root := []byte("name: root\nimports: [{path: shared.yaml, namespace: lib}]\n")
		child := []byte(`
name: shared
module:
  id: example/shared
  version: 1.0.0
  parameters: [cores]
  exports:
    nodes: [web]
variables:
  cores:
    type: string
    default: '2'
nodes:
  web:
    type: compute
    resources:
      cpu: '${cores}'
      ram: 512 MiB
`)
		_, err := parser.Decode(Request{
			Source: root,
			Name:   "main.yaml",
			FS:     fstest.MapFS{"main.yaml": {Data: root}, "shared.yaml": {Data: child}},
		})
		requireSemanticFailure(t, nil, err,
			"Variable 'cores' of type 'string' is incompatible with field 'nodes.web.resources.cpu' of type 'integer'",
		)
	})

	t.Run("imported module explicitly supplied string parameter in integer cpu is rejected before binding", func(t *testing.T) {
		root := []byte("name: root\nimports: [{path: shared.yaml, namespace: lib, parameters: {cores: '2'}}]\n")
		child := []byte(`
name: shared
module:
  id: example/shared
  version: 1.0.0
  parameters: [cores]
  exports:
    nodes: [web]
variables:
  cores:
    type: string
    required: true
nodes:
  web:
    type: compute
    resources:
      cpu: '${cores}'
      ram: 512 MiB
`)
		_, err := parser.Decode(Request{
			Source: root,
			Name:   "main.yaml",
			FS:     fstest.MapFS{"main.yaml": {Data: root}, "shared.yaml": {Data: child}},
		})
		requireSemanticFailure(t, nil, err,
			"Variable 'cores' of type 'string' is incompatible with field 'nodes.web.resources.cpu' of type 'integer'",
		)
	})

	t.Run("imported module compatible integer parameter in integer cpu succeeds", func(t *testing.T) {
		root := []byte("name: root\nimports: [{path: shared.yaml, namespace: lib, parameters: {cores: 2}}]\n")
		child := []byte(`
name: shared
module:
  id: example/shared
  version: 1.0.0
  parameters: [cores]
  exports:
    nodes: [web]
variables:
  cores:
    type: integer
    required: true
nodes:
  web:
    type: compute
    resources:
      cpu: '${cores}'
      ram: 512 MiB
`)
		doc, err := parser.Decode(Request{
			Source: root,
			Name:   "main.yaml",
			FS:     fstest.MapFS{"main.yaml": {Data: root}, "shared.yaml": {Data: child}},
		})
		if err != nil {
			t.Fatalf("expected compatible imported module to decode, got %v", err)
		}
		admitted, _, err := parser.Validate(doc)
		if err != nil || admitted == nil {
			t.Fatalf("expected compatible imported module to pass validation, got %v", err)
		}
	})
}
