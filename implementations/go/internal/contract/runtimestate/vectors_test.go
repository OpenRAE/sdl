package runtimestate

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const behaviorStage = "runtime.snapshot.participant-behavior-history"

type vector struct {
	Contract    string          `json:"contract"`
	Name        string          `json:"name"`
	Payload     json.RawMessage `json:"payload"`
	Diagnostics [][2]string     `json:"diagnostics"`
}

// The reference recorded each vector from a schema-valid document; see
// testdata/reference_vectors.py.
func TestRecordedVectors(t *testing.T) {
	raw := gunzipFile(t, os.DirFS("testdata"), "vectors.json.gz")
	var vectors []vector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			got := checkVector(t, v)
			want := [][2]string{}
			for _, item := range v.Diagnostics {
				// The processor owns the participant behavior stage; the
				// conformance semantic test covers it. The shared-state rule
				// owns behavior shared-state references.
				if !strings.HasPrefix(item[1], behaviorStage) || strings.HasSuffix(item[1], ".shared_state_refs") {
					want = append(want, item)
				}
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("diagnostics mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func checkVector(t *testing.T, v vector) [][2]string {
	t.Helper()
	got := [][2]string{}
	switch v.Contract {
	case "runtime-snapshot-v1":
		got = snapshotPairs(t, v.Payload)
	case "evaluation-result-envelope-v1":
		if CheckEvaluationResult(v.Payload) != nil {
			got = append(got, [2]string{"conformance.semantic-invalid", v.Contract})
		}
	case "workflow-result-envelope-v1":
		if CheckWorkflowResult(v.Payload) != nil {
			got = append(got, [2]string{"conformance.semantic-invalid", v.Contract})
		}
	case "participant-episode-state-envelope-v1":
		if CheckEpisodeState(v.Payload) != nil {
			got = append(got, [2]string{"conformance.semantic-invalid", v.Contract})
		}
	default:
		t.Fatalf("no check for %s", v.Contract)
	}
	return got
}

// snapshotPairs composes the rule families in the reference order, without
// the participant behavior stage that the processor owns.
func snapshotPairs(t *testing.T, data []byte) [][2]string {
	t.Helper()
	s, err := ParseSnapshot(data)
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(findings []Finding) [][2]string {
		pairs := [][2]string{}
		for _, finding := range findings {
			pairs = append(pairs, [2]string{"conformance.semantic-invalid", finding.Address})
		}
		return pairs
	}
	if findings := s.AutonomousStateFindings(); len(findings) > 0 {
		return wrap(findings)
	}
	if findings := s.AutonomousRuntimeFindings(); len(findings) > 0 {
		return wrap(findings)
	}
	pairs := [][2]string{}
	for _, item := range append(s.WorkflowDiagnostics(), s.EvaluationDiagnostics()...) {
		pairs = append(pairs, [2]string{item.Code, item.Address})
	}
	for _, findings := range [][]Finding{s.EpisodeFindings(), s.ClosureFindings(), s.SharedStateFindings(), s.ConcurrencyFindings(), s.InformationFindings(nil)} {
		pairs = append(pairs, wrap(findings)...)
	}
	return pairs
}

func loadSharedStateRecordFixture(t *testing.T, mutate func(record, access map[string]any)) map[string]any {
	t.Helper()
	path := filepath.Join("..", "..", "..", "..", "..", "contracts", "fixtures", "participant-runtime", "participant-shared-state-record-v1", "valid", "serialized-service-state-commit.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		accesses := record["accesses"].([]any)
		access := accesses[0].(map[string]any)
		mutate(record, access)
	}
	return record
}

func TestSharedStateAccessFindings(t *testing.T) {
	const (
		recordAddr      = "hosts.web01.service.http"
		recordLocator   = "runtime.snapshot.shared-state-records." + recordAddr
		access0Locator  = recordLocator + ".accesses[0]"
		access1Locator  = recordLocator + ".accesses[1]"
		history0Locator = "runtime.snapshot.shared-state-history." + recordAddr + "[0].accesses[0]"

		msgAddressMismatch  = "The shared state access address does not match the record state address."
		msgRevisionMismatch = "The shared state write access revision does not match the record revision."
		msgWriteMarkers     = "A shared state write access needs a write revision or write digest."
		msgKeyMismatch      = "The shared state record key does not match its state address."
	)

	cases := []struct {
		name     string
		build    func(t *testing.T) map[string]any
		expected []Finding
	}{
		{
			name: "matching_read_write",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, nil)},
				}
			},
			expected: []Finding{},
		},
		{
			name: "matching_write",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(_, access map[string]any) {
						access["access_kind"] = "write"
						access["read_revision"] = nil
						access["read_digest"] = nil
						access["write_revision"] = "rev8"
					})},
				}
			},
			expected: []Finding{},
		},
		{
			name: "foreign_access_address",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(_, access map[string]any) {
						access["state_address"] = "hosts.web02.service.http"
					})},
				}
			},
			expected: []Finding{{Address: access0Locator, Message: msgAddressMismatch}},
		},
		{
			name: "conflicting_write_revision",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(_, access map[string]any) {
						access["write_revision"] = "rev9"
					})},
				}
			},
			expected: []Finding{{Address: access0Locator, Message: msgRevisionMismatch}},
		},
		{
			name: "conflicting_write_only",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(_, access map[string]any) {
						access["access_kind"] = "write"
						access["read_revision"] = nil
						access["read_digest"] = nil
						access["write_revision"] = "rev9"
					})},
				}
			},
			expected: []Finding{{Address: access0Locator, Message: msgRevisionMismatch}},
		},
		{
			name: "foreign_address_and_conflicting_write_revision",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(_, access map[string]any) {
						access["state_address"] = "hosts.web02.service.http"
						access["write_revision"] = "rev9"
					})},
				}
			},
			expected: []Finding{
				{Address: access0Locator, Message: msgAddressMismatch},
				{Address: access0Locator, Message: msgRevisionMismatch},
			},
		},
		{
			name: "second_access_conflicts",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(record, access map[string]any) {
						second := maps.Clone(access)
						second["write_revision"] = "rev9"
						record["accesses"] = []any{access, second}
					})},
				}
			},
			expected: []Finding{{Address: access1Locator, Message: msgRevisionMismatch}},
		},
		{
			name: "predecessor_read",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(_, access map[string]any) {
						access["access_kind"] = "read"
						access["read_revision"] = "rev7"
						access["write_revision"] = nil
						access["write_digest"] = nil
					})},
				}
			},
			expected: []Finding{},
		},
		{
			name: "digest_only_record",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(record, _ map[string]any) {
						record["revision"] = nil
					})},
				}
			},
			expected: []Finding{},
		},
		{
			name: "digest_only_write",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(_, access map[string]any) {
						access["write_revision"] = nil
					})},
				}
			},
			expected: []Finding{},
		},
		{
			name: "missing_write_markers",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, func(_, access map[string]any) {
						access["write_revision"] = nil
						access["write_digest"] = nil
					})},
				}
			},
			expected: []Finding{{Address: access0Locator, Message: msgWriteMarkers}},
		},
		{
			name: "history_conflicting_write_revision",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{recordAddr: loadSharedStateRecordFixture(t, nil)},
					"shared_state_history": map[string]any{recordAddr: []any{loadSharedStateRecordFixture(t, func(_, access map[string]any) {
						access["write_revision"] = "rev9"
					})}},
				}
			},
			expected: []Finding{{Address: history0Locator, Message: msgRevisionMismatch}},
		},
		{
			name: "snapshot_key_mismatch",
			build: func(t *testing.T) map[string]any {
				return map[string]any{
					"shared_state_records": map[string]any{"hosts.web02.service.http": loadSharedStateRecordFixture(t, nil)},
				}
			},
			expected: []Finding{{Address: "runtime.snapshot.shared-state-records.hosts.web02.service.http", Message: msgKeyMismatch}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.build(t))
			if err != nil {
				t.Fatal(err)
			}
			s, err := ParseSnapshot(raw)
			if err != nil {
				t.Fatal(err)
			}
			got := s.SharedStateFindings()
			if diff := cmp.Diff(tc.expected, got); diff != "" {
				t.Errorf("SharedStateFindings mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
