package admission

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/internal/base/graph"
)

const (
	fieldBudgetShortagePolicies = "budget_shortage_policies"
	fieldResourceBudgets        = "resource_budgets"
	shortageWait                = "wait"
)

// shortageOffer checks the closed graph and the bounds of one joint offer.
func shortageOffer(v any) error {
	rows, edges := map[string]bool{}, map[string][]string{}
	for _, pool := range array(at(v, "pools")) {
		identity := shortagePool(pool)
		if rows[identity] {
			return invalid()
		}
		rows[identity] = true
		if parent := at(pool, "parent"); parent != nil {
			edges[identity] = []string{shortagePool(parent)}
		}
	}
	for _, parents := range edges {
		if !subset(parents, rows) {
			return invalid()
		}
	}
	return require(!graph.HasCycle(edges) &&
		fieldsUnique(v, "triggers", "responses", "evidence_contract_ids") &&
		set(at(v, "evidence_contract_ids"))[contractResourceBudgetEvent] &&
		set(at(v, "responses"))[shortageWait] == (at(v, "max_wait_ticks") != nil))
}

// shortagePool identifies one pool row by its reference, measure and meter.
func shortagePool(pool any) string {
	raw, err := json.Marshal([]any{at(pool, "pool_ref"), at(pool, "resource_kind"), at(pool, fieldMeterProfileRef)})
	if err != nil {
		panic("invalid admitted pool")
	}
	return string(raw)
}

// shortageOffers binds each offer to the configured pools of the same backend.
func shortageOffers(v any) error {
	offers := array(at(v, fieldBudgetShortagePolicies))
	if len(offers) == 0 {
		return nil
	}
	if !set(at(v, "supported_autonomous_policy_profiles"))["participant-autonomous-execution/v3"] || at(v, fieldResourceBudgets) == nil {
		return invalid()
	}
	configured := map[string]int{}
	for _, pool := range array(at(v, fieldResourceBudgets, "configured_pools")) {
		configured[shortagePool(pool)]++
	}
	identities := make([]string, 0, len(offers))
	for _, offer := range offers {
		for _, pool := range array(at(offer, "pools")) {
			if configured[shortagePool(pool)] != 1 {
				return invalid()
			}
		}
		raw, err := json.Marshal(offer)
		if err != nil {
			return invalid()
		}
		identities = append(identities, string(raw))
	}
	return require(unique(identities))
}
