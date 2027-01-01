package processor

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/contractvalue"
)

type participantOutcomeRule struct {
	sources               []participantOutcomeSourceDeclaration
	targets               []participantOutcomeTargetDeclaration
	Name                  string          `json:"name"`
	Spec                  json.RawMessage `json:"spec"`
	RuleName              string          `json:"rule_name"`
	SemanticVersion       string          `json:"semantic_version"`
	ParticipantScope      string          `json:"participant_scope"`
	ObservationPointBasis string          `json:"observation_point_basis"`
	InterpretationBasis   string          `json:"interpretation_basis"`
	SourceLayers          []string        `json:"source_layers"`
	SourceRefs            []string        `json:"source_refs"`
	TargetLayers          []string        `json:"target_layers"`
	TargetRefs            []string        `json:"target_refs"`
	EvidenceRefs          []string        `json:"evidence_refs"`
	Limitations           []string        `json:"limitations"`
}

func (state *compilerState) outcomeReference(layer, ref string, source bool) string {
	switch layer {
	case "participant_action_outcome":
		if source {
			return state.address(termParticipant, termActionContract, ref)
		}
	case "objective_result":
		return state.address(termEvaluation, termObjective, ref)
	case "workflow_result":
		return state.address(termOrchestration, termWorkflow, ref)
	case "evaluation_result":
		return state.address(termEvaluation, termEvaluation, ref)
	}
	return ref
}
func (state *compilerState) compileOutcomeRules() {
	rules := contractvalue.FieldValue(state.input.model.OutcomeInterpretationRules)
	state.outcomes = map[string]participantOutcomeRule{}
	for _, name := range orderedNames(rules, state.names(termOutcomeInterpretationRules)) {
		source := rules[name]
		output := participantOutcomeRule{Name: name, Spec: rawJSON(source), RuleName: name, SemanticVersion: contractvalue.FieldValue(source.SemanticVersion), ParticipantScope: contractvalue.FieldValue(source.ParticipantScope), ObservationPointBasis: contractvalue.FieldValue(source.ObservationPointBasis), InterpretationBasis: contractvalue.FieldValue(source.InterpretationBasis), SourceLayers: []string{}, SourceRefs: []string{}, TargetLayers: []string{}, TargetRefs: []string{}, EvidenceRefs: nonNilStrings(contractvalue.FieldValue(source.EvidenceRefs)), Limitations: nonNilStrings(contractvalue.FieldValue(source.Limitations))}
		for _, binding := range contractvalue.FieldValue(source.SourceBindings) {
			layer := contractvalue.FieldValue(binding.SourceLayer)
			output.SourceLayers = append(output.SourceLayers, layer)
			output.SourceRefs = append(output.SourceRefs, state.outcomeReference(layer, contractvalue.FieldValue(binding.Ref), true))
			output.sources = append(output.sources, participantOutcomeSourceDeclaration{ID: contractvalue.FieldValue(binding.SourceId), Layer: layer, Ref: output.SourceRefs[len(output.SourceRefs)-1], EvidenceRefs: contractvalue.FieldValue(binding.EvidenceRefs), ProvenanceRefs: contractvalue.FieldValue(binding.ProvenanceRefs)})
		}
		for _, binding := range contractvalue.FieldValue(source.TargetBindings) {
			layer := contractvalue.FieldValue(binding.TargetLayer)
			output.TargetLayers = append(output.TargetLayers, layer)
			output.TargetRefs = append(output.TargetRefs, state.outcomeReference(layer, contractvalue.FieldValue(binding.Ref), false))
			output.targets = append(output.targets, participantOutcomeTargetDeclaration{ID: contractvalue.FieldValue(binding.TargetId), Layer: layer, Ref: output.TargetRefs[len(output.TargetRefs)-1], EvidenceRefs: contractvalue.FieldValue(binding.EvidenceRefs), Limitations: contractvalue.FieldValue(binding.Limitations), Governance: participantOptionalString(contractvalue.FieldValue(binding.GovernanceRef))})
		}
		address := state.address(termParticipant, termOutcomeInterpretationRule, name)
		state.outcomes[address] = output
		state.model.ParticipantResources = append(state.model.ParticipantResources, Resource{Address: address, Name: name, Domain: termParticipant, Kind: termOutcomeInterpretationRule, Payload: state.payload(output)})
	}
}
