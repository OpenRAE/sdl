package processor

import (
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/contractvalue"
)

func (state *compilerState) compileBehaviorSpecifications() {
	specifications := contractvalue.FieldValue(state.input.model.BehaviorSpecifications)
	state.specifications = map[string]participantSpecification{}
	findings := []diagnostic.Diagnostic{}
	for _, name := range orderedNames(specifications, state.names(termBehaviorSpecifications)) {
		source := specifications[name]
		address := state.address(termParticipant, termBehaviorSpecification, name)
		participants, local := state.selectParticipants(participantSelector{contractvalue.FieldValue(source.ParticipantRefs), contractvalue.FieldValue(source.ParticipantRoleRefs)}, address, false)
		findings = append(findings, local...)
		actions, local := state.participantReferences(contractvalue.FieldValue(source.ActionContractRefs), termActionContracts, termActionContract, address, "participant.behavior-specification-action-contract-ref-unbound", "participant action contract")
		findings = append(findings, local...)
		observations, local := state.participantReferences(contractvalue.FieldValue(source.ObservationBoundaryRefs), termObservationBoundaries, termObservationBoundary, address, "participant.behavior-specification-observation-boundary-ref-unbound", "participant observation boundary")
		findings = append(findings, local...)
		outcomes, local := state.participantReferences(contractvalue.FieldValue(source.OutcomeInterpretationRuleRefs), termOutcomeInterpretationRules, termOutcomeInterpretationRule, address, "participant.behavior-specification-outcome-rule-ref-unbound", "participant outcome interpretation rule")
		findings = append(findings, local...)
		scope := state.runtimeAddressesFor(contractvalue.FieldValue(source.AuthorityScopeRefs), "authority-scope")
		mixed := state.compileMixed(name, contractvalue.FieldValue(source.MixedControl))
		findings = append(findings, mixed.diagnostics...)
		context := state.contextByOwner["behavior_specifications."+name]
		if context == nil {
			context = []controlContextSelection{}
		}
		output := participantSpecification{Name: name, Spec: state.participantSpecificationSource(name), ControlContext: context, SpecName: name, SemanticVersion: contractvalue.FieldValue(source.SemanticVersion), LifecycleState: contractvalue.FieldValue(source.LifecycleState), ParticipantAddresses: participants, ParticipantRoleRefs: nonNilStrings(contractvalue.FieldValue(source.ParticipantRoleRefs)), ActionContractAddresses: actions, ObservationBoundaryAddresses: observations, OutcomeInterpretationRuleAddresses: outcomes, AuthorityScopeRefs: nonNilStrings(contractvalue.FieldValue(source.AuthorityScopeRefs)), AuthorityScopeAddresses: scope, BehaviorMode: rawString(contractvalue.FieldValue(source.BehaviorMode)), AutonomousExecution: state.compileShortagePolicy(state.compileAutonomous(name, participants, contractvalue.FieldValue(source.AutonomousExecution)), rawJSON(source.BudgetShortagePolicy)), MixedControlParticipantAddress: mixed.participant, MixedControlPolicyRevision: mixed.revision, MixedControlOrderStrategy: mixed.order, MixedControlInitialStateAddress: mixed.initial, MixedControlDispositions: mixed.dispositions, ControllerStates: mixed.states, ControlTransitions: mixed.transitions, MixedControlSemantics: mixed.semantics, MixedControlPolicy: mixed.policy, RealizationProfileRef: rawString(contractvalue.FieldValue(source.RealizationProfileRef)), BackendFeatureSupportRefs: nonNilStrings(contractvalue.FieldValue(source.BackendFeatureSupportRefs)), EvidenceContractRefs: nonNilStrings(contractvalue.FieldValue(source.EvidenceContractRefs)), ToolAffordanceAddresses: []string{}, ParticipantInjectDeliveryAddresses: []string{}, ExtensionPolicy: contractvalue.FieldValue(source.ExtensionPolicy), ExtensionKeys: nonNilStrings(slices.Sorted(maps.Keys(contractvalue.FieldValue(source.Extensions))))}
		for _, id := range slices.Sorted(maps.Keys(contractvalue.FieldValue(source.ToolAffordances))) {
			output.ToolAffordanceAddresses = append(output.ToolAffordanceAddresses, state.mixedAddress(name, "tool-affordance", id))
		}
		for _, id := range slices.Sorted(maps.Keys(contractvalue.FieldValue(source.ParticipantInjectDeliveries))) {
			output.ParticipantInjectDeliveryAddresses = append(output.ParticipantInjectDeliveryAddresses, state.mixedAddress(name, "inject-delivery", id))
		}
		dependencies := slices.Clone(participants)
		for _, refs := range [][]string{actions, observations, outcomes, scope, mixed.dependencies} {
			dependencies = append(dependencies, refs...)
		}
		if policy := contractvalue.FieldValue(source.EpisodePolicy); len(policy) > 0 && string(policy) != termNull {
			output.EpisodePolicyAddress = state.address(termParticipant, "episode-policy", name)
		}
		state.specifications[address] = output
		state.model.ParticipantResources = append(state.model.ParticipantResources, Resource{Address: address, Name: name, Domain: termParticipant, Kind: termBehaviorSpecification, OrderingDependencies: []string{}, RefreshDependencies: dedupe(dependencies), Payload: state.payload(output)})
	}
	state.addDiagnostics(findings)
}

func (state *compilerState) joinParticipantTools() {
	for i := range state.model.ParticipantResources {
		resource := &state.model.ParticipantResources[i]
		if resource.Kind != termBehaviorSpecification {
			continue
		}
		output := state.specifications[resource.Address]
		if output.AutonomousExecution == nil {
			continue
		}
		policy := output.AutonomousExecution
		source := participantExecutionSource{ParticipantImplementationRef: policy.ParticipantImplementationRef, MaxActionAttempts: policy.MaxActionAttempts, MaxInFlight: policy.MaxInFlight}
		policy.InvocationToolBindings = state.participantInvocationTools(invocationToolScope{policy.BehaviorSpecificationAddress, policy.ParticipantAddresses, source})
		state.specifications[resource.Address] = output
		resource.Payload = state.payload(output)
	}
}
