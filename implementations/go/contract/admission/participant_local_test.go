package admission

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

func TestParticipantLocalRules(t *testing.T) {
	for _, test := range []struct {
		id, raw string
		valid   bool
	}{
		{"participant-control-occurrence-v2-acting-controller", `{"actor_ref":"a","occurrence":{"disposition":"accepted","controller_ref":"a"}}`, true},
		{"participant-control-occurrence-v2-acting-controller", `{"actor_ref":"a","occurrence":{"disposition":"rejected","attempted":{"controller_ref":"b"}}}`, false},
		{"participant-control-occurrence-v2-revision-advance", `{"occurrence":{"disposition":"accepted","expected_state_revision":9007199254740993,"resulting_state_revision":9007199254740994}}`, true},
		{"participant-control-occurrence-v2-revision-advance", `{"occurrence":{"disposition":"accepted","expected_state_revision":2,"resulting_state_revision":2}}`, false},
		{"participant-control-occurrence-v2-history-head", `{"occurrence":{"disposition":"accepted","expected_history_head":0,"occurrence_revision":1}}`, true},
		{"participant-control-occurrence-v2-history-head", `{"occurrence":{"disposition":"accepted","expected_history_head":1,"occurrence_revision":1}}`, false},
		{"participant-control-occurrence-v2-validity-bounds", `{"occurrence":{"disposition":"accepted","valid_from_order":1,"effective_order":1,"valid_until_order":1}}`, true},
		{"participant-control-occurrence-v2-validity-bounds", `{"occurrence":{"disposition":"accepted","valid_from_order":1,"effective_order":3,"valid_until_order":2}}`, false},
		{"context-view-sem216-archival-source-mediated", `{"audience_scope":"participant_visible","derivation_basis_ref":"basis","redaction_policy_ref":"redact","source_layers":[{"source_id":"a","source_layer":"derived_measure"}],"transformation":{"input_source_ids":["a"]}}`, true},
		{"context-view-sem216-archival-source-mediated", `{"audience_scope":"participant_visible","derivation_basis_ref":"basis","redaction_policy_ref":"redact","source_layers":[{"source_id":"a","source_layer":"derived_measure"}],"transformation":{"input_source_ids":[]}}`, false},
		{"context-view-sem216-payload-not-raw-archival", `{"audience_scope":"participant_visible","source_layers":[{"source_layer":"evidence_record","ref":"raw","evidence_refs":["also-raw"]}],"payload_ref":"view"}`, true},
		{"context-view-sem216-payload-not-raw-archival", `{"audience_scope":"participant_visible","source_layers":[{"source_layer":"evidence_record","ref":"raw","evidence_refs":["also-raw"]}],"payload_ref":"also-raw"}`, false},
		{"manifest-reference-digest-scope-valid", `{"ref_id":"p","ref_version":"processor-manifest/v2","ref_digest":"sha256:x","subject_ref":{"ref_kind":"processor","ref_id":"p"}}`, true},
		{"manifest-reference-digest-scope-valid", `{"ref_id":"p","ref_version":"processor-manifest/v2","ref_digest":"sha256:x","subject_ref":{"ref_kind":"processor","ref_id":"other"}}`, false},
		{"manifest-reference-digest-scope-valid", `{"ref_path":"/x"}`, false},
	} {
		assertRule(t, test.id, test.raw, test.valid)
	}
}

func TestContextViewSameObservationPointValidation(t *testing.T) {
	if root, strength, ok := PortableContract(termParticipantContextViewV1); !ok || root != "object" || strength != portableSemantic {
		t.Fatalf("PortableContract(%q) = %q, %q, %v; want object, semantic, true", termParticipantContextViewV1, root, strength, ok)
	}
	e := boundTestOwner(t)
	limits := ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}

	matching := fixtureObject(t, "fixtures/control-plane/participant-context-view-v1/valid/network-posture-context.json")
	omittedLayerPoint := fixtureObject(t, "fixtures/control-plane/participant-context-view-v1/valid/control-context-asset.json")

	staleDifferentPoint := fixtureObject(t, "fixtures/control-plane/participant-context-view-v1/valid/network-posture-context.json")
	staleLayers := array(staleDifferentPoint["source_layers"])
	staleLayer, ok := staleLayers[1].(map[string]any)
	if !ok {
		t.Fatalf("source_layers[1] has type %T, want map[string]any", staleLayers[1])
	}
	staleLayer["temporal_relation"] = "bounded_staleness"
	staleLayer["observation_point"] = "episode-step:tick41"
	staleLayer["freshness_basis_ref"] = "freshness.one-tick.v1"

	mismatched := fixtureObject(t, "fixtures/control-plane/participant-context-view-v1/valid/network-posture-context.json")
	mismatchedLayers := array(mismatched["source_layers"])
	mismatchedLayer, ok := mismatchedLayers[0].(map[string]any)
	if !ok {
		t.Fatalf("source_layers[0] has type %T, want map[string]any", mismatchedLayers[0])
	}
	mismatchedLayer["observation_point"] = "episode-step:tick41"

	for _, tc := range []struct {
		name  string
		doc   map[string]any
		valid bool
	}{
		{name: "matching same_observation_point layer", doc: matching, valid: true},
		{name: "omitted layer observation_point", doc: omittedLayerPoint, valid: true},
		{name: "bounded_staleness with different observation_point", doc: staleDifferentPoint, valid: true},
		{name: "mismatched same_observation_point layer", doc: mismatched, valid: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := controlJSON(t, tc.doc)
			if err := e.CheckPortable(termParticipantContextViewV1, raw, limits); (err == nil) != tc.valid {
				t.Errorf("CheckPortable() error = %v, want valid=%v", err, tc.valid)
			}
			if _, err := e.Validate(termParticipantContextViewV1, raw, limits, nil); (err == nil) != tc.valid {
				t.Errorf("Validate() error = %v, want valid=%v", err, tc.valid)
			}
		})
	}
}
