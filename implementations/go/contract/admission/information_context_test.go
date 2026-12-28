package admission

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type informationTestContext struct {
	sources   []InformationSource
	histories map[string][][]byte
	proofs    map[string]string
	surfaces  [][]byte
}

func (c informationTestContext) InformationSources() []InformationSource    { return c.sources }
func (c informationTestContext) InformationHistories() map[string][][]byte  { return c.histories }
func (c informationTestContext) InformationProofDigests() map[string]string { return c.proofs }
func (c informationTestContext) InformationDecisionSurfaces() [][]byte      { return c.surfaces }

func TestSharedStateRecordRequiresRevisionOrDigest(t *testing.T) {
	validator := boundTestOwner(t)
	for _, row := range []struct {
		name     string
		clear    []string
		accepted bool
	}{
		{name: "both present", accepted: true},
		{name: "revision only", clear: []string{"digest"}, accepted: true},
		{name: "digest only", clear: []string{"revision"}, accepted: true},
		{name: "neither present", clear: []string{"revision", "digest"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			document := fixtureObject(t, "fixtures/participant-runtime/participant-shared-state-record-v1/valid/serialized-service-state-commit.json")
			for _, name := range row.clear {
				document[name] = nil
			}
			raw := controlJSON(t, document)
			limits := ingress.Limits{MaxBytes: 64 << 10, MaxDepth: 32}
			portable := validator.CheckPortable(termParticipantSharedStateRecordV1, raw, limits)
			_, admitted := validator.Validate(termParticipantSharedStateRecordV1, raw, limits, nil)
			if (portable == nil) != row.accepted || (admitted == nil) != row.accepted {
				t.Fatalf("shared-state admission has the wrong verdict: portable %v, full %v", portable, admitted)
			}
		})
	}
}

func sharedStateFixtureRecord(t *testing.T, mutate func(record, access map[string]any)) map[string]any {
	t.Helper()
	record := fixtureObject(t, "fixtures/participant-runtime/participant-shared-state-record-v1/valid/serialized-service-state-commit.json")
	if mutate != nil {
		accesses, ok := record["accesses"].([]any)
		if !ok || len(accesses) == 0 {
			t.Fatal("shared-state fixture missing accesses list")
		}
		access, ok := accesses[0].(map[string]any)
		if !ok {
			t.Fatal("shared-state fixture access is not an object")
		}
		mutate(record, access)
	}
	return record
}

func TestSharedStateAccessAdmission(t *testing.T) {
	validator := boundTestOwner(t)
	limits := ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 32}

	checkContract := func(t *testing.T, contract string, doc map[string]any, accepted bool) {
		t.Helper()
		raw := controlJSON(t, doc)
		portable := validator.CheckPortable(contract, raw, limits)
		_, full := validator.Validate(contract, raw, limits, nil)
		if (portable == nil) != accepted || (full == nil) != accepted {
			t.Fatalf("%s admission has the wrong verdict (want accepted=%v): portable=%v full=%v", contract, accepted, portable, full)
		}
	}

	cases := []struct {
		name     string
		mutate   func(record, access map[string]any)
		accepted bool
	}{
		{
			name:     "matching_read_write",
			accepted: true,
		},
		{
			name: "matching_write",
			mutate: func(_, access map[string]any) {
				access["access_kind"] = "write"
				access["read_revision"] = nil
				access["read_digest"] = nil
				access["write_revision"] = "rev8"
			},
			accepted: true,
		},
		{
			name: "foreign_access_address",
			mutate: func(_, access map[string]any) {
				access["state_address"] = "hosts.web02.service.http"
			},
		},
		{
			name: "conflicting_write_revision",
			mutate: func(_, access map[string]any) {
				access["write_revision"] = "rev9"
			},
		},
		{
			name: "conflicting_write_only",
			mutate: func(_, access map[string]any) {
				access["access_kind"] = "write"
				access["read_revision"] = nil
				access["read_digest"] = nil
				access["write_revision"] = "rev9"
			},
		},
		{
			name: "second_access_conflicts",
			mutate: func(record, access map[string]any) {
				second := maps.Clone(access)
				second["write_revision"] = "rev9"
				record["accesses"] = []any{access, second}
			},
		},
		{
			name: "predecessor_read",
			mutate: func(_, access map[string]any) {
				access["access_kind"] = "read"
				access["read_revision"] = "rev7"
				access["write_revision"] = nil
				access["write_digest"] = nil
			},
			accepted: true,
		},
		{
			name: "digest_only_record",
			mutate: func(record, _ map[string]any) {
				record["revision"] = nil
			},
			accepted: true,
		},
		{
			name: "digest_only_write",
			mutate: func(_, access map[string]any) {
				access["write_revision"] = nil
			},
			accepted: true,
		},
		{
			name: "missing_write_markers",
			mutate: func(_, access map[string]any) {
				access["write_revision"] = nil
				access["write_digest"] = nil
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := sharedStateFixtureRecord(t, tc.mutate)
			checkContract(t, termParticipantSharedStateRecordV1, record, tc.accepted)

			address := stringAt(record, "state_address")
			snapshot := fixtureObject(t, "fixtures/snapshots/runtime-snapshot-v1/valid/reference.json")
			snapshot["shared_state_records"] = map[string]any{address: sharedStateFixtureRecord(t, tc.mutate)}
			checkContract(t, termRuntimeSnapshotV1, snapshot, tc.accepted)

			historySnapshot := fixtureObject(t, "fixtures/snapshots/runtime-snapshot-v1/valid/reference.json")
			historySnapshot["shared_state_history"] = map[string]any{address: []any{sharedStateFixtureRecord(t, tc.mutate)}}
			checkContract(t, termRuntimeSnapshotV1, historySnapshot, tc.accepted)
		})
	}

	t.Run("history_conflicting_write_revision", func(t *testing.T) {
		validRecord := sharedStateFixtureRecord(t, nil)
		badHistoryRecord := sharedStateFixtureRecord(t, func(_, access map[string]any) {
			access["write_revision"] = "rev9"
		})
		address := stringAt(validRecord, "state_address")
		snapshot := fixtureObject(t, "fixtures/snapshots/runtime-snapshot-v1/valid/reference.json")
		snapshot["shared_state_records"] = map[string]any{address: validRecord}
		snapshot["shared_state_history"] = map[string]any{address: []any{badHistoryRecord}}
		checkContract(t, termRuntimeSnapshotV1, snapshot, false)
	})

	t.Run("missing_and_malformed_helper_inputs", func(t *testing.T) {
		if addrOK, revOK := SharedStateAccessMatches(nil, nil); addrOK || !revOK {
			t.Fatalf("nil inputs: got (%v, %v), want (false, true)", addrOK, revOK)
		}
		if addrOK, revOK := SharedStateAccessMatches(map[string]any{"state_address": 42}, map[string]any{"state_address": 42}); addrOK || !revOK {
			t.Fatalf("non-string addresses: got (%v, %v), want (false, true)", addrOK, revOK)
		}
		if addrOK, revOK := SharedStateAccessMatches(map[string]any{"state_address": ""}, map[string]any{"state_address": ""}); addrOK || !revOK {
			t.Fatalf("empty addresses: got (%v, %v), want (false, true)", addrOK, revOK)
		}
	})
}

func TestInformationStateStrongClaimResolvesExactCut(t *testing.T) {
	e := boundTestOwner(t)
	v := fixtureObject(t, "fixtures/participant-runtime/participant-information-state-record-v1/valid/history-consistent-cut.json")
	observation := fixtureObject(t, "fixtures/participant-runtime/participant-observation-envelope-v1/valid/rl-observation-only.json")
	raw := controlJSON(t, observation)
	coordinate := InformationSourceCoordinate{ParticipantAddress: stringAt(v, "participant_address"), EpisodeID: stringAt(v, "episode_id"), AudienceScopeRef: stringAt(v, "audience_scope_ref"), VisibilityProjectionRef: stringAt(v, "visibility_projection_ref"), ProjectionPolicyRevision: stringAt(v, "projection_policy_revision"), RedactionPolicyRef: stringAt(v, "redaction_policy_ref"), RedactionPolicyRevision: stringAt(v, "redaction_policy_revision"), StateCut: controlJSON(t, at(v, "state_cut"))}
	context := informationTestContext{sources: []InformationSource{{ContractID: "participant-observation-envelope-v1", Reference: stringAt(observation, "observation_ref"), Document: raw, Coordinate: coordinate}}, histories: map[string][][]byte{stringAt(v, "occurrence_history_ref"): {raw}}, proofs: map[string]string{stringAt(v, "reconstruction_proof_ref"): stringAt(v, "information_state_digest")}}
	i := validation.Invocation{Instance: v, Context: context}
	if err := validateTestDocument(t, e, "participant-information-state-record-v1", i.Instance, i.Context); err != nil {
		t.Fatal(err)
	}
	context.sources[0].Coordinate.RedactionPolicyRevision = "foreign"
	if err := validateTestDocument(t, e, "participant-information-state-record-v1", i.Instance, i.Context); err == nil {
		t.Error("accepted unrelated source revision")
	}
	context.sources[0].Coordinate = coordinate
	context.proofs[stringAt(v, "reconstruction_proof_ref")] = "sha256:wrong"
	if err := validateTestDocument(t, e, "participant-information-state-record-v1", i.Instance, i.Context); err == nil {
		t.Error("accepted unrelated proof digest")
	}
	context.proofs[stringAt(v, "reconstruction_proof_ref")] = stringAt(v, "information_state_digest")
	observation["sequence_number"] = json.Number("44")
	context.sources[0].Document = controlJSON(t, observation)
	if err := validateTestDocument(t, e, "participant-information-state-record-v1", i.Instance, i.Context); err == nil {
		t.Error("accepted a source after the committed cut")
	}
	context.sources[0].Document = raw
	context.histories[stringAt(v, "occurrence_history_ref")] = nil
	if err := validateTestDocument(t, e, "participant-information-state-record-v1", i.Instance, i.Context); err == nil {
		t.Error("accepted missing strong occurrence history")
	}
}
