// Package contractvalue owns shared helpers for contract binding and diagnostic values.
package contractvalue

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// FieldValue returns the value of field, or the zero value of T when field is missing or null.
//
//nolint:ireturn // Generic helper returns the caller's field value type T.
func FieldValue[T any](field binding.Field[T]) T {
	value, _ := field.Value()
	return value
}

// CopyDiagnostics returns an independent copy of input and each non-nil diagnostic Range.
func CopyDiagnostics(input []diagnostic.Diagnostic) []diagnostic.Diagnostic {
	out := slices.Clone(input)
	for i := range out {
		if out[i].Range != nil {
			copied := *out[i].Range
			out[i].Range = &copied
		}
	}
	return out
}
