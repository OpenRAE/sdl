package authoring

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

func newTestEditionParser(t *testing.T) *Parser {
	t.Helper()
	p, err := New(source.DefaultLimits())
	if err != nil {
		t.Fatalf("New(DefaultLimits) failed: %v", err)
	}
	return p
}

func TestEditionEditor(t *testing.T) {
	parser := newTestEditionParser(t)
	src := []byte("edition: " + progressiveRevision + "\nname: ed-ok\n")
	ed, err := parser.Editor(context.Background(), Request{Source: src, Name: "ed.yaml"})
	if err != nil {
		t.Fatalf("Editor(valid edition) failed: %v", err)
	}
	if !ed.Valid() {
		t.Fatal("Editor(valid edition) reported invalid")
	}
	if got := ed.Data()["edition"]; got != progressiveRevision {
		t.Fatalf("Editor.Data()[edition] = %v, want %q", got, progressiveRevision)
	}
}

func TestEditionEditorRefusals(t *testing.T) {
	parser := newTestEditionParser(t)
	cases := []struct {
		name string
		src  string
	}{
		{"unknown edition", "edition: unknown/v1\nname: ed-bad\n"},
		{"null edition", "edition: null\nname: ed-bad\n"},
		{"both selectors", "edition: " + progressiveRevision + "\nsemantic_revision: " + progressiveRevision + "\nname: ed-bad\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parser.Editor(context.Background(), Request{Source: []byte(tc.src), Name: "ed.yaml"}); err == nil {
				t.Fatalf("Editor(%s) succeeded, want refusal", tc.name)
			}
		})
	}
}

func TestEditionMigration(t *testing.T) {
	parser := newTestEditionParser(t)
	src := []byte("edition: " + progressiveRevision + "\nname: mig-ok\n")
	doc, report, err := parser.Migrate(src, nil)
	if err != nil {
		t.Fatalf("Migrate(edition) failed: %v", err)
	}
	if doc == nil || len(report) == 0 {
		t.Fatalf("Migrate(edition) returned doc=%v report=%s, want admitted document and report", doc, report)
	}
}

func TestEditionMigrationRefusals(t *testing.T) {
	parser := newTestEditionParser(t)
	cases := []struct {
		name string
		src  string
	}{
		{"legacy revision in edition", "edition: " + legacyRevision + "\nname: mig-bad\n"},
		{"unknown edition", "edition: unknown/v9\nname: mig-bad\n"},
		{"both selectors", "edition: " + progressiveRevision + "\nsemantic_revision: " + progressiveRevision + "\nname: mig-bad\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc, report, err := parser.Migrate([]byte(tc.src), nil)
			if err == nil && doc != nil {
				t.Fatalf("Migrate(%s) succeeded with doc and report=%s, want refusal", tc.name, report)
			}
		})
	}
}

func TestEditionValidateDispatchesOnSelection(t *testing.T) {
	parser := newTestEditionParser(t)
	doc, err := parser.Decode(Request{Source: []byte("edition: " + progressiveRevision + "\nname: dispatch-ok\n")})
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	// Mutating the unexported edition to an unsupported value must cause Validate to refuse
	// before running progressive v2 semantic checks.
	broken := *doc
	broken.edition = "unsupported/v99"
	if _, _, err := parser.Validate(&broken); err == nil {
		t.Fatal("Validate succeeded with unsupported edition dispatch value")
	}

	// Comparison projection v2 retains edition.
	proj, err := parser.ComparisonProjection(doc, "2")
	if err != nil {
		t.Fatalf("ComparisonProjection(v2) failed: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(proj, &parsed); err != nil {
		t.Fatal(err)
	}
	root, _ := parsed["Semantic"].(map[string]any)
	if root["edition"] != progressiveRevision {
		t.Fatalf("ComparisonProjection(v2) Semantic.edition = %v, want %q", root["edition"], progressiveRevision)
	}
}

func TestEditionEditorCompletions(t *testing.T) {
	parser := newTestEditionParser(t)
	hasLabel := func(items []CompletionItem, label string) bool {
		for _, item := range items {
			if item.Label == label {
				return true
			}
		}
		return false
	}

	// Untagged doc offers both edition and semantic_revision.
	edUntagged, err := parser.Editor(context.Background(), Request{Source: []byte("name: comp\n"), Name: "c.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	_, items := edUntagged.Complete(nil)
	if !hasLabel(items, "edition") || !hasLabel(items, "semantic_revision") {
		t.Fatalf("untagged completions missing selector items: hasEdition=%v hasRev=%v", hasLabel(items, "edition"), hasLabel(items, "semantic_revision"))
	}

	// Edition-tagged doc suppresses semantic_revision.
	edEdition, err := parser.Editor(context.Background(), Request{Source: []byte("edition: " + progressiveRevision + "\nname: comp\n"), Name: "c.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	_, items = edEdition.Complete(nil)
	if hasLabel(items, "edition") || hasLabel(items, "semantic_revision") {
		t.Fatalf("edition-tagged completions should suppress both selectors: hasEdition=%v hasRev=%v", hasLabel(items, "edition"), hasLabel(items, "semantic_revision"))
	}

	// Semantic-revision-tagged doc suppresses edition.
	edRev, err := parser.Editor(context.Background(), Request{Source: []byte("semantic_revision: " + progressiveRevision + "\nname: comp\n"), Name: "c.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	_, items = edRev.Complete(nil)
	if hasLabel(items, "edition") || hasLabel(items, "semantic_revision") {
		t.Fatalf("semantic_revision-tagged completions should suppress both selectors: hasEdition=%v hasRev=%v", hasLabel(items, "edition"), hasLabel(items, "semantic_revision"))
	}
}
