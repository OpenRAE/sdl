package sdl_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestEditionSelectsProgressiveSemantics(t *testing.T) {
	// Exercise an explicit edition with a progressive v2 recursive/typed scenario.
	src := []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: edition-basic\nnodes:\n  web:\n    type: compute\n    os: linux\n")
	scenario, err := sdl.Parse(src, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatalf("Parse(valid edition) failed: %v", err)
	}
	raw, err := sdl.CanonicalBytes(scenario)
	if err != nil {
		t.Fatalf("CanonicalBytes: %v", err)
	}
	var env struct {
		Scenario map[string]any `json:"scenario"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("unmarshal scenario JSON: %v", err)
	}
	doc := env.Scenario
	if got := doc["edition"]; got != sdl.CurrentSemanticRevision {
		t.Fatalf("scenario JSON edition = %v, want %q", got, sdl.CurrentSemanticRevision)
	}
	if _, hasRev := doc["semantic_revision"]; hasRev {
		t.Fatalf("scenario JSON unexpectedly synthesized semantic_revision: %v", doc["semantic_revision"])
	}

	// Verify progressive v2 semantic constraint still fires under explicit edition
	// (os_distribution requires os).
	invalidSem := []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: edition-sem-err\nnodes:\n  web:\n    type: compute\n    os_distribution: ubuntu\n")
	if _, err := sdl.Parse(invalidSem, sdl.DefaultParseOptions()); err == nil {
		t.Fatal("Parse(edition + invalid progressive semantics) succeeded, want semantic refusal")
	}
}

func TestEditionRejectsInvalidSelectors(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"unknown string", "edition: unknown/v9\nname: bad\n"},
		{"legacy revision as edition", "edition: raes-legacy-semantics/384e8b19\nname: bad\n"},
		{"explicit null", "edition: null\nname: bad\n"},
		{"empty string", "edition: \"\"\nname: bad\n"},
		{"whitespace padded", "edition: \" raes-progressive-semantics/v2 \"\nname: bad\n"},
		{"wrong case", "edition: RAES-PROGRESSIVE-SEMANTICS/V2\nname: bad\n"},
		{"non-string integer", "edition: 2\nname: bad\n"},
		{"non-string bool", "edition: true\nname: bad\n"},
		{"non-string mapping", "edition:\n  name: v2\nname: bad\n"},
		{"variable reference", "edition: ${ed}\nname: bad\nvariables:\n  ed:\n    type: string\n    default: raes-progressive-semantics/v2\n"},
		{"duplicate edition key", "edition: " + sdl.CurrentSemanticRevision + "\nedition: " + sdl.CurrentSemanticRevision + "\nname: bad\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := sdl.Parse([]byte(tc.src), sdl.DefaultParseOptions()); err == nil {
				t.Fatalf("Parse(%s) succeeded, want refusal", tc.name)
			}
		})
	}
}

func TestEditionRejectsConflictingSelectors(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"both valid and equal", "edition: " + sdl.CurrentSemanticRevision + "\nsemantic_revision: " + sdl.CurrentSemanticRevision + "\nname: conflict\n"},
		{"edition valid and semantic_revision null", "edition: " + sdl.CurrentSemanticRevision + "\nsemantic_revision: null\nname: conflict\n"},
		{"edition null and semantic_revision valid", "edition: null\nsemantic_revision: " + sdl.CurrentSemanticRevision + "\nname: conflict\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := sdl.Parse([]byte(tc.src), sdl.DefaultParseOptions()); err == nil {
				t.Fatalf("Parse(%s) succeeded, want simultaneous-selector refusal", tc.name)
			}
		})
	}
}

func TestEditionMigrationAcceptStillRejectsInvalidSelectors(t *testing.T) {
	opts := sdl.DefaultParseOptions()
	opts.MigrationPolicy = sdl.MigrationPolicy("accept")
	cases := []struct {
		name string
		src  string
	}{
		{"migrated null edition", "Edition: null\nname: migrated-null\n"},
		{"migrated null edition with valid semantic_revision", "Edition: null\nsemantic_revision: " + sdl.CurrentSemanticRevision + "\nname: migrated-conflict\n"},
		{"migrated null semantic_revision with valid edition", "Semantic-Revision: null\nedition: " + sdl.CurrentSemanticRevision + "\nname: migrated-conflict-rev\n"},
		{"migrated unknown edition", "Edition: unknown/v9\nname: migrated-unknown\n"},
		{"migrated both valid selectors", "Edition: " + sdl.CurrentSemanticRevision + "\nSemantic-Revision: " + sdl.CurrentSemanticRevision + "\nname: migrated-both\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := sdl.Parse([]byte(tc.src), opts); err == nil {
				t.Fatalf("Parse(%s, MigrationAccept) succeeded, want refusal", tc.name)
			}
		})
	}
}

func TestEditionScenarioVersionIndependence(t *testing.T) {
	// Changing scenario version metadata must not select or alter language edition.
	src := []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: ver-indep\nversion: 1.2.3\n")
	scenario, err := sdl.Parse(src, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatalf("Parse(edition + version) failed: %v", err)
	}
	raw, err := sdl.CanonicalBytes(scenario)
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Scenario map[string]any `json:"scenario"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	doc := env.Scenario
	if doc["version"] != "1.2.3" || doc["edition"] != sdl.CurrentSemanticRevision {
		t.Fatalf("got version=%v edition=%v", doc["version"], doc["edition"])
	}

	// Setting version to an arbitrary string on an invalid edition must still fail.
	bad := []byte("edition: unsupported/v1\nname: ver-bad\nversion: 2.0.0\n")
	if _, err := sdl.Parse(bad, sdl.DefaultParseOptions()); err == nil {
		t.Fatal("Parse(bad edition + version) succeeded, want refusal")
	}
}

func TestEditionRoundTrip(t *testing.T) {
	src := []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: roundtrip\n")
	scenario, err := sdl.Parse(src, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	rendered, err := sdl.RenderSource(context.Background(), scenario)
	if err != nil {
		t.Fatalf("RenderSource failed: %v", err)
	}
	if !strings.Contains(string(rendered), "edition: "+sdl.CurrentSemanticRevision) {
		t.Fatalf("RenderSource dropped edition:\n%s", rendered)
	}
	reparsed, err := sdl.Parse(rendered, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatalf("re-Parse after RenderSource failed: %v", err)
	}
	c1, err := sdl.CanonicalBytes(scenario)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := sdl.CanonicalBytes(reparsed)
	if err != nil {
		t.Fatal(err)
	}
	if string(c1) != string(c2) {
		t.Fatalf("canonical bytes differed after round-trip:\n%s\nvs\n%s", c1, c2)
	}
}
