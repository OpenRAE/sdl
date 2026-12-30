package admission

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

func offerFixture(t *testing.T, name string, target any) {
	t.Helper()
	raw, err := fs.ReadFile(os.DirFS("../../processor/testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}

func TestShortageOfferAdmission(t *testing.T) {
	t.Parallel()
	owner := boundTestOwner(t)
	pool := func(offer map[string]any, index int) map[string]any { return object(array(offer["pools"])[index]) }
	reference := func(pool map[string]any) map[string]any {
		return map[string]any{"pool_ref": pool["pool_ref"], "resource_kind": pool["resource_kind"], "meter_profile_ref": pool["meter_profile_ref"]}
	}
	for _, c := range []struct {
		name   string
		valid  bool
		change func(runtime, offer map[string]any)
	}{
		{"complete", true, func(_, _ map[string]any) {}},
		{"refusal only", true, func(_, offer map[string]any) {
			offer["responses"] = []any{"refuse"}
			delete(offer, "max_wait_ticks")
		}},
		{"two offers", true, func(runtime, offer map[string]any) {
			other := maps.Clone(offer)
			other["max_wait_ticks"] = 5
			runtime["budget_shortage_policies"] = []any{offer, other}
		}},
		{"repeated offer", false, func(runtime, offer map[string]any) { runtime["budget_shortage_policies"] = []any{offer, offer} }},
		{"no resource profile", false, func(runtime, _ map[string]any) {
			profiles := array(runtime["supported_autonomous_policy_profiles"])
			runtime["supported_autonomous_policy_profiles"] = slices.DeleteFunc(profiles, func(item any) bool { return item == "participant-autonomous-execution/v3" })
			runtime["resource_budgets"] = nil
		}},
		{"no autonomous execution", false, func(runtime, _ map[string]any) { withoutAutonomy(runtime) }},
		{"unconfigured pool", false, func(_, offer map[string]any) { pool(offer, 3)["pool_ref"] = "absent" }},
		{"repeated pool", false, func(_, offer map[string]any) { offer["pools"] = append(array(offer["pools"]), pool(offer, 0)) }},
		{"foreign parent", false, func(_, offer map[string]any) {
			parent := reference(pool(offer, 0))
			parent["pool_ref"] = "absent"
			pool(offer, 1)["parent"] = parent
		}},
		{"pool cycle", false, func(_, offer map[string]any) {
			pool(offer, 0)["parent"], pool(offer, 1)["parent"] = reference(pool(offer, 1)), reference(pool(offer, 0))
		}},
		{"wait without a bound", false, func(_, offer map[string]any) { delete(offer, "max_wait_ticks") }},
		{"bound without a wait", false, func(_, offer map[string]any) { offer["responses"] = []any{"refuse"} }},
		{"no event evidence", false, func(_, offer map[string]any) { offer["evidence_contract_ids"] = []any{"runtime-snapshot-v1"} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var cases []struct {
				Manifest map[string]any `json:"manifest"`
			}
			var offer map[string]any
			offerFixture(t, "autonomous-v3-support.json", &cases)
			offerFixture(t, "budget-shortage-offer.json", &offer)
			runtime := object(at(cases[0].Manifest, "capabilities", "participant_runtime"))
			runtime["budget_shortage_policies"] = []any{offer}
			c.change(runtime, offer)
			raw, err := json.Marshal(cases[0].Manifest)
			if err != nil {
				t.Fatal(err)
			}
			err = owner.CheckPortable("backend-manifest-v2", raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64})
			if (err == nil) != c.valid {
				t.Fatalf("valid=%v err=%v", c.valid, err)
			}
		})
	}
}
