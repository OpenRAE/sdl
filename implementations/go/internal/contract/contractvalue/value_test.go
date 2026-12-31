package contractvalue

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

func TestFieldValue(t *testing.T) {
	t.Parallel()

	t.Run("missing field returns zero value", func(t *testing.T) {
		t.Parallel()
		var field binding.Field[string]
		if got := FieldValue(field); got != "" {
			t.Fatalf("FieldValue(missing) = %q, want empty string", got)
		}
	})

	t.Run("null field returns zero value", func(t *testing.T) {
		t.Parallel()
		var field binding.Field[int]
		if err := json.Unmarshal([]byte("null"), &field); err != nil {
			t.Fatalf("Unmarshal null: %v", err)
		}
		if got := FieldValue(field); got != 0 {
			t.Fatalf("FieldValue(null) = %d, want 0", got)
		}
	})

	t.Run("explicit zero scalar returns zero value", func(t *testing.T) {
		t.Parallel()
		var field binding.Field[int]
		if err := json.Unmarshal([]byte("0"), &field); err != nil {
			t.Fatalf("Unmarshal 0: %v", err)
		}
		if !field.Present() || field.Null() {
			t.Fatal("expected explicit zero field to be present and non-null")
		}
		if got := FieldValue(field); got != 0 {
			t.Fatalf("FieldValue(0) = %d, want 0", got)
		}
	})

	t.Run("scalar and collection fields return stored value", func(t *testing.T) {
		t.Parallel()
		var strField binding.Field[string]
		if err := json.Unmarshal([]byte(`"hello"`), &strField); err != nil {
			t.Fatalf("Unmarshal string: %v", err)
		}
		if got := FieldValue(strField); got != "hello" {
			t.Fatalf("FieldValue(string) = %q, want %q", got, "hello")
		}

		var sliceField binding.Field[[]string]
		if err := json.Unmarshal([]byte(`["a","b"]`), &sliceField); err != nil {
			t.Fatalf("Unmarshal slice: %v", err)
		}
		want := []string{"a", "b"}
		if got := FieldValue(sliceField); !reflect.DeepEqual(got, want) {
			t.Fatalf("FieldValue(slice) = %#v, want %#v", got, want)
		}
	})
}

func TestCopyDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("nil stays nil", func(t *testing.T) {
		t.Parallel()
		if got := CopyDiagnostics(nil); got != nil {
			t.Fatalf("CopyDiagnostics(nil) = %#v, want nil", got)
		}
	})

	t.Run("non-nil empty stays non-nil empty", func(t *testing.T) {
		t.Parallel()
		got := CopyDiagnostics([]diagnostic.Diagnostic{})
		if got == nil {
			t.Fatal("CopyDiagnostics([]diagnostic.Diagnostic{}) returned nil")
		}
		if len(got) != 0 {
			t.Fatalf("len = %d, want 0", len(got))
		}
	})

	t.Run("clones slice and range pointers independently", func(t *testing.T) {
		t.Parallel()
		sharedRange := &diagnostic.Range{
			StartLine:   2,
			StartColumn: 4,
			EndLine:     2,
			EndColumn:   10,
		}
		input := []diagnostic.Diagnostic{
			{
				Domain:   "processor",
				Code:     "E1",
				Severity: "error",
				Address:  "a.b",
				Message:  "first",
				Range:    sharedRange,
			},
			{
				Domain:   "processor",
				Code:     "E2",
				Severity: "warning",
				Address:  "c.d",
				Message:  "second",
				Range:    sharedRange,
			},
			{
				Domain:   "processor",
				Code:     "E3",
				Severity: "error",
				Address:  "e.f",
				Message:  "no range",
			},
		}
		got := CopyDiagnostics(input)
		if !reflect.DeepEqual(got, input) {
			t.Fatalf("CopyDiagnostics mismatch:\ngot:  %#v\nwant: %#v", got, input)
		}
		if got[0].Range == sharedRange || got[1].Range == sharedRange || got[0].Range == got[1].Range {
			t.Fatal("expected each copied diagnostic to own an independent Range pointer")
		}
		// Mutate input and verify copy is unaffected.
		sharedRange.StartLine = 99
		input[0].Message = "mutated"
		if got[0].Range.StartLine != 2 || got[1].Range.StartLine != 2 {
			t.Fatalf("mutating source Range affected copy: %+v, %+v", got[0].Range, got[1].Range)
		}
		if got[0].Message != "first" {
			t.Fatalf("mutating source slice affected copy: %q", got[0].Message)
		}
		if got[2].Range != nil {
			t.Fatalf("expected nil Range to remain nil, got %+v", got[2].Range)
		}
	})
}
