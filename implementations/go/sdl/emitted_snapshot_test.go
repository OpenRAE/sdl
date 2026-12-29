package sdl_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// clockSnapshotSource binds a guest clock. An open concern selects the second
// snapshot version.
const clockSnapshotSource = `name: guest-clock
variables:
  guest_offset: {type: integer, default: -120}
nodes:
  workstation:
    type: compute
    guest_wall_clock: {clock_ref: guest, mapping_ref: real-to-guest}
time_domains:
  real: {kind: wall_clock, tick_period_seconds: {numerator: 1, denominator: 1}, epoch: unix, visibility: runtime_only, description: Real time}
  guest: {kind: wall_clock, tick_period_seconds: {numerator: 1, denominator: 1}, epoch: unix, visibility: participant_visible, description: Guest time}
clocks:
  guest: {time_domain_ref: guest, authority_kind: backend, authority_ref: apparatus.guest-clock, monotonicity: non_decreasing, description: Guest clock}
time_domain_mappings:
  real-to-guest: {source_domain_ref: real, target_domain_ref: guest, mapping_kind: affine_rational, scale: {numerator: 1, denominator: 1}, offset_ticks: "${guest_offset}", description: Boot offset}
time_progression_policies:
  guest-policy: {clock_ref: guest, advancement_mode: real_time, synchronization_mode: authority, reset_behavior: unsupported, replay_behavior: unsupported, description: Real time}
`

const plainSnapshotSource = "name: plain\nnodes: {server: {type: compute}}\n"

const endStepSource = "name: demo\nworkflows: {w: {start: finish, steps: {finish: {type: end}}}}\n"

// emittedSnapshot is the exact artifact that the writer ships.
type emittedSnapshot struct {
	instance sdl.InstantiatedScenario
	raw      []byte
	digest   string
}

func emitSnapshot(t *testing.T, source sdl.SourceContext) emittedSnapshot {
	t.Helper()
	family, err := sdl.ParseContext(source, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	instance, err := sdl.Instantiate(family, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sdl.CanonicalBytes(instance)
	if err != nil {
		t.Fatal(err)
	}
	return emittedSnapshot{instance: instance, raw: raw, digest: digest.SHA256(raw)}
}

func textSource(source string) sdl.SourceContext {
	return sdl.SourceContext{Root: "root.yaml", Sources: map[string][]byte{"root.yaml": []byte(source)}}
}

// typedSource selects an integer field of the recorded route scenario.
func typedSource() sdl.SourceContext {
	return textSource(strings.NewReplacer(
		"{type: string, default: blue, allowed_values: [blue, green]}", "{type: integer, default: 200}",
		"'/${value}/${value}'", "/",
		"status_code: 200", "status_code: '${value}'",
	).Replace(parameterImageScenario))
}

// workflowSource reuses the recorded workflow whose two branch targets differ.
func workflowSource(t *testing.T) sdl.SourceContext {
	t.Helper()
	raw, err := os.ReadFile("testdata/envelope-model-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []envelopeModelReference
	if err = json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("workflow fixture: %v", err)
	}
	return textSource(cases[0].Source)
}

// switchSource changes the recorded decision into a switch with the same targets.
func switchSource(t *testing.T) sdl.SourceContext {
	t.Helper()
	const (
		decision = "{type: decision, when: {assertions: [gate]}, then: execute, else: finish}"
		choice   = "{type: switch, cases: [{when: {assertions: [gate]}, next: execute}], default: finish}"
	)
	source := string(workflowSource(t).Sources["root.yaml"])
	if strings.Count(source, decision) != 1 {
		t.Fatalf("workflow fixture does not contain %s exactly once", decision)
	}
	return textSource(strings.Replace(source, decision, choice, 1))
}

func composedSource() sdl.SourceContext {
	return sdl.SourceContext{Root: "root.yaml", FS: numericFixture("1.5", "module-provided").files}
}

// checkEmittedSchema selects the published contract from the profile in raw.
func checkEmittedSchema(t *testing.T, raw []byte) error {
	t.Helper()
	var envelope struct {
		Profile string `json:"profile"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	contract, known := map[string]string{
		"raes-sdl-instantiated-snapshot/v2": "instantiated-scenario-snapshot-v1",
		"raes-sdl-instantiated-snapshot/v3": "instantiated-scenario-snapshot-v2",
	}[envelope.Profile]
	if !known {
		t.Fatalf("no published contract for emitted profile %q", envelope.Profile)
	}
	schemas, err := validation.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return schemas.CheckSchema(contract, raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 128})
}

// readbackCase gives the JSON values and reference identities that must survive.
type readbackCase struct {
	name       string
	source     sdl.SourceContext
	values     map[string]string
	references map[string]string
}

func TestEmittedSnapshotReadback(t *testing.T) {
	const (
		typedField      = "/nodes/host/runtime/applications/0/routes/0/responses/0/status_code"
		composedField   = "/nodes/lib.box/runtime/software_components/0/model"
		composedSegment = `{"allowed_values":[],"kind":"parameter","parameter":["lib","v"],"variable_type":"number"}`
	)
	for _, test := range []readbackCase{
		{
			name:   "plain",
			source: textSource(plainSnapshotSource),
			values: map[string]string{
				"/name":                              `"plain"`,
				"/nodes/server/type":                 `"compute"`,
				"/instantiation_provenance/bindings": `[]`,
			},
			references: map[string]string{"server": "nodes.server"},
		},
		{
			name:   "guest-wall-clock",
			source: textSource(clockSnapshotSource),
			values: map[string]string{
				"/nodes/workstation/guest_wall_clock":              `{"clock_ref":"guest","mapping_ref":"real-to-guest"}`,
				"/time_domain_mappings/real-to-guest/offset_ticks": `-120`,
			},
			references: map[string]string{"workstation": "nodes.workstation"},
		},
		{
			name:   "workflow-branch",
			source: workflowSource(t),
			values: map[string]string{
				"/workflows/flow/start":                        `"branch"`,
				"/workflows/flow/steps/branch/then":            `"execute"`,
				"/workflows/flow/steps/branch/else":            `"finish"`,
				"/workflows/flow/steps/branch/when/assertions": `["gate"]`,
				"/workflows/flow/steps/execute/objective":      `"first"`,
				"/workflows/flow/steps/execute/on_success":     `"finish"`,
			},
			references: map[string]string{"flow": "workflows.flow", "first": "objectives.first", "gate": "assertions.gate"},
		},
		{
			name:   "workflow-end",
			source: textSource(endStepSource),
			values: map[string]string{
				"/workflows/w/steps/finish/type":    `"end"`,
				"/workflows/w/steps/finish/then":    `""`,
				"/workflows/w/steps/finish/else":    `""`,
				"/workflows/w/steps/finish/default": `""`,
			},
			references: map[string]string{"w": "workflows.w"},
		},
		{
			name:   "workflow-switch",
			source: switchSource(t),
			values: map[string]string{
				"/workflows/flow/steps/branch/type":                    `"switch"`,
				"/workflows/flow/steps/branch/cases/0/next":            `"execute"`,
				"/workflows/flow/steps/branch/cases/0/when/assertions": `["gate"]`,
				"/workflows/flow/steps/branch/default":                 `"finish"`,
			},
			references: map[string]string{"flow": "workflows.flow"},
		},
		{
			name:   "typed-scalar",
			source: typedSource(),
			values: map[string]string{
				typedField:                           `200`,
				"/instantiation_provenance/bindings": `[{"origin":"default","parameter":["value"],"value":200}]`,
				"/instantiation_provenance/parameter_derivations": `[{"field_pointer":"` + typedField + `","segments":[{"allowed_values":[],"kind":"parameter","parameter":["value"],"variable_type":"integer"}]}]`,
			},
			references: map[string]string{"nodes.host.services.http": "nodes.host.services.http"},
		},
		{
			name:   "composed-parameter",
			source: composedSource(),
			values: map[string]string{
				composedField: `"model-1.5-1.5"`,
				"/instantiation_provenance/imports/0/namespace": `["lib"]`,
				"/instantiation_provenance/imports/0/bindings":  `[{"origin":"provided","parameter":["v"],"value":1.5}]`,
				"/instantiation_provenance/parameter_derivations": `[{"field_pointer":"` + composedField + `","segments":[` +
					`{"kind":"literal","value":"model-"},` + composedSegment + `,{"kind":"literal","value":"-"},` + composedSegment + `]}]`,
			},
			references: map[string]string{"lib.box": "nodes.lib.box"},
		},
	} {
		t.Run(test.name, func(t *testing.T) { checkEmittedReadback(t, test) })
	}
}

func TestEmittedExampleSnapshotReadback(t *testing.T) {
	for _, name := range []string{
		"reconciliation-demo-v1",
		"reconciliation-demo-v2",
		"enterprise-participant-evidence-loop",
		"port-authority-surge-response",
		"satcom-release-poisoning",
	} {
		t.Run(name, func(t *testing.T) {
			checkEmittedReadback(t, readbackCase{source: sdl.SourceContext{
				Root: "examples/scenarios/" + name + ".sdl.yaml",
				FS:   os.DirFS(repositoryRoot),
			}})
		})
	}
}

func checkEmittedReadback(t *testing.T, test readbackCase) {
	t.Helper()
	emitted := emitSnapshot(t, test.source)
	if err := checkEmittedSchema(t, emitted.raw); err != nil {
		t.Fatalf("emitted snapshot fails its own schema: %v", err)
	}
	var envelope struct {
		Profile  string `json:"profile"`
		Scenario any    `json:"scenario"`
	}
	if err := json.Unmarshal(emitted.raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if want := "raes-sdl-instantiated-snapshot/v2"; envelope.Profile != want {
		t.Errorf("emitted profile = %q, want %q", envelope.Profile, want)
	}
	restored, err := sdl.AdmitSnapshotWithContext(t.Context(), emitted.raw, emitted.digest)
	if err != nil {
		t.Fatalf("emitted snapshot refused: %v", err)
	}
	for pointer, want := range test.values {
		if got := string(snapshotTestJSON(t, documentValue(t, envelope.Scenario, pointer))); got != want {
			t.Errorf("emitted %s = %s, want %s", pointer, got, want)
		}
		if got := string(snapshotTestJSON(t, documentValue(t, restored.Document(), pointer))); got != want {
			t.Errorf("restored %s = %s, want %s", pointer, got, want)
		}
	}
	checkRestoredReferences(t, emitted.instance, restored, test.references)
	again, err := sdl.CanonicalBytes(restored)
	if err != nil || !bytes.Equal(again, emitted.raw) {
		t.Errorf("restored scenario emits different bytes: %v", err)
	}
}

func checkRestoredReferences(t *testing.T, instance, restored sdl.Scenario, references map[string]string) {
	t.Helper()
	before, err := sdl.ReferenceBindings(instance)
	if err != nil {
		t.Fatal(err)
	}
	after, err := sdl.ReferenceBindings(restored)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(before, after); diff != "" {
		t.Errorf("reference identities changed on readback:\n%s", diff)
	}
	for alias, want := range references {
		if diff := cmp.Diff([]string{want}, after[alias]); diff != "" {
			t.Errorf("reference %q:\n%s", alias, diff)
		}
	}
}

func documentValue(t *testing.T, document any, pointer string) any {
	t.Helper()
	for _, token := range jsonpointer.Tokens(pointer) {
		if items, ok := document.([]any); ok {
			index, valid := jsonpointer.ArrayIndex(token, len(items))
			if !valid {
				t.Fatalf("%s: no item %q", pointer, token)
			}
			document = items[index]
			continue
		}
		value, present := requireType[map[string]any](t, document)[token]
		if !present {
			t.Fatalf("%s: no member %q", pointer, token)
		}
		document = value
	}
	return document
}

func TestChangedSnapshotFailsTheOwningCheck(t *testing.T) {
	for _, test := range []struct {
		name, before, after string
		source              sdl.SourceContext
		staleDigest         bool
		schema, admission   string
	}{
		{name: "wrong-wire-name", source: workflowSource(t), before: `"then":"execute"`, after: `"then_step":"execute"`, schema: "contract-schema-mismatch", admission: "sdl-model-invalid"},
		{name: "wrong-else-name", source: workflowSource(t), before: `"else":"finish"`, after: `"else_step":"finish"`, schema: "contract-schema-mismatch", admission: "sdl-model-invalid"},
		{name: "wrong-default-name", source: switchSource(t), before: `"default":"finish"`, after: `"default_step":"finish"`, schema: "contract-schema-mismatch", admission: "sdl-model-invalid"},
		{name: "wrong-case-next-name", source: switchSource(t), before: `"next":"execute"`, after: `"next_step":"execute"`, schema: "contract-schema-mismatch", admission: "sdl-model-invalid"},
		{name: "wrong-end-names", source: textSource(endStepSource), before: `"default":"","description":"","else":""`, after: `"default_step":"","description":"","else_step":""`, schema: "contract-schema-mismatch", admission: "sdl-model-invalid"},
		{name: "inconsistent-derivation", source: composedSource(), before: `"model":"model-1.5-1.5"`, after: `"model":"model-1.5-2"`, admission: "sdl-model-invalid"},
		{name: "undeclared-branch-target", source: workflowSource(t), before: `"then":"execute"`, after: `"then":"absent"`, admission: "sdl-semantic-invalid"},
		{name: "foreign-clock", source: textSource(clockSnapshotSource), before: `"clock_ref":"guest","mapping_ref"`, after: `"clock_ref":"absent","mapping_ref"`, admission: "sdl-semantic-invalid"},
		{name: "clock-mapping-stale-digest", source: textSource(clockSnapshotSource), before: `"clock_ref":"guest","mapping_ref":"real-to-guest"`, after: `"clock_ref":"guest"`, staleDigest: true, admission: "sdl-scenario-invalid"},
		{name: "stale-digest", source: textSource(plainSnapshotSource), before: `"name":"plain"`, after: `"name":"other"`, staleDigest: true, admission: "sdl-scenario-invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			emitted := emitSnapshot(t, test.source)
			if bytes.Count(emitted.raw, []byte(test.before)) != 1 {
				t.Fatalf("emitted snapshot does not contain %s exactly once", test.before)
			}
			changed, err := canonjson.JCS(bytes.Replace(emitted.raw, []byte(test.before), []byte(test.after), 1))
			if err != nil {
				t.Fatal(err)
			}
			requireErrorCode(t, "schema", checkEmittedSchema(t, changed), test.schema)
			_, err = sdl.AdmitSnapshotWithContext(t.Context(), changed, digest.SHA256(changed))
			if test.staleDigest {
				requireErrorCode(t, "current digest", err, "")
				_, err = sdl.AdmitSnapshotWithContext(t.Context(), changed, emitted.digest)
			}
			requireErrorCode(t, "admission", err, test.admission)
		})
	}
}

// requireErrorCode checks a stable error code. An empty want requires success.
func requireErrorCode(t *testing.T, check string, err error, want string) {
	t.Helper()
	got := ""
	if coded, ok := errors.AsType[interface {
		error
		Code() string
	}](err); ok {
		got = coded.Code()
	}
	if got != want || (err == nil) != (want == "") {
		t.Fatalf("%s check: got %v, want code %q", check, err, want)
	}
}

func TestHistoricalEmptyVariableDomainReadback(t *testing.T) {
	// Fixed pre-change snapshot recorded at e109874282 (phase-fixture-valid-selected-runtime-parameter),
	// where omitted source allowed_values normalized to an internal empty list in parameter_derivations.
	const (
		historicalDigest   = "sha256:748c2271fc3f1e64829b857d8b7e5926c4a65294c124b24034ad389df1438737"
		historicalSnapshot = `{"profile":"raes-sdl-instantiated-snapshot/v2","scenario":{` +
			`"accounts":{},"action_contracts":{},"agents":{},"assertions":{},"behavior_specifications":{},` +
			`"clocks":{},"conditions":{},"content":{},"deployment_cells":{},"deployment_tenants":{},` +
			`"description":"","entities":{},"events":{},"evidence_requirements":{},"features":{},` +
			`"forwarding_agents":[],"generated_artifacts":{},"identity_domains":{},"identity_facades":{},` +
			`"identity_forests":{},"infrastructure":{},"injects":{},` +
			`"instantiation_provenance":{` +
			`"authored_digest":{"algorithm":"sha256","profile":"raes-sdl-semantic/v2","value":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},` +
			`"bindings":[{"origin":"provided","parameter":["database_name"],"value":"customer_data"}],` +
			`"capability_constraints":[],"explicitness":[],"imports":[],` +
			`"parameter_derivations":[{"field_pointer":"/nodes/host/runtime/database_services/0/databases/0/name",` +
			`"segments":[{"allowed_values":[],"kind":"parameter","parameter":["database_name"],"variable_type":"string"}]}],` +
			`"realization_constraints":[],"realization_designations":[],"selected_profile":null},` +
			`"name":"selected-runtime-parameter",` +
			`"nodes":{"host":{"architecture":null,"asset_value":null,"conditions":{},"description":"","endpoint_persona":null,` +
			`"features":{},"injects":{},"os":null,"os_distribution":null,"os_version":"","resources":null,"roles":{},` +
			`"runtime":{"app_authorizations":[],"applications":[],"container":null,` +
			`"database_services":[{"database_service_id":"db","databases":[{"database_id":"data","description":"","name":"customer_data","origin":"unknown","schemas":[]}],` +
			`"description":"","engine":"sqlite","grants":[],"listeners":[],"name":"","protocol":"unknown","roles":[],"service":"","settings":[],"version":""}],` +
			`"datastore_services":[],"dependency_manifests":[],"dns_services":[],"environment":[],"environment_files":[],"file_services":[],` +
			`"filesystem_inventory":[],"forwarding_agents":[],"identity_authorities":[],"linux_capabilities":null,"local_control_interfaces":[],` +
			`"local_identity":null,"mail_services":[],"mounts":[],"network":null,"network_detection_engines":[],"network_sensors":[],` +
			`"operational_policy":null,"orchestration_authorities":[],"packages":[],"platform_applications":[],"processes":[],` +
			`"repository_state":null,"scheduled_jobs":[],"security_monitoring_managers":[],"service_listeners":[],"service_manager_units":[],` +
			`"software_components":[],"ssh_servers":[]},"services":[],"source":null,"type":"compute"}},` +
			`"objectives":{},"observation_boundaries":{},"outcome_interpretation_rules":{},"persistent_volumes":{},` +
			`"propositions":{},"relationships":{},"scripts":{},"stories":{},"temporal_constraints":{},` +
			`"time_domain_mappings":{},"time_domains":{},"time_progression_policies":{},"version":"*","workflows":{}}}`
	)

	raw := []byte(historicalSnapshot)
	if got := digest.SHA256(raw); got != historicalDigest {
		t.Fatalf("historical fixture digest = %s, want %s", got, historicalDigest)
	}

	restored, err := sdl.AdmitSnapshotWithContext(t.Context(), raw, historicalDigest)
	if err != nil {
		t.Fatalf("historical empty-domain snapshot refused: %v", err)
	}
	const targetPointer = "/nodes/host/runtime/database_services/0/databases/0/name"
	if got := string(snapshotTestJSON(t, documentValue(t, restored.Document(), targetPointer))); got != `"customer_data"` {
		t.Errorf("%s = %s, want %q", targetPointer, got, "customer_data")
	}
	if got := string(snapshotTestJSON(t, documentValue(t, restored.Document(), "/instantiation_provenance/bindings/0/value"))); got != `"customer_data"` {
		t.Errorf("binding value = %s, want %q", got, "customer_data")
	}
	again, err := sdl.CanonicalBytes(restored)
	if err != nil || !bytes.Equal(again, raw) {
		t.Errorf("restored historical snapshot changed canonical bytes: %v", err)
	}
	if _, staleErr := sdl.AdmitSnapshotWithContext(t.Context(), raw, "sha256:"+strings.Repeat("0", 64)); staleErr == nil {
		t.Fatal("stale digest accepted for historical snapshot")
	}

	// Negative control: a contradictory nonempty retained domain with a valid recomputed digest must fail admission.
	contradictory, err := canonjson.JCS(bytes.Replace(raw, []byte(`"allowed_values":[]`), []byte(`"allowed_values":["other_data"]`), 1))
	if err != nil {
		t.Fatal(err)
	}
	_, err = sdl.AdmitSnapshotWithContext(t.Context(), contradictory, digest.SHA256(contradictory))
	requireErrorCode(t, "contradictory historical domain", err, "sdl-model-invalid")
}
