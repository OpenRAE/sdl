package authoring

// Representative runtime and memory comparison for complete family + member
// admission (checkFamilySelection, including solver construction and encoding).
//
// Conditions: linux/amd64, AMD Ryzen 7 9700X, go1.27.5, -benchtime=200ms -count=5
// (median of 5 runs). Legacy baseline measured at commit 243d8be27a before
// solver removal; props candidate measured on branch 2294-replace-solver-props
// with github.com/autarchy-ai/props v0.1.0 (commit 083abcf752e7,
// EXKCardinalityNetwork enabled for exact-size subsets, lazy SAT init).
//
//   Case                    | Legacy ns/op | Props ns/op | Legacy B/op | Props B/op | Legacy allocs | Props allocs
//   ------------------------|--------------|-------------|-------------|------------|---------------|-------------
//   NoGroups_Empty          |          109 |         111 |         432 |        448 |             5 |            5
//   SmallAlternatives_2x3   |        3,036 |      14,106 |       4,760 |     66,520 |            98 |          257
//   IndependentGroups_8x4   |       53,870 |      62,484 |      39,904 |    122,304 |           670 |        1,138
//   DenseRelations_6x3      |       22,172 |      52,940 |      23,984 |    111,472 |           327 |        1,196
//   ConstrainedSubsets_5x4  |       28,998 |     134,439 |      25,264 |    190,763 |           414 |        2,547
//   ExactSubset_64of128     |    2,156,058 |  41,202,430 |   1,478,636 |  7,926,870 |        10,880 |      238,685
//   ImpossibleMembers_4x3   |       11,536 |      32,395 |      11,771 |     87,897 |           228 |          714
//   ContradictoryCycles_4x2 |        3,089 |      24,186 |       3,512 |     77,344 |            68 |          513

import (
	"fmt"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

func benchmarkIntPtr(v int) *int {
	return &v
}

func populateSelectionOrder(m *semanticModel) *semanticModel {
	if m.order == nil {
		m.order = map[string][]string{}
	}
	for _, point := range m.variations {
		field, members := termMembers, point.Members
		if point.Kind == variationAlternativeKind {
			field, members = termAlternatives, point.Alternatives
		}
		names := make([]string, 0, len(members))
		for name := range members {
			names = append(names, name)
		}
		slices.Sort(names)
		m.order[jsonpointer.FromTokens([]string{variationPointsField, point.name, field})] = names
	}
	return m
}

func benchmarkAlternativeModel(groups, membersPerGroup int) *semanticModel {
	variations := make([]semanticVariation, 0, groups)
	for g := 0; g < groups; g++ {
		alts := make(map[string]semanticVariationMember, membersPerGroup)
		for m := 0; m < membersPerGroup; m++ {
			alts[fmt.Sprintf("m%d", m)] = semanticVariationMember{}
		}
		variations = append(variations, semanticVariation{
			name:         fmt.Sprintf("g%d", g),
			Kind:         variationAlternativeKind,
			Alternatives: alts,
		})
	}
	return populateSelectionOrder(&semanticModel{variations: variations})
}

func benchmarkDenseRelationsModel() *semanticModel {
	// 6 alternative groups x 3 members = 18 members with cross-group requires/excludes.
	const groups, members = 6, 3
	variations := make([]semanticVariation, 0, groups)
	for g := 0; g < groups; g++ {
		alts := make(map[string]semanticVariationMember, members)
		for m := 0; m < members; m++ {
			var reqs, excls []semanticSelectionRelation
			if g+1 < groups {
				nextPoint := fmt.Sprintf("g%d", g+1)
				if m == 0 {
					reqs = append(reqs, semanticSelectionRelation{Point: nextPoint, Members: []string{"m0"}})
				} else if m == 1 {
					excls = append(excls, semanticSelectionRelation{Point: nextPoint, Members: []string{"m2"}})
				}
			}
			if g+2 < groups && m == 2 {
				excls = append(excls, semanticSelectionRelation{Point: fmt.Sprintf("g%d", g+2), Members: []string{"m0"}})
			}
			alts[fmt.Sprintf("m%d", m)] = semanticVariationMember{Requires: reqs, Excludes: excls}
		}
		variations = append(variations, semanticVariation{
			name:         fmt.Sprintf("g%d", g),
			Kind:         variationAlternativeKind,
			Alternatives: alts,
		})
	}
	return populateSelectionOrder(&semanticModel{variations: variations})
}

func benchmarkConstrainedSubsetsModel() *semanticModel {
	// 5 subset groups x 4 members = 20 members with min/max bounds and cross-group relations.
	const groups, members = 5, 4
	variations := make([]semanticVariation, 0, groups)
	for g := 0; g < groups; g++ {
		mems := make(map[string]semanticVariationMember, members)
		for m := 0; m < members; m++ {
			var reqs, excls []semanticSelectionRelation
			if g+1 < groups && m == 0 {
				reqs = append(reqs, semanticSelectionRelation{Point: fmt.Sprintf("s%d", g+1), Members: []string{"m1"}})
			}
			if g+1 < groups && m == 3 {
				excls = append(excls, semanticSelectionRelation{Point: fmt.Sprintf("s%d", g+1), Members: []string{"m0"}})
			}
			mems[fmt.Sprintf("m%d", m)] = semanticVariationMember{Requires: reqs, Excludes: excls}
		}
		variations = append(variations, semanticVariation{
			name:    fmt.Sprintf("s%d", g),
			Kind:    termSubset,
			Minimum: 1,
			Maximum: benchmarkIntPtr(2),
			Members: mems,
		})
	}
	return populateSelectionOrder(&semanticModel{variations: variations})
}

func benchmarkImpossibleMembersModel() *semanticModel {
	// Satisfiable family of 4 alternative groups x 3 members where several members are impossible.
	return populateSelectionOrder(&semanticModel{
		variations: []semanticVariation{
			{
				name: "g0",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"a": {Requires: []semanticSelectionRelation{{Point: "g0", Members: []string{"b"}}}}, // impossible
					"b": {},
					"c": {Excludes: []semanticSelectionRelation{{Point: "g1", Members: []string{"x", "y", "z"}}}}, // impossible
				},
			},
			{
				name: "g1",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"x": {},
					"y": {Requires: []semanticSelectionRelation{{Point: "g2", Members: []string{"p"}}}},
					"z": {Excludes: []semanticSelectionRelation{{Point: "g1", Members: []string{"z"}}}}, // impossible
				},
			},
			{
				name: "g2",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"p": {},
					"q": {},
					"r": {Requires: []semanticSelectionRelation{{Point: "g0", Members: []string{"a"}}}}, // impossible via g0.a
				},
			},
			{
				name: "g3",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"u": {},
					"v": {},
					"w": {},
				},
			},
		},
	})
}

func benchmarkContradictoryCyclesModel() *semanticModel {
	// Unsatisfiable 4-group cycle where every branch leads to contradiction.
	return populateSelectionOrder(&semanticModel{
		variations: []semanticVariation{
			{
				name: "g0",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"a": {Requires: []semanticSelectionRelation{{Point: "g1", Members: []string{"a"}}}},
					"b": {Requires: []semanticSelectionRelation{{Point: "g1", Members: []string{"b"}}}},
				},
			},
			{
				name: "g1",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"a": {Requires: []semanticSelectionRelation{{Point: "g2", Members: []string{"a"}}}},
					"b": {Requires: []semanticSelectionRelation{{Point: "g2", Members: []string{"b"}}}},
				},
			},
			{
				name: "g2",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"a": {Requires: []semanticSelectionRelation{{Point: "g3", Members: []string{"a"}}}},
					"b": {Requires: []semanticSelectionRelation{{Point: "g3", Members: []string{"b"}}}},
				},
			},
			{
				name: "g3",
				Kind: variationAlternativeKind,
				Alternatives: map[string]semanticVariationMember{
					"a": {Excludes: []semanticSelectionRelation{{Point: "g0", Members: []string{"a"}}}},
					"b": {Excludes: []semanticSelectionRelation{{Point: "g0", Members: []string{"b"}}}},
				},
			},
		},
	})
}

func benchmarkExactSubsetModel(count, exact int) *semanticModel {
	members := make(map[string]semanticVariationMember, count)
	for i := 0; i < count; i++ {
		members[fmt.Sprintf("m%03d", i)] = semanticVariationMember{}
	}
	return populateSelectionOrder(&semanticModel{
		variations: []semanticVariation{
			{
				name:    "exact_sub",
				Kind:    termSubset,
				Minimum: exact,
				Maximum: benchmarkIntPtr(exact),
				Members: members,
			},
		},
	})
}

func BenchmarkSemanticSelection(b *testing.B) {
	cases := []struct {
		name  string
		model *semanticModel
	}{
		{"NoGroups_Empty", &semanticModel{}},
		{"SmallAlternatives_2x3", benchmarkAlternativeModel(2, 3)},
		{"IndependentGroups_8x4", benchmarkAlternativeModel(8, 4)},
		{"DenseRelations_6x3", benchmarkDenseRelationsModel()},
		{"ConstrainedSubsets_5x4", benchmarkConstrainedSubsetsModel()},
		{"ExactSubset_64of128", benchmarkExactSubsetModel(128, 64)},
		{"ImpossibleMembers_4x3", benchmarkImpossibleMembersModel()},
		{"ContradictoryCycles_4x2", benchmarkContradictoryCyclesModel()},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c := newSemanticCollector(&Document{})
				tc.model.checkFamilySelection(&c)
			}
		})
	}
}
