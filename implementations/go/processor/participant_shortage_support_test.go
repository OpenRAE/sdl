package processor_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

// shortageOfferDocument gives the joint offer for the V3 fixture.
func shortageOfferDocument(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("testdata/budget-shortage-offer.json")
	if err != nil {
		t.Fatal(err)
	}
	return shortageMember(shortageValue(t, string(raw)))
}

func shortageManifest(t *testing.T, offers ...any) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/autonomous-v3-support.json")
	if err != nil {
		t.Fatal(err)
	}
	cases, ok := shortageValue(t, string(raw)).([]any)
	if !ok || len(cases) == 0 {
		t.Fatal("missing support fixture")
	}
	manifest := shortageMember(cases[0], "manifest")
	if len(offers) > 0 {
		shortageMember(manifest, "capabilities", "participant_runtime")["budget_shortage_policies"] = offers
	}
	if raw, err = json.Marshal(manifest); err != nil {
		t.Fatal(err)
	}
	return raw
}

func shortageGaps(t *testing.T, model processor.RuntimeModel, offers ...any) []string {
	t.Helper()
	var manifest binding.BackendManifestV2
	decodeShortage(t, string(shortageManifest(t, offers...)), &manifest)
	result, err := processor.ParticipantSupport(model, manifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	return autonomousTestMessages(result.Execution)
}

const shortageGap = "no single budget shortage offer covers the policy for participant.behavior-specification.participant-behavior"

type offerEdit struct {
	name string
	edit func(offer map[string]any)
}

func set(name string, value any) func(map[string]any) {
	return func(offer map[string]any) { offer[name] = value }
}

func editPool(t *testing.T, index int, edit func(pool map[string]any)) func(map[string]any) {
	t.Helper()
	return func(offer map[string]any) {
		pools, ok := offer["pools"].([]any)
		if !ok {
			t.Fatal("the offer has no pools")
		}
		edit(shortageMember(pools[index]))
	}
}

func TestShortageSupportNeedsOneCompleteOffer(t *testing.T) {
	model := shortageModel(t, shortageFull)
	if gaps := shortageGaps(t, model, shortageOfferDocument(t)); len(gaps) != 0 {
		t.Fatalf("a complete offer has gaps: %v", gaps)
	}
	if gaps := shortageGaps(t, model); !slices.Equal(gaps, []string{shortageGap}) {
		t.Fatalf("missing offer: %v", gaps)
	}
	for _, test := range []offerEdit{
		{"trigger", set("triggers", []any{"on_exhaustion"})},
		{"response", func(offer map[string]any) { offer["responses"] = []any{"refuse"}; delete(offer, "max_wait_ticks") }},
		{"implicit refusal", set("responses", []any{"wait"})},
		{"wait bound", set("max_wait_ticks", 19)},
		{"clock", set("clock_address", "time.clock.other")},
		{"reset", editPool(t, 0, set("reset", "episode"))},
		{"parent", func(offer map[string]any) {
			pools, _ := offer["pools"].([]any)
			for _, pool := range pools {
				delete(shortageMember(pool), "parent")
			}
		}},
		{"missing requested evidence", func(offer map[string]any) {
			offer["evidence_contract_ids"] = []any{"participant-resource-budget-event-v1"}
		}},
		{"missing pool", func(offer map[string]any) {
			pools, _ := offer["pools"].([]any)
			offer["pools"] = pools[1:]
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			offer := shortageOfferDocument(t)
			test.edit(offer)
			if gaps := shortageGaps(t, model, offer); !slices.Equal(gaps, []string{shortageGap}) {
				t.Fatalf("gaps=%v", gaps)
			}
		})
	}
}

func TestShortageSupportNeverCombinesOffers(t *testing.T) {
	model := shortageModel(t, shortageFull)
	first, second := shortageOfferDocument(t), shortageOfferDocument(t)
	first["responses"] = []any{"refuse"}
	delete(first, "max_wait_ticks")
	second["responses"] = []any{"wait"}
	if gaps := shortageGaps(t, model, first, second); !slices.Equal(gaps, []string{shortageGap}) {
		t.Fatalf("two partial offers became one promise: %v", gaps)
	}
	first, second = shortageOfferDocument(t), shortageOfferDocument(t)
	first["evidence_contract_ids"] = []any{"participant-resource-budget-event-v1"}
	second["triggers"] = []any{"on_exhaustion"}
	if gaps := shortageGaps(t, model, first, second); !slices.Equal(gaps, []string{shortageGap}) {
		t.Fatalf("a separate offer supplied the requested evidence: %v", gaps)
	}
	if gaps := shortageGaps(t, model, first, shortageOfferDocument(t)); len(gaps) != 0 {
		t.Fatalf("a partial offer hid a complete offer: %v", gaps)
	}
}

func TestShortageSupportIgnoresUnselectedDefinitions(t *testing.T) {
	model := shortageModel(t, shortageFull)
	offer := shortageOfferDocument(t)
	offer["triggers"] = []any{"on_refusal"} // Only the unselected definition uses exhaustion.
	if gaps := shortageGaps(t, model, offer); len(gaps) != 0 {
		t.Fatalf("an unselected definition needed support: %v", gaps)
	}
}

func TestShortageCompatibilityNeedsNoOffer(t *testing.T) {
	if gaps := shortageGaps(t, shortageModel(t, "")); len(gaps) != 0 {
		t.Fatalf("an omitted policy needed support: %v", gaps)
	}
}

func TestShortageSupportChecksTheManifest(t *testing.T) {
	owner, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	check := func(offers ...any) error {
		return owner.CheckPortable("backend-manifest-v2", shortageManifest(t, offers...), limits)
	}
	if err = check(shortageOfferDocument(t)); err != nil {
		t.Fatalf("a valid offer was refused: %v", err)
	}
	if check(shortageOfferDocument(t), shortageOfferDocument(t)) == nil {
		t.Error("a repeated offer was admitted")
	}
	for _, test := range []offerEdit{
		{"stronger span", set("span", "action")},
		{"truncation claim", set("responses", []any{"refuse", "truncate"})},
		{"wait without bound", func(offer map[string]any) { delete(offer, "max_wait_ticks") }},
		{"bound without wait", set("responses", []any{"refuse"})},
		{"missing event contract", set("evidence_contract_ids", []any{"runtime-snapshot-v1"})},
		{"unknown pool", editPool(t, 3, set("pool_ref", "absent"))},
		{"unknown parent", editPool(t, 3, set("parent", map[string]any{"pool_ref": "absent", "resource_kind": "action_rate", "meter_profile_ref": "raes.action-attempt/v1"}))},
		{"own parent", editPool(t, 3, func(pool map[string]any) {
			pool["parent"] = map[string]any{"pool_ref": pool["pool_ref"], "resource_kind": pool["resource_kind"], "meter_profile_ref": pool["meter_profile_ref"]}
		})},
		{"repeated pool", func(offer map[string]any) {
			pools, _ := offer["pools"].([]any)
			offer["pools"] = append(slices.Clone(pools), pools[0])
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			offer := shortageOfferDocument(t)
			test.edit(offer)
			if check(offer) == nil {
				t.Fatal("an invalid offer was admitted")
			}
		})
	}
}
