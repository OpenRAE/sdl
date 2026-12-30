package processor

import (
	"encoding/json"
	"maps"
	"slices"
)

const shortageEventContract = "participant-resource-budget-event-v1"

type shortagePoolRef struct {
	PoolRef         string                  `json:"pool_ref"`
	ResourceKind    participantResourceKind `json:"resource_kind"`
	MeterProfileRef string                  `json:"meter_profile_ref"`
}

type shortagePool struct {
	shortagePoolRef

	Reset  string           `json:"reset"`
	Parent *shortagePoolRef `json:"parent"`
}

// shortageOffer is one joint promise of a backend.
type shortageOffer struct {
	SchemaVersion string         `json:"schema_version"`
	Span          string         `json:"span"`
	Admission     string         `json:"admission"`
	Pools         []shortagePool `json:"pools"`
	Triggers      []string       `json:"triggers"`
	Responses     []string       `json:"responses"`
	ClockAddress  string         `json:"clock_address"`
	MaxWaitTicks  json.Number    `json:"max_wait_ticks"`
	Evidence      []string       `json:"evidence_contract_ids"`
}

// shortageDemand is the complete need of the selected definitions of one
// specification. One offer must cover all of it.
type shortageDemand struct {
	schema, clock               string
	spans, admissions, triggers []string
	responses, evidence         []string
	maxWait                     json.Number
	pools                       map[shortagePoolRow]bool
	truncation                  bool
}

type shortagePoolRow struct {
	pool, parent shortagePoolRef
	reset        string
}

func shortageCapabilityGaps(model *runtimeModel, offers []shortageOffer, policies []*participantAutonomous) []string {
	gaps := []string{}
	for _, policy := range policies {
		if policy.BudgetShortagePolicy == nil || len(policy.BudgetShortagePolicy.Selections) == 0 {
			continue
		}
		demand := policy.shortageDemand()
		for _, specification := range model.participants.specifications {
			if execution := specification.AutonomousExecution; execution != nil && execution.Address == policy.Address {
				demand.evidence = append(demand.evidence, specification.EvidenceContractRefs...)
			}
		}
		switch {
		case demand.truncation:
			gaps = append(gaps, "budget shortage policy for "+policy.BehaviorSpecificationAddress+" selects a truncation without defined evidence")
		case !slices.ContainsFunc(offers, demand.covered):
			gaps = append(gaps, "no single budget shortage offer covers the policy for "+policy.BehaviorSpecificationAddress)
		}
	}
	return gaps
}

func (policy *participantAutonomous) shortageDemand() shortageDemand {
	shortage := policy.BudgetShortagePolicy
	demand := shortageDemand{schema: shortage.SchemaVersion, clock: policy.ClockAddress, maxWait: "0", evidence: []string{shortageEventContract}, pools: shortagePoolRows(policy.ResourceDemands)}
	for _, selection := range shortage.Selections {
		definition := shortage.Definitions[selection.Name]
		demand.spans = append(demand.spans, definition.Span)
		demand.admissions = append(demand.admissions, definition.Admission)
		demand.triggers = append(demand.triggers, definition.Trigger)
		for _, response := range definition.responses() {
			demand.include(response)
		}
	}
	return demand
}

func (demand *shortageDemand) include(response shortageResponse) {
	switch {
	case response.refusal():
		demand.responses = append(demand.responses, shortageRefuse)
	case response.Truncate != "":
		demand.truncation = true
	default:
		demand.responses = append(demand.responses, "wait")
		demand.maxWait = numberMaximum(demand.maxWait, response.Wait)
		demand.include(*response.Then)
	}
}

func (demand *shortageDemand) covered(offer shortageOffer) bool {
	rows := map[shortagePoolRow]bool{}
	for _, pool := range offer.Pools {
		row := shortagePoolRow{pool: pool.shortagePoolRef, reset: pool.Reset}
		if pool.Parent != nil {
			row.parent = *pool.Parent
		}
		rows[row] = true
	}
	return offer.SchemaVersion == demand.schema && offer.ClockAddress == demand.clock &&
		len(missingStrings(demand.spans, []string{offer.Span})) == 0 &&
		len(missingStrings(demand.admissions, []string{offer.Admission})) == 0 &&
		len(missingStrings(demand.triggers, offer.Triggers)) == 0 &&
		len(missingStrings(demand.responses, offer.Responses)) == 0 &&
		exactInteger(demand.maxWait).Cmp(exactInteger(offer.MaxWaitTicks)) <= 0 &&
		len(missingStrings(demand.evidence, offer.Evidence)) == 0 &&
		maps.Equal(rows, demand.pools)
}

// shortagePoolRows gives the exact demand graph as configured pool rows.
func shortagePoolRows(demands []participantResourceDemand) map[shortagePoolRow]bool {
	pools := map[string]shortagePoolRef{}
	for _, demand := range demands {
		pools[demand.BudgetID] = shortagePoolRef{demand.PoolRef, demand.ResourceKind, demand.MeterProfileRef}
	}
	rows := map[shortagePoolRow]bool{}
	for _, demand := range demands {
		row := shortagePoolRow{pool: pools[demand.BudgetID], reset: demand.Reset}
		if demand.ParentBudgetRef != nil {
			row.parent = pools[*demand.ParentBudgetRef]
		}
		rows[row] = true
	}
	return rows
}
