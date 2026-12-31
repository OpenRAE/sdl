// Package confcheck owns shared conformance comparison and diagnostic helpers.
package confcheck

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// SameSet reports whether left and right contain the same string elements,
// ignoring order and duplicates.
func SameSet(left, right []string) bool {
	for _, item := range left {
		if !slices.Contains(right, item) {
			return false
		}
	}
	for _, item := range right {
		if !slices.Contains(left, item) {
			return false
		}
	}
	return true
}

// NewDiagnostic returns an error diagnostic in the conformance domain.
func NewDiagnostic(code, address, message string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{
		Domain:   "conformance",
		Code:     code,
		Severity: "error",
		Address:  address,
		Message:  message,
	}
}
