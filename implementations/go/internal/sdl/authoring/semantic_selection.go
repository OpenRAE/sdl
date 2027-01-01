package authoring

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/autarchy-ai/props/encoding"
	"github.com/autarchy-ai/props/event"
	"github.com/autarchy-ai/props/formula"
	"github.com/autarchy-ai/props/sat"
)

const selectionStateLimit = 100000

const (
	selectionFalse byte = iota
	selectionTrue
)

type semanticSelectionGroup struct {
	members          []int
	minimum, maximum int
}

type semanticSelectionLiteral struct {
	variable int
	value    byte
}

type semanticSelectionBudget struct {
	remaining int
	exhausted bool
}

func (b *semanticSelectionBudget) ShouldResume(e event.Event) bool {
	if e != event.SatCallStarted && e != event.SatConflictDetected {
		return true
	}
	b.remaining--
	if b.remaining < 0 {
		b.exhausted = true
		return false
	}
	return true
}

type semanticSelectionSolver struct {
	variables []semanticSelectionVariable
	ids       map[semanticSelectionVariable]int
	groups    []semanticSelectionGroup
	clauses   [][2]semanticSelectionLiteral
	budget    semanticSelectionBudget
	sat       *sat.Solver
	satVars   []formula.Variable
}

func (m *semanticModel) selectionSolver() *semanticSelectionSolver {
	solver := &semanticSelectionSolver{
		ids:    map[semanticSelectionVariable]int{},
		budget: semanticSelectionBudget{remaining: selectionStateLimit},
	}
	for _, point := range m.variations {
		check := semanticVariationCheck{model: m, point: point}
		members, _ := check.members()
		if len(members) == 0 {
			continue
		}
		names := make([]string, 0, len(members))
		for name := range members {
			names = append(names, name)
		}
		slices.Sort(names)
		solver.addGroup(point, names)
	}
	for _, point := range m.variations {
		check := semanticVariationCheck{model: m, point: point}
		members, names := check.members()
		for _, name := range names {
			source := solver.ids[semanticSelectionVariable{point.name, name}]
			solver.addRelations(m, source, members[name].Requires, selectionTrue)
			solver.addRelations(m, source, members[name].Excludes, selectionFalse)
		}
	}
	return solver
}

func (s *semanticSelectionSolver) addGroup(point semanticVariation, names []string) {
	group := semanticSelectionGroup{minimum: len(names), maximum: len(names)}
	if point.Kind == variationAlternativeKind {
		group.minimum, group.maximum = 1, 1
	}
	if point.Kind == termSubset {
		group.minimum = point.Minimum
		if point.Maximum != nil {
			group.maximum = *point.Maximum
		}
	}
	for _, name := range names {
		id := len(s.variables)
		variable := semanticSelectionVariable{point.name, name}
		s.ids[variable] = id
		s.variables = append(s.variables, variable)
		group.members = append(group.members, id)
	}
	s.groups = append(s.groups, group)
}

func (s *semanticSelectionSolver) addRelations(m *semanticModel, source int, relations []semanticSelectionRelation, value byte) {
	for _, relation := range relations {
		matches := m.variationMatches(relation.Point)
		if len(matches) != 1 {
			continue
		}
		point := m.variations[matches[0]].name
		for _, member := range relation.Members {
			if id, known := s.ids[semanticSelectionVariable{point, member}]; known {
				s.clauses = append(s.clauses, [2]semanticSelectionLiteral{{source, selectionFalse}, {id, value}})
			}
		}
	}
}

func (s *semanticSelectionSolver) ensureSAT() {
	if s.sat != nil {
		return
	}
	fac := formula.NewFactory()
	encCfg := encoding.DefaultConfig()
	encCfg.EXKEncoder = encoding.EXKCardinalityNetwork
	_ = fac.PutConfiguration(encCfg)
	solver := sat.NewSolver(fac)
	names := make([]string, len(s.variables))
	satVars := make([]formula.Variable, len(s.variables))
	for i := range s.variables {
		name := strconv.Itoa(i)
		names[i] = name
		satVars[i] = fac.Var(name)
	}
	for _, group := range s.groups {
		encodeSelectionGroup(fac, solver, satVars, group)
	}
	for _, clause := range s.clauses {
		left := fac.Lit(names[clause[0].variable], clause[0].value == selectionTrue)
		right := fac.Lit(names[clause[1].variable], clause[1].value == selectionTrue)
		solver.Add(fac.Clause(left, right))
	}
	s.sat = solver
	s.satVars = satVars
}

func encodeSelectionGroup(fac formula.Factory, solver *sat.Solver, satVars []formula.Variable, group semanticSelectionGroup) {
	count := len(group.members)
	if group.minimum > group.maximum || group.minimum > count || group.maximum < 0 {
		solver.Add(fac.Falsum())
		return
	}
	if count == 0 {
		return
	}
	if group.minimum == count && group.maximum == count {
		addSelectionUnits(fac, solver, satVars, group.members, true)
		return
	}
	if group.minimum == 0 && group.maximum == 0 {
		addSelectionUnits(fac, solver, satVars, group.members, false)
		return
	}
	groupVars := make([]formula.Variable, count)
	for i, id := range group.members {
		groupVars[i] = satVars[id]
	}
	if group.minimum == group.maximum {
		addSelectionCC(fac, solver, formula.EQ, group.minimum, groupVars)
		return
	}
	if group.minimum > 0 {
		addSelectionCC(fac, solver, formula.GE, group.minimum, groupVars)
	}
	if group.maximum < count {
		addSelectionCC(fac, solver, formula.LE, group.maximum, groupVars)
	}
}

func addSelectionUnits(fac formula.Factory, solver *sat.Solver, satVars []formula.Variable, members []int, positive bool) {
	for _, id := range members {
		if positive {
			solver.Add(satVars[id].AsFormula())
		} else {
			solver.Add(satVars[id].Negate(fac).AsFormula())
		}
	}
}

func addSelectionCC(fac formula.Factory, solver *sat.Solver, comparator formula.CSort, value int, groupVars []formula.Variable) {
	if bound, ok := selectionBoundUint32(value); ok {
		solver.Add(fac.CC(comparator, bound, groupVars...))
	}
}

func selectionBoundUint32(value int) (uint32, bool) {
	if value < 0 || uint64(value) > math.MaxUint32 {
		return 0, false
	}
	return uint32(value), true
}

func (m *semanticModel) checkFamilySelection(c *semanticCollector) {
	solver := m.selectionSolver()
	if len(solver.groups) == 0 {
		return
	}
	valid, exhausted := solver.witness(-1)
	if exhausted {
		c.report(semanticOwner{}, "Variation point constraints exceed the deterministic satisfiability budget")
		return
	}
	if !valid {
		c.report(semanticOwner{}, "Variation point constraints have no satisfying selection")
		return
	}
	for _, group := range solver.groups {
		for _, id := range group.members {
			valid, exhausted = solver.witness(id)
			if exhausted {
				c.report(semanticOwner{}, "Variation point constraints exceed the deterministic satisfiability budget")
				return
			}
			if !valid {
				variable := solver.variables[id]
				c.report(semanticOwner{variationPointsField, variable.point}, fmt.Sprintf("Variation point '%s' member '%s' cannot participate in any satisfying selection", variable.point, variable.member))
			}
		}
	}
}

func (s *semanticSelectionSolver) witness(required int) (bool, bool) {
	s.ensureSAT()
	params := sat.Params().Handler(&s.budget)
	if required >= 0 {
		params = params.Variable(s.satVars[required])
	}
	res := s.sat.Call(params)
	if res.Canceled() || s.budget.exhausted {
		return false, true
	}
	return res.Sat(), false
}
