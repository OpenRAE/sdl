package value

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestDecodeExactKeepsNumberText(t *testing.T) {
	t.Parallel()
	var got struct {
		Value any `json:"value"`
	}
	if err := DecodeExact([]byte(`{"value":[1.0,12345678901234567890,"it's"]}`), &got); err != nil {
		t.Fatal(err)
	}
	items, _ := got.Value.([]any)
	if !slices.Equal(items, []any{json.Number("1.0"), json.Number("12345678901234567890"), "it's"}) {
		t.Fatalf("decoded %v", got.Value)
	}
	var empty any = "kept"
	if err := DecodeExact([]byte("null"), &empty); err != nil || empty != nil {
		t.Fatalf("null = %v, %v", empty, err)
	}
}

func TestDecodeExactRefusesInvalidText(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "{", "1 2", `{"value":1}x`} {
		var got any
		if err := DecodeExact([]byte(text), &got); err == nil {
			t.Errorf("%q decoded to %v", text, got)
		}
	}
	var typed struct {
		Value string `json:"value"`
	}
	if err := DecodeExact([]byte(`{"value":1}`), &typed); err == nil {
		t.Error("a number became text")
	}
}

func TestJSONValueReaders(t *testing.T) {
	t.Parallel()
	type namedText string
	type namedObject map[string]any
	type namedArray []any
	object, array := map[string]any{"a": "b"}, []any{"a"}
	Object(object)["shared"] = true
	Array(array)[0] = "shared"
	if object["shared"] != true || array[0] != "shared" {
		t.Error("a reader copied its input")
	}
	if Object(map[string]any{}) == nil || Array([]any{}) == nil {
		t.Error("a reader lost an empty collection")
	}
	if Text("text") != "text" {
		t.Error("Text() changed its input")
	}
	for _, input := range []any{nil, true, "text", json.Number("1"), array, []any(nil), namedObject{"a": 1}, map[string]any(nil), json.RawMessage(`{}`)} {
		if got := Object(input); got != nil {
			t.Errorf("Object(%#v) = %v", input, got)
		}
	}
	for _, input := range []any{nil, true, "text", json.Number("1"), object, []any(nil), namedArray{1}, []string{"a"}, json.RawMessage(`[]`)} {
		if got := Array(input); got != nil {
			t.Errorf("Array(%#v) = %v", input, got)
		}
	}
	for _, input := range []any{nil, true, json.Number("1"), object, array, namedText("text"), []byte("text"), json.RawMessage(`"text"`)} {
		if got := Text(input); got != "" {
			t.Errorf("Text(%#v) = %q", input, got)
		}
	}
}
