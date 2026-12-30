package admission

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const sharedExample = "fixtures/participant-runtime/participant-shared-state-record-v1/valid/serialized-service-state-commit.json"

func exampleView(t *testing.T) map[string]any {
	t.Helper()
	root, err := os.OpenRoot("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	page, err := root.ReadFile("docs/explain/reference/shared-state-context-composition.md")
	if closeErr := root.Close(); closeErr != nil {
		t.Error(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	start, end := []byte("<!-- api-410-composition-view:start -->"), []byte("<!-- api-410-composition-view:end -->")
	_, tail, _ := bytes.Cut(page, start)
	block, _, found := bytes.Cut(tail, end)
	if !found || bytes.Count(page, start) != 1 || bytes.Count(page, end) != 1 {
		t.Fatal("expected one composition example")
	}
	raw, ok := bytes.CutPrefix(bytes.TrimSpace(block), []byte("```json\n"))
	raw, closed := bytes.CutSuffix(raw, []byte("\n```"))
	if !ok || !closed {
		t.Fatal("expected fenced JSON")
	}
	if _, err := boundTestOwner(t).Validate(termParticipantContextViewV1, raw, ingress.Limits{MaxBytes: 64 << 10, MaxDepth: 32}, nil); err != nil {
		t.Fatal(err)
	}
	var view map[string]any
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	return view
}

// These links belong to the example. Admission does not resolve revision citations.
func exampleAligned(state, view map[string]any) bool {
	accesses, layers := array(state["accesses"]), array(view["source_layers"])
	if len(accesses) != 1 || len(layers) != 2 {
		return false
	}
	access, source := object(accesses[0]), object(layers[0])
	prefix := stringAt(state, "state_address") + "@"
	return matchingFields(state, view, "participant_address", "episode_id", "redaction_policy_ref", "marking_definition_refs", "provenance_refs") &&
		state["visibility_projection_basis"] == view["visibility_projection_ref"] &&
		state["logical_order_ref"] == view["observation_point"] && source["observation_point"] == view["observation_point"] &&
		source["source_layer"] == "source_snapshot" && source["ref"] == access["snapshot_ref"] && source["ref"] == view["source_snapshot_ref"] &&
		matchingFields(state, source, "evidence_refs", "provenance_refs") && subset(stringsOf(state["evidence_refs"]), set(view["evidence_refs"])) &&
		state["revision"] == access["write_revision"] && state["state_address"] == access["state_address"] &&
		set(state["predecessor_revision_refs"])[prefix+stringAt(access, "read_revision")] &&
		set(view["derived_from_refs"])[prefix+stringAt(state, "revision")]
}

func TestAPI410Composition(t *testing.T) {
	view := exampleView(t)
	state := fixtureObject(t, sharedExample)
	if !exampleAligned(state, view) {
		t.Fatal("example disagrees with the published record")
	}
	for _, name := range []string{"wrong_predecessor", "wrong_revision"} {
		t.Run(name, func(t *testing.T) {
			changed := fixtureObject(t, sharedExample)
			changedView := exampleView(t)
			if name == "wrong_predecessor" {
				changed["predecessor_revision_refs"] = []any{"hosts.web01.service.http@rev6"}
			} else {
				array(changedView["derived_from_refs"])[1] = "hosts.web01.service.http@rev6"
			}
			if exampleAligned(changed, changedView) {
				t.Error("example missed mismatched revision")
			}
		})
	}
}

const (
	schemaFailure   = "contract-schema-mismatch"
	semanticFailure = "contract-semantic-mismatch"
	modelFailure    = "contract-model-mismatch"
)

func checkExampleAdmission(t *testing.T, id string, doc, ctx any, want string) {
	t.Helper()
	e := boundTestOwner(t)
	raw := controlJSON(t, doc)
	limits := ingress.Limits{MaxBytes: 64 << 10, MaxDepth: 32}
	check := func(err error) {
		t.Helper()
		if want == "" && err == nil {
			return
		}
		refusal, ok := errors.AsType[*fault.Error](err)
		if !ok || refusal.Category() != fault.InvalidInput || refusal.Code() != want {
			t.Fatalf("expected %q, got %v", want, err)
		}
	}
	if id != termParticipantInformationStateRecordV1 {
		check(e.CheckPortable(id, raw, limits))
	}
	value, err := e.Validate(id, raw, limits, ctx)
	if err == nil && (value.ContractID() != id || len(value.JSON()) == 0) {
		t.Fatal("missing admitted record")
	}
	check(err)
	if want != "" && (value.ContractID() != "" || len(value.JSON()) != 0) {
		t.Error("refused input returned an admitted value")
	}
}

func TestAPI410SharedState(t *testing.T) {
	state := fixtureObject(t, sharedExample)
	checkExampleAdmission(t, termParticipantSharedStateRecordV1, state, nil, "")
	for _, kind := range []string{"read", "write"} {
		t.Run("missing_"+kind+"_markers", func(t *testing.T) {
			changed := fixtureObject(t, sharedExample)
			access := object(array(changed["accesses"])[0])
			delete(access, kind+"_revision")
			delete(access, kind+"_digest")
			checkExampleAdmission(t, termParticipantSharedStateRecordV1, changed, nil, schemaFailure)
		})
	}
	const joint = "fixtures/participant-runtime/participant-joint-action-record-v1/valid/serialized-red-blue-shared-state.json"
	checkExampleAdmission(t, termParticipantJointActionRecordV1, fixtureObject(t, joint), nil, "")
	for _, tc := range []struct{ name, field, value, code string }{
		{"implicit_last_writer", "conflict_policy", "implicit_last_writer_wins", schemaFailure},
		{"wrong_conflict_class", "conflict_class", "write_write", modelFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := fixtureObject(t, joint)
			changed[tc.field] = tc.value
			checkExampleAdmission(t, termParticipantJointActionRecordV1, changed, nil, tc.code)
			if tc.name == "wrong_conflict_class" {
				changed["unsupported_disclosure"] = true
				checkExampleAdmission(t, termParticipantJointActionRecordV1, changed, nil, "")
				changed["exact_concurrency_claim"] = true
				checkExampleAdmission(t, termParticipantJointActionRecordV1, changed, nil, modelFailure)
			}
		})
	}
}

func TestAPI410Context(t *testing.T) {
	for _, tc := range []struct {
		name, target, key string
		value             any
		code              string
	}{
		{"missing_freshness", "observation", "freshness_basis_ref", nil, schemaFailure},
		{"future", "observation", "temporal_relation", "future_state", schemaFailure},
		{"hidden", "observation", "source_layer", "hidden_global_state", schemaFailure},
		{"missing_evidence", "view", "evidence_refs", []any{}, schemaFailure},
		{"missing_provenance", "view", "provenance_refs", []any{}, schemaFailure},
		{"source_evidence", "observation", "evidence_refs", []any{}, schemaFailure},
		{"source_provenance", "observation", "provenance_refs", []any{}, schemaFailure},
		{"snapshot_evidence", "snapshot", "evidence_refs", []any{}, schemaFailure},
		{"snapshot_provenance", "snapshot", "provenance_refs", []any{}, schemaFailure},
		{"semantic_limits", "view", "semantic_limitations", []any{}, schemaFailure},
		{"comparison_limits", "comparability", "limitations", []any{}, schemaFailure},
		{"duplicate_source", "observation", "source_id", "shared-state-snapshot", modelFailure},
		{"undeclared_input", "transformation", "input_source_ids", []any{"unknown"}, modelFailure},
		{"unlisted_reference", "observation", "ref", "obs-red-86", modelFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := exampleView(t)
			targets := map[string]map[string]any{"view": view, "snapshot": object(array(view["source_layers"])[0]), "observation": object(array(view["source_layers"])[1]), "transformation": object(view["transformation"]), "comparability": object(view["comparability"])}
			if tc.value == nil {
				delete(targets[tc.target], tc.key)
			} else {
				targets[tc.target][tc.key] = tc.value
			}
			checkExampleAdmission(t, termParticipantContextViewV1, view, nil, tc.code)
		})
	}
	for _, class := range []string{"portable_with_disclosed_weakening", "backend_specific_non_comparable"} {
		t.Run("missing_disclosure/"+class, func(t *testing.T) {
			view := exampleView(t)
			comparison := object(view["comparability"])
			comparison["comparability_class"] = class
			checkExampleAdmission(t, termParticipantContextViewV1, view, nil, "")
			comparison["backend_disclosure_refs"] = []any{}
			checkExampleAdmission(t, termParticipantContextViewV1, view, nil, schemaFailure)
		})
	}
	t.Run("raw_archival_payload", func(t *testing.T) {
		view := exampleView(t)
		layer := object(array(view["source_layers"])[1])
		layer["source_layer"] = "evidence_record"
		checkExampleAdmission(t, termParticipantContextViewV1, view, nil, "")
		view["payload_ref"] = layer["ref"]
		checkExampleAdmission(t, termParticipantContextViewV1, view, nil, semanticFailure)
	})
}

func compositionRecord(t *testing.T, state, view map[string]any) (map[string]any, InformationSourceCoordinate) {
	t.Helper()
	// The trusted coordinates come from the scenario, independently of the submitted documents.
	cut := map[string]any{
		"cut_kind": "sequence_prefix", "cut_ref": "cut.red.ep004.18",
		"history_domain": "participant_behavior_history", "order_model": "backend_serialized_order",
		"anchor_event_ref": "evt-red-18", "anchor_order": 18, "history_prefix_length": 19,
		"predecessor_event_refs": []any{"evt-red-17"},
	}
	coord := InformationSourceCoordinate{
		ParticipantAddress: "participants.red.llm", EpisodeID: "ep-red-004",
		AudienceScopeRef: "audiences.participant.red", VisibilityProjectionRef: "projections.shared-state.default.v1",
		ProjectionPolicyRevision: "projection.red.v1", RedactionPolicyRef: "redaction.shared-state.v1",
		RedactionPolicyRevision: "redaction.red.v1", StateCut: controlJSON(t, cut),
	}
	record := map[string]any{
		"event_id": "information-state-red-18", "schema_name": "raes.participant_runtime.information_state",
		"schema_version": "1.0.0", "event_type": "participant_information_state", "extension_policy": "reject_unknown_required",
		"participant_address": view["participant_address"], "episode_id": view["episode_id"], "sequence_number": state["sequence_number"],
		"actor_ref": state["actor_ref"], "producer_ref": state["producer_ref"], "clock_authority": state["clock_authority"],
		"ordering_basis": state["ordering_basis"], "occurred_at": view["generated_at"], "recorded_at": view["generated_at"], "ingested_at": view["generated_at"],
		"provenance_refs": view["provenance_refs"], "evidence_refs": view["evidence_refs"],
		"authorization_scope": "participant:participants.red.llm", "information_state_ref": "information-state.red.ep004.cut18",
		"information_state_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"payload_ref":              "payloads.information-state.red.ep004.cut18", "state_cut": cut,
		"participant_memory_scope": "episode_local_reset", "memory_reset_authority_ref": "episode-reset.red.ep004",
		"audience_scope_ref": coord.AudienceScopeRef, "visibility_projection_ref": view["visibility_projection_ref"],
		"projection_version": "projection.red.v1", "projection_policy_revision": coord.ProjectionPolicyRevision,
		"redaction_policy_ref": view["redaction_policy_ref"], "redaction_policy_revision": coord.RedactionPolicyRevision,
		"information_guarantee": "observation_only",
	}
	shared := map[string]any{"contract_id": termParticipantSharedStateRecordV1, "ref": state["event_id"], "relation": "shared_state_projection"}
	derived := map[string]any{"contract_id": termParticipantContextViewV1, "ref": view["view_id"], "relation": "derived"}
	record["source_refs"] = []any{shared, derived}
	return record, coord
}

func checkPortableContextRequired(t *testing.T) {
	t.Helper()
	record, _ := compositionRecord(t, fixtureObject(t, sharedExample), exampleView(t))
	if record["sequence_number"] != json.Number("18") || record["actor_ref"] != "participants.red.llm" {
		t.Fatal("record does not represent the red participant at sequence 18")
	}
	err := boundTestOwner(t).CheckPortable(termParticipantInformationStateRecordV1, controlJSON(t, record), ingress.Limits{MaxBytes: 64 << 10, MaxDepth: 32})
	if refusal, ok := errors.AsType[*fault.Error](err); !ok || refusal.Category() != fault.InvalidInput || refusal.Code() != "contract-semantic-context-required" {
		t.Fatalf("expected context refusal, got %v", err)
	}
}

func TestAPI410InformationSources(t *testing.T) {
	t.Run("portable_context_required", checkPortableContextRequired)
	for _, name := range []string{
		"valid", "foreign_participant", "foreign_episode", "foreign_projection", "foreign_redaction",
		"after_cut", "wrong_relation", "wrong_reference", "missing_source", "missing_context",
		"foreign_policy_revision", "foreign_redaction_revision", "foreign_audience", "foreign_cut",
	} {
		t.Run(name, func(t *testing.T) {
			state, view := fixtureObject(t, sharedExample), exampleView(t)
			record, coord := compositionRecord(t, state, view)
			refs := array(record["source_refs"])
			shared, derived := object(refs[0]), object(refs[1])
			want := semanticFailure
			switch name {
			case "valid":
				want = ""
			case "foreign_participant":
				state["participant_address"] = "participants.blue.rl"
			case "foreign_episode":
				view["episode_id"] = "ep-red-003"
			case "foreign_projection":
				state["visibility_projection_basis"] = "foreign"
			case "foreign_redaction":
				view["redaction_policy_ref"] = "foreign"
			case "after_cut":
				state["sequence_number"] = 19
			case "wrong_relation":
				shared["relation"] = "derived"
			case "wrong_reference":
				view["view_id"] = "views.other"
			case "missing_context":
				want = "contract-semantic-context-required"
			}
			sources := []InformationSource{
				{ContractID: termParticipantSharedStateRecordV1, Reference: stringAt(shared, "ref"), Document: controlJSON(t, state), Coordinate: coord},
				{ContractID: termParticipantContextViewV1, Reference: stringAt(derived, "ref"), Document: controlJSON(t, view), Coordinate: coord},
			}
			switch name {
			case "missing_source":
				sources = sources[:1]
			case "foreign_policy_revision":
				sources[1].Coordinate.ProjectionPolicyRevision = "foreign"
			case "foreign_redaction_revision":
				sources[1].Coordinate.RedactionPolicyRevision = "foreign"
			case "foreign_audience":
				sources[0].Coordinate.AudienceScopeRef = "foreign"
			case "foreign_cut":
				object(record["state_cut"])["cut_ref"] = "different"
			}
			var ctx any = informationTestContext{sources: sources}
			if name == "missing_context" {
				ctx = nil
			}
			checkExampleAdmission(t, termParticipantInformationStateRecordV1, record, ctx, want)
		})
	}
}
