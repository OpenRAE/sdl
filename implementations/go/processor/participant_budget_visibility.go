package processor

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

// budgetMention is one place in an observation that names a budget state.
type budgetMention struct {
	path, ref string
	evidence  bool
}

// authoredView is the view that a boundary specification declares.
type authoredView struct {
	rules  map[string]string
	replay boundaryReplay
	// unresolved holds the references of the transitions without an anchor,
	// or without the integer order that the replay needs.
	unresolved map[string]bool
}

// budgetVisibilityViolations checks each text of an observation that contains a
// budget state reference. The reference is hidden unless the authored view
// shows it at the time of the observation. An observation without a resolved
// boundary has no view rule.
func (analysis *participantHistoryAnalysis) budgetVisibilityViolations(anchors participantHistoryAnchors) {
	views := map[string]authoredView{}
	for index, event := range analysis.events {
		if event.Type != termObservationEmitted {
			continue
		}
		mentions := analysis.budgetMentions(analysis.raw[index])
		if len(mentions) == 0 {
			continue
		}
		address := participantText(event.Boundary)
		boundary := analysis.authority.boundaries[address]
		view, present := views[address]
		if !present {
			view = analysis.authoredView(boundary, address, anchors)
			views[address] = view
		}
		if !analysis.violations.spend(len(view.rules)) {
			return
		}
		relation, _ := analysis.replayRelation(maps.Clone(view.rules), view.replay, address, index, anchors)
		for _, mention := range mentions {
			ref, resolved := participantResolvedRef(boundary, mention.ref)
			if !resolved || view.unresolved[ref] || !mention.shown(relation[ref]) {
				analysis.add(participantEventLocator(index), fmt.Sprintf("observation field %s names a resource budget state without a view rule", mention.path))
			}
		}
	}
}

// shown reports whether the disposition of the reference permits the mention.
func (mention budgetMention) shown(disposition string) bool {
	return participantVisible(disposition) || mention.evidence && disposition == "evidence_only"
}

// authoredView reads the view rules and the view transitions of the boundary
// specification. It does not use the relation, the transitions or the timeline
// that a snapshot records beside the specification. A specification that the
// published boundary model refuses gives no permission.
func (analysis *participantHistoryAnalysis) authoredView(boundary participantBoundary, address string, anchors participantHistoryAnchors) authoredView {
	view := authoredView{rules: map[string]string{}, unresolved: map[string]bool{}}
	var spec map[string]any
	if len(boundary.Spec) == 0 || !analysis.violations.spend(1+len(boundary.Spec)/64) {
		return view
	}
	owner, err := processorAdmissionOwner()
	if err != nil {
		analysis.violations.err = err
		return view
	}
	if owner.CheckModelFragment("instantiated-scenario-v1", "#/$defs/ParticipantObservationBoundary", boundary.Spec, participantRelationLimits()) != nil ||
		participantDecode(boundary.Spec, &spec) != nil {
		return view
	}
	for _, rule := range mappings(spec["view_rules"]) {
		ref, _ := participantResolvedRef(boundary, stringOr(rule, "information_ref"))
		view.rules[ref] = stringOr(rule, "disposition")
	}
	closed, transitions := analysis.episodes.closes(analysis.events), []compiledViewTransition{}
	for _, item := range mappings(spec["view_transitions"]) {
		transition, err := snapshotTransition(item)
		if err != nil {
			analysis.violations.err = err
			return view
		}
		transition.informationRef, _ = participantResolvedRef(boundary, transition.informationRef)
		if transition.integerOrder == nil || participantAnchorViolation(transition, address, anchors, closed) != "" {
			view.unresolved[transition.informationRef] = true
		}
		transitions = append(transitions, transition)
	}
	view.replay.transitions = orderedTransitions(transitions)
	return view
}

// budgetMentions finds the budget state references in an observation. The
// resource measurements of a result are accounting evidence, not a view.
func (analysis *participantHistoryAnalysis) budgetMentions(raw json.RawMessage) []budgetMention {
	if !analysis.violations.spend(1 + len(raw)/64) {
		return nil
	}
	var observation map[string]any
	if err := participantDecode(raw, &observation); err != nil {
		analysis.violations.err = err
		return nil
	}
	if result, ok := observation["action_result"].(map[string]any); ok {
		delete(result, "resource_measurements")
	}
	return appendBudgetMentions(nil, "", observation, false)
}

func appendBudgetMentions(mentions []budgetMention, path string, value any, evidence bool) []budgetMention {
	switch value := value.(type) {
	case string:
		if budgetStateRef(value) {
			mentions = append(mentions, budgetMention{path: path, ref: value, evidence: evidence})
		}
	case []any:
		for index, item := range value {
			mentions = appendBudgetMentions(mentions, fmt.Sprintf("%s[%d]", path, index), item, evidence)
		}
	case map[string]any:
		for _, name := range sortedParticipantKeys(value) {
			if budgetStateRef(name) {
				mentions = append(mentions, budgetMention{path: path + ".*", ref: name})
				continue
			}
			authorized := name == eventFieldEvidenceRefs || name == "ref" && value["candidate_kind"] == eventFieldEvidence
			mentions = appendBudgetMentions(mentions, strings.TrimPrefix(path+"."+name, "."), value[name], authorized)
		}
	}
	return mentions
}

// budgetStateRef reports whether the text contains the reference of a budget
// state. A budget identifier can contain any text, so a longer text counts as
// a different reference. A policy address can start with the separator, so the
// search starts after the first byte.
func budgetStateRef(text string) bool {
	if text == "" {
		return false
	}
	_, budget, found := strings.Cut(text[1:], ".resource-budget-state.")
	return found && budget != ""
}
