package sdl_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestEditionVersionedSource(t *testing.T) {
	src := []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: ver-edition\n")
	doc, err := sdl.ReadVersionedSource(src, sdl.RevisionSelection{}, sdl.DefaultLimits())
	if err != nil {
		t.Fatalf("ReadVersionedSource(edition) failed: %v", err)
	}
	if doc.SemanticRevision != sdl.CurrentSemanticRevision {
		t.Fatalf("SemanticRevision = %q, want %q", doc.SemanticRevision, sdl.CurrentSemanticRevision)
	}
	if doc.SourceDigest != digest.SHA256(src) {
		t.Fatalf("SourceDigest = %q, want %q", doc.SourceDigest, digest.SHA256(src))
	}
	formatted, err := sdl.FormatVersionedSource(src, sdl.RevisionSelection{}, sdl.DefaultLimits())
	if err != nil {
		t.Fatalf("FormatVersionedSource(edition) failed: %v", err)
	}
	if !strings.Contains(string(formatted.Content), "edition: "+sdl.CurrentSemanticRevision) {
		t.Fatalf("FormatVersionedSource dropped edition:\n%s", formatted.Content)
	}
	if strings.Contains(string(formatted.Content), "semantic_revision:") {
		t.Fatalf("FormatVersionedSource injected semantic_revision:\n%s", formatted.Content)
	}
}

func TestEditionVersionedSourceRefusals(t *testing.T) {
	validSrc := "edition: " + sdl.CurrentSemanticRevision + "\nname: ver-refusal\n"
	cases := []struct {
		name string
		src  string
		sel  sdl.RevisionSelection
		code string
	}{
		{"caller disagreement", validSrc, sdl.RevisionSelection{SemanticRevision: "PRIVATE-REV"}, "sdl-semantic-revision-disagreement"},
		{"digest mismatch", validSrc, sdl.RevisionSelection{SourceDigest: "PRIVATE-DIGEST"}, "sdl-source-digest-mismatch"},
		{"explicit edition null", "edition: null\nname: x\n", sdl.RevisionSelection{SemanticRevision: sdl.CurrentSemanticRevision, SourceDigest: digest.SHA256([]byte("edition: null\nname: x\n"))}, "sdl-semantic-revision-unsupported"},
		{"unknown edition", "edition: PRIVATE-ED\nname: x\n", sdl.RevisionSelection{}, "sdl-semantic-revision-unsupported"},
		{"both selectors", "edition: " + sdl.CurrentSemanticRevision + "\nsemantic_revision: " + sdl.CurrentSemanticRevision + "\nname: x\n", sdl.RevisionSelection{}, "sdl-semantic-revision-unsupported"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := sdl.ReadVersionedSource([]byte(tc.src), tc.sel, sdl.DefaultLimits())
			if err == nil {
				t.Fatalf("ReadVersionedSource(%s) succeeded, want %s", tc.name, tc.code)
			}
			if !strings.Contains(err.Error(), tc.code) {
				t.Fatalf("ReadVersionedSource(%s) err = %v, want code %s", tc.name, err, tc.code)
			}
			if strings.Contains(err.Error(), "PRIVATE-") {
				t.Fatalf("ReadVersionedSource(%s) leaked input value in err: %v", tc.name, err)
			}
		})
	}
}

func TestEditionSnapshotRoundTrip(t *testing.T) {
	src := []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: snap-edition\n")
	scenario, err := sdl.Parse(src, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	instantiated, err := sdl.Instantiate(scenario, nil)
	if err != nil {
		t.Fatalf("Instantiate failed: %v", err)
	}
	snap, err := sdl.CanonicalBytes(instantiated)
	if err != nil {
		t.Fatalf("CanonicalBytes(instantiated) failed: %v", err)
	}
	if !bytes.Contains(snap, []byte(`"edition":"`+sdl.CurrentSemanticRevision+`"`)) {
		t.Fatalf("snapshot missing edition:\n%s", snap)
	}
	admitted, err := sdl.AdmitSnapshotWithContext(context.Background(), snap, digest.SHA256(snap))
	if err != nil {
		t.Fatalf("AdmitSnapshotWithContext failed: %v", err)
	}
	if admitted == nil {
		t.Fatal("expected admitted snapshot")
	}
}

func TestEditionSnapshotTampering(t *testing.T) {
	src := []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: snap-tamper\n")
	scenario, err := sdl.Parse(src, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	instantiated, err := sdl.Instantiate(scenario, nil)
	if err != nil {
		t.Fatalf("Instantiate failed: %v", err)
	}
	snap, err := sdl.CanonicalBytes(instantiated)
	if err != nil {
		t.Fatalf("CanonicalBytes failed: %v", err)
	}
	needle := []byte(`"edition":"` + sdl.CurrentSemanticRevision + `"`)
	if got := bytes.Count(snap, needle); got != 1 {
		t.Fatalf("expected 1 edition selector in snapshot, got %d", got)
	}
	tampered := bytes.Replace(snap, needle, []byte(`"edition":"unknown/v9"`), 1)
	// Pass the tampered snapshot's own digest so refusal proves edition validation, not digest mismatch.
	if _, err := sdl.AdmitSnapshotWithContext(context.Background(), tampered, digest.SHA256(tampered)); err == nil {
		t.Fatal("AdmitSnapshotWithContext accepted tampered edition snapshot with matching digest")
	}
	// Separately verify a stale digest on an untampered snapshot is still refused.
	if _, err := sdl.AdmitSnapshotWithContext(context.Background(), snap, digest.SHA256(tampered)); err == nil {
		t.Fatal("AdmitSnapshotWithContext accepted valid snapshot with stale digest")
	}
}
