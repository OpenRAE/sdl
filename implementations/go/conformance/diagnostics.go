package conformance

import "github.com/OpenRAE/rae/implementations/go/contract/diagnostic"

// Diagnostic codes of the conformance domain.
const (
	CodeSchemaInvalid          = "conformance.schema-invalid"
	CodeSemanticInvalid        = "conformance.semantic-invalid"
	CodeSemanticContext        = "conformance.semantic-context-required"
	CodeContractUnknown        = "conformance.contract-unknown"
	CodeContextFailed          = "conformance.context-resolution-failed"
	CodeObservabilityInvalid   = "conformance.observability-evidence-invalid"
	CodeProfileLoadFailed      = "conformance.profile-load-failed"
	CodeFixtureMissing         = "conformance.fixture-missing"
	codeProcessorParseRefused  = "conformance.processor-parse-refused"
	codeProcessorCheckFailed   = "conformance.processor-check-failed"
	codeProcessorManifest      = "conformance.processor-manifest-invalid"
	codeProcessorUnverified    = "conformance.processor-feature-unverified"
	codeProcessorPlan          = "conformance.processor-plan-incomplete"
	codeProcessorBackend       = "conformance.processor-backend-mismatch"
	codeProcessorBindings      = "conformance.processor-bindings-missing"
	codeProcessorProbesMissing = "conformance.processor-probes-missing"
	codeProcessorDiagnostic    = "conformance.processor-diagnostic"
)

const severityError = "error"

// hasError reports whether any diagnostic has error severity.
func hasError(diagnostics []diagnostic.Diagnostic) bool {
	for _, item := range diagnostics {
		if item.Severity == severityError {
			return true
		}
	}
	return false
}
