package processor

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

const (
	shortageRefusal        = "on_refusal"
	shortageExhaustion     = "on_exhaustion"
	shortageRefuse         = "refuse"
	shortageCandidateScope = "/autonomous_execution/action_candidates/"
)

// participantShortagePolicy is the compiled budget shortage policy of one
// behavior specification. The digest covers the other members.
type participantShortagePolicy struct {
	SchemaVersion string                        `json:"schema_version"`
	Definitions   map[string]shortageDefinition `json:"definitions"`
	Selections    []shortageSelection           `json:"selections"`
	PolicyDigest  string                        `json:"policy_digest,omitempty"`
}

type shortageDefinition struct {
	Revision  json.Number                 `json:"revision"`
	Span      string                      `json:"span"`
	Admission string                      `json:"admission"`
	Trigger   string                      `json:"trigger"`
	Single    map[string]shortageResponse `json:"single,omitempty"`
	Sets      []shortageRule              `json:"sets,omitempty"`
	Otherwise *shortageResponse           `json:"otherwise,omitempty"`
}

type shortageRule struct {
	Blockers []string         `json:"blockers"`
	Response shortageResponse `json:"response"`
}

// shortageSelection names the effective definition of one candidate. An empty
// governing scope names the default of the specification.
type shortageSelection struct {
	CandidateID    string      `json:"candidate_id"`
	GoverningScope string      `json:"governing_scope"`
	Name           string      `json:"name"`
	Revision       json.Number `json:"revision"`
}

// shortageResponse is a wait when it has an exit, a truncation request when it
// names a condition, and otherwise a refusal.
type shortageResponse struct {
	Wait         json.Number       `json:"wait,omitempty"`
	Clock        string            `json:"clock,omitempty"`
	Then         *shortageResponse `json:"then,omitempty"`
	Truncate     string            `json:"truncate,omitempty"`
	AssertionRef string            `json:"assertion_ref,omitempty"`
}

type shortageResponseObject shortageResponse

func (r shortageResponse) refusal() bool { return r.Then == nil && r.Truncate == "" }

func (r shortageResponse) MarshalJSON() ([]byte, error) {
	if r.refusal() {
		return json.Marshal(shortageRefuse)
	}
	return json.Marshal(shortageResponseObject(r))
}

func (r *shortageResponse) UnmarshalJSON(data []byte) error {
	*r = shortageResponse{}
	if string(data) == `"`+shortageRefuse+`"` {
		return nil
	}
	return json.Unmarshal(data, (*shortageResponseObject)(r))
}

type shortagePolicySource struct {
	SchemaVersion string                        `json:"schema_version"`
	Definitions   map[string]shortageDefinition `json:"definitions"`
	Default       *shortageSelection            `json:"default"`
	Scopes        []struct {
		Scope  string            `json:"scope"`
		Policy shortageSelection `json:"policy"`
	} `json:"scopes"`
}

// compileShortagePolicy adds the policy to the compiled execution. A
// specification without a policy keeps its previous compiled form.
func (state *compilerState) compileShortagePolicy(execution *participantAutonomous, raw json.RawMessage) *participantAutonomous {
	if len(raw) == 0 || string(raw) == termNull {
		return execution
	}
	var source shortagePolicySource
	if execution == nil || json.Unmarshal(raw, &source) != nil {
		state.err = invalidCompiled()
		return nil
	}
	policy := &participantShortagePolicy{SchemaVersion: source.SchemaVersion, Definitions: map[string]shortageDefinition{}, Selections: source.selections(execution.ActionCandidateIDs)}
	for name, definition := range source.Definitions {
		policy.Definitions[name] = state.shortageDefinition(definition)
	}
	policy.PolicyDigest = state.shortageDigest(*policy)
	execution.BudgetShortagePolicy = policy
	return execution
}

func (state *compilerState) shortageDefinition(definition shortageDefinition) shortageDefinition {
	definition.Revision = json.Number(exactInteger(definition.Revision).String())
	for blocker, response := range definition.Single {
		definition.Single[blocker] = state.shortageResponse(response)
	}
	for i := range definition.Sets {
		slices.Sort(definition.Sets[i].Blockers)
		definition.Sets[i].Response = state.shortageResponse(definition.Sets[i].Response)
	}
	slices.SortFunc(definition.Sets, func(a, b shortageRule) int { return slices.Compare(a.Blockers, b.Blockers) })
	if definition.Otherwise != nil {
		otherwise := state.shortageResponse(*definition.Otherwise)
		definition.Otherwise = &otherwise
	}
	return definition
}

// shortageResponse resolves the references of a response to their owners.
func (state *compilerState) shortageResponse(response shortageResponse) shortageResponse {
	if response.Then != nil {
		exit := state.shortageResponse(*response.Then)
		response.Then = &exit
		response.Wait = json.Number(exactInteger(response.Wait).String())
		response.Clock = state.address("time", "clock", state.sectionName(response.Clock, "clocks"))
	}
	if response.Truncate != "" {
		response.AssertionRef = state.episodeAssertions([]string{response.AssertionRef})[0]
	}
	return response
}

// selections gives each governed candidate its nearest complete policy.
func (source shortagePolicySource) selections(candidates []string) []shortageSelection {
	scoped := map[string]shortageSelection{}
	for _, scope := range source.Scopes {
		selected := scope.Policy
		selected.GoverningScope = scope.Scope
		scoped[scope.Scope] = selected
	}
	result := []shortageSelection{}
	for _, candidate := range slices.Sorted(slices.Values(candidates)) {
		selected, governed := scoped[shortageCandidateScope+candidate]
		if !governed {
			selected, governed = scoped["/autonomous_execution"]
		}
		if !governed && source.Default != nil {
			selected, governed = *source.Default, true
		}
		if governed {
			selected.CandidateID = candidate
			selected.Revision = json.Number(exactInteger(selected.Revision).String())
			result = append(result, selected)
		}
	}
	return result
}

func (state *compilerState) shortageDigest(policy participantShortagePolicy) string {
	policy.PolicyDigest = ""
	raw, err := json.Marshal(policy)
	if err == nil {
		raw, err = canonjson.Sorted(raw, false)
	}
	if err != nil {
		state.err = invalidCompiled()
		return ""
	}
	return digest.SHA256(raw)
}

// selected returns the effective definition of a candidate.
func (policy *participantShortagePolicy) selected(candidate string) (shortageSelection, shortageDefinition, bool) {
	for _, selection := range policy.Selections {
		if selection.CandidateID == candidate {
			definition, known := policy.Definitions[selection.Name]
			return selection, definition, known
		}
	}
	return shortageSelection{}, shortageDefinition{}, false
}

// respond selects the response to one complete blocker set. An unlisted single
// blocker is refused. The fallback applies to simultaneous blockers only.
func (definition shortageDefinition) respond(blockers []string) shortageResponse {
	blockers = slices.Sorted(slices.Values(blockers))
	if len(blockers) == 1 {
		return definition.Single[blockers[0]]
	}
	for _, rule := range definition.Sets {
		if slices.Equal(rule.Blockers, blockers) {
			return rule.Response
		}
	}
	if definition.Otherwise != nil {
		return *definition.Otherwise
	}
	return shortageResponse{}
}

// responses lists every response that the definition can select.
func (definition shortageDefinition) responses() []shortageResponse {
	responses := slices.AppendSeq([]shortageResponse{{}}, maps.Values(definition.Single))
	for _, rule := range definition.Sets {
		responses = append(responses, rule.Response)
	}
	if definition.Otherwise != nil {
		responses = append(responses, *definition.Otherwise)
	}
	return responses
}
