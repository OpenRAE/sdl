package processor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/behavior"
)

type participantConditionDeclaration struct {
	ID, Class                 string
	SupportRefs, EvidenceRefs []string
}
type participantEffectDeclaration struct {
	ID, Class                string
	TargetRefs, EvidenceRefs []string
}

// participantActionResult compares a result with its compiled action contract.
type participantActionResult struct{ behavior.Result }

type participantViolations struct {
	messages []string
	work     participantWork
	bytes    int
	err      error
}

func newParticipantViolations() *participantViolations {
	return &participantViolations{messages: []string{}, work: participantWork{remaining: participantRelationWork}, bytes: 8 << 20}
}
func (violations *participantViolations) add(message string) {
	if violations.err != nil {
		return
	}
	if !violations.work.spend(1) || len(message) > violations.bytes {
		violations.err = participantContractInput()
		return
	}
	violations.bytes -= len(message)
	violations.messages = append(violations.messages, message)
}
func (violations *participantViolations) difference(left, right []string) []string {
	if !violations.spend(len(left) + len(right)) {
		return nil
	}
	return participantStringDifference(left, right)
}
func (violations *participantViolations) spend(count int) bool {
	if violations.err != nil {
		return false
	}
	if !violations.work.spend(count) {
		violations.err = participantContractInput()
		return false
	}
	return true
}
func (result participantActionResult) contractViolations(action participantAction, address string, violations *participantViolations) {
	if result.Action != address {
		violations.add(fmt.Sprintf("action_result action_contract_address %s does not match compiled action contract %s", pyrepr.Quote(result.Action), pyrepr.Quote(address)))
		return
	}
	result.preconditionViolations(action, address, violations)
	result.effectViolations(action, address, violations)
	result.evidenceViolations(action, violations)
	if result.Failure != nil && !slices.Contains(action.FailureClasses, *result.Failure) {
		violations.add(fmt.Sprintf("action_result failure_class %s is not declared by %s", pyrepr.Quote(*result.Failure), address))
	}
}

type participantDeclarationKey struct{ id, class string }

func (result participantActionResult) preconditionViolations(action participantAction, address string, violations *participantViolations) {
	if !violations.spend(len(action.preconditions) + len(result.Preconditions)) {
		return
	}
	declared := map[participantDeclarationKey]participantConditionDeclaration{}
	for _, item := range action.preconditions {
		declared[participantDeclarationKey{item.ID, item.Class}] = item
	}
	reported := map[participantDeclarationKey]bool{}
	for _, item := range result.Preconditions {
		key := participantDeclarationKey{item.ID, item.Class}
		reported[key] = true
		if !slices.Contains(action.PreconditionClasses, item.Class) {
			violations.add(fmt.Sprintf("action_result precondition %s uses undeclared precondition_class %s", pyrepr.Quote(item.ID), pyrepr.Quote(item.Class)))
		}
		definition, present := declared[key]
		if len(declared) > 0 && !present {
			violations.add(fmt.Sprintf("action_result precondition %s/%s is not declared by %s", pyrepr.Quote(item.ID), pyrepr.Quote(item.Class), address))
		}
		if present {
			participantPreconditionRefViolations(item, definition, violations)
		}
	}
	result.missingPreconditionViolations(declared, reported, address, violations)
}
func participantPreconditionRefViolations(item behavior.Precondition, definition participantConditionDeclaration, violations *participantViolations) {
	for _, ref := range violations.difference(item.SupportRefs, definition.SupportRefs) {
		violations.add(fmt.Sprintf("action_result precondition %s reports undeclared support_ref %s", pyrepr.Quote(item.ID), pyrepr.Quote(ref)))
	}
	for _, ref := range violations.difference(item.EvidenceRefs, definition.EvidenceRefs) {
		violations.add(fmt.Sprintf("action_result precondition %s reports undeclared evidence_ref %s", pyrepr.Quote(item.ID), pyrepr.Quote(ref)))
	}
}
func (result participantActionResult) missingPreconditionViolations(declared map[participantDeclarationKey]participantConditionDeclaration, reported map[participantDeclarationKey]bool, address string, violations *participantViolations) {
	missing := []participantDeclarationKey{}
	for key := range declared {
		if !reported[key] {
			missing = append(missing, key)
		}
	}
	slices.SortFunc(missing, func(a, b participantDeclarationKey) int {
		if a.id != b.id {
			return strings.Compare(a.id, b.id)
		}
		return strings.Compare(a.class, b.class)
	})
	for _, key := range missing {
		violations.add(fmt.Sprintf("action_result is missing declared precondition %s/%s for %s", pyrepr.Quote(key.id), pyrepr.Quote(key.class), address))
	}
}
func (result participantActionResult) effectViolations(action participantAction, address string, violations *participantViolations) {
	if !violations.spend(len(action.effects) + len(result.Effects)) {
		return
	}
	declared := map[participantDeclarationKey]participantEffectDeclaration{}
	for _, item := range action.effects {
		declared[participantDeclarationKey{item.ID, item.Class}] = item
	}
	for _, item := range result.Effects {
		if !slices.Contains(action.EffectClasses, item.Class) {
			violations.add(fmt.Sprintf("action_result effect %s uses undeclared effect_class %s", pyrepr.Quote(item.ID), pyrepr.Quote(item.Class)))
		}
		definition, present := declared[participantDeclarationKey{item.ID, item.Class}]
		if len(declared) > 0 && !present {
			violations.add(fmt.Sprintf("action_result effect %s/%s is not declared by %s", pyrepr.Quote(item.ID), pyrepr.Quote(item.Class), address))
		}
		if present {
			participantEffectRefViolations(item, definition, violations)
		}
	}
}
func participantEffectRefViolations(item behavior.Effect, definition participantEffectDeclaration, violations *participantViolations) {
	for _, ref := range violations.difference(item.TargetRefs, definition.TargetRefs) {
		violations.add(fmt.Sprintf("action_result effect %s reports undeclared target_ref %s", pyrepr.Quote(item.ID), pyrepr.Quote(ref)))
	}
	for _, ref := range violations.difference(item.EvidenceRefs, definition.EvidenceRefs) {
		violations.add(fmt.Sprintf("action_result effect %s reports undeclared evidence_ref %s", pyrepr.Quote(item.ID), pyrepr.Quote(ref)))
	}
}
func (result participantActionResult) evidenceViolations(action participantAction, violations *participantViolations) {
	if len(action.preconditions)+len(action.effects) == 0 {
		return
	}
	declared := []string{}
	reported := []string{}
	for _, item := range action.preconditions {
		declared = append(declared, item.EvidenceRefs...)
	}
	for _, item := range action.effects {
		declared = append(declared, item.EvidenceRefs...)
	}
	for _, item := range result.Preconditions {
		reported = append(reported, item.EvidenceRefs...)
	}
	for _, item := range result.Effects {
		reported = append(reported, item.EvidenceRefs...)
	}
	for _, ref := range violations.difference(result.EvidenceRefs, declared) {
		violations.add("action_result reports undeclared evidence_ref " + pyrepr.Quote(ref))
	}
	for _, ref := range violations.difference(result.EvidenceRefs, reported) {
		if slices.Contains(declared, ref) {
			violations.add(fmt.Sprintf("action_result evidence_ref %s is not grounded in reported precondition or effect evidence_refs", pyrepr.Quote(ref)))
		}
	}
}

// ParticipantActionResultViolations compares a typed local result with its compiled contract.
func ParticipantActionResultViolations(model RuntimeModel, actionContractAddress string, result admission.Fragment) ([]diagnostic.Diagnostic, error) {
	owned, err := nativeRuntimeModel(model)
	if err != nil {
		return nil, err
	}
	action, ok := owned.participants.actions[actionContractAddress]
	if !ok {
		return nil, participantContractInput()
	}
	var record participantActionResult
	if err := participantFragmentDecode(result, admission.ParticipantActionResult, &record); err != nil {
		return nil, err
	}
	if !record.Valid() {
		return nil, participantContractInput()
	}
	violations := newParticipantViolations()
	record.contractViolations(action, actionContractAddress, violations)
	if violations.err != nil {
		return nil, violations.err
	}
	return participantFindings("participant.action-result-contract-violation", actionContractAddress, violations.messages), nil
}
