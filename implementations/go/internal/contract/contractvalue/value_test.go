package contractvalue

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

func unmarshalField[T any](t *testing.T, raw string) binding.Field[T] {
	t.Helper()
	var field binding.Field[T]
	if err := json.Unmarshal([]byte(raw), &field); err != nil {
		t.Fatalf("Unmarshal %s: %v", raw, err)
	}
	return field
}

func TestFieldValue(t *testing.T) {
	t.Parallel()

	var missing binding.Field[string]
	if got := FieldValue(missing); got != "" {
		t.Fatalf("FieldValue(missing) = %q, want empty string", got)
	}

	nullField := unmarshalField[int](t, "null")
	if got := FieldValue(nullField); got != 0 {
		t.Fatalf("FieldValue(null) = %d, want 0", got)
	}

	zeroField := unmarshalField[int](t, "0")
	if !zeroField.Present() || zeroField.Null() || FieldValue(zeroField) != 0 {
		t.Fatal("expected explicit zero field to be present, non-null, and return 0")
	}

	if got := FieldValue(unmarshalField[string](t, `"hello"`)); got != "hello" {
		t.Fatalf("FieldValue(string) = %q, want %q", got, "hello")
	}

	want := []string{"a", "b"}
	if got := FieldValue(unmarshalField[[]string](t, `["a","b"]`)); !slices.Equal(got, want) {
		t.Fatalf("FieldValue(slice) = %#v, want %#v", got, want)
	}
}

func TestCopyDiagnostics(t *testing.T) {
	t.Parallel()

	if got := CopyDiagnostics(nil); got != nil {
		t.Fatalf("CopyDiagnostics(nil) = %#v, want nil", got)
	}

	empty := CopyDiagnostics([]diagnostic.Diagnostic{})
	if empty == nil || len(empty) != 0 {
		t.Fatalf("CopyDiagnostics(empty) = %#v, want non-nil empty slice", empty)
	}

	sharedRange := &diagnostic.Range{StartLine: 2, StartColumn: 4, EndLine: 2, EndColumn: 10}
	input := []diagnostic.Diagnostic{
		{Domain: "processor", Code: "E1", Severity: "error", Address: "a.b", Message: "first", Range: sharedRange},
		{Domain: "processor", Code: "E2", Severity: "warning", Address: "c.d", Message: "second", Range: sharedRange},
		{Domain: "processor", Code: "E3", Severity: "error", Address: "e.f", Message: "no range"},
	}
	got := CopyDiagnostics(input)
	if !slices.EqualFunc(got, input, equalDiagnostic) {
		t.Fatalf("CopyDiagnostics mismatch:\ngot:  %#v\nwant: %#v", got, input)
	}
	if got[0].Range == sharedRange || got[1].Range == sharedRange || got[0].Range == got[1].Range {
		t.Fatal("expected each copied diagnostic to own an independent Range pointer")
	}
	sharedRange.StartLine = 99
	input[0].Message = "mutated"
	if got[0].Range.StartLine != 2 || got[1].Range.StartLine != 2 || got[0].Message != "first" || got[2].Range != nil {
		t.Fatalf("source mutation leaked into copy: %#v", got)
	}
}

func equalDiagnostic(a, b diagnostic.Diagnostic) bool {
	if (a.Range == nil) != (b.Range == nil) {
		return false
	}
	if a.Range != nil && *a.Range != *b.Range {
		return false
	}
	a.Range, b.Range = nil, nil
	return a == b
}
