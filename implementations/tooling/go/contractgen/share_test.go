package contractgen

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func closedObject(properties map[string]any) map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
}

// generatedBindings returns the binding files that one schema per contract gives.
func generatedBindings(t *testing.T, schemas map[string]map[string]any) map[string]string {
	t.Helper()
	source := generatorSource()
	for id, schema := range schemas {
		raw, err := json.Marshal(schema)
		if err != nil {
			t.Fatal(err)
		}
		entry := fmt.Sprintf(`{"contract_id":%q,"schema_path":"contracts/schemas/%s.json"}`, id, id)
		source["contracts/schemas/"+id+".json"] = &fstest.MapFile{Data: raw}
		source["contracts/schema-publication/entries/"+id+".json"] = &fstest.MapFile{Data: []byte(entry)}
	}
	output, err := Generate(source)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for name, data := range output {
		if file, found := strings.CutPrefix(name, bindingRoot); found {
			files[file] = strings.Join(strings.Fields(string(data)), " ")
		}
	}
	return files
}

func countDeclarations(files map[string]string, text string) int {
	return strings.Count(strings.Join(slices.Collect(maps.Values(files)), " "), text)
}

func TestContractsShareOneDeclaration(t *testing.T) {
	part := closedObject(map[string]any{"size": map[string]any{"type": "integer"}})
	described := maps.Clone(part)
	described["description"] = "Text that does not change the Go form."
	files := generatedBindings(t, map[string]map[string]any{
		"first-v1":  closedObject(map[string]any{"one": part}),
		"second-v1": closedObject(map[string]any{"two": described}),
	})
	if !strings.Contains(files["shared_generated.go"], "Size Field[json.Number]") || countDeclarations(files, "Size Field[json.Number]") != 1 {
		t.Fatalf("the nested type is not shared once: %v", files)
	}
}

func TestNestedTypeUsesTheRootOfItsContract(t *testing.T) {
	part := closedObject(map[string]any{"size": map[string]any{"type": "integer"}})
	files := generatedBindings(t, map[string]map[string]any{
		"part-v1":  part,
		"copy-v1":  part,
		"whole-v1": closedObject(map[string]any{"part": part}),
	})
	if countDeclarations(files, "Size Field[json.Number]") != 1 {
		t.Fatalf("the root form is repeated: %v", files)
	}
	if !strings.Contains(files["whole-v1_generated.go"], "Part Field[CopyV1]") || !strings.Contains(files["part-v1_generated.go"], "type PartV1 CopyV1") {
		t.Fatalf("the types do not refer to the first root: %v", files)
	}
}

func TestRecursiveTypesKeepTheirForm(t *testing.T) {
	recursive := func(member string) map[string]any {
		schema := closedObject(map[string]any{"value": map[string]any{"$ref": "#/$defs/Tree"}})
		schema["$defs"] = map[string]any{"Tree": closedObject(map[string]any{member: map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/Tree"}}})}
		return schema
	}
	files := generatedBindings(t, map[string]map[string]any{"a-v1": recursive("children"), "b-v1": recursive("children"), "c-v1": recursive("parents")})
	if countDeclarations(files, "Children Field[") != 1 || countDeclarations(files, "Parents Field[") != 1 {
		t.Fatalf("recursive forms are repeated or merged: %v", files)
	}
}

func TestStructsEmbedCommonFields(t *testing.T) {
	fields := func(count int, own string) map[string]any {
		properties := map[string]any{own: map[string]any{"type": "boolean"}}
		for i := range count {
			properties[fmt.Sprintf("field%02d", i)] = map[string]any{"type": "string"}
		}
		return closedObject(properties)
	}
	for _, test := range []struct{ common, declarations int }{{minCommonFields, 1}, {minCommonFields - 1, 2}} {
		files := generatedBindings(t, map[string]map[string]any{"left-v1": fields(test.common, "left"), "right-v1": fields(test.common, "right")})
		if got := countDeclarations(files, "Field00 Field[string]"); got != test.declarations {
			t.Errorf("%d common fields have %d declarations, want %d", test.common, got, test.declarations)
		}
	}
}
