// Package behavior checks participant behavior history records, their action
// results and the records of one action. Callers check the published schema.
package behavior

import (
	"encoding/json"
	"slices"
	"strings"
)

const (
	contractPrefix = "participant.action-contract."
	boundaryPrefix = "participant.observation-boundary."
	attempted      = "action_attempted"
	transitioned   = "state_transition_recorded"
	observed       = "observation_emitted"
	terminal       = "terminal"
	orphaned       = "orphaned_action"
	accepted       = "accepted"
)

// Record holds the history record fields that these rules read.
type Record struct {
	Type        string  `json:"event_type"`
	Timestamp   string  `json:"timestamp"`
	Participant string  `json:"participant_address"`
	Episode     string  `json:"episode_id"`
	Instance    string  `json:"action_instance_id"`
	Action      *string `json:"action_contract_address"`
	Boundary    *string `json:"observation_boundary_address"`
	Status      *string `json:"observation_status"`
	Actor       *string `json:"actor_provenance"`
	Transition  *string `json:"state_transition_kind"`
	Digest      *string `json:"post_state_digest"`
	Result      *Result `json:"action_result"`

	Joint          *string           `json:"joint_action_set_id"`
	Order          *json.Number      `json:"realized_order"`
	Interaction    *string           `json:"interaction_class"`
	InteractionRef *string           `json:"interaction_ref"`
	Shared         []string          `json:"shared_state_refs"`
	Attributions   []Attribution     `json:"attribution_edges"`
	Outcomes       []Outcome         `json:"outcome_interpretations"`
	Temporal       []TemporalContext `json:"temporal_contexts"`
	Details        Details           `json:"details"`
}

// Consistent applies every rule for one record that needs no compiled scenario.
// The statuses are the sorted terminal statuses of the record's episode.
func (r Record) Consistent(statuses []string) bool {
	if !r.Valid() || len(r.DetailViolations()) > 0 {
		return false
	}
	consistent := true
	r.OutcomeViolations(statuses, func(string) { consistent = false })
	return consistent
}

// Valid checks the values of the record and its nested records. A record
// without an action contract can be valid.
func (r Record) Valid() bool {
	if slices.Contains([]string{r.Timestamp, r.Participant, r.Episode, r.Instance}, "") || r.Action != nil && !strings.HasPrefix(*r.Action, contractPrefix) {
		return false
	}
	return r.fieldsValid() && (r.Result == nil || r.Result.Valid() && r.identifies(*r.Result)) && r.interactionValid() && r.outcomesValid() && r.attributionsValid() && r.temporalValid()
}

// Terminal reports whether the record ends its action.
func (r Record) Terminal() bool {
	return r.Type == observed && r.Status != nil && (*r.Status == terminal || *r.Status == orphaned)
}

func (r Record) fieldsValid() bool {
	switch r.Type {
	case attempted:
		return r.Actor != nil && r.Boundary == nil && r.Status == nil && r.Transition == nil && r.Digest == nil && r.Result == nil
	case transitioned:
		return r.Transition != nil && r.Digest != nil && r.Boundary == nil && r.Status == nil && r.Result == nil
	case observed:
		if r.Boundary == nil || !strings.HasPrefix(*r.Boundary, boundaryPrefix) || r.Status == nil || r.Transition != nil {
			return false
		}
		return (*r.Status != terminal || r.Digest != nil) && (r.Result == nil || !r.Terminal() || r.Result.Status != accepted)
	default:
		return false
	}
}

func (r Record) identifies(result Result) bool {
	return result.Participant == r.Participant && result.Episode == r.Episode && result.Instance == r.Instance && (r.Action == nil || result.Action == *r.Action)
}

// Action is the state of the records of one action instance.
type Action struct {
	// Message describes the first broken rule of a completed action.
	Message string
	// Conflict reports records that no completed action can have.
	Conflict bool
	// Unfinished reports one attempt without a terminal observation.
	Unfinished bool
}

// CheckAction checks the records of one action instance.
func CheckAction(records []Record) Action {
	attempts, observations, transitions := 0, []Record{}, []Record{}
	for _, record := range records {
		switch {
		case record.Type == attempted:
			attempts++
		case record.Type == transitioned:
			transitions = append(transitions, record)
		case record.Terminal():
			observations = append(observations, record)
		}
	}
	switch {
	case attempts > 1:
		return Action{Message: "participant action instance may only have one action_attempted event", Conflict: true}
	case attempts == 0:
		return Action{Message: "participant behavior events require a matching action_attempted event", Conflict: len(observations) > 1}
	case len(observations) != 1:
		repeated := len(observations) > 1 || len(transitions) > 1
		return Action{Message: "participant action instance requires exactly one terminal observation or orphaned-action observation", Conflict: repeated, Unfinished: !repeated}
	case *observations[0].Status == orphaned:
		return Action{}
	case len(transitions) != 1:
		return Action{Message: "participant action instance requires exactly one state transition", Conflict: len(transitions) > 1}
	case !sameText(observations[0].Digest, transitions[0].Digest):
		return Action{Message: "terminal observation post_state_digest must match the state transition post_state_digest", Conflict: true}
	default:
		return Action{}
	}
}

func sameText(left, right *string) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}
