package admission

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSDLFieldRecordsFailClosed(t *testing.T) {
	for _, raw := range []string{`{}`, `null`, `{"X":{}}`, `{"X":{"id":"unknown"}}`, `{"":{"id":"portable"}}`, `{"X":{"":"portable"}}`, `{"X":{"id":"nullable-unknown"}}`, `{"X":{"id":"list-"}}`, `{"X":{"id":"` + strings.Repeat("list-", 17) + `portable"}}`} {
		if _, err := decodeSDLFieldRules(raw); err == nil {
			t.Errorf("accepted invalid record shape: %s", raw)
		}
	}
	if _, err := readSDLFieldRules(); err != nil {
		t.Fatal(err)
	}
}

type sdlPortCase struct {
	name  string
	model string
	value map[string]any
	want  error
}

func checkSDLPortCases(t *testing.T, cases []sdlPortCase) {
	t.Helper()
	owner, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.model+"/"+c.name, func(t *testing.T) {
			// The comparison includes the member that the refusal names.
			got := owner.definitions[c.model](c.value)
			if diff := cmp.Diff(c.want, got, cmp.Exporter(func(reflect.Type) bool { return true })); diff != "" {
				t.Errorf("%v: %s", c.value, diff)
			}
		})
	}
}

func TestSDLPortRulePrecedence(t *testing.T) {
	number := func(text string) any { return json.Number(text) }
	const listener, published, reference = "RuntimeServiceListener", "RuntimePublishedPort", "RuntimePublishedPortRef"
	cases := []sdlPortCase{
		{"no port", listener, map[string]any{}, nil},
		{"null port", listener, map[string]any{"port": nil}, nil},
		{"port and socket", listener, map[string]any{"port": number("80"), "protocol": "unix"}, invalid()},
	}
	for _, model := range []string{published, reference} {
		cases = append(cases,
			sdlPortCase{"no container port", model, map[string]any{}, invalid()},
			sdlPortCase{"null container port", model, map[string]any{"container_port": nil}, memberInvalid("container_port")},
			sdlPortCase{"null host port", model, map[string]any{"container_port": number("80"), "host_port": nil}, nil},
			sdlPortCase{"first member in order", model, map[string]any{"container_port": number("0"), "host_port": number("0")}, memberInvalid("container_port")},
			sdlPortCase{"member before model", model, map[string]any{"container_port": number("80"), "host_port": number("0"), "host_ip": "bad address"}, memberInvalid("host_port")},
			sdlPortCase{"model after member", model, map[string]any{"container_port": number("80"), "host_ip": "bad address"}, invalid()},
		)
	}
	for _, field := range []struct{ model, name string }{{listener, "port"}, {published, "container_port"}, {published, "host_port"}, {reference, "container_port"}, {reference, "host_port"}} {
		with := func(port any) map[string]any {
			value := map[string]any{field.name: port}
			if field.name == "host_port" {
				value["container_port"] = number("80")
			}
			return value
		}
		for name, port := range map[string]any{"minimum": number("1"), "maximum": number("65535"), "variable": "${port}"} {
			cases = append(cases, sdlPortCase{field.name + " " + name, field.model, with(port), nil})
		}
		for name, port := range map[string]any{"zero": number("0"), "above maximum": number("65536"), "decimal": number("1.0"), "exponent": number("1e0"), "float": float64(1), "text": "80", "empty": "", "bad variable": "${Bad Name}", "boolean": true} {
			cases = append(cases, sdlPortCase{field.name + " " + name, field.model, with(port), memberInvalid(field.name)})
		}
	}
	checkSDLPortCases(t, cases)
}

func TestSDLServicePortNumericForms(t *testing.T) {
	const service = "ServicePort"
	cases := []sdlPortCase{{"no port", service, map[string]any{}, invalid()}}
	for name, port := range map[string]any{"minimum": json.Number("1"), "maximum": json.Number("65535"), "decimal": json.Number("1.0"), "exponent": json.Number("1e0"), "variable": "${port}"} {
		cases = append(cases, sdlPortCase{name, service, map[string]any{"port": port}, nil})
	}
	for name, port := range map[string]any{"null": nil, "zero": json.Number("0"), "above maximum": json.Number("65536"), "fraction": json.Number("1.5"), "float": float64(1), "text": "80", "bad variable": "${Bad Name}"} {
		cases = append(cases, sdlPortCase{name, service, map[string]any{"port": port}, invalid()})
	}
	checkSDLPortCases(t, cases)
}
