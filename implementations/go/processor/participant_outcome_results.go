package processor

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/behavior"
)

type participantOutcomeSourceDeclaration struct {
	ID, Layer, Ref               string
	EvidenceRefs, ProvenanceRefs []string
}
type participantOutcomeTargetDeclaration struct {
	ID, Layer, Ref            string
	EvidenceRefs, Limitations []string
	Governance                *string
}

// participantOutcomeRecord compares an outcome with its compiled rule.
type participantOutcomeRecord struct{ behavior.Outcome }

func participantOptionalString(raw json.RawMessage) *string {
	if len(raw) == 0 || string(raw) == termNull {
		return nil
	}
	text := rawString(raw)
	return &text
}
func participantOptionalEqual(left, right *string) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}
func participantOptionalRepr(value *string) string {
	if value == nil {
		return termPythonNone
	}
	return pyrepr.Quote(*value)
}
func participantProvenanceRequired(layer string) bool {
	return slices.Contains([]string{"participant_episode_status", "benchmark_milestone", "subtask", "gold_step", "human_assistance", "scaffold_variant", "cost_resource_telemetry", "privacy_redaction_result"}, layer)
}
func (record participantOutcomeRecord) sourceViolations(rule participantOutcomeRule, address string, violations *participantViolations) {
	if !violations.spend(len(rule.sources) + len(record.Sources)) {
		return
	}
	declared := map[participantDeclarationKey]participantOutcomeSourceDeclaration{}
	for _, item := range rule.sources {
		declared[participantDeclarationKey{item.ID, item.Layer}] = item
	}
	reported := map[participantDeclarationKey]bool{}
	for _, source := range record.Sources {
		key := participantDeclarationKey{source.ID, source.Layer}
		reported[key] = true
		definition, present := declared[key]
		if !present {
			violations.add(fmt.Sprintf("outcome interpretation %s source %s is not declared by %s", pyrepr.Quote(record.ID), pyrepr.Quote(source.ID), address))
			continue
		}
		prefix := fmt.Sprintf("outcome interpretation %s source %s", pyrepr.Quote(record.ID), pyrepr.Quote(source.ID))
		if source.Ref != definition.Ref {
			violations.add(fmt.Sprintf("%s ref %s does not match declared ref %s", prefix, pyrepr.Quote(source.Ref), pyrepr.Quote(definition.Ref)))
		}
		for _, ref := range violations.difference(source.EvidenceRefs, definition.EvidenceRefs) {
			violations.add(fmt.Sprintf("%s reports undeclared evidence_ref %s", prefix, pyrepr.Quote(ref)))
		}
		for _, ref := range violations.difference(source.ProvenanceRefs, definition.ProvenanceRefs) {
			violations.add(fmt.Sprintf("%s reports undeclared provenance_ref %s", prefix, pyrepr.Quote(ref)))
		}
		for _, ref := range violations.difference(definition.ProvenanceRefs, source.ProvenanceRefs) {
			violations.add(fmt.Sprintf("%s omits declared provenance_ref %s", prefix, pyrepr.Quote(ref)))
		}
	}
	record.unreportedSourceViolations(declared, reported, violations)
}
func (record participantOutcomeRecord) unreportedSourceViolations(declared map[participantDeclarationKey]participantOutcomeSourceDeclaration, reported map[participantDeclarationKey]bool, violations *participantViolations) {
	keys := []participantDeclarationKey{}
	for key := range declared {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b participantDeclarationKey) int {
		if a.id != b.id {
			return strings.Compare(a.id, b.id)
		}
		return strings.Compare(a.class, b.class)
	})
	for _, key := range keys {
		if participantProvenanceRequired(key.class) && !reported[key] {
			violations.add(fmt.Sprintf("outcome interpretation %s source %s with provenance-required layer %s is not reported", pyrepr.Quote(record.ID), pyrepr.Quote(key.id), pyrepr.Quote(key.class)))
		}
	}
}
func (record participantOutcomeRecord) targetViolations(rule participantOutcomeRule, address string, violations *participantViolations) {
	if !violations.spend(len(rule.targets) + len(record.Targets)) {
		return
	}
	declared := map[participantDeclarationKey]participantOutcomeTargetDeclaration{}
	for _, item := range rule.targets {
		declared[participantDeclarationKey{item.ID, item.Layer}] = item
	}
	for _, target := range record.Targets {
		definition, present := declared[participantDeclarationKey{target.ID, target.Layer}]
		if !present {
			violations.add(fmt.Sprintf("outcome interpretation %s target %s is not declared by %s", pyrepr.Quote(record.ID), pyrepr.Quote(target.ID), address))
			continue
		}
		prefix := fmt.Sprintf("outcome interpretation %s target %s", pyrepr.Quote(record.ID), pyrepr.Quote(target.ID))
		if target.Ref != definition.Ref {
			violations.add(fmt.Sprintf("%s ref %s does not match declared ref %s", prefix, pyrepr.Quote(target.Ref), pyrepr.Quote(definition.Ref)))
		}
		if !participantOptionalEqual(target.Governance, definition.Governance) {
			violations.add(fmt.Sprintf("%s governance_ref %s does not match declared governance_ref %s", prefix, participantOptionalRepr(target.Governance), participantOptionalRepr(definition.Governance)))
		}
		for _, ref := range violations.difference(target.EvidenceRefs, definition.EvidenceRefs) {
			violations.add(fmt.Sprintf("%s reports undeclared evidence_ref %s", prefix, pyrepr.Quote(ref)))
		}
		if len(definition.Limitations) > 0 && len(violations.difference(target.Limitations, definition.Limitations)) > 0 {
			violations.add(prefix + " reports limitations outside the declared rule")
		}
	}
}
func (record participantOutcomeRecord) contractViolations(rule participantOutcomeRule, address string, violations *participantViolations) {
	record.sourceViolations(rule, address, violations)
	record.targetViolations(rule, address, violations)
	for _, ref := range violations.difference(record.EvidenceRefs, rule.EvidenceRefs) {
		violations.add(fmt.Sprintf("outcome interpretation %s reports undeclared evidence_ref %s", pyrepr.Quote(record.ID), pyrepr.Quote(ref)))
	}
}

// ParticipantOutcomeInterpretationViolations compares one local interpretation with its compiled rule.
func ParticipantOutcomeInterpretationViolations(model RuntimeModel, ruleAddress string, record admission.Fragment) ([]diagnostic.Diagnostic, error) {
	owned, err := nativeRuntimeModel(model)
	if err != nil {
		return nil, err
	}
	rule, ok := owned.participants.outcomes[ruleAddress]
	if !ok {
		return nil, participantContractInput()
	}
	var typed participantOutcomeRecord
	if err := participantFragmentDecode(record, admission.ParticipantOutcomeInterpretationRecord, &typed); err != nil {
		return nil, err
	}
	if !typed.Valid() {
		return nil, participantContractInput()
	}
	violations := newParticipantViolations()
	typed.contractViolations(rule, ruleAddress, violations)
	if violations.err != nil {
		return nil, violations.err
	}
	return participantFindings("participant.outcome-interpretation-rule-violation", ruleAddress, violations.messages), nil
}
