package value

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSetOf(t *testing.T) {
	t.Parallel()

	t.Run("nil returns fresh non-nil empty map", func(t *testing.T) {
		t.Parallel()
		got := SetOf(nil)
		if got == nil {
			t.Fatal("SetOf(nil) returned nil map, want non-nil empty map")
		}
		if len(got) != 0 {
			t.Fatalf("len(SetOf(nil)) = %d, want 0", len(got))
		}
	})

	t.Run("empty returns fresh non-nil empty map", func(t *testing.T) {
		t.Parallel()
		first := SetOf([]string{})
		second := SetOf([]string{})
		if first == nil || second == nil {
			t.Fatal("SetOf([]string{}) returned nil map")
		}
		first["a"] = true
		if second["a"] {
			t.Fatal("mutating first map affected second map")
		}
	})

	t.Run("deduplicates entries", func(t *testing.T) {
		t.Parallel()
		got := SetOf([]string{"alpha", "beta", "alpha", ""})
		want := map[string]bool{"alpha": true, "beta": true, "": true}
		if !maps.Equal(got, want) {
			t.Fatalf("SetOf(...) = %v, want %v", got, want)
		}
	})
}

func TestStringValues(t *testing.T) {
	t.Parallel()

	t.Run("nil marshals as empty JSON array", func(t *testing.T) {
		t.Parallel()
		got := StringValues(nil)
		if got == nil {
			t.Fatal("StringValues(nil) returned nil slice, want non-nil empty slice")
		}
		raw, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("json.Marshal(StringValues(nil)) error = %v", err)
		}
		if string(raw) != "[]" {
			t.Fatalf("json.Marshal(StringValues(nil)) = %s, want []", raw)
		}
	})

	t.Run("empty marshals as empty JSON array", func(t *testing.T) {
		t.Parallel()
		got := StringValues([]string{})
		raw, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("json.Marshal(StringValues([]string{})) error = %v", err)
		}
		if string(raw) != "[]" {
			t.Fatalf("json.Marshal(StringValues([]string{})) = %s, want []", raw)
		}
	})

	t.Run("preserves order duplicates and independent storage", func(t *testing.T) {
		t.Parallel()
		items := []string{"b", "a", "b"}
		got := StringValues(items)
		items[0] = "mutated"
		want := []any{"b", "a", "b"}
		if !cmp.Equal(got, want) {
			t.Fatalf("StringValues(...) = %#v, want %#v", got, want)
		}
	})
}
