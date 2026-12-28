package sdl_test

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func TestEditionConsistentImports(t *testing.T) {
	files := fstest.MapFS{
		"root.yaml":  {Data: []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: root\nimports: [{path: child.yaml, namespace: child}]\n")},
		"child.yaml": {Data: []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: child\nmodule: {id: example/child, version: 1.0.0, exports: {nodes: [app]}}\nnodes:\n  app:\n    type: compute\n")},
	}
	scenario, err := sdl.ParseFile(files, "root.yaml", sdl.DefaultParseOptions())
	if err != nil {
		t.Fatalf("ParseFile(consistent edition imports) failed: %v (%#v)", err, err)
	}
	if scenario == nil {
		t.Fatal("expected non-nil scenario")
	}
}

func TestEditionRejectsMixedImports(t *testing.T) {
	makeTwo := func(rootHeader, childHeader string) fstest.MapFS {
		return fstest.MapFS{
			"root.yaml":  {Data: []byte(rootHeader + "name: root\nimports: [{path: child.yaml, namespace: child}]\n")},
			"child.yaml": {Data: []byte(childHeader + "name: child\nmodule: {id: example/child, version: 1.0.0, exports: {}}\n")},
		}
	}
	cases := []struct {
		name  string
		files fstest.MapFS
	}{
		{
			name:  "edition root with untagged child",
			files: makeTwo("edition: "+sdl.CurrentSemanticRevision+"\n", ""),
		},
		{
			name:  "untagged root with edition child",
			files: makeTwo("", "edition: "+sdl.CurrentSemanticRevision+"\n"),
		},
		{
			name:  "edition root with semantic_revision child",
			files: makeTwo("edition: "+sdl.CurrentSemanticRevision+"\n", "semantic_revision: "+sdl.CurrentSemanticRevision+"\n"),
		},
		{
			name:  "semantic_revision root with edition child",
			files: makeTwo("semantic_revision: "+sdl.CurrentSemanticRevision+"\n", "edition: "+sdl.CurrentSemanticRevision+"\n"),
		},
		{
			name: "transitive mismatch at leaf",
			files: fstest.MapFS{
				"root.yaml":  {Data: []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: root\nimports: [{path: child.yaml, namespace: outer}]\n")},
				"child.yaml": {Data: []byte("edition: " + sdl.CurrentSemanticRevision + "\nname: child\nmodule: {id: example/child, version: 1.0.0, exports: {}}\nimports: [{path: leaf.yaml, namespace: inner}]\n")},
				"leaf.yaml":  {Data: []byte("semantic_revision: " + sdl.CurrentSemanticRevision + "\nname: leaf\nmodule: {id: example/leaf, version: 1.0.0, exports: {}}\n")},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := sdl.ParseFile(tc.files, "root.yaml", sdl.DefaultParseOptions())
			if err == nil {
				t.Fatalf("ParseFile(%s) succeeded, want revision-mismatch refusal", tc.name)
			}
			if !strings.Contains(fmt.Sprintf("%#v", err), "revision-mismatch") {
				t.Fatalf("ParseFile(%s) err = %#v, want revision-mismatch", tc.name, err)
			}
		})
	}
}
