package parity

import (
	"encoding/json"
	"errors"
)

const keySDLCompletions = "mcp sdl_completions"

// Issue #2015 adds the top-level `edition` completion item right after
// `semantic_revision` when neither selector is present. Historical parity
// fixtures predate `edition`; verify the exact new item and project it out
// before exact comparison of all historical items.
func compareSDLCompletions(want, got json.RawMessage) (string, error) {
	expectedVal, err := decodeResult(want)
	if err != nil {
		return "", err
	}
	actualVal, err := decodeResult(got)
	if err != nil {
		return "", err
	}
	wantItems, wantOK := topLevelCompletionItems(expectedVal)
	gotItems, gotOK := topLevelCompletionItems(actualVal)
	if !wantOK || !gotOK || !hasCompletionLabel(wantItems, "semantic_revision") || hasCompletionLabel(wantItems, "edition") {
		return compareResults(want, got)
	}
	filtered, removed, err := removeExpectedEditionItem(gotItems)
	if err != nil {
		return "", err
	}
	if !removed {
		return compareResults(want, got)
	}
	setTopLevelCompletionItems(actualVal, filtered)
	projected, err := json.Marshal(actualVal)
	if err != nil {
		return "", err
	}
	return compareResults(want, projected)
}

func topLevelCompletionItems(result any) ([]any, bool) {
	root, ok := result.(map[string]any)
	if !ok {
		return nil, false
	}
	content, ok := root["content"].([]any)
	if !ok || len(content) != 1 {
		return nil, false
	}
	entry, ok := content[0].(map[string]any)
	if !ok {
		return nil, false
	}
	text, ok := entry["text"].(map[string]any)
	if !ok || text["context"] != "top-level" {
		return nil, false
	}
	items, ok := text["items"].([]any)
	return items, ok
}

func setTopLevelCompletionItems(result any, items []any) {
	root := result.(map[string]any)
	content := root["content"].([]any)
	entry := content[0].(map[string]any)
	text := entry["text"].(map[string]any)
	text["items"] = items
}

func hasCompletionLabel(items []any, label string) bool {
	for _, raw := range items {
		if item, ok := raw.(map[string]any); ok && item["label"] == label {
			return true
		}
	}
	return false
}

func removeExpectedEditionItem(items []any) ([]any, bool, error) {
	out := make([]any, 0, len(items))
	removed := false
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if ok && item["label"] == "edition" {
			if removed {
				return nil, false, errors.New("duplicate edition completion item")
			}
			if item["kind"] != "field" || item["detail"] != "top-level SDL key" || item["insert_text"] != "edition: " {
				return nil, false, errors.New("unexpected edition completion item shape")
			}
			removed = true
			continue
		}
		out = append(out, raw)
	}
	return out, removed, nil
}
