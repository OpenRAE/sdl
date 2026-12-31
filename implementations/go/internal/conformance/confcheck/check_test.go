package confcheck

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

func TestSameSet(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		left  []string
		right []string
		want  bool
	}{
		{name: "both nil", left: nil, right: nil, want: true},
		{name: "nil and empty", left: nil, right: []string{}, want: true},
		{name: "empty and nil", left: []string{}, right: nil, want: true},
		{name: "reordered", left: []string{"b", "a"}, right: []string{"a", "b"}, want: true},
		{name: "duplicates", left: []string{"a", "a", "b"}, right: []string{"b", "a", "b"}, want: true},
		{name: "left superset", left: []string{"a", "b"}, right: []string{"a"}, want: false},
		{name: "right superset", left: []string{"a"}, right: []string{"a", "b"}, want: false},
		{name: "disjoint", left: []string{"a"}, right: []string{"b"}, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := SameSet(tc.left, tc.right); got != tc.want {
				t.Fatalf("SameSet(%v, %v) = %v, want %v", tc.left, tc.right, got, tc.want)
			}
		})
	}
}

func TestNewDiagnostic(t *testing.T) {
	t.Parallel()

	got := NewDiagnostic("CONF-001", "subject.path", "mismatch detected")
	want := diagnostic.Diagnostic{
		Domain:   "conformance",
		Code:     "CONF-001",
		Severity: "error",
		Address:  "subject.path",
		Message:  "mismatch detected",
	}
	if !cmp.Equal(got, want) {
		t.Fatalf("NewDiagnostic(...) = %#v, want %#v", got, want)
	}
}
