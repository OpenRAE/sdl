package processor

import (
	"bytes"
	"encoding/json"
	"math/big"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

// BudgetShortageContext holds the trusted records of one budget shortage check.
// The consumer supplies them. The event cannot supply its own observation.
type BudgetShortageContext struct {
	Model  RuntimeModel
	Budget admission.ResourceBudgetContext
	// CandidateID names the selected action candidate.
	CandidateID string
	// Trigger is on_refusal or on_exhaustion. An empty trigger states that the
	// consumer observed no shortage decision.
	Trigger string
	// Blockers holds every budget ID that blocked the dispatch at one point.
	Blockers []string
	// ObservedFailureClass is the failure that the consumer observed, after any
	// declared backend mapping. It is empty if the consumer observed no failure.
	ObservedFailureClass string
}

type shortageDecision struct {
	SchemaVersion string           `json:"schema_version"`
	Name          string           `json:"name"`
	Revision      json.Number      `json:"revision"`
	PolicyDigest  string           `json:"policy_digest"`
	CandidateID   string           `json:"candidate_id"`
	Trigger       string           `json:"trigger"`
	Blockers      []string         `json:"blockers"`
	Response      shortageResponse `json:"response"`
}

type shortageEvent struct {
	PolicyAddress string            `json:"policy_address"`
	BudgetID      string            `json:"budget_id"`
	Generation    json.Number       `json:"execution_generation"`
	Requested     json.Number       `json:"requested"`
	Measured      *json.Number      `json:"measured"`
	Shortage      *shortageDecision `json:"shortage"`
}

type shortageUse struct {
	Reserved   json.Number `json:"reserved"`
	Current    json.Number `json:"current_use"`
	Cumulative json.Number `json:"cumulative_use"`
}

type shortageState struct {
	shortageUse

	PolicyAddress   string                  `json:"policy_address"`
	BudgetID        string                  `json:"budget_id"`
	OwnerKind       string                  `json:"owner_kind"`
	OwnerRef        string                  `json:"owner_ref"`
	PoolRef         string                  `json:"pool_ref"`
	ResourceKind    participantResourceKind `json:"resource_kind"`
	Unit            string                  `json:"unit"`
	AccountingMode  string                  `json:"accounting_mode"`
	MeterProfileRef string                  `json:"meter_profile_ref"`
	Limit           json.Number             `json:"limit"`
	Reset           string                  `json:"reset"`
	Window          *struct {
		Clock string      `json:"clock_address"`
		Ticks json.Number `json:"window_ticks"`
	} `json:"window"`
	Generation json.Number `json:"generation"`
}

type shortageMeasurement struct {
	StateRef        string                  `json:"budget_state_ref"`
	OperationID     string                  `json:"operation_id"`
	Generation      json.Number             `json:"execution_generation"`
	ResourceKind    participantResourceKind `json:"resource_kind"`
	Unit            string                  `json:"unit"`
	MeterProfileRef string                  `json:"meter_profile_ref"`
	Measured        json.Number             `json:"measured"`
}

type shortageSnapshot struct {
	States map[string]shortageState `json:"participant_resource_budget_states"`
	Pools  map[string]struct {
		Capacity    json.Number            `json:"capacity"`
		Allocations map[string]shortageUse `json:"allocations"`
	} `json:"participant_resource_pool_states"`
	History map[string][]struct {
		Instance string          `json:"action_instance_id"`
		Action   string          `json:"action_contract_address"`
		Result   json.RawMessage `json:"action_result"`
	} `json:"participant_behavior_history"`
}

type shortageAllowance struct {
	Demands []struct {
		BudgetID string `json:"budget_id"`
		Owner    struct {
			Kind string `json:"kind"`
			Ref  string `json:"owner_ref"`
		} `json:"owner"`
		PoolRef  string `json:"pool_ref"`
		Quantity struct {
			ResourceKind    participantResourceKind `json:"resource_kind"`
			Unit            string                  `json:"unit"`
			AccountingMode  string                  `json:"accounting_mode"`
			MeterProfileRef string                  `json:"meter_profile_ref"`
		} `json:"quantity"`
		Limit           json.Number  `json:"limit"`
		Reservation     json.Number  `json:"reservation"`
		Reset           string       `json:"reset"`
		WindowTicks     *json.Number `json:"window_ticks"`
		ParentBudgetRef *string      `json:"parent_budget_ref"`
	} `json:"demands"`
}

// shortageRecords gives each check the same copy of the trusted records.
type shortageRecords struct {
	policy, snapshot []byte
	use              admission.ResourceBudgetUse
	model            *runtimeModel
}

func (r shortageRecords) ResourceBudgetPolicy() []byte                   { return r.policy }
func (r shortageRecords) RuntimeSnapshot() []byte                        { return r.snapshot }
func (r shortageRecords) ResourceBudgetUse() admission.ResourceBudgetUse { return r.use }

// ResourceBudgetClock gives the clock of the compiled policy. It is empty if the
// model does not have the policy.
func (r shortageRecords) ResourceBudgetClock(policyAddress string) string {
	if execution := shortageExecution(r.model, policyAddress); execution != nil {
		return execution.ClockAddress
	}
	return ""
}

type shortageEvidence struct {
	validator *admission.Validator
	limits    ingress.Limits
	context   BudgetShortageContext
	use       admission.ResourceBudgetUse
	pools     map[string]string
	execution *participantAutonomous
	event     shortageEvent
	snapshot  shortageSnapshot
}

func shortageMissing() error {
	return fault.New(fault.InvalidInput, "contract-semantic-context-required", nil)
}

func shortageInvalid() error {
	return fault.New(fault.InvalidInput, "contract-semantic-mismatch", nil)
}

func shortageRequire(valid bool) error {
	if !valid {
		return shortageInvalid()
	}
	return nil
}

// CheckBudgetShortage checks one budget event against the compiled policy, the
// budget state and the SEM-211 failure rules. A missing trusted fact and a
// conflict give different faults. A pass grants no authority and does not prove
// that the consumer's observation is correct.
func CheckBudgetShortage(validator *admission.Validator, event []byte, limits ingress.Limits, context BudgetShortageContext) error {
	if validator == nil {
		return participantContractInput()
	}
	if context.Model == nil || context.Budget == nil {
		return shortageMissing()
	}
	model, err := nativeRuntimeModel(context.Model)
	if err != nil {
		return err
	}
	records := shortageRecords{policy: context.Budget.ResourceBudgetPolicy(), snapshot: context.Budget.RuntimeSnapshot(), use: context.Budget.ResourceBudgetUse(), model: model}
	admitted, err := validator.Validate(shortageEventContract, event, limits, records)
	if err != nil {
		return err
	}
	pools, err := validator.ResourceBudgetPools(records.policy, records.snapshot)
	if err != nil {
		return err
	}
	evidence := shortageEvidence{validator: validator, limits: limits, context: context, use: records.use, pools: pools}
	var allowance shortageAllowance
	for _, record := range []struct {
		raw    []byte
		target any
	}{{admitted.JSON(), &evidence.event}, {records.policy, &allowance}, {records.snapshot, &evidence.snapshot}} {
		if err := participantDecode(record.raw, record.target); err != nil {
			return err
		}
	}
	if err := evidence.bind(model, allowance); err != nil {
		return err
	}
	if err := bindShortageWindows(model, evidence.snapshot.States); err != nil {
		return err
	}
	for _, check := range []func() error{evidence.settlement, evidence.decision, evidence.failure} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

// bind selects the compiled execution of the allowance and compares each demand.
func (evidence *shortageEvidence) bind(model *runtimeModel, allowance shortageAllowance) error {
	evidence.execution = shortageExecution(model, evidence.event.PolicyAddress)
	if evidence.execution == nil || len(allowance.Demands) != len(evidence.execution.ResourceDemands) {
		return shortageInvalid()
	}
	if participant := evidence.use.ParticipantAddress; participant != "" && !slices.Contains(evidence.execution.ParticipantAddresses, participant) {
		return shortageInvalid()
	}
	for _, demand := range allowance.Demands {
		compiled, known := evidence.demand(demand.BudgetID)
		supplied := participantResourceDemand{
			BudgetID: demand.BudgetID, OwnerKind: demand.Owner.Kind, OwnerAddress: demand.Owner.Ref, PoolRef: demand.PoolRef,
			ResourceKind: demand.Quantity.ResourceKind, Unit: demand.Quantity.Unit, AccountingMode: demand.Quantity.AccountingMode, MeterProfileRef: demand.Quantity.MeterProfileRef,
			Limit: demand.Limit, Reservation: demand.Reservation, Reset: demand.Reset, WindowTicks: demand.WindowTicks, ParentBudgetRef: demand.ParentBudgetRef,
		}
		if !known || !shortageSame(shortageTerms(supplied), shortageTerms(compiled)) {
			return shortageInvalid()
		}
	}
	return nil
}

// bindShortageWindows compares each budget that records its window with the
// compiled demand and clock of its policy. Budgets of other policies can share a
// pool with the selected budget.
func bindShortageWindows(model *runtimeModel, states map[string]shortageState) error {
	for _, state := range states {
		if state.Window == nil {
			continue
		}
		execution := shortageExecution(model, state.PolicyAddress)
		if execution == nil || state.Window.Clock != execution.ClockAddress {
			return shortageInvalid()
		}
		demand, known := compiledDemand(execution, state.BudgetID)
		if !known || !shortageSame(shortageTerms(state.demand(demand)), shortageTerms(demand)) {
			return shortageInvalid()
		}
	}
	return nil
}

// demand gives the terms that the state records. A state does not record the
// reservation or the parent, so these come from the compiled demand.
func (state shortageState) demand(compiled participantResourceDemand) participantResourceDemand {
	return participantResourceDemand{
		BudgetID: state.BudgetID, OwnerKind: state.OwnerKind, OwnerAddress: state.OwnerRef, PoolRef: state.PoolRef,
		ResourceKind: state.ResourceKind, Unit: state.Unit, AccountingMode: state.AccountingMode, MeterProfileRef: state.MeterProfileRef,
		Limit: state.Limit, Reservation: compiled.Reservation, Reset: state.Reset, WindowTicks: &state.Window.Ticks, ParentBudgetRef: compiled.ParentBudgetRef,
	}
}

func shortageExecution(model *runtimeModel, address string) *participantAutonomous {
	for _, specification := range model.participants.specifications {
		if execution := specification.AutonomousExecution; execution != nil && execution.Address == address {
			return execution
		}
	}
	return nil
}

func compiledDemand(execution *participantAutonomous, budget string) (participantResourceDemand, bool) {
	for _, demand := range execution.ResourceDemands {
		if demand.BudgetID == budget {
			return demand, true
		}
	}
	return participantResourceDemand{}, false
}

// shortageTerms keeps the accounting terms of a demand in one number form.
func shortageTerms(demand participantResourceDemand) participantResourceDemand {
	demand.OwnerID, demand.EvidenceRefs, demand.Provenance = "", nil, ""
	demand.Limit, demand.Reservation = shortageNumber(demand.Limit), shortageNumber(demand.Reservation)
	if demand.WindowTicks != nil {
		ticks := shortageNumber(*demand.WindowTicks)
		demand.WindowTicks = &ticks
	}
	return demand
}

// shortageSame compares every member of two records in their wire form.
func shortageSame(left, right any) bool {
	return bytes.Equal(rawJSON(left), rawJSON(right))
}

func shortageNumber(value json.Number) json.Number {
	return json.Number(exactInteger(value).String())
}

func (evidence *shortageEvidence) demand(budget string) (participantResourceDemand, bool) {
	return compiledDemand(evidence.execution, budget)
}

// settlement keeps the request and the measured use of a dispatch within the
// compiled reservation, also when the snapshot retains no reservation event.
func (evidence *shortageEvidence) settlement() error {
	if evidence.use.ParticipantAddress == "" {
		return nil
	}
	demand, _ := evidence.demand(evidence.event.BudgetID)
	reservation, measured := exactInteger(demand.Reservation), evidence.event.Measured
	return shortageRequire(exactInteger(evidence.event.Requested).Cmp(reservation) == 0 &&
		(measured == nil || exactInteger(*measured).Cmp(reservation) <= 0))
}

// measurement checks each measurement of the operation against its own demand.
// A blocker of an exhaustion must have measured use, because it crossed its limit.
func (evidence *shortageEvidence) measurement(raw json.RawMessage) error {
	var result struct {
		Measurements []shortageMeasurement `json:"resource_measurements"`
	}
	if err := participantDecode(raw, &result); err != nil {
		return err
	}
	for _, row := range result.Measurements {
		for _, demand := range evidence.execution.ResourceDemands {
			if row.OperationID != evidence.use.OperationID || row.StateRef != evidence.stateRef(demand) {
				continue
			}
			measured := exactInteger(row.Measured)
			crossed := evidence.context.Trigger == shortageExhaustion && slices.Contains(evidence.context.Blockers, demand.BudgetID)
			if !shortageSame(row.ResourceKind, demand.ResourceKind) || row.Unit != demand.Unit || row.MeterProfileRef != demand.MeterProfileRef ||
				exactInteger(row.Generation).Cmp(exactInteger(evidence.event.Generation)) != 0 ||
				measured.Cmp(exactInteger(demand.Reservation)) > 0 || crossed && measured.Sign() == 0 {
				return shortageInvalid()
			}
		}
	}
	return nil
}

// decision recomputes the complete decision from the independent observation.
func (evidence *shortageEvidence) decision() error {
	context := evidence.context
	if context.CandidateID != "" && !slices.Contains(evidence.execution.ActionCandidateIDs, context.CandidateID) {
		return shortageInvalid()
	}
	if context.Trigger == "" {
		if evidence.use.Refused {
			return shortageMissing()
		}
		return shortageRequire(len(context.Blockers) == 0 && evidence.event.Shortage == nil)
	}
	if context.CandidateID == "" || len(context.Blockers) == 0 || evidence.use.ParticipantAddress == "" {
		return shortageMissing()
	}
	blockers := slices.Sorted(slices.Values(context.Blockers))
	if len(slices.Compact(slices.Clone(blockers))) != len(blockers) {
		return shortageInvalid()
	}
	if err := evidence.observation(blockers); err != nil {
		return err
	}
	expected := evidence.expected(blockers)
	if expected == nil || evidence.event.Shortage == nil {
		return shortageRequire(expected == nil && evidence.event.Shortage == nil)
	}
	reported := *evidence.event.Shortage
	reported.Revision, reported.Response = shortageNumber(reported.Revision), shortageResponseNumbers(reported.Response)
	return shortageRequire(shortageSame(reported, *expected))
}

func shortageResponseNumbers(response shortageResponse) shortageResponse {
	if response.Wait != "" {
		response.Wait = shortageNumber(response.Wait)
	}
	return response
}

// expected gives the decision that the event must carry. It is nil if the
// policy selects no response or if another event carries the decision.
func (evidence *shortageEvidence) expected(blockers []string) *shortageDecision {
	policy := evidence.execution.BudgetShortagePolicy
	if policy == nil || evidence.event.BudgetID != blockers[0] {
		return nil
	}
	selection, definition, selected := policy.selected(evidence.context.CandidateID)
	if !selected || definition.Trigger != evidence.context.Trigger {
		return nil
	}
	return &shortageDecision{
		SchemaVersion: policy.SchemaVersion, Name: selection.Name, Revision: selection.Revision, PolicyDigest: policy.PolicyDigest,
		CandidateID: selection.CandidateID, Trigger: definition.Trigger, Blockers: blockers, Response: definition.respond(blockers),
	}
}

// observation compares the blocker set with the snapshot.
func (evidence *shortageEvidence) observation(blockers []string) error {
	for _, blocker := range blockers {
		if _, known := evidence.demand(blocker); !known {
			return shortageInvalid()
		}
	}
	switch evidence.context.Trigger {
	case shortageRefusal:
		return evidence.refusal(blockers)
	case shortageExhaustion:
		return evidence.exhaustion(blockers)
	default:
		return shortageInvalid()
	}
}

// refusal requires each demand that the snapshot proves short. Fairness and
// protected capacity can add members that only the consumer observes.
func (evidence *shortageEvidence) refusal(blockers []string) error {
	if !evidence.use.Refused {
		return shortageInvalid()
	}
	for _, demand := range evidence.execution.ResourceDemands {
		state, known, err := evidence.state(demand)
		if err != nil {
			return err
		}
		if !slices.Contains(blockers, demand.BudgetID) && (known && evidence.spent(demand, state) || evidence.full(demand)) {
			return shortageInvalid()
		}
	}
	return nil
}

// exhaustion requires committed use at the limit for each member. The event of
// a member must show the crossing. A held last unit proves no crossing.
func (evidence *shortageEvidence) exhaustion(blockers []string) error {
	if evidence.use.ActionInstanceID == "" {
		return shortageMissing()
	}
	for _, blocker := range blockers {
		demand, _ := evidence.demand(blocker)
		state, known, err := evidence.state(demand)
		if err != nil {
			return err
		}
		if !shortageCounter(demand.AccountingMode) {
			return shortageInvalid()
		}
		if !known {
			return shortageMissing()
		}
		if exactInteger(state.Cumulative).Cmp(exactInteger(demand.Limit)) != 0 {
			return shortageInvalid()
		}
	}
	return shortageRequire(!slices.Contains(blockers, evidence.event.BudgetID) || evidence.event.Measured != nil && exactInteger(*evidence.event.Measured).Sign() > 0)
}

// state returns the budget state of a demand at the decision point. The pool
// check already compared its identity and limit with the demand.
func (evidence *shortageEvidence) state(demand participantResourceDemand) (shortageState, bool, error) {
	state, known := evidence.snapshot.States[evidence.stateRef(demand)]
	if !known {
		return shortageState{}, false, nil
	}
	return state, true, shortageRequire(exactInteger(state.Generation).Cmp(exactInteger(evidence.event.Generation)) == 0)
}

func (evidence *shortageEvidence) stateRef(demand participantResourceDemand) string {
	return evidence.execution.Address + ".resource-budget-state." + demand.BudgetID
}

// spent reports whether the reservation does not fit the allowance.
func (evidence *shortageEvidence) spent(demand participantResourceDemand, state shortageState) bool {
	held := state.held(demand.AccountingMode)
	return held.Add(held, exactInteger(demand.Reservation)).Cmp(exactInteger(demand.Limit)) > 0
}

// full reports whether the reservation does not fit the physical pool. The
// snapshot can show this without a budget state of the demand.
func (evidence *shortageEvidence) full(demand participantResourceDemand) bool {
	pool, known := evidence.snapshot.Pools[evidence.pools[demand.BudgetID]]
	held := exactInteger(demand.Reservation)
	for _, allocation := range pool.Allocations {
		held.Add(held, allocation.held(demand.AccountingMode))
	}
	return known && held.Cmp(exactInteger(pool.Capacity)) > 0
}

// held adds the reservations to the committed or current use of the mode.
func (use shortageUse) held(mode string) *big.Int {
	used := use.Current
	if shortageCounter(mode) {
		used = use.Cumulative
	}
	return new(big.Int).Add(exactInteger(used), exactInteger(use.Reserved))
}

func shortageCounter(mode string) bool {
	return mode != "reservable_gauge" && mode != "lease"
}

// failure applies SEM-211 to each result of the selected action. A budget
// decision neither supplies nor removes a failure class.
func (evidence *shortageEvidence) failure() error {
	observed := evidence.context.ObservedFailureClass
	if evidence.use.ActionInstanceID == "" {
		return shortageRequire(observed == "")
	}
	found := false
	for _, record := range evidence.snapshot.History[evidence.use.ParticipantAddress] {
		if record.Instance != evidence.use.ActionInstanceID {
			continue
		}
		if !evidence.permits(record.Action) {
			return shortageInvalid()
		}
		if len(record.Result) == 0 || string(record.Result) == termNull {
			continue
		}
		found = true
		if err := evidence.result(record.Action, record.Result); err != nil {
			return err
		}
		if err := evidence.measurement(record.Result); err != nil {
			return err
		}
	}
	if !found && observed != "" {
		return shortageMissing()
	}
	return nil
}

// permits binds an invoked action to the selected candidate.
func (evidence *shortageEvidence) permits(action string) bool {
	if evidence.context.CandidateID == "" {
		return slices.Contains(evidence.execution.ActionContractAddresses, action)
	}
	index := slices.Index(evidence.execution.ActionCandidateIDs, evidence.context.CandidateID)
	return evidence.execution.ActionContractAddresses[index] == action
}

func (evidence *shortageEvidence) result(action string, raw json.RawMessage) error {
	var document map[string]any
	if err := participantDecode(raw, &document); err != nil {
		return err
	}
	fragment, err := admission.AdmitFragment(evidence.validator, admission.ParticipantActionResult, document, evidence.limits)
	if err != nil {
		return err
	}
	violations, err := ParticipantActionResultViolations(evidence.context.Model, action, fragment)
	if err != nil {
		return err
	}
	reported, _ := document["failure_class"].(string)
	return shortageRequire(len(violations) == 0 && reported == evidence.context.ObservedFailureClass)
}
