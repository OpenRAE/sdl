package sdl_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type shortageDoc = map[string]any

func shortageMember(value any, path ...string) shortageDoc {
	for _, name := range path {
		object, _ := value.(shortageDoc)
		value = object[name]
	}
	object, _ := value.(shortageDoc)
	return object
}

func shortageScenario(t *testing.T, policy string) (scenario, specification shortageDoc) {
	t.Helper()
	raw, err := os.ReadFile("../processor/testdata/participant-resource-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &scenario); err != nil {
		t.Fatal(err)
	}
	specification = shortageMember(scenario, "behavior_specifications", "participant-behavior")
	if policy != "" {
		specification["budget_shortage_policy"] = shortageJSON(t, policy)
	}
	return scenario, specification
}

func shortageJSON(t *testing.T, raw string) any {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func shortageText(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func parseShortage(t *testing.T, scenario any) (sdl.Scenario, error) { //nolint:ireturn // The SDL API returns an opaque scenario.
	t.Helper()
	raw, err := json.Marshal(scenario)
	if err != nil {
		t.Fatal(err)
	}
	return sdl.Parse(raw, sdl.DefaultParseOptions())
}

const (
	shortageStop = `"stop":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","otherwise":"refuse"}`
	shortageBase = `{"schema_version":"participant-budget-shortage/v1","definitions":{` + shortageStop + `},"default":{"name":"stop","revision":1}}`
	shortageFull = `{"schema_version":"participant-budget-shortage/v1","definitions":{
"spent":{"revision":2,"span":"dispatch","admission":"per_dispatch","trigger":"on_exhaustion","single":{"tokens":"refuse"}},
"pause":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","single":{"tokens":"refuse","images":"refuse"},"sets":[{"blockers":["tokens","images"],"response":{"wait":20,"clock":"scenario-clock","then":"refuse"}}],"otherwise":"refuse"}},
"default":{"name":"spent","revision":2},
"scopes":[{"scope":"/autonomous_execution/action_candidates/portal_login","policy":{"name":"pause","revision":1}}]}`
	shortageTruncate = `{"schema_version":"participant-budget-shortage/v1","definitions":{"end":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","single":{"tokens":{"truncate":"budget","assertion_ref":"participant-observation-recorded"}}}},"default":{"name":"end","revision":1}}`
	shortageEpisode  = `{"profile":"participant-episode-policy/v1","truncation_conditions":{"budget":{"assertion_refs":["participant-observation-recorded"],"evidence_requirement_refs":["objective-truth-evidence"]}}}`
)

func TestShortageAuthorAcceptsCompletePolicies(t *testing.T) {
	for name, policy := range map[string]string{"minimal": shortageBase, "full": shortageFull, "truncate": shortageTruncate} {
		t.Run(name, func(t *testing.T) {
			scenario, specification := shortageScenario(t, policy)
			if name == "truncate" {
				specification["episode_policy"] = shortageJSON(t, shortageEpisode)
			}
			parsed, err := parseShortage(t, scenario)
			if err != nil {
				t.Fatal(err)
			}
			got := shortageText(t, shortageMember(parsed.Document(), "behavior_specifications", "participant-behavior")["budget_shortage_policy"])
			if want := shortageText(t, shortageJSON(t, policy)); got != want {
				t.Fatalf("the author policy changed:\n got %s\nwant %s", got, want)
			}
		})
	}
}

// edit replaces one authored part so that each case has one fault.
type shortageEdit struct {
	name, before, after, code string
}

func shortageModelEdits() []shortageEdit {
	const invalid = "sdl.model.invalid"
	return []shortageEdit{
		{"span", `"span":"dispatch"`, `"span":"action"`, invalid},
		{"admission", `"admission":"per_dispatch"`, `"admission":"whole_span"`, invalid},
		{"trigger", `"on_refusal"`, `"on_low"`, invalid},
		{"version", `budget-shortage/v1`, `budget-shortage/v2`, invalid},
		{"unknown field", `"revision":1,"span"`, `"note":"x","revision":1,"span"`, invalid},
		{"missing revision", `"revision":1,"span"`, `"span"`, invalid},
		{"zero revision", `"revision":1,"span"`, `"revision":0,"span"`, invalid},
		{"large revision", `"revision":1,"span"`, `"revision":9007199254740992,"span"`, invalid},
		{"text revision", `"revision":1,"span"`, `"revision":"1","span"`, invalid},
		{"variable revision", `"revision":1,"span"`, `"revision":"${revision}","span"`, invalid},
		{"null response", `"otherwise":"refuse"`, `"otherwise":null`, invalid},
		{"success response", `"otherwise":"refuse"`, `"otherwise":"succeed"`, invalid},
		{"no selection", `,"default":{"name":"stop","revision":1}`, ``, invalid},
		{"null default", `"default":{"name":"stop","revision":1}`, `"default":null`, invalid},
		{"bad name", `{"name":"stop"`, `{"name":"Stop"`, "sdl.identifier.invalid"},
		{"unchecked definition name", `"definitions":{`, `"definitions":{"_bad":{},`, invalid},
		{"unchecked blocker name", `"otherwise":"refuse"`, `"single":{"_bad":{"interrupt":true}}`, invalid},
		{"empty single", `"otherwise":"refuse"`, `"single":{}`, invalid},
		{"one blocker set", `"otherwise":"refuse"`, `"sets":[{"blockers":["tokens"],"response":"refuse"}]`, invalid},
		{"repeated blocker", `"otherwise":"refuse"`, `"sets":[{"blockers":["tokens","tokens"],"response":"refuse"}]`, invalid},
		{"zero wait", `"otherwise":"refuse"`, `"otherwise":{"wait":0,"clock":"scenario-clock","then":"refuse"}`, invalid},
		{"long wait", `"otherwise":"refuse"`, `"otherwise":{"wait":1000000001,"clock":"scenario-clock","then":"refuse"}`, invalid},
		{"wait without exit", `"otherwise":"refuse"`, `"otherwise":{"wait":1,"clock":"scenario-clock"}`, invalid},
		{"nested wait", `"otherwise":"refuse"`, `"otherwise":{"wait":1,"clock":"scenario-clock","then":{"wait":1,"clock":"scenario-clock","then":"refuse"}}`, invalid},
		{"variable clock", `"otherwise":"refuse"`, `"otherwise":{"wait":1,"clock":"${clock}","then":"refuse"}`, invalid},
		{"relative scope", `"default":{"name":"stop","revision":1}`, `"scopes":[{"scope":"autonomous_execution","policy":{"name":"stop","revision":1}}]`, invalid},
		{"foreign scope", `"default":{"name":"stop","revision":1}`, `"scopes":[{"scope":"/participant_refs/0","policy":{"name":"stop","revision":1}}]`, invalid},
	}
}

func shortageSemanticEdits() []shortageEdit {
	const invalid = "sdl.semantic"
	selection := `"default":{"name":"stop","revision":1}`
	root := `{"scope":"/autonomous_execution","policy":{"name":"stop","revision":1}}`
	return []shortageEdit{
		{"unknown definition", `{"name":"stop"`, `{"name":"absent"`, invalid},
		{"other revision", `"stop","revision":1}`, `"stop","revision":2}`, invalid},
		{"unknown dimension", `"otherwise":"refuse"`, `"single":{"absent":"refuse"}`, invalid},
		{"unknown set dimension", `"otherwise":"refuse"`, `"sets":[{"blockers":["tokens","absent"],"response":"refuse"}]`, invalid},
		{"permuted sets", `"otherwise":"refuse"`, `"sets":[{"blockers":["tokens","images"],"response":"refuse"},{"blockers":["images","tokens"],"response":"refuse"}]`, invalid},
		{"gauge exhaustion", `"trigger":"on_refusal","otherwise":"refuse"`, `"trigger":"on_exhaustion","single":{"concurrency":"refuse"}`, invalid},
		{"lease exhaustion", `"trigger":"on_refusal","otherwise":"refuse"`, `"trigger":"on_exhaustion","sets":[{"blockers":["accelerator","tokens"],"response":"refuse"}]`, invalid},
		{"foreign clock", `"otherwise":"refuse"`, `"otherwise":{"wait":10,"clock":"other-clock","then":"refuse"}`, invalid},
		{"unreachable wait", `"otherwise":"refuse"`, `"otherwise":{"wait":15,"clock":"scenario-clock","then":"refuse"}`, invalid},
		{"unknown candidate", selection, `"scopes":[{"scope":"/autonomous_execution/action_candidates/absent","policy":{"name":"stop","revision":1}}]`, invalid},
		{"default and root", selection, selection + `,"scopes":[` + root + `]`, invalid},
		{"repeated scope", selection, `"scopes":[` + root + `,` + root + `]`, invalid},
		{"truncation without episode policy", `"otherwise":"refuse"`, `"otherwise":{"truncate":"budget","assertion_ref":"participant-observation-recorded"}`, invalid},
	}
}

func TestShortageAuthorRefusesInvalidPolicies(t *testing.T) {
	for _, edit := range append(shortageModelEdits(), shortageSemanticEdits()...) {
		t.Run(edit.name, func(t *testing.T) {
			if strings.Count(shortageBase, edit.before) != 1 {
				t.Fatalf("the edit %q is not unique", edit.before)
			}
			scenario, _ := shortageScenario(t, strings.Replace(shortageBase, edit.before, edit.after, 1))
			requireShortageCode(t, scenario, edit.code)
		})
	}
}

// shortageFindings returns the public diagnostics of the author boundary.
func shortageFindings(t *testing.T, scenario any) []diagnostic.Diagnostic {
	t.Helper()
	raw, err := json.Marshal(scenario)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sdl.ParseWithContext(t.Context(), raw, sdl.DefaultParseOptions())
	if err == nil {
		return nil
	}
	refusal, ok := errors.AsType[interface {
		error
		Diagnostics() []diagnostic.Diagnostic
	}](err)
	if !ok {
		t.Fatalf("no diagnostics: %v", err)
	}
	return refusal.Diagnostics()
}

func requireShortageCode(t *testing.T, scenario any, want string) {
	t.Helper()
	findings := shortageFindings(t, scenario)
	if len(findings) == 0 || slices.ContainsFunc(findings, func(finding diagnostic.Diagnostic) bool { return finding.Code != want }) {
		t.Fatalf("findings=%#v want code %s", findings, want)
	}
}

func TestShortageAuthorRefusesUnusedDefinitions(t *testing.T) {
	unused := strings.Replace(shortageBase, shortageStop, shortageStop+`,"later":{"revision":1,"span":"action","admission":"per_dispatch","trigger":"on_refusal"}`, 1)
	scenario, _ := shortageScenario(t, unused)
	requireShortageCode(t, scenario, "sdl.model.invalid")
	unused = strings.Replace(shortageBase, shortageStop, shortageStop+`,"later":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","single":{"absent":"refuse"}}`, 1)
	scenario, _ = shortageScenario(t, unused)
	requireShortageCode(t, scenario, "sdl.semantic")
}

func TestShortageAuthorLocatesRefusals(t *testing.T) {
	for member, edit := range map[string][2]string{
		"/span":      {`"span":"dispatch"`, `"span":"secret-span"`},
		"/admission": {`"admission":"per_dispatch"`, `"admission":"secret-admission"`},
	} {
		t.Run(member, func(t *testing.T) {
			scenario, _ := shortageScenario(t, strings.Replace(shortageBase, edit[0], edit[1], 1))
			findings := shortageFindings(t, scenario)
			found := false
			for _, finding := range findings {
				if strings.Contains(finding.Message, "secret") {
					t.Fatalf("a diagnostic discloses the value: %s", finding.Message)
				}
				found = found || finding.Pointer == "/behavior_specifications/participant-behavior/budget_shortage_policy/definitions/stop"+member
			}
			if !found {
				t.Fatalf("diagnostics=%#v", findings)
			}
		})
	}
}

func TestShortageAuthorRequiresTheBudgetProfile(t *testing.T) {
	scenario, specification := shortageScenario(t, shortageBase)
	delete(specification, "autonomous_execution")
	requireShortageCode(t, scenario, "sdl.semantic")

	raw, err := os.ReadFile("../processor/testdata/autonomous-v2.sdl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := sdl.Parse(raw, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	document := maps.Clone(parsed.Document())
	for _, entry := range shortageMember(document, "behavior_specifications") {
		if behavior := shortageMember(entry); behavior["autonomous_execution"] != nil {
			behavior["budget_shortage_policy"] = shortageJSON(t, shortageBase)
		}
	}
	requireShortageCode(t, document, "sdl.semantic")
}

func TestShortageAuthorBindsTruncation(t *testing.T) {
	for name, edit := range map[string][2]string{
		"condition": {`"truncate":"budget"`, `"truncate":"absent"`},
		"assertion": {`"assertion_ref":"participant-observation-recorded"`, `"assertion_ref":"policy-decision-recorded"`},
	} {
		t.Run(name, func(t *testing.T) {
			scenario, specification := shortageScenario(t, strings.Replace(shortageTruncate, edit[0], edit[1], 1))
			specification["episode_policy"] = shortageJSON(t, shortageEpisode)
			requireShortageCode(t, scenario, "sdl.semantic")
		})
	}
}

// shortageImport composes the policy module below one namespace.
func shortageImport(t *testing.T, policy string) (sdl.Scenario, error) { //nolint:ireturn // The SDL API returns an opaque scenario.
	t.Helper()
	module, specification := shortageScenario(t, policy)
	specification["episode_policy"] = shortageJSON(t, shortageEpisode)
	module["module"] = shortageJSON(t, `{"id":"example/budget","version":"1.0.0","exports":{}}`)
	raw, err := json.Marshal(module)
	if err != nil {
		t.Fatal(err)
	}
	return sdl.ParseContext(sdl.SourceContext{Root: "root.yaml", FS: fstest.MapFS{
		"root.yaml":  {Data: []byte("name: root\nimports: [{path: child.yaml, namespace: lib}]\n")},
		"child.yaml": {Data: raw},
	}}, sdl.DefaultParseOptions())
}

func TestShortageImportsKeepTheDefiningReferences(t *testing.T) {
	policy := strings.Replace(shortageFull, `"then":"refuse"`, `"then":{"truncate":"budget","assertion_ref":"participant-observation-recorded"}`, 1)
	parsed, err := shortageImport(t, policy)
	if err != nil {
		t.Fatalf("%v: %s", err, boundaryFindings(err))
	}
	instance, err := sdl.Instantiate(parsed, nil)
	if err != nil {
		t.Fatalf("%v: %s", err, boundaryFindings(err))
	}
	specifications := shortageMember(instance.Document(), "behavior_specifications")
	if len(specifications) != 1 {
		t.Fatalf("specifications=%d", len(specifications))
	}
	for name, raw := range specifications {
		if !strings.HasPrefix(name, "lib.") {
			t.Fatalf("the specification %q has no namespace", name)
		}
		checkImportedShortage(t, shortageMember(raw))
	}
}

// checkImportedShortage compares the composed references with their moved owners.
func checkImportedShortage(t *testing.T, specification shortageDoc) {
	t.Helper()
	shortage := shortageMember(specification, "budget_shortage_policy")
	rules, ok := shortageMember(shortage, "definitions", "pause")["sets"].([]any)
	if !ok || len(rules) != 1 {
		t.Fatalf("sets=%v", rules)
	}
	wait := shortageMember(rules[0], "response")
	if clock := shortageMember(specification, "autonomous_execution")["clock_ref"]; wait["clock"] != clock || clock == "scenario-clock" {
		t.Errorf("wait clock=%v autonomous clock=%v", wait["clock"], clock)
	}
	refs, ok := shortageMember(specification, "episode_policy", "truncation_conditions", "budget")["assertion_refs"].([]any)
	if !ok || shortageMember(wait, "then")["assertion_ref"] != refs[0] || refs[0] == "participant-observation-recorded" {
		t.Errorf("truncation=%v condition=%v", wait["then"], refs)
	}
	scopes, ok := shortage["scopes"].([]any)
	if !ok || shortageMember(scopes[0])["scope"] != "/autonomous_execution/action_candidates/portal_login" {
		t.Errorf("the relative scope changed: %v", shortage["scopes"])
	}
}

func TestShortageImportsRefuseInvalidModules(t *testing.T) {
	parsed, err := shortageImport(t, strings.Replace(shortageBase, `{"name":"stop"`, `{"name":"absent"`, 1))
	if err == nil {
		_, err = sdl.Instantiate(parsed, nil)
	}
	if found := boundaryFindings(err); !strings.Contains(found, "budget shortage policy 'absent' is not defined") {
		t.Fatalf("error=%v findings=%s", err, found)
	}
}

func TestShortageInstantiationChecksResolvedAssertion(t *testing.T) {
	scenario, specification := shortageScenario(t, shortageTruncate)
	specification["episode_policy"] = shortageJSON(t, strings.Replace(shortageEpisode, "participant-observation-recorded", "${assertion}", 1))
	scenario["variables"] = shortageJSON(t, `{"assertion":{"type":"string","default":"participant-observation-recorded"}}`)
	parsed, err := parseShortage(t, scenario)
	if err != nil {
		t.Fatalf("%v: %s", err, boundaryFindings(err))
	}
	if _, err = sdl.Instantiate(parsed, nil); err != nil {
		t.Fatalf("%v: %s", err, boundaryFindings(err))
	}
	_, err = sdl.Instantiate(parsed, map[string]any{"assertion": "policy-decision-recorded"})
	if found := boundaryFindings(err); !strings.Contains(found, "names an assertion outside the truncation condition 'budget'") {
		t.Fatalf("error=%v findings=%s", err, found)
	}
}

// An omitted policy adds no member to the author or instantiated document.
func TestShortageCompatibilityKeepsOmission(t *testing.T) {
	scenario, _ := shortageScenario(t, "")
	parsed, err := parseShortage(t, scenario)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := sdl.Instantiate(parsed, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, document := range []sdl.Scenario{parsed, instance} {
		raw, err := sdl.DocumentBytes(document)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "budget_shortage") {
			t.Fatal("an omitted policy added a member")
		}
	}
}

// shortageDefinitions returns a policy with the given number of definitions.
func shortageDefinitions(count int) string {
	rows := make([]string, 0, count)
	for i := range count {
		rows = append(rows, fmt.Sprintf(`"stop%d":{"revision":1,"span":"dispatch","admission":"per_dispatch","trigger":"on_refusal","otherwise":"refuse"}`, i))
	}
	return `{"schema_version":"participant-budget-shortage/v1","definitions":{` + strings.Join(rows, ",") + `},"default":{"name":"stop0","revision":1}}`
}

func TestShortageBoundsAcceptOnlyTheLimit(t *testing.T) {
	wait := func(ticks string) string {
		return strings.Replace(shortageBase, `"otherwise":"refuse"`, `"otherwise":{"wait":`+ticks+`,"clock":"scenario-clock","then":"refuse"}`, 1)
	}
	revision := func(value string) string {
		return strings.ReplaceAll(shortageBase, `"revision":1`, `"revision":`+value)
	}
	for _, test := range []struct{ name, limit, over string }{
		{"definitions", shortageDefinitions(256), shortageDefinitions(257)},
		{"wait", wait("1000000000"), wait("1000000001")},
		{"revision", revision("9007199254740991"), revision("9007199254740992")},
	} {
		t.Run(test.name, func(t *testing.T) {
			scenario, _ := shortageScenario(t, test.limit)
			if _, err := parseShortage(t, scenario); err != nil {
				t.Fatalf("the limit was refused: %v: %s", err, boundaryFindings(err))
			}
			scenario, _ = shortageScenario(t, test.over)
			requireShortageCode(t, scenario, "sdl.model.invalid")
		})
	}
}

// A decision record cannot contain an ID that starts with an underscore.
func TestShortageAuthorRequiresPortableIdentifiers(t *testing.T) {
	scoped := strings.Replace(shortageBase, `"default":{"name":"stop","revision":1}`, `"scopes":[{"scope":"/autonomous_execution/action_candidates/portal_login","policy":{"name":"stop","revision":1}}]`, 1)
	rename := func(section shortageDoc, before, after string) {
		section[after] = section[before]
		delete(section, before)
	}
	for _, test := range []struct {
		name, policy string
		path         []string
		before       string
		refused      bool
	}{
		{"candidate", shortageBase, []string{"action_candidates"}, "portal_login", true},
		{"dimension", shortageBase, []string{"resource_budget", "dimensions"}, "tokens", true},
		{"dimension of a scope", scoped, []string{"resource_budget", "dimensions"}, "tokens", true},
		{"candidate without a policy", "", []string{"action_candidates"}, "portal_login", false},
		{"dimension without a policy", "", []string{"resource_budget", "dimensions"}, "tokens", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			scenario, specification := shortageScenario(t, test.policy)
			rename(shortageMember(specification, append([]string{"autonomous_execution"}, test.path...)...), test.before, "_"+test.before)
			if test.refused {
				requireShortageCode(t, scenario, "sdl.semantic")
			} else if _, err := parseShortage(t, scenario); err != nil {
				t.Fatalf("the omission changed the result: %v: %s", err, boundaryFindings(err))
			}
		})
	}
}
