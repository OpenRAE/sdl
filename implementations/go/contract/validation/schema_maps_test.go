package validation

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

// Without additionalProperties, a map accepts each value whose key matches no
// pattern. Every published map must state its rule for those values.
func TestPublishedPatternMapsRuleEveryValue(t *testing.T) {
	root := os.DirFS("../../../../contracts/schemas")
	maps := 0
	err := fs.WalkDir(root, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path.Ext(name) != ".json" {
			return err
		}
		raw, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		var schema any
		if err = json.Unmarshal(raw, &schema); err != nil {
			return err
		}
		maps += checkPatternMaps(t, name+"#", schema)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if maps == 0 {
		t.Fatal("no pattern maps found")
	}
}

func checkPatternMaps(t *testing.T, location string, node any) int {
	t.Helper()
	count := 0
	switch typed := node.(type) {
	case map[string]any:
		if _, patterned := typed["patternProperties"].(map[string]any); patterned {
			count++
			if _, ruled := typed["additionalProperties"]; !ruled {
				t.Errorf("%s has no additionalProperties rule", location)
			}
		}
		for key, child := range typed {
			count += checkPatternMaps(t, location+"/"+jsonpointer.EscapeToken(key), child)
		}
	case []any:
		for index, child := range typed {
			count += checkPatternMaps(t, location+"/"+strconv.Itoa(index), child)
		}
	}
	return count
}
