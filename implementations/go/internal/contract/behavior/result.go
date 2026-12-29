package behavior

import (
	"encoding/json"
	"slices"
	"strings"
)

// Precondition is the reported state of one action precondition.
type Precondition struct {
	ID           string   `json:"precondition_id"`
	Class        string   `json:"precondition_class"`
	Status       string   `json:"status"`
	Participant  string   `json:"participant_address"`
	Episode      string   `json:"episode_id"`
	Action       string   `json:"action_contract_address"`
	Point        string   `json:"observation_point"`
	SupportRefs  []string `json:"support_refs"`
	EvidenceRefs []string `json:"evidence_refs"`
	Diagnostics  []string `json:"diagnostics"`
}

// Effect is one reported action effect.
type Effect struct {
	ID           string   `json:"effect_id"`
	Class        string   `json:"effect_class"`
	Description  string   `json:"description"`
	TargetRefs   []string `json:"target_refs"`
	EvidenceRefs []string `json:"evidence_refs"`
	Diagnostics  []string `json:"diagnostics"`
}

// Measurement names the budget state of one resource measurement.
type Measurement struct {
	BudgetStateRef string `json:"budget_state_ref"`
}

// Result is a participant action result.
type Result struct {
	Status               string            `json:"status"`
	Participant          string            `json:"participant_address"`
	Episode              string            `json:"episode_id"`
	Instance             string            `json:"action_instance_id"`
	Action               string            `json:"action_contract_address"`
	Point                string            `json:"observation_point"`
	Preconditions        []Precondition    `json:"preconditions"`
	Effects              []Effect          `json:"effects"`
	Failure              *string           `json:"failure_class"`
	Observations         []string          `json:"observations"`
	EvidenceRefs         []string          `json:"evidence_refs"`
	Diagnostics          []string          `json:"diagnostics"`
	TemporalEvidence     []json.RawMessage `json:"temporal_evidence"`
	ResourceMeasurements []Measurement     `json:"resource_measurements"`
}

// Valid checks the result without its compiled action contract.
func (r Result) Valid() bool {
	if r.Participant == "" || r.Episode == "" || r.Instance == "" || !strings.HasPrefix(r.Action, contractPrefix) || !PointOf(r.Point, r.Instance) || len(r.Preconditions) == 0 {
		return false
	}
	return distinct(r.Observations, r.EvidenceRefs, r.Diagnostics) && r.preconditionsValid() && r.effectsValid() && r.measurementsValid() && r.statusValid()
}

func (r Result) preconditionsValid() bool {
	ids := make([]string, 0, len(r.Preconditions))
	for _, item := range r.Preconditions {
		if item.Participant != r.Participant || item.Episode != r.Episode || item.Action != r.Action || !PointOf(item.Point, r.Instance) || !distinct(item.SupportRefs, item.EvidenceRefs, item.Diagnostics) {
			return false
		}
		ids = append(ids, item.ID)
	}
	return distinct(ids)
}

func (r Result) effectsValid() bool {
	ids := make([]string, 0, len(r.Effects))
	for _, item := range r.Effects {
		if item.Description == "" || !distinct(item.TargetRefs, item.EvidenceRefs, item.Diagnostics) {
			return false
		}
		if item.Class != "no_effect" && item.Class != "unknown_effect" && len(item.TargetRefs)+len(item.EvidenceRefs) == 0 {
			return false
		}
		ids = append(ids, item.ID)
	}
	return distinct(ids)
}

func (r Result) measurementsValid() bool {
	refs := make([]string, 0, len(r.ResourceMeasurements))
	for _, item := range r.ResourceMeasurements {
		refs = append(refs, item.BudgetStateRef)
	}
	return distinct(refs)
}

// statusValid checks the status against the failure class, the effects and
// the preconditions.
func (r Result) statusValid() bool {
	succeeded, partial := r.Status == accepted || r.Status == "succeeded", r.Status == "partial_success"
	blocked := slices.ContainsFunc(r.Preconditions, func(item Precondition) bool { return item.Status == "unsatisfied" || item.Status == "unresolved" })
	if blocked && (succeeded || partial || r.Failure == nil) || succeeded && r.Failure != nil {
		return false
	}
	if (r.Status == "succeeded" || partial) && len(r.Effects) == 0 {
		return false
	}
	return r.Failure != nil || !slices.Contains([]string{"rejected", "withheld", "failed", "partial_success", "unknown"}, r.Status)
}

// PointOf reports whether the observation point names the action instance.
func PointOf(point, instance string) bool {
	return instance != "" && slices.Contains(strings.Split(point, ":"), instance)
}

// distinct reports whether each list has only different, nonempty values.
func distinct(lists ...[]string) bool {
	for _, values := range lists {
		seen := map[string]bool{"": true}
		for _, value := range values {
			if seen[value] {
				return false
			}
			seen[value] = true
		}
	}
	return true
}
