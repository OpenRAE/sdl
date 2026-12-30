package parity

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAmendedSchemasCompareExactly(t *testing.T) {
	digests, err := amendedSchemas()
	if err != nil {
		t.Fatal(err)
	}
	for recorded, current := range digests {
		result := func(digest string) json.RawMessage {
			return json.RawMessage(`{"contract_digests":{"schema":"` + digest + `"}}`)
		}
		for _, tc := range []struct {
			name, command, got string
			equal              bool
		}{
			{"current digest", "conformance backend", current, true},
			{"processor report", "conformance processor", current, true},
			{"recorded digest", "conformance backend", recorded, false},
			{"other digest", "conformance backend", "sha256:" + strings.Repeat("0", 64), false},
			{"other command", "sdl validate", current, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				diff, err := compareCaseResults(Case{Surface: "cli", Command: tc.command}, result(recorded), result(tc.got))
				if err != nil || (diff == "") != tc.equal {
					t.Fatalf("difference %q, error %v, want equal %v", diff, err, tc.equal)
				}
			})
		}
	}
}

func TestAmendedSchemasAreRecorded(t *testing.T) {
	digests, err := amendedSchemas()
	if err != nil {
		t.Fatal(err)
	}
	cases, err := loadTestCases()
	if err != nil {
		t.Fatal(err)
	}
	var recorded strings.Builder
	for _, c := range cases {
		if namesSchemaDigests(c) {
			recorded.Write(expectedResult(t, c))
		}
	}
	for digest := range digests {
		if !strings.Contains(recorded.String(), `"`+digest+`"`) {
			t.Errorf("no recorded report has %s", digest)
		}
	}
}
