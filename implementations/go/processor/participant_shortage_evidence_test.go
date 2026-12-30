package processor_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

const (
	shortageMismatch = "contract-semantic-mismatch"
	shortageMissing  = "contract-semantic-context-required"
	shortageProbe    = "participant.behavior.participant-agent"
	shortageOwner    = "participant.autonomous-execution.participant-behavior"
	shortageWaiting  = `{"schema_version":"participant-budget-shortage/v1","definitions":{"pause":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","otherwise":{"wait":20,"clock":"scenario-clock","then":"refuse"}}},"default":{"name":"pause","revision":1}}`
	shortageSpent    = `{"schema_version":"participant-budget-shortage/v1","definitions":{"spent":{"revision":2,"span":"dispatch","admission":"per_dispatch","trigger":"on_exhaustion","single":{"tokens":"refuse"}}},"default":{"name":"spent","revision":2}}`
)

// shortageCase holds one event and the records that a consumer supplies for it.
type shortageCase struct {
	Event    map[string]any   `json:"event"`
	Policy   map[string]any   `json:"policy"`
	Snapshot map[string]any   `json:"snapshot"`
	Action   []map[string]any `json:"action"`
	use      admission.ResourceBudgetUse
	context  processor.BudgetShortageContext
}

type shortageBudget struct {
	policy, snapshot []byte
	use              admission.ResourceBudgetUse
}

func (b shortageBudget) ResourceBudgetPolicy() []byte                   { return b.policy }
func (b shortageBudget) RuntimeSnapshot() []byte                        { return b.snapshot }
func (b shortageBudget) ResourceBudgetUse() admission.ResourceBudgetUse { return b.use }

func shortageRaw(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func shortageRecords(t *testing.T, model processor.RuntimeModel) *shortageCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/budget-shortage-records.json")
	if err != nil {
		t.Fatal(err)
	}
	records := &shortageCase{
		use:     admission.ResourceBudgetUse{OperationID: "dispatch-1", ParticipantAddress: shortageProbe, EpisodeID: "episode-2", Refused: true},
		context: processor.BudgetShortageContext{Model: model, CandidateID: "portal_login"},
	}
	decodeShortage(t, string(raw), records)
	return records
}

// decide adds the decision that a correct producer records.
func (c *shortageCase) decide(t *testing.T, name string, revision int, trigger, response string, blockers ...string) {
	t.Helper()
	policy := shortageMember(shortagePayload(t, c.context.Model), "budget_shortage_policy")
	c.context.Trigger, c.context.Blockers = trigger, blockers
	c.Event["shortage"] = map[string]any{
		"schema_version": policy["schema_version"], "name": name, "revision": revision, "policy_digest": policy["policy_digest"],
		"candidate_id": "portal_login", "trigger": trigger, "blockers": blockers, "response": shortageValue(t, response),
	}
}

func (c *shortageCase) decision() map[string]any { return shortageMember(c.Event, "shortage") }

func (c *shortageCase) result() map[string]any { return shortageMember(c.Action[2], "action_result") }

// setUse changes the state and the pool allocation of one budget.
func (c *shortageCase) setUse(budget, member string, amount int) {
	ref := shortageOwner + ".resource-budget-state." + budget
	shortageMember(c.Snapshot, "participant_resource_budget_states", ref)[member] = amount
	for _, pool := range shortageMember(c.Snapshot, "participant_resource_pool_states") {
		if allocation, ok := shortageMember(pool, "allocations")[ref].(map[string]any); ok {
			allocation[member] = amount
		}
	}
}

// invoke records the action, its measured commit and its actual result.
func (c *shortageCase) invoke() {
	c.use.ActionInstanceID, c.use.Refused = "probe-1", false
	c.Event["transition"], c.Event["disposition"], c.Event["measured"] = "commit", "committed", 200
	c.Event["predecessor_event_ref"] = "dispatch-1:tokens:reserve"
	c.setUse("tokens", "cumulative_use", 20000)
	shortageMember(c.Snapshot, "participant_behavior_history")[shortageProbe] = c.Action
}

func (c *shortageCase) fail(class string) {
	c.result()["status"], c.result()["failure_class"] = "failed", class
}

func (c *shortageCase) check(t *testing.T, owner *admission.Validator) error {
	t.Helper()
	context := c.context
	context.Budget = shortageBudget{shortageRaw(t, c.Policy), shortageRaw(t, c.Snapshot), c.use}
	return processor.CheckBudgetShortage(owner, shortageRaw(t, c.Event), ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, context)
}

type shortageChange struct {
	name, code string
	change     func(*testing.T, *shortageCase)
}

func runShortage(t *testing.T, control func(*testing.T) *shortageCase, changes []shortageChange) {
	t.Helper()
	owner, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	if err = control(t).check(t, owner); err != nil {
		t.Fatalf("control: %v", err)
	}
	for _, test := range changes {
		t.Run(test.name, func(t *testing.T) {
			records := control(t)
			test.change(t, records)
			err := records.check(t, owner)
			if test.code == "" {
				if err != nil {
					t.Fatalf("valid evidence was refused: %v", err)
				}
				return
			}
			if refused, ok := errors.AsType[*fault.Error](err); !ok || refused.Category() != fault.InvalidInput || refused.Code() != test.code {
				t.Fatalf("got %v want %s", err, test.code)
			}
		})
	}
}

func refusedShortage(model processor.RuntimeModel) func(*testing.T) *shortageCase {
	return func(t *testing.T) *shortageCase {
		t.Helper()
		records := shortageRecords(t, model)
		records.decide(t, "stop", 1, "on_refusal", `"refuse"`, "tokens")
		return records
	}
}

func TestShortageEvidenceBindsTheDecision(t *testing.T) {
	edit := func(name string, value any) func(*testing.T, *shortageCase) {
		return func(_ *testing.T, c *shortageCase) { c.decision()[name] = value }
	}
	runShortage(t, refusedShortage(shortageModel(t, shortageStop)), []shortageChange{
		{"integral number form", "", edit("revision", json.Number("1.0"))},
		{"definition", shortageMismatch, edit("name", "other")},
		{"revision", shortageMismatch, edit("revision", 2)},
		{"digest", shortageMismatch, edit("policy_digest", "sha256:"+strings.Repeat("0", 64))},
		{"candidate", shortageMismatch, edit("candidate_id", "other")},
		{"blockers", shortageMismatch, edit("blockers", []any{"tokens", "uploads"})},
		{"response", shortageMismatch, edit("response", map[string]any{"truncate": "budget", "assertion_ref": "evaluation.assertion.spent"})},
		{"absent decision", shortageMismatch, func(_ *testing.T, c *shortageCase) { delete(c.Event, "shortage") }},
		{"refusal without an observation", shortageMissing, func(_ *testing.T, c *shortageCase) {
			c.context.Trigger, c.context.Blockers = "", nil
			delete(c.Event, "shortage")
		}},
		{"dispatch without an observation", shortageMissing, func(_ *testing.T, c *shortageCase) { c.use.Refused = false }},
		{"inflated request", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.Event["requested"] = 501 }},
		{"unknown trigger", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.context.Trigger = "on_warning" }},
		{"unknown candidate", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.context.CandidateID = "other" }},
		{"no candidate", shortageMissing, func(_ *testing.T, c *shortageCase) { c.context.CandidateID = "" }},
		{"no blockers", shortageMissing, func(_ *testing.T, c *shortageCase) { c.context.Blockers = nil }},
		{"no model", shortageMissing, func(_ *testing.T, c *shortageCase) { c.context.Model = nil }},
		{"repeated blocker", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.context.Blockers = []string{"tokens", "tokens"} }},
		{"unknown blocker", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.context.Blockers = []string{"tokens", "uploads"} }},
		{"other policy", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			demands, _ := c.Policy["demands"].([]any)
			shortageMember(demands[0])["reservation"] = 999
		}},
		{"missing demand", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			demands, _ := c.Policy["demands"].([]any)
			c.Policy["demands"] = slices.DeleteFunc(demands, func(demand any) bool { return shortageMember(demand)["budget_id"] == "packets" })
		}},
	})
}

func imagesState(member string, value any) func(*testing.T, *shortageCase) {
	return func(_ *testing.T, c *shortageCase) {
		shortageMember(c.Snapshot, "participant_resource_budget_states", shortageOwner+".resource-budget-state.images")[member] = value
	}
}

func imagesPool(c *shortageCase) map[string]any {
	for _, pool := range shortageMember(c.Snapshot, "participant_resource_pool_states") {
		if shortageMember(pool)["resource_kind"] == "image_generations" {
			return shortageMember(pool)
		}
	}
	return nil
}

// withoutImages removes the budget state and gives its pool share to a policy.
func withoutImages(c *shortageCase, policy string) {
	const suffix = ".resource-budget-state.images"
	delete(shortageMember(c.Snapshot, "participant_resource_budget_states"), shortageOwner+suffix)
	allocations := shortageMember(imagesPool(c), "allocations")
	share := shortageMember(allocations, shortageOwner+suffix)
	delete(allocations, shortageOwner+suffix)
	share["policy_address"], share["budget_state_ref"] = policy, policy+suffix
	allocations[policy+suffix] = share
}

func TestShortageEvidenceNeedsEveryProvenBlocker(t *testing.T) {
	model := shortageModel(t, shortageWaiting)
	control := func(t *testing.T) *shortageCase {
		t.Helper()
		c := shortageRecords(t, model)
		c.decide(t, "pause", 1, "on_refusal", `"refuse"`, "tokens")
		return c
	}
	short := func(budget, member string, amount int) func(*testing.T, *shortageCase) {
		return func(_ *testing.T, c *shortageCase) { c.setUse(budget, member, amount) }
	}
	runShortage(t, control, []shortageChange{
		{"hidden counter", shortageMismatch, short("images", "cumulative_use", 20)},
		{"held counter", shortageMismatch, short("images", "reserved", 15)},
		{"held unit fits", "", short("images", "reserved", 14)},
		{"hidden lease", shortageMismatch, short("accelerator", "current_use", 59001)},
		{"lease total is not occupancy", "", short("accelerator", "cumulative_use", 60000)},
		{"full pool", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			imagesPool(c)["capacity"] = 5
		}},
		{"other generation", shortageMismatch, short("images", "generation", 4)},
		{"other owner", shortageMismatch, imagesState("owner_ref", "provision.node.other.service.http")},
		{"other meter", shortageMismatch, imagesState("meter_profile_ref", "raes.other/v1")},
		{"other reset", shortageMismatch, imagesState("reset", "time_segment")},
		{"other limit", shortageMismatch, imagesState("limit", 19)},
		{"full pool without a state", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			withoutImages(c, "participant.autonomous-execution.other")
			imagesPool(c)["capacity"] = 5
		}},
		{"free pool without a state", "", func(_ *testing.T, c *shortageCase) { withoutImages(c, "participant.autonomous-execution.other") }},
		{"pool share without a state", shortageMissing, func(_ *testing.T, c *shortageCase) {
			withoutImages(c, shortageOwner)
			imagesPool(c)["capacity"] = 5
		}},
		{"no pool share", shortageMissing, func(_ *testing.T, c *shortageCase) {
			for _, pool := range shortageMember(c.Snapshot, "participant_resource_pool_states") {
				delete(shortageMember(pool, "allocations"), shortageOwner+".resource-budget-state.images")
			}
		}},
		{"wait at the carrier", "", func(t *testing.T, c *shortageCase) {
			t.Helper()
			c.setUse("images", "cumulative_use", 20)
			c.decide(t, "pause", 1, "on_refusal", `{"wait":20,"clock":"time.clock.scenario-clock","then":"refuse"}`, "tokens", "images")
			c.decision()["blockers"] = []string{"images", "tokens"}
			images := shortageMember(c.Snapshot, "participant_resource_budget_states", shortageOwner+".resource-budget-state.images")
			for _, name := range []string{"budget_id", "resource_kind", "unit", "meter_profile_ref"} {
				c.Event[name] = images[name]
			}
			c.Event["budget_state_ref"], c.Event["event_id"] = images["state_ref"], "dispatch-1:images"
			c.Event["requested"] = 1
			c.Event["transition"], c.Event["disposition"] = "throttle", "throttled"
		}},
		{"other blocker without a decision", "", func(_ *testing.T, c *shortageCase) {
			c.setUse("images", "cumulative_use", 20)
			c.context.Blockers = []string{"tokens", "images"}
			delete(c.Event, "shortage")
		}},
		{"decision at another blocker", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			c.setUse("images", "cumulative_use", 20)
			c.context.Blockers = []string{"tokens", "images"}
		}},
	})
}

// measure changes the measured use in the event and the action result.
func measure(amount int) func(*testing.T, *shortageCase) {
	return func(_ *testing.T, c *shortageCase) {
		c.Event["measured"] = amount
		measurements, _ := c.result()["resource_measurements"].([]any)
		shortageMember(measurements[0])["measured"] = amount
	}
}

func TestShortageEvidenceShowsTheCrossing(t *testing.T) {
	model := shortageModel(t, shortageSpent)
	control := func(t *testing.T) *shortageCase {
		t.Helper()
		c := shortageRecords(t, model)
		c.invoke()
		c.decide(t, "spent", 2, "on_exhaustion", `"refuse"`, "tokens")
		return c
	}
	runShortage(t, control, []shortageChange{
		{"below the limit", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.setUse("tokens", "cumulative_use", 19999) }},
		{"held last unit", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			c.setUse("tokens", "cumulative_use", 19800)
			c.setUse("tokens", "reserved", 200)
		}},
		{"unobserved decision", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.context.Trigger, c.context.Blockers = "", nil }},
		{"blockers without trigger", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			c.context.Trigger = ""
			delete(c.Event, "shortage")
		}},
		{"no measured use", shortageMismatch, measure(0)},
		{"complete reservation", "", measure(500)},
		{"use above the reservation", shortageMismatch, measure(501)},
		{"inflated request", shortageMismatch, func(t *testing.T, c *shortageCase) {
			t.Helper()
			measure(501)(t, c)
			c.Event["requested"] = 501
		}},
		{"other member below its limit", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			c.context.Blockers = []string{"images", "tokens"}
			delete(c.Event, "shortage")
		}},
		{"gauge", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			c.setUse("concurrency", "cumulative_use", 1)
			c.context.Blockers = []string{"concurrency"}
			delete(c.Event, "shortage")
		}},
		{"unknown state", shortageMissing, func(_ *testing.T, c *shortageCase) { c.context.Blockers = []string{"packets", "tokens"} }},
		{"refusal of an invoked action", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			c.context.Trigger = "on_refusal"
			delete(c.Event, "shortage")
		}},
	})
}

// The action result measures every member of a simultaneous exhaustion.
func TestShortageEvidenceBoundsEveryMeasurement(t *testing.T) {
	model := shortageModel(t, shortageSpent)
	secondary := map[string]any{}
	control := func(t *testing.T) *shortageCase {
		t.Helper()
		c := shortageRecords(t, model)
		c.invoke()
		c.setUse("images", "cumulative_use", 20)
		c.context.Trigger, c.context.Blockers = "on_exhaustion", []string{"images", "tokens"}
		rows, _ := c.result()["resource_measurements"].([]any)
		clear(secondary)
		maps.Copy(secondary, shortageMember(rows[0]))
		images := shortageMember(c.Snapshot, "participant_resource_budget_states", shortageOwner+".resource-budget-state.images")
		for _, name := range []string{"resource_kind", "unit", "meter_profile_ref"} {
			secondary[name] = images[name]
		}
		secondary["budget_state_ref"], secondary["measured"] = images["state_ref"], 1
		c.result()["resource_measurements"] = append(rows, secondary)
		return c
	}
	edit := func(name string, value any) func(*testing.T, *shortageCase) {
		return func(*testing.T, *shortageCase) { secondary[name] = value }
	}
	runShortage(t, control, []shortageChange{
		{"use above the reservation", shortageMismatch, edit("measured", 2)},
		{"no measured use", shortageMismatch, edit("measured", 0)},
		{"other generation", shortageMismatch, edit("execution_generation", 4)},
		{"other unit", shortageMismatch, edit("unit", "token")},
		{"other meter", shortageMismatch, edit("meter_profile_ref", "raes.other/v1")},
		{"other operation", "", edit("operation_id", "dispatch-0")},
	})
}

func TestShortageFailureFollowsTheActionContract(t *testing.T) {
	model := shortageModel(t, shortageSpent)
	control := func(t *testing.T) *shortageCase {
		t.Helper()
		c := shortageRecords(t, model)
		c.invoke()
		c.decide(t, "spent", 2, "on_exhaustion", `"refuse"`, "tokens")
		return c
	}
	observed := func(class string) func(*testing.T, *shortageCase) {
		return func(_ *testing.T, c *shortageCase) {
			c.fail(class)
			c.context.ObservedFailureClass = class
		}
	}
	runShortage(t, control, []shortageChange{
		{"declared exhaustion", "", observed("resource_exhausted")},
		{"other declared failure", "", observed("target_unavailable")},
		{"undeclared failure", shortageMismatch, observed("timeout")},
		{"budget decision as a failure", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.fail("resource_exhausted") }},
		{"replaced failure", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			c.fail("resource_exhausted")
			c.context.ObservedFailureClass = "target_unavailable"
		}},
		{"hidden failure", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.context.ObservedFailureClass = "resource_exhausted" }},
		{"undeclared precondition", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			preconditions, _ := c.result()["preconditions"].([]any)
			shortageMember(preconditions[0])["precondition_id"] = "budget"
		}},
		{"other action", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			for _, record := range c.Action {
				record["action_contract_address"] = "participant.action-contract.other"
			}
			c.result()["action_contract_address"] = "participant.action-contract.other"
			preconditions, _ := c.result()["preconditions"].([]any)
			for _, precondition := range preconditions {
				shortageMember(precondition)["action_contract_address"] = "participant.action-contract.other"
			}
		}},
		{"event without a decision", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			c.context.Trigger, c.context.Blockers = "", nil
			delete(c.Event, "shortage")
			c.fail("resource_exhausted")
		}},
		{"failure of an unfinished action", shortageMissing, func(_ *testing.T, c *shortageCase) {
			c.context.Trigger, c.context.Blockers, c.context.ObservedFailureClass = "", nil, "target_unavailable"
			delete(c.Event, "shortage")
			delete(c.Event, "measured")
			c.Event["transition"], c.Event["disposition"] = "release", "released"
			shortageMember(c.Snapshot, "participant_behavior_history")[shortageProbe] = c.Action[:1]
		}},
	})
}

// The unchanged action contract does not declare resource_exhausted.
func TestShortageFailureNeedsADeclaredClass(t *testing.T) {
	model := shortageCompileFailures(t, shortageSpent, nil).Model()
	control := func(t *testing.T) *shortageCase {
		t.Helper()
		c := shortageRecords(t, model)
		c.invoke()
		c.decide(t, "spent", 2, "on_exhaustion", `"refuse"`, "tokens")
		return c
	}
	runShortage(t, control, []shortageChange{{"observed and reported exhaustion", shortageMismatch, func(_ *testing.T, c *shortageCase) {
		c.fail("resource_exhausted")
		c.context.ObservedFailureClass = "resource_exhausted"
	}}})
}

func TestShortageFailureOfARefusedDispatch(t *testing.T) {
	runShortage(t, refusedShortage(shortageModel(t, shortageStop)), []shortageChange{
		{"observed failure", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.context.ObservedFailureClass = "resource_exhausted" }},
		{"recorded result", shortageMismatch, func(_ *testing.T, c *shortageCase) {
			c.fail("resource_exhausted")
			shortageMember(c.Snapshot, "participant_behavior_history")[shortageProbe] = c.Action
		}},
	})
}

// A specification without a policy, or with another trigger, records no decision.
func TestShortageCompatibilityKeepsOtherEvents(t *testing.T) {
	for name, model := range map[string]processor.RuntimeModel{"no policy": shortageModel(t, ""), "other trigger": shortageModel(t, shortageSpent)} {
		t.Run(name, func(t *testing.T) {
			control := func(t *testing.T) *shortageCase {
				t.Helper()
				c := shortageRecords(t, model)
				c.context.Trigger, c.context.Blockers = "on_refusal", []string{"tokens"}
				return c
			}
			decided := maps.Clone(refusedShortage(shortageModel(t, shortageStop))(t).Event)
			runShortage(t, control, []shortageChange{
				{"added decision", shortageMismatch, func(_ *testing.T, c *shortageCase) { c.Event = decided }},
			})
		})
	}
}

// A fault gives no value from the trusted records.
func TestShortageDisclosureKeepsRecordsPrivate(t *testing.T) {
	owner, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	c := refusedShortage(shortageModel(t, shortageStop))(t)
	c.setUse("images", "cumulative_use", 20)
	err = c.check(t, owner)
	if err == nil {
		t.Fatal("a hidden blocker was admitted")
	}
	for _, private := range []string{"images", "tokens", "20000", "dispatch-1", shortageProbe} {
		if strings.Contains(err.Error(), private) {
			t.Errorf("the fault disclosed %q: %v", private, err)
		}
	}
	if processor.CheckBudgetShortage(nil, nil, ingress.Limits{}, c.context) == nil {
		t.Error("a check without a validator passed")
	}
}
