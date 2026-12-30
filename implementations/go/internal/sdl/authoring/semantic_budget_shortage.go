package authoring

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	budgetShortageProfile = "participant-autonomous-execution/v3"
	shortageAutonomous    = "/autonomous_execution"
	shortageCandidates    = shortageAutonomous + "/action_candidates/"
	shortageExhaustion    = "on_exhaustion"
)

type semanticShortagePolicy struct {
	Definitions map[string]semanticShortageDefinition `json:"definitions"`
	Default     *semanticShortageSelection            `json:"default"`
	Scopes      []struct {
		Scope  string                    `json:"scope"`
		Policy semanticShortageSelection `json:"policy"`
	} `json:"scopes"`
}

type semanticShortageSelection struct {
	Name     string      `json:"name"`
	Revision json.Number `json:"revision"`
}

type semanticShortageDefinition struct {
	Revision json.Number                         `json:"revision"`
	Trigger  string                              `json:"trigger"`
	Single   map[string]semanticShortageResponse `json:"single"`
	Sets     []struct {
		Blockers []string                 `json:"blockers"`
		Response semanticShortageResponse `json:"response"`
	} `json:"sets"`
	Otherwise *semanticShortageResponse `json:"otherwise"`
}

// semanticShortageResponse is a refusal when it names no wait and no condition.
type semanticShortageResponse struct {
	Wait      json.Number               `json:"wait"`
	Clock     string                    `json:"clock"`
	Then      *semanticShortageResponse `json:"then"`
	Truncate  string                    `json:"truncate"`
	Assertion string                    `json:"assertion_ref"`
}

func (r *semanticShortageResponse) UnmarshalJSON(data []byte) error {
	var name string
	if json.Unmarshal(data, &name) == nil {
		return nil
	}
	type object semanticShortageResponse
	return json.Unmarshal(data, (*object)(r))
}

type semanticShortageCheck struct {
	semanticAutonomousCheck

	shortage   semanticShortagePolicy
	dimensions map[string]semanticResourceDimension
	conditions map[string]semanticEpisodeCondition
}

// checkBudgetShortages resolves each authored shortage policy against the work,
// the demands and the episode policy of its own specification.
func (m *semanticModel) checkBudgetShortages(c *semanticCollector) {
	specifications := fieldValue(m.transport.BehaviorSpecifications)
	for _, row := range m.behaviors {
		raw := specifications[row.name]
		if !hasField(raw.BudgetShortagePolicy) {
			continue
		}
		check := semanticShortageCheck{model: m, collector: c, row: row, policy: row.autonomous}
		if !decodeTransport(raw.BudgetShortagePolicy, &check.shortage) {
			check.reportf("budget shortage policy could not be resolved")
			continue
		}
		if row.autonomous == nil || row.autonomous.Profile != budgetShortageProfile || row.autonomous.Budget == nil {
			check.reportf("budget shortage policy requires autonomous execution with profile '%s'", budgetShortageProfile)
			continue
		}
		check.dimensions = row.autonomous.Budget.Dimensions
		if hasField(raw.EpisodePolicy) {
			var episode semanticEpisodePolicy
			if json.Unmarshal(fieldValue(raw.EpisodePolicy), &episode) == nil {
				check.conditions = episode.TruncationConditions
			}
		}
		check.selections()
		for _, name := range slices.Sorted(maps.Keys(check.shortage.Definitions)) {
			check.definition(name, check.shortage.Definitions[name])
		}
	}
}

func (s semanticShortageCheck) selections() {
	governed := map[string]bool{}
	if s.shortage.Default != nil {
		s.selection(*s.shortage.Default)
		governed[shortageAutonomous] = true
	}
	candidates := s.model.keys(behaviorSection, s.row.name, "autonomous_execution", "action_candidates")
	for _, scope := range s.shortage.Scopes {
		s.selection(scope.Policy)
		if governed[scope.Scope] {
			s.reportf("budget shortage policy governs the scope '%s' more than once", scope.Scope)
		}
		governed[scope.Scope] = true
		if candidate, named := strings.CutPrefix(scope.Scope, shortageCandidates); named && !slices.Contains(candidates, candidate) {
			s.reportf("budget shortage scope '%s' names no action candidate", scope.Scope)
		}
	}
	if !governed[shortageAutonomous] {
		candidates = nil
	}
	s.identifiers(candidates)
}

func (s semanticShortageCheck) selection(selected semanticShortageSelection) {
	definition, known := s.shortage.Definitions[selected.Name]
	if !known {
		s.reportf("budget shortage policy '%s' is not defined", selected.Name)
	} else if !sameShortageRevision(definition.Revision, selected.Revision) {
		s.reportf("budget shortage policy '%s' has no definition with the selected revision", selected.Name)
	}
}

// identifiers requires IDs that a decision record can contain. The older maps
// also accept other keys. A candidate scope already has the portable form.
func (s semanticShortageCheck) identifiers(candidates []string) {
	for _, id := range slices.Concat(candidates, slices.Sorted(maps.Keys(s.dimensions))) {
		if !portableIdentifier(id) {
			s.reportf("budget shortage policy cannot govern the identifier '%s'", id)
		}
	}
}

// sameShortageRevision compares integers, because JSON permits other spellings.
func sameShortageRevision(a, b json.Number) bool {
	left, leftKnown := scalarNumber(a)
	right, rightKnown := scalarNumber(b)
	return leftKnown && rightKnown && left.Cmp(right) == 0
}

func (s semanticShortageCheck) definition(name string, definition semanticShortageDefinition) {
	label := fmt.Sprintf("budget shortage policy '%s'", name)
	for _, blocker := range slices.Sorted(maps.Keys(definition.Single)) {
		s.blockers(label, definition.Trigger, []string{blocker})
		s.response(label, definition.Single[blocker])
	}
	seen := map[string]bool{}
	for _, rule := range definition.Sets {
		s.blockers(label, definition.Trigger, rule.Blockers)
		s.response(label, rule.Response)
		// Dimension IDs cannot contain a space.
		key := strings.Join(slices.Sorted(slices.Values(rule.Blockers)), " ")
		if seen[key] {
			s.reportf("%s repeats a set of blockers", label)
		}
		seen[key] = true
	}
	if definition.Otherwise != nil {
		s.response(label, *definition.Otherwise)
	}
}

// blockers requires declared demands. Only a counter has a committed crossing.
func (s semanticShortageCheck) blockers(label, trigger string, blockers []string) {
	for _, blocker := range blockers {
		dimension, known := s.dimensions[blocker]
		switch {
		case !known:
			s.reportf("%s names the undeclared budget dimension '%s'", label, blocker)
		case trigger == shortageExhaustion && !dimension.counter():
			s.reportf("%s cannot use '%s' for the budget dimension '%s', which is not a counter", label, shortageExhaustion, blocker)
		}
	}
}

func (s semanticShortageCheck) response(label string, response semanticShortageResponse) {
	if response.Then != nil {
		if strings.TrimPrefix(response.Clock, "clocks.") != strings.TrimPrefix(s.policy.Clock, "clocks.") {
			s.reportf("%s must wait on the clock of the autonomous execution", label)
		}
		wait, _ := modelInteger(response.Wait)
		if step, _ := s.step(); step != nil && wait != nil && !divisible(wait, step) {
			s.reportf("%s has a wait that is unreachable by stepped progression '%s'", label, s.policy.Progression)
		}
		s.response(label, *response.Then)
		return
	}
	if response.Truncate == "" {
		return
	}
	condition, known := s.conditions[response.Truncate]
	if !known {
		s.reportf("%s names the undeclared truncation condition '%s'", label, response.Truncate)
	} else if !slices.Contains(condition.AssertionRefs, response.Assertion) && !slices.ContainsFunc(condition.AssertionRefs, variableText) {
		s.reportf("%s names an assertion outside the truncation condition '%s'", label, response.Truncate)
	}
}
