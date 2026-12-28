package parity

import (
	"encoding/json"
	"testing"
)

func TestCompareSDLCompletionsAccountsForEditionAddition(t *testing.T) {
	c := Case{Surface: "mcp", Command: "sdl_completions"}
	want := json.RawMessage(`{"content":[{"text":{"context":"top-level","items":[{"detail":"top-level SDL key","insert_text":"semantic_revision: ","kind":"field","label":"semantic_revision"},{"detail":"top-level SDL key","insert_text":"nodes: ","kind":"field","label":"nodes"}],"status":"ok"},"type":"text"}],"is_error":false,"structured_content":null}`)
	gotWithEdition := json.RawMessage(`{"content":[{"text":{"context":"top-level","items":[{"detail":"top-level SDL key","insert_text":"semantic_revision: ","kind":"field","label":"semantic_revision"},{"detail":"top-level SDL key","insert_text":"edition: ","kind":"field","label":"edition"},{"detail":"top-level SDL key","insert_text":"nodes: ","kind":"field","label":"nodes"}],"status":"ok"},"type":"text"}],"is_error":false,"structured_content":null}`)
	if diff, err := compareCaseResults(c, want, gotWithEdition); err != nil || diff != "" {
		t.Fatalf("compareCaseResults(expected edition addition) = %q, %v; want match", diff, err)
	}
	gotWrongShape := json.RawMessage(`{"content":[{"text":{"context":"top-level","items":[{"detail":"top-level SDL key","insert_text":"semantic_revision: ","kind":"field","label":"semantic_revision"},{"detail":"wrong","insert_text":"edition: ","kind":"field","label":"edition"},{"detail":"top-level SDL key","insert_text":"nodes: ","kind":"field","label":"nodes"}],"status":"ok"},"type":"text"}],"is_error":false,"structured_content":null}`)
	if _, err := compareCaseResults(c, want, gotWrongShape); err == nil {
		t.Fatal("compareCaseResults(malformed edition item) succeeded, want error")
	}
}
