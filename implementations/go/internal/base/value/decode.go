package value

import (
	"bytes"
	"encoding/json"
)

// exactNumbers decodes one JSON value and keeps each untyped number as text.
type exactNumbers struct{ target any }

// UnmarshalJSON decodes the one value that json.Unmarshal delimited.
func (e *exactNumbers) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(e.target)
}

// DecodeExact decodes data into target. It refuses text after the value. An
// untyped number becomes a json.Number, so its digits do not change.
func DecodeExact(data []byte, target any) error {
	return json.Unmarshal(data, &exactNumbers{target: target})
}

// Object returns input when it is a decoded JSON object, and nil otherwise.
// The result shares the storage of input.
func Object(input any) map[string]any { result, _ := input.(map[string]any); return result }

// Array returns input when it is a decoded JSON array, and nil otherwise.
// The result shares the storage of input.
func Array(input any) []any { result, _ := input.([]any); return result }

// Text returns input when it is decoded JSON text, and empty text otherwise.
func Text(input any) string { result, _ := input.(string); return result }
