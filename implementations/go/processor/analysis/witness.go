package analysis

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// witnessPhaseOwner supplies only the native closed-phase facts required by
// satisfiability admission. It cannot admit materialization or project nodes.
// The admission callback has no context argument, so parse carries the caller's cancellation.
type witnessPhaseOwner struct {
	parse func(source []byte) (sdl.Scenario, error)
}

func newWitnessPhaseOwner(ctx context.Context) witnessPhaseOwner {
	return witnessPhaseOwner{parse: func(source []byte) (sdl.Scenario, error) {
		return sdl.ParseWithContext(ctx, source, sdl.DefaultParseOptions())
	}}
}

func (o witnessPhaseOwner) CompileMaterialization(request admission.MaterializationCompileRequest) (admission.MaterializationCompilation, error) {
	if request.ContractID != "instantiated-scenario-v1" || request.Plan.ContractID() != "" || len(request.Predecessor) != 0 {
		return admission.MaterializationCompilation{}, invalidAnalysis()
	}
	scenario, err := o.parse(request.Source)
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	instance, err := sdl.AdmitInstantiated(scenario)
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	document, err := sdl.DocumentBytes(instance)
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	full, err := sdl.DocumentBytes(instance)
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	return admission.MaterializationCompilation{SourceSHA256: digest.SHA256(request.Source), Document: document, FullDocument: full}, nil
}
func (witnessPhaseOwner) NormalizeMaterializationNode(admission.MaterializationNodeProjection) (json.RawMessage, error) {
	return nil, invalidAnalysis()
}
