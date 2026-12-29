package behavior

import (
	"fmt"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

const rulePrefix = "participant.outcome-interpretation-rule."

// AttributionCandidate is a possible cause or effect.
type AttributionCandidate struct {
	Kind        string `json:"candidate_kind"`
	Ref         string `json:"ref"`
	Description string `json:"description"`
}

// Attribution relates a cause to an effect at one observation.
type Attribution struct {
	ID          string               `json:"edge_id"`
	Participant string               `json:"participant_address"`
	Episode     string               `json:"episode_id"`
	Point       string               `json:"observation_point"`
	Cause       AttributionCandidate `json:"cause_candidate"`
	Effect      AttributionCandidate `json:"effect_candidate"`
	Ordering    struct {
		Kind string   `json:"basis_kind"`
		Refs []string `json:"ordered_event_refs"`
	} `json:"ordering_basis"`
	EvidenceBasis struct {
		ObserverEffects []string `json:"observer_effects"`
	} `json:"evidence_basis"`
	Support     string   `json:"support_class"`
	Limitations []string `json:"limitations"`
	Evidence    []string `json:"evidence_refs"`
	Rule        *string  `json:"interpretation_rule_ref"`
}

// TemporalContext is the time context of a record.
type TemporalContext struct {
	ID                    string   `json:"temporal_contract_id"`
	Domain                string   `json:"time_domain"`
	Authority             string   `json:"clock_authority"`
	EventPoints           []string `json:"event_points"`
	BackendDisclosureRefs []string `json:"backend_disclosure_refs"`
	Reset                 *string  `json:"reset_boundary"`
	Replay                *string  `json:"replay_boundary"`
}

// OutcomeSource is one observed input of an outcome interpretation.
type OutcomeSource struct {
	ID             string   `json:"source_id"`
	Layer          string   `json:"source_layer"`
	Ref            string   `json:"ref"`
	Observed       string   `json:"observed_value"`
	EvidenceRefs   []string `json:"evidence_refs"`
	ProvenanceRefs []string `json:"provenance_refs"`
	Diagnostics    []string `json:"diagnostics"`
}

// OutcomeTarget is one interpreted value.
type OutcomeTarget struct {
	ID           string   `json:"target_id"`
	Layer        string   `json:"target_layer"`
	Ref          string   `json:"ref"`
	Interpreted  string   `json:"interpreted_value"`
	EvidenceRefs []string `json:"evidence_refs"`
	Limitations  []string `json:"limitations"`
	Governance   *string  `json:"governance_ref"`
	Diagnostics  []string `json:"diagnostics"`
}

// Outcome is an interpretation of an observation.
type Outcome struct {
	ID           string          `json:"interpretation_id"`
	Rule         string          `json:"rule_address"`
	Participant  string          `json:"participant_address"`
	Episode      string          `json:"episode_id"`
	Point        string          `json:"observation_point"`
	Sources      []OutcomeSource `json:"source_bindings"`
	Targets      []OutcomeTarget `json:"target_bindings"`
	EvidenceRefs []string        `json:"evidence_refs"`
	Limitations  []string        `json:"limitations"`
	Diagnostics  []string        `json:"diagnostics"`
}

// Valid checks the outcome without its compiled rule.
func (o Outcome) Valid() bool {
	if o.ID == "" || !strings.HasPrefix(o.Rule, rulePrefix) || o.Participant == "" || o.Episode == "" || o.Point == "" {
		return false
	}
	return filled(o.EvidenceRefs, o.Limitations) && distinct(o.EvidenceRefs, o.Limitations, o.Diagnostics) && o.sourcesValid() && o.targetsValid()
}

func (o Outcome) sourcesValid() bool {
	ids := make([]string, 0, len(o.Sources))
	for _, source := range o.Sources {
		if source.Ref == "" || source.Observed == "" || !distinct(source.EvidenceRefs, source.ProvenanceRefs, source.Diagnostics) {
			return false
		}
		ids = append(ids, source.ID)
	}
	return filled(ids) && distinct(ids)
}

func (o Outcome) targetsValid() bool {
	ids := make([]string, 0, len(o.Targets))
	for _, target := range o.Targets {
		if target.Ref == "" || target.Interpreted == "" || !filled(target.EvidenceRefs, target.Limitations) || !distinct(target.EvidenceRefs, target.Limitations, target.Diagnostics) {
			return false
		}
		if target.Governance != nil && *target.Governance == "" || target.Layer == "reward_signal" && target.Governance == nil {
			return false
		}
		ids = append(ids, target.ID)
	}
	return filled(ids) && distinct(ids)
}

// interactionValid checks the joint action and interaction fields.
func (r Record) interactionValid() bool {
	if (r.Joint == nil) != (r.Order == nil) || !distinct(r.Shared) || r.Order != nil && !pyrepr.IsNonNegativeInteger(*r.Order) {
		return false
	}
	if r.Interaction == nil {
		return r.InteractionRef == nil
	}
	switch *r.Interaction {
	case "coordination", "interference":
		return r.Joint != nil && r.InteractionRef != nil
	case "contention", "shared_state_change":
		return r.Joint != nil && len(r.Shared) > 0
	default:
		return r.Joint != nil
	}
}

func (r Record) outcomesValid() bool {
	ids := make([]string, 0, len(r.Outcomes))
	for _, outcome := range r.Outcomes {
		if !outcome.Valid() || !r.observes(outcome.Participant, outcome.Episode, outcome.Point) {
			return false
		}
		ids = append(ids, outcome.ID)
	}
	return distinct(ids)
}

func (r Record) temporalValid() bool {
	ids := make([]string, 0, len(r.Temporal))
	for _, context := range r.Temporal {
		if !distinct(context.EventPoints, context.BackendDisclosureRefs) {
			return false
		}
		ids = append(ids, context.ID)
	}
	return distinct(ids)
}

func (r Record) attributionsValid() bool {
	ids, grounded := make([]string, 0, len(r.Attributions)), r.groundedRefs()
	for _, edge := range r.Attributions {
		if !distinct(edge.Limitations, edge.Evidence, edge.Ordering.Refs, edge.EvidenceBasis.ObserverEffects) || !r.observes(edge.Participant, edge.Episode, edge.Point) || !r.supports(edge, grounded) {
			return false
		}
		ids = append(ids, edge.ID)
	}
	return distinct(ids)
}

// observes reports whether the record is the observation that a nested record names.
func (r Record) observes(participant, episode, point string) bool {
	if r.Type != observed || participant != r.Participant || episode != r.Episode {
		return false
	}
	if r.Result != nil {
		return point == r.Result.Point
	}
	return PointOf(point, r.Instance)
}

// supports checks the ordering basis and the references of an attribution.
func (r Record) supports(edge Attribution, grounded map[string]bool) bool {
	if edge.Ordering.Kind == "timestamp_adjacency" && slices.Contains([]string{"intervention_support", "replay_support", "counterfactual_support", "ablation_support", "structural_causal_support"}, edge.Support) {
		return false
	}
	cause := grounded[edge.Cause.Ref]
	if edge.Cause.Kind == "action" {
		cause = edge.Cause.Ref == r.Instance || edge.Cause.Ref == text(r.Action)
	}
	if slices.Contains([]string{"downstream_outcome", "objective_result", "evaluation_result"}, edge.Effect.Kind) {
		return cause && edge.Rule != nil
	}
	return cause && grounded[edge.Effect.Ref]
}

// groundedRefs returns the references that the record itself supplies.
func (r Record) groundedRefs() map[string]bool {
	refs := map[string]bool{}
	mark(refs, []string{r.Instance, text(r.Action), text(r.Boundary), text(r.Digest)}, r.Details.Visible, r.Details.Disclosed, r.Details.Evidence)
	if r.Result != nil {
		mark(refs, r.Result.Observations, r.Result.EvidenceRefs)
		for _, item := range r.Result.Preconditions {
			mark(refs, item.SupportRefs, item.EvidenceRefs)
		}
		for _, item := range r.Result.Effects {
			mark(refs, item.TargetRefs, item.EvidenceRefs)
		}
	}
	return refs
}

func (r Record) evidenceRefs() map[string]bool {
	refs := map[string]bool{}
	mark(refs, r.Details.Evidence)
	if r.Result != nil {
		mark(refs, r.Result.EvidenceRefs)
		for _, item := range r.Result.Preconditions {
			mark(refs, item.EvidenceRefs)
		}
		for _, item := range r.Result.Effects {
			mark(refs, item.EvidenceRefs)
		}
	}
	for _, edge := range r.Attributions {
		mark(refs, edge.Evidence)
	}
	return refs
}

// OutcomeViolations gives report each outcome claim that the record or the
// terminal statuses of its episode do not support. The statuses are sorted.
func (r Record) OutcomeViolations(statuses []string, report func(string)) {
	if len(r.Outcomes) == 0 {
		return
	}
	grounded := r.evidenceRefs()
	for _, outcome := range r.Outcomes {
		name := "outcome interpretation " + pyrepr.Quote(outcome.ID)
		reportUngrounded(name, outcome.EvidenceRefs, grounded, report)
		for _, source := range outcome.Sources {
			label := name + " source " + pyrepr.Quote(source.ID)
			r.sourceViolations(label, source, statuses, report)
			if source.Layer == "evidence_claim" && !grounded[source.Ref] {
				report(fmt.Sprintf("%s evidence_claim source %s ref %s is not grounded in event evidence", name, pyrepr.Quote(source.ID), pyrepr.Quote(source.Ref)))
			}
			reportUngrounded(label, source.EvidenceRefs, grounded, report)
		}
		for _, target := range outcome.Targets {
			reportUngrounded(name+" target "+pyrepr.Quote(target.ID), target.EvidenceRefs, grounded, report)
		}
	}
}

func (r Record) sourceViolations(label string, source OutcomeSource, statuses []string, report func(string)) {
	switch source.Layer {
	case "participant_action_outcome":
		if r.Result == nil {
			report(label + " uses participant_action_outcome without an action_result")
			return
		}
		if source.Ref != r.Result.Action {
			report(fmt.Sprintf("%s ref %s does not match action_result action_contract_address %s", label, pyrepr.Quote(source.Ref), pyrepr.Quote(r.Result.Action)))
		}
		if source.Observed != r.Result.Status {
			report(fmt.Sprintf("%s observed_value %s does not match action_result status %s", label, pyrepr.Quote(source.Observed), pyrepr.Quote(r.Result.Status)))
		}
	case "participant_episode_status":
		if len(statuses) == 0 {
			report(label + " participant_episode_status is not grounded by a terminal participant_episode_history event")
			return
		}
		if !slices.Contains(statuses, source.Observed) {
			expected := make([]string, 0, len(statuses))
			for _, status := range statuses {
				expected = append(expected, pyrepr.Quote(status))
			}
			report(fmt.Sprintf("%s observed_value %s does not match participant_episode_history terminal status %s", label, pyrepr.Quote(source.Observed), strings.Join(expected, ", ")))
		}
	}
}

func reportUngrounded(label string, refs []string, grounded map[string]bool, report func(string)) {
	for _, ref := range refs {
		if !grounded[ref] {
			report(label + " evidence_ref " + pyrepr.Quote(ref) + " is not grounded in event evidence")
		}
	}
}

func mark(refs map[string]bool, lists ...[]string) {
	for _, list := range lists {
		for _, ref := range list {
			refs[ref] = true
		}
	}
}

func filled(lists ...[]string) bool {
	return !slices.ContainsFunc(lists, func(list []string) bool { return len(list) == 0 })
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
