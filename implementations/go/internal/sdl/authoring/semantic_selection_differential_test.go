package authoring

import (
	"fmt"
	"math/rand"
	"sync"
	"testing"
)

// exhaustiveSelectionOracle evaluates raw group bounds and binary clauses over
// every Boolean assignment of n variables without sharing any solver encoding.
func exhaustiveSelectionOracle(n int, groups []semanticSelectionGroup, clauses [][2]semanticSelectionLiteral) (bool, []bool) {
	familySat := false
	memberSat := make([]bool, n)
	limit := 1 << n
	for mask := 0; mask < limit; mask++ {
		if !assignmentSatisfies(mask, groups, clauses) {
			continue
		}
		familySat = true
		for i := 0; i < n; i++ {
			if (mask & (1 << i)) != 0 {
				memberSat[i] = true
			}
		}
	}
	return familySat, memberSat
}

func assignmentSatisfies(mask int, groups []semanticSelectionGroup, clauses [][2]semanticSelectionLiteral) bool {
	for _, g := range groups {
		count := 0
		for _, id := range g.members {
			if (mask & (1 << id)) != 0 {
				count++
			}
		}
		if count < g.minimum || count > g.maximum {
			return false
		}
	}
	for _, cl := range clauses {
		lit0 := ((mask & (1 << cl[0].variable)) != 0) == (cl[0].value == selectionTrue)
		lit1 := ((mask & (1 << cl[1].variable)) != 0) == (cl[1].value == selectionTrue)
		if !lit0 && !lit1 {
			return false
		}
	}
	return true
}

func TestSemanticSelectionDifferential(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(2294))

	for caseIdx := 0; caseIdx < 120; caseIdx++ {
		numGroups := 1 + rng.Intn(4)
		var vars []semanticSelectionVariable
		var groups []semanticSelectionGroup
		for g := 0; g < numGroups && len(vars) < 10; g++ {
			maxAdd := 10 - len(vars)
			size := 1 + rng.Intn(min(4, maxAdd))
			members := make([]int, 0, size)
			for m := 0; m < size; m++ {
				id := len(vars)
				vars = append(vars, semanticSelectionVariable{
					point:  fmt.Sprintf("p%d", g),
					member: fmt.Sprintf("m%d", m),
				})
				members = append(members, id)
			}
			var lo, hi int
			switch rng.Intn(4) {
			case 0: // alternative
				lo, hi = 1, 1
			case 1: // order (all required)
				lo, hi = size, size
			case 2: // subset with explicit bounds
				lo = rng.Intn(size + 1)
				hi = lo + rng.Intn(size-lo+1)
			default: // subset with omitted max (full size)
				lo = rng.Intn(size + 1)
				hi = size
			}
			groups = append(groups, semanticSelectionGroup{members: members, minimum: lo, maximum: hi})
		}

		numClauses := rng.Intn(len(vars)*2 + 1)
		clauses := make([][2]semanticSelectionLiteral, 0, numClauses)
		for c := 0; c < numClauses; c++ {
			src := rng.Intn(len(vars))
			dst := rng.Intn(len(vars))
			val := selectionTrue
			if rng.Intn(2) == 0 {
				val = selectionFalse
			}
			clauses = append(clauses, [2]semanticSelectionLiteral{
				{variable: src, value: selectionFalse},
				{variable: dst, value: val},
			})
		}

		wantFamily, wantMembers := exhaustiveSelectionOracle(len(vars), groups, clauses)
		solver := newSelectionSolverForTest(vars, groups, clauses, selectionStateLimit)
		gotFamily, exhausted := solver.witness(-1)
		if exhausted {
			t.Fatalf("case %d: unexpected budget exhaustion on family check", caseIdx)
		}
		if gotFamily != wantFamily {
			t.Fatalf("case %d: family witness = %t, want %t", caseIdx, gotFamily, wantFamily)
		}
		for id := range vars {
			gotMember, memberExhausted := solver.witness(id)
			if memberExhausted {
				t.Fatalf("case %d member %d: unexpected budget exhaustion", caseIdx, id)
			}
			if gotMember != wantMembers[id] {
				t.Fatalf("case %d member %d: witness = %t, want %t", caseIdx, id, gotMember, wantMembers[id])
			}
		}
	}
}

func TestSemanticSelectionDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("contradiction reports family diagnostic only", func(t *testing.T) {
		t.Parallel()
		model := benchmarkContradictoryCyclesModel()
		c := newSemanticCollector(&Document{})
		model.checkFamilySelection(&c)
		if len(c.errors) != 1 {
			t.Fatalf("errors = %v, want 1", c.errors)
		}
		if c.errors[0].Message != "Variation point constraints have no satisfying selection" {
			t.Fatalf("message = %q", c.errors[0].Message)
		}
	})

	t.Run("impossible members reported in deterministic order", func(t *testing.T) {
		t.Parallel()
		model := benchmarkImpossibleMembersModel()
		c := newSemanticCollector(&Document{})
		model.checkFamilySelection(&c)
		want := []string{
			"Variation point 'g0' member 'a' cannot participate in any satisfying selection",
			"Variation point 'g0' member 'c' cannot participate in any satisfying selection",
			"Variation point 'g1' member 'z' cannot participate in any satisfying selection",
			"Variation point 'g2' member 'r' cannot participate in any satisfying selection",
		}
		if len(c.errors) != len(want) {
			t.Fatalf("got %d errors (%v), want %d", len(c.errors), c.errors, len(want))
		}
		for i, w := range want {
			if c.errors[i].Message != w {
				t.Fatalf("error[%d] = %q, want %q", i, c.errors[i].Message, w)
			}
		}
	})

	t.Run("empty groups produce no findings", func(t *testing.T) {
		t.Parallel()
		model := &semanticModel{
			variations: []semanticVariation{
				{name: "empty", Kind: variationAlternativeKind, Alternatives: map[string]semanticVariationMember{}},
			},
		}
		c := newSemanticCollector(&Document{})
		model.checkFamilySelection(&c)
		if len(c.errors) != 0 {
			t.Fatalf("errors = %v, want none", c.errors)
		}
	})
}

func TestSemanticSelectionAssumptionIsolation(t *testing.T) {
	t.Parallel()
	// Member 0 is impossible; members 1 and 2 must remain satisfiable afterward
	// on the same solver instance without assumption leakage.
	vars := []semanticSelectionVariable{{"p0", "dead"}, {"p0", "live1"}, {"p0", "live2"}}
	groups := []semanticSelectionGroup{{members: []int{0, 1, 2}, minimum: 1, maximum: 1}}
	clauses := [][2]semanticSelectionLiteral{{{0, selectionFalse}, {1, selectionTrue}}}
	solver := newSelectionSolverForTest(vars, groups, clauses, selectionStateLimit)

	if ok, ex := solver.witness(-1); !ok || ex {
		t.Fatalf("family witness = (%t,%t), want (true,false)", ok, ex)
	}
	if ok, ex := solver.witness(0); ok || ex {
		t.Fatalf("dead member witness = (%t,%t), want (false,false)", ok, ex)
	}
	if ok, ex := solver.witness(1); !ok || ex {
		t.Fatalf("live1 member witness after dead assumption = (%t,%t), want (true,false)", ok, ex)
	}
	if ok, ex := solver.witness(2); !ok || ex {
		t.Fatalf("live2 member witness after dead assumption = (%t,%t), want (true,false)", ok, ex)
	}
}

func TestSemanticSelectionMemberIdentity(t *testing.T) {
	t.Parallel()
	// Two points share identical member names ("same", "other") and cross-point relations.
	model := populateSelectionOrder(&semanticModel{
		variations: []semanticVariation{
			{
				name: "alpha",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"same":  {Requires: []semanticSelectionRelation{{Point: "beta", Members: []string{"same"}}}},
					"other": {},
				},
			},
			{
				name: "beta",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"same":  {Excludes: []semanticSelectionRelation{{Point: "alpha", Members: []string{"same"}}}},
					"other": {},
				},
			},
		},
	})
	c := newSemanticCollector(&Document{})
	model.checkFamilySelection(&c)
	// alpha.same requires beta.same which excludes alpha.same -> alpha.same is impossible,
	// while beta.same is still possible (paired with alpha.other).
	if len(c.errors) != 1 {
		t.Fatalf("errors = %v, want 1", c.errors)
	}
	want := "Variation point 'alpha' member 'same' cannot participate in any satisfying selection"
	if c.errors[0].Message != want {
		t.Fatalf("message = %q, want %q", c.errors[0].Message, want)
	}
}

func TestSemanticSelectionConcurrentFamilies(t *testing.T) {
	t.Parallel()
	var wg sync.WaitGroup
	errs := make(chan string, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			var model *semanticModel
			var wantCount int
			if idx%2 == 0 {
				model = benchmarkImpossibleMembersModel()
				wantCount = 4
			} else {
				model = benchmarkContradictoryCyclesModel()
				wantCount = 1
			}
			c := newSemanticCollector(&Document{})
			model.checkFamilySelection(&c)
			if len(c.errors) != wantCount {
				errs <- fmt.Sprintf("goroutine %d: got %d errors, want %d", idx, len(c.errors), wantCount)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatal(msg)
	}
}

func TestSemanticSelectionDomainAndOrder(t *testing.T) {
	t.Parallel()
	// Verify SDL still rejects order precedence cycles and conflicting fixed
	// positions independently of SAT selection.
	cyclic := semanticVariation{
		name: "stage_order",
		Kind: termOrder,
		Members: map[string]semanticVariationMember{
			"first":  {},
			"second": {},
		},
		Precedence: []struct {
			Before string `json:"before"`
			After  string `json:"after"`
		}{
			{Before: "first", After: "second"},
			{Before: "second", After: "first"},
		},
	}
	index := map[string]int{"first": 0, "second": 1}
	if cyclic.admitsOrder(index) {
		t.Fatal("expected order precedence cycle to be rejected")
	}

	valid := semanticVariation{
		name: "stage_order",
		Kind: termOrder,
		Members: map[string]semanticVariationMember{
			"first":  {},
			"second": {},
		},
		Precedence: []struct {
			Before string `json:"before"`
			After  string `json:"after"`
		}{
			{Before: "first", After: "second"},
		},
		FixedPositions: map[string]int{"first": 0},
	}
	if !valid.admitsOrder(index) {
		t.Fatal("expected valid constrained order to be admitted")
	}

	conflictFixed := valid
	conflictFixed.FixedPositions = map[string]int{"first": 1, "second": 0}
	if conflictFixed.admitsOrder(index) {
		t.Fatal("expected fixed-position precedence conflict to be rejected")
	}
}

func TestSemanticSelectionBudgetBoundaries(t *testing.T) {
	t.Parallel()

	vars := []semanticSelectionVariable{{"p0", "0"}, {"p0", "1"}, {"p0", "2"}}
	groups := []semanticSelectionGroup{{members: []int{0, 1, 2}, minimum: 1, maximum: 1}}
	clauses := [][2]semanticSelectionLiteral{{{0, selectionFalse}, {1, selectionTrue}}}

	t.Run("zero budget exhausts before solving", func(t *testing.T) {
		t.Parallel()
		s := newSelectionSolverForTest(vars, groups, clauses, 0)
		valid, exhausted := s.witness(-1)
		if valid || !exhausted {
			t.Fatalf("witness = (%t,%t), want (false,true)", valid, exhausted)
		}
	})

	t.Run("shared budget exhausts across calls", func(t *testing.T) {
		t.Parallel()
		// Budget of 3 allows the family check (1 call) and member 0 check (1 call
		// + 1 conflict), then exhausts on the third call.
		s := newSelectionSolverForTest(vars, groups, clauses, 3)
		if valid, exhausted := s.witness(-1); !valid || exhausted {
			t.Fatalf("family = (%t,%t), want (true,false)", valid, exhausted)
		}
		if valid, exhausted := s.witness(0); valid || exhausted {
			t.Fatalf("member 0 = (%t,%t), want (false,false)", valid, exhausted)
		}
		if valid, exhausted := s.witness(1); valid || !exhausted {
			t.Fatalf("member 1 = (%t,%t), want (false,true)", valid, exhausted)
		}
	})
}

func TestSemanticSelectionConflictCancellation(t *testing.T) {
	t.Parallel()
	// Pigeonhole problem: 8 pigeons in 7 holes.
	// Each pigeon is an alternative group of 7 holes; each hole excludes all
	// other pigeons from picking the same hole. Unsatisfiable with many conflicts.
	const pigeons, holes = 8, 7
	var vars []semanticSelectionVariable
	var groups []semanticSelectionGroup
	for p := 0; p < pigeons; p++ {
		members := make([]int, 0, holes)
		for h := 0; h < holes; h++ {
			id := len(vars)
			vars = append(vars, semanticSelectionVariable{
				point:  fmt.Sprintf("pigeon_%d", p),
				member: fmt.Sprintf("hole_%d", h),
			})
			members = append(members, id)
		}
		groups = append(groups, semanticSelectionGroup{members: members, minimum: 1, maximum: 1})
	}
	var clauses [][2]semanticSelectionLiteral
	for h := 0; h < holes; h++ {
		for p1 := 0; p1 < pigeons; p1++ {
			for p2 := p1 + 1; p2 < pigeons; p2++ {
				clauses = append(clauses, [2]semanticSelectionLiteral{
					{variable: p1*holes + h, value: selectionFalse},
					{variable: p2*holes + h, value: selectionFalse},
				})
			}
		}
	}

	// Small budget must cancel mid-solve on conflict and report exhaustion
	// (distinct from unsatisfiability).
	s := newSelectionSolverForTest(vars, groups, clauses, 10)
	valid, exhausted := s.witness(-1)
	if valid || !exhausted {
		t.Fatalf("pigeonhole with budget 10 = (%t,%t), want (false,true)", valid, exhausted)
	}

	// A subsequent fresh family admission must succeed cleanly.
	fresh := benchmarkAlternativeModel(2, 3)
	c := newSemanticCollector(&Document{})
	fresh.checkFamilySelection(&c)
	if len(c.errors) != 0 {
		t.Fatalf("fresh admission after exhaustion got errors: %v", c.errors)
	}
}

func TestSemanticSelectionNoGroupsSkipsSolverInit(t *testing.T) {
	t.Parallel()
	model := &semanticModel{}
	solver := model.selectionSolver()
	if solver.sat != nil {
		t.Fatal("expected no SAT solver allocation for model with no selection groups")
	}
	c := newSemanticCollector(&Document{})
	model.checkFamilySelection(&c)
	if len(c.errors) != 0 {
		t.Fatalf("unexpected errors: %v", c.errors)
	}
}

func TestSemanticSelectionLargeExactSubset(t *testing.T) {
	t.Parallel()
	// Exact-size subset (1 < min == max < count) must enforce both lower and
	// upper bounds and scale sub-quadratically under EXKCardinalityNetwork.
	const count, exact = 256, 128
	makeExact := func(n, k int, clauses [][2]semanticSelectionLiteral) *semanticSelectionSolver {
		vars := make([]semanticSelectionVariable, n)
		members := make([]int, n)
		for i := 0; i < n; i++ {
			vars[i] = semanticSelectionVariable{point: "exact_sub", member: fmt.Sprintf("m%03d", i)}
			members[i] = i
		}
		groups := []semanticSelectionGroup{{members: members, minimum: k, maximum: k}}
		return newSelectionSolverForTest(vars, groups, clauses, selectionStateLimit)
	}

	t.Run("exact lower bound enforced", func(t *testing.T) {
		t.Parallel()
		// Excluding 128 of 256 leaves exactly 128 eligible -> SAT.
		exclude128 := make([][2]semanticSelectionLiteral, 0, exact)
		for i := 0; i < exact; i++ {
			exclude128 = append(exclude128, [2]semanticSelectionLiteral{{i, selectionFalse}, {i, selectionFalse}})
		}
		if ok, ex := makeExact(count, exact, exclude128).witness(-1); !ok || ex {
			t.Fatalf("128 eligible of 256 (exact 128) = (%t,%t), want (true,false)", ok, ex)
		}
		// Excluding 129 of 256 leaves only 127 eligible -> UNSAT.
		exclude129 := append(exclude128, [2]semanticSelectionLiteral{{exact, selectionFalse}, {exact, selectionFalse}})
		if ok, ex := makeExact(count, exact, exclude129).witness(-1); ok || ex {
			t.Fatalf("127 eligible of 256 (exact 128) = (%t,%t), want (false,false)", ok, ex)
		}
	})

	t.Run("exact upper bound enforced", func(t *testing.T) {
		t.Parallel()
		// Chain 0 -> 1 -> ... -> 127 forces 128 members when 0 is assumed -> SAT.
		chain128 := make([][2]semanticSelectionLiteral, 0, exact-1)
		for i := 0; i < exact-1; i++ {
			chain128 = append(chain128, [2]semanticSelectionLiteral{{i, selectionFalse}, {i + 1, selectionTrue}})
		}
		if ok, ex := makeExact(count, exact, chain128).witness(0); !ok || ex {
			t.Fatalf("128 forced of 256 (exact 128) = (%t,%t), want (true,false)", ok, ex)
		}
		// Extending chain to 128 forces 129 members when 0 is assumed -> UNSAT.
		chain129 := append(chain128, [2]semanticSelectionLiteral{{exact - 1, selectionFalse}, {exact, selectionTrue}})
		if ok, ex := makeExact(count, exact, chain129).witness(0); ok || ex {
			t.Fatalf("129 forced of 256 (exact 128) = (%t,%t), want (false,false)", ok, ex)
		}
	})
}

func TestSemanticSelectionExactSubsetEncodingScaling(t *testing.T) {
	// Compare ensureSAT() allocations at n=64 (k=32) vs n=256 (k=128).
	// A 4x input increase would grow ~16x under quadratic totalizerEXK;
	// EXKCardinalityNetwork stays well below 10x.
	makeExact := func(n, k int) *semanticSelectionSolver {
		vars := make([]semanticSelectionVariable, n)
		members := make([]int, n)
		for i := 0; i < n; i++ {
			vars[i] = semanticSelectionVariable{point: "exact_sub", member: fmt.Sprintf("m%03d", i)}
			members[i] = i
		}
		groups := []semanticSelectionGroup{{members: members, minimum: k, maximum: k}}
		return newSelectionSolverForTest(vars, groups, nil, selectionStateLimit)
	}
	allocsSmall := testing.AllocsPerRun(5, func() {
		makeExact(64, 32).ensureSAT()
	})
	allocsLarge := testing.AllocsPerRun(5, func() {
		makeExact(256, 128).ensureSAT()
	})
	ratio := allocsLarge / allocsSmall
	if ratio >= 10.0 {
		t.Fatalf("exact-subset encoding alloc ratio (256 vs 64) = %.2fx (%.0f vs %.0f), want < 10x", ratio, allocsLarge, allocsSmall)
	}
}

func newSelectionSolverForTest(
	vars []semanticSelectionVariable,
	groups []semanticSelectionGroup,
	clauses [][2]semanticSelectionLiteral,
	budget int,
) *semanticSelectionSolver {
	return &semanticSelectionSolver{
		variables: vars,
		groups:    groups,
		clauses:   clauses,
		budget:    semanticSelectionBudget{remaining: budget},
	}
}
