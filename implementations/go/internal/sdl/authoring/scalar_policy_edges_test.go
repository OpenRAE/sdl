package authoring

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestScalarPolicyConversionsPreserveStrictAndCoercingKinds(t *testing.T) {
	for _, test := range []struct {
		name   string
		value  any
		shapes []string
		want   any
		refuse bool
	}{
		{"true as number", true, []string{numberType}, json.Number("1.0"), false},
		{"false as number", false, []string{numberType}, json.Number("0.0"), false},
		{"integer text", "7", []string{integerType}, json.Number("7"), false},
		{"boolean text", "yes", []string{booleanType}, true, false},
		{"strict integer text", "7", []string{"integer!"}, nil, true},
		{"strict number text", "7", []string{strictNumberShape}, nil, true},
		{"strict numeric token", json.Number("2.5"), []string{strictNumberShape}, json.Number("2.5"), false},
		{"fractional number", float64(2.5), []string{numberType}, json.Number("2.5"), false},
		{"unknown shape", "value", []string{"custom"}, "value", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := coerceScalar(test.value, test.shapes)
			if (err != nil) != test.refuse {
				t.Fatalf("scalar refusal=%v", err)
			}
			if !test.refuse {
				if diff := cmp.Diff(test.want, got); diff != "" {
					t.Fatal(diff)
				}
			}
		})
	}
}

func TestScalarBoundsVisitNestedMembersAndRefuseInvalidDefinitions(t *testing.T) {
	policy := scalarPolicy{Minimum: new("0"), Maximum: new("2")}
	if err := scalarBounds([]any{json.Number("1"), map[string]any{"value": json.Number("2")}}, policy); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{json.Number("NaN"), json.Number("-1"), json.Number("2.1"), []any{json.Number("3")}, map[string]any{"x": json.Number("3")}} {
		if scalarBounds(value, policy) == nil {
			t.Fatalf("out-of-range nested scalar accepted: %v", value)
		}
	}
	for _, bad := range []scalarPolicy{{Minimum: new("invalid")}, {Maximum: new("invalid")}} {
		if scalarBounds(json.Number("1"), bad) == nil {
			t.Fatal("invalid scalar bound definition accepted")
		}
	}
	if scalarBounds("not-a-number", policy) != nil {
		t.Fatal("numeric bounds changed a nonnumeric shape")
	}
	if childPolicy(nil).Minimum != nil || childPolicy(&policy).Minimum == nil {
		t.Fatal("optional child policy changed")
	}
}

// integerField runs the early check of one model field for one contract.
func integerField(t *testing.T, id, model, name string, value any) (any, error) {
	t.Helper()
	walk := normalizer{parser: operationParser(t), id: id, workingLimit: 1 << 20}
	return walk.memoField("#/$defs/"+model, name, value)
}

type integerFieldCase struct {
	model, name string
	accepted    map[string]any
	refused     []any
}

func (c integerFieldCase) check(t *testing.T, id string) {
	t.Helper()
	for want, value := range c.accepted {
		got, err := integerField(t, id, c.model, c.name, value)
		if err != nil || got != json.Number(want) {
			t.Errorf("%s %s.%s: %v = %v, %v; want %s", id, c.model, c.name, value, got, err, want)
		}
	}
	for _, value := range c.refused {
		if got, err := integerField(t, id, c.model, c.name, value); !cmp.Equal(err, invalid(), cmp.AllowUnexported(fault.Error{})) {
			t.Errorf("%s %s.%s: %v = %v, %v; want a model refusal", id, c.model, c.name, value, got, err)
		}
	}
	for _, value := range []any{nil, "${count}"} {
		if got, err := integerField(t, id, c.model, c.name, value); err != nil || got != value {
			t.Errorf("%s %s.%s: %v = %v, %v; want no change", id, c.model, c.name, value, got, err)
		}
	}
}

// A lost layout limit must fail here for each contract that has these models.
func TestLayoutIntegerLimits(t *testing.T) {
	malformed := []any{json.Number("0"), "0", "-1", "1.0", "1e0", float64(1), true, "", "${Bad Name}", []any{json.Number("1")}}
	const large = "123456789012345678901234567890"
	cases := []integerFieldCase{
		{"ServicePort", "port", map[string]any{"1": json.Number("1"), "65535": "65535", "7": " 0007 "}, append([]any{json.Number("65536"), large}, malformed...)},
		{"Resources", "cpu", map[string]any{"1": "0001", large: json.Number(large)}, malformed},
		{"InfraNode", "count", map[string]any{"1": "0001", large: json.Number(large)}, malformed},
	}
	parser := operationParser(t)
	covered := 0
	for _, id := range slices.Sorted(maps.Keys(parser.schemas)) {
		if resolve(parser.schemas[id], "#/$defs/ServicePort") == nil {
			continue
		}
		covered++
		for _, c := range cases {
			c.check(t, id)
		}
	}
	if covered < 3 {
		t.Fatalf("only %d contracts have the models", covered)
	}
}

func TestConditionIntegerLimits(t *testing.T) {
	for name, minimum := range map[string]int{"interval": 1, "timeout": 1, "retries": 0, "start_period": 0} {
		first, below := strconv.Itoa(minimum), strconv.Itoa(minimum-1)
		integerFieldCase{"Condition", name, map[string]any{first: first, "99": json.Number("99")}, []any{below, json.Number(below), "1.0", float64(1), false}}.check(t, authoringContract)
	}
}

func TestIntegerFieldWorkAccounting(t *testing.T) {
	walk := normalizer{parser: operationParser(t), id: authoringContract, workingLimit: 5}
	port := func(value any) error {
		_, err := walk.memoField("#/$defs/ServicePort", "port", value)
		return err
	}
	for _, value := range []any{"65536", "0", "1.0", json.Number("70000")} {
		if port(value) == nil {
			t.Fatalf("accepted port %v", value)
		}
	}
	if len(walk.scalars) != 0 || len(walk.fields) != 0 {
		t.Fatal("a refused port used scalar storage")
	}
	// The three spellings share one canonical scalar of two bytes.
	for _, value := range []any{"0080", json.Number("80"), " 80 ", "0080"} {
		if err := port(value); err != nil || walk.scalarRemaining != 3 {
			t.Fatalf("port %v: %v, remaining %d", value, err, walk.scalarRemaining)
		}
	}
	if port("8080") == nil {
		t.Fatal("a port exceeded the scalar allowance")
	}
}
