package authoring

import (
	"fmt"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/contractvalue"
)

func (m *semanticModel) checkRelatedActions(c *semanticCollector) {
	values := contractvalue.FieldValue(m.transport.ActionContracts)
	for _, name := range m.keys(actionsSection) {
		for _, interaction := range contractvalue.FieldValue(values[name].Interactions) {
			for _, ref := range contractvalue.FieldValue(interaction.RelatedActions) {
				if !variable(ref) && !m.definitions[actionsSection][ref] {
					c.report(semanticOwner{actionsSection, name}, fmt.Sprintf("Action contract '%s' interaction related_action '%s' does not reference a declared action_contract", name, ref))
				}
			}
		}
	}
}
func (m *semanticModel) checkBoundaryViews(c *semanticCollector) {
	values := contractvalue.FieldValue(m.transport.ObservationBoundaries)
	for _, name := range m.keys(boundariesSection) {
		boundary := values[name]
		declared, evidence := map[string]bool{}, map[string]bool{}
		for _, group := range [][]string{contractvalue.FieldValue(boundary.ObservableRefs), contractvalue.FieldValue(boundary.HiddenRefs), contractvalue.FieldValue(boundary.EvidenceRefs)} {
			for _, ref := range group {
				declared[ref] = true
			}
		}
		for _, ref := range contractvalue.FieldValue(boundary.EvidenceRefs) {
			evidence[ref] = true
		}
		owner := semanticOwner{boundariesSection, name}
		for _, row := range contractvalue.FieldValue(boundary.ViewRules) {
			checkBoundaryReferences(c, owner, "Observation boundary '"+name+"' view_rule", contractvalue.FieldValue(row.InformationRef), contractvalue.FieldValue(row.EvidenceRefs), declared, evidence)
		}
		for _, row := range contractvalue.FieldValue(boundary.ViewTransitions) {
			label := fmt.Sprintf("Observation boundary '%s' view_transition '%s'", name, contractvalue.FieldValue(row.TransitionId))
			checkBoundaryReferences(c, owner, label, contractvalue.FieldValue(row.InformationRef), contractvalue.FieldValue(row.EvidenceRefs), declared, evidence)
		}
	}
}
func checkBoundaryReferences(c *semanticCollector, owner semanticOwner, label, information string, refs []string, declared, evidence map[string]bool) {
	if !variable(information) && !declared[information] {
		c.report(owner, fmt.Sprintf("%s information_ref '%s' is not declared by observable_refs, hidden_refs, or evidence_refs", label, information))
	}
	for _, ref := range refs {
		if !variable(ref) && !evidence[ref] {
			c.report(owner, fmt.Sprintf("%s evidence_ref '%s' is not declared by evidence_refs", label, ref))
		}
	}
}

type semanticBoundaryRule struct{ information, disposition, visibility, disclosure string }

func (m *semanticModel) boundaryRuleFacts() error {
	m.boundaryRules = map[string][]semanticBoundaryRule{}
	for name, boundary := range contractvalue.FieldValue(m.transport.ObservationBoundaries) {
		for _, value := range contractvalue.FieldValue(boundary.ViewRules) {
			disclosure, err := scalarText(contractvalue.FieldValue(value.DisclosureRule), "")
			if err != nil {
				return err
			}
			m.boundaryRules[name] = append(m.boundaryRules[name], semanticBoundaryRule{contractvalue.FieldValue(value.InformationRef), contractvalue.FieldValue(value.Disposition), contractvalue.FieldValue(value.VisibilityBasis), disclosure})
		}
	}
	return nil
}
