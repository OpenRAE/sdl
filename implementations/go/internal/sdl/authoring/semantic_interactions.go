package authoring

import (
	"fmt"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/contractvalue"
)

func (m *semanticModel) checkEffectTargets(c *semanticCollector) {
	values := contractvalue.FieldValue(m.transport.ActionContracts)
	for _, name := range m.keys(actionsSection) {
		for _, effect := range contractvalue.FieldValue(values[name].Effects) {
			label := fmt.Sprintf("Action contract '%s' effect '%s'", name, contractvalue.FieldValue(effect.EffectId))
			for _, ref := range contractvalue.FieldValue(effect.TargetRefs) {
				// An undeclared token is observation information. A registered identity
				// remains subject to the shared action-target purpose policy.
				if len(m.index.aliases[ref]) != 0 {
					m.namedReference(c, semanticOwner{actionsSection, name}, label, "target_ref", ref, referenceActionTarget)
				}
			}
		}
	}
}
func (m *semanticModel) checkParticipantInteractions(c *semanticCollector) {
	m.checkEffectTargets(c)
	values := contractvalue.FieldValue(m.transport.ActionContracts)
	for _, name := range m.keys(actionsSection) {
		for index, interaction := range contractvalue.FieldValue(values[name].Interactions) {
			owner, label := semanticOwner{actionsSection, name}, fmt.Sprintf("Action contract '%s' interaction[%d]", name, index)
			m.namedReference(c, owner, label, targetField, contractvalue.FieldValue(interaction.Target), referenceActionTarget)
			for _, ref := range contractvalue.FieldValue(interaction.SharedStateRefs) {
				m.namedReference(c, owner, label, "shared_state_ref", ref, referenceSharedState)
			}
		}
	}
}
func (p *Parser) checkModuleReferenceTargets(document *Document) error {
	model, err := p.newSemanticModel(document)
	if err != nil {
		return err
	}
	if len(model.index.collisions) != 0 {
		return semanticInvalid()
	}
	collector := newSemanticCollector(document)
	model.checkEffectTargets(&collector)
	model.checkModuleEpisodeResetAuthorities(&collector)
	if len(collector.errors) != 0 {
		return &semanticError{findings: collector.errors}
	}
	return nil
}
