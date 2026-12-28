package authoring

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

type variableTypeMask uint8

const (
	varTypeString variableTypeMask = 1 << iota
	varTypeInteger
	varTypeNumber
	varTypeBoolean

	varTypeAll = varTypeString | varTypeInteger | varTypeNumber | varTypeBoolean
)

func variableTypeBit(kind string) variableTypeMask {
	switch kind {
	case stringType:
		return varTypeString
	case integerType:
		return varTypeInteger
	case numberType:
		return varTypeNumber
	case booleanType:
		return varTypeBoolean
	default:
		return 0
	}
}

func (m variableTypeMask) describe() string {
	var names []string
	if m&varTypeBoolean != 0 {
		names = append(names, booleanType)
	}
	if m&varTypeInteger != 0 {
		names = append(names, integerType)
	}
	if m&varTypeNumber != 0 {
		names = append(names, numberType)
	}
	if m&varTypeString != 0 {
		names = append(names, stringType)
	}
	switch len(names) {
	case 0:
		return "non-scalar"
	case 1:
		return names[0]
	case 2:
		return names[0] + " or " + names[1]
	default:
		return strings.Join(names[:len(names)-1], ", ") + ", or " + names[len(names)-1]
	}
}

type semanticString struct {
	path, value        string
	variableDefinition bool
	acceptedTypes      variableTypeMask
	typed              bool
	atomic             bool
}

// This is a value walk, not a semantic field lookup. Construction has already
// bounded and checked the JSON. Token order retains model and native-map order.
func semanticOrder(raw []byte) (map[string][]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	walk := semanticJSONWalk{decoder: decoder, order: map[string][]string{}}
	if err := walk.value(nil); err != nil {
		return nil, err
	}
	return walk.order, nil
}

type semanticJSONWalk struct {
	decoder *json.Decoder
	order   map[string][]string
}

func (w *semanticJSONWalk) value(tokens []string) error {
	token, err := w.decoder.Token()
	if err != nil {
		return invalid()
	}
	if delimiter, ok := token.(json.Delim); ok {
		if delimiter == '{' {
			return w.mapping(tokens)
		}
		return w.sequence(tokens)
	}
	return nil
}
func (w *semanticJSONWalk) mapping(tokens []string) error {
	pointer := jsonpointer.FromTokens(tokens)
	for w.decoder.More() {
		token, err := w.decoder.Token()
		if err != nil {
			return invalid()
		}
		key, ok := token.(string)
		if !ok {
			return invalid()
		}
		w.order[pointer] = append(w.order[pointer], key)
		if err := w.value(appendPath(tokens, key)); err != nil {
			return err
		}
	}
	_, err := w.decoder.Token()
	return err
}
func (w *semanticJSONWalk) sequence(tokens []string) error {
	for i := 0; w.decoder.More(); i++ {
		if err := w.value(appendPath(tokens, strconv.Itoa(i))); err != nil {
			return err
		}
	}
	_, err := w.decoder.Token()
	return err
}

func semanticVariableNames(value string) []string {
	var result []string
	seen := map[string]bool{}
	for _, match := range variableTokens.FindAllStringSubmatch(value, -1) {
		if !seen[match[1]] {
			result = append(result, match[1])
			seen[match[1]] = true
		}
	}
	return result
}

func (m *semanticModel) checkVariables(c *semanticCollector) error {
	if err := m.loadIntent(); err != nil {
		return err
	}
	for _, leaf := range m.intent.references {
		if !leaf.variableDefinition {
			m.checkVariableLeaf(c, leaf)
		}
	}
	return nil
}

func (m *semanticModel) checkVariableLeaf(c *semanticCollector, leaf semanticString) {
	whole := variable(leaf.value)
	for _, name := range semanticVariableNames(leaf.value) {
		if !m.definitions[variablesSection][name] {
			if !leaf.atomic {
				c.report(semanticOwner{}, fmt.Sprintf("Undefined variable '%s' referenced at '%s'", name, leaf.path))
			}
			continue
		}
		if !leaf.typed {
			continue
		}
		if decl, known := m.variationVariables[name]; known {
			m.checkVariableType(c, leaf, name, decl.Type, whole)
		}
	}
}

func (m *semanticModel) checkDeclaredVariableTypes(c *semanticCollector) error {
	if err := m.loadIntent(); err != nil {
		return err
	}
	for _, leaf := range m.intent.references {
		if leaf.variableDefinition || !leaf.typed {
			continue
		}
		whole := variable(leaf.value)
		for _, name := range semanticVariableNames(leaf.value) {
			decl, known := m.variationVariables[name]
			if !known {
				continue
			}
			m.checkVariableType(c, leaf, name, decl.Type, whole)
		}
	}
	return nil
}

func (m *semanticModel) checkVariableType(c *semanticCollector, leaf semanticString, name, varType string, whole bool) {
	bit := variableTypeBit(varType)
	if bit == 0 {
		return
	}
	if whole {
		if leaf.acceptedTypes&bit != 0 {
			return
		}
	} else if leaf.acceptedTypes&varTypeString != 0 {
		return
	}
	c.report(semanticOwner{}, fmt.Sprintf(
		"Variable '%s' of type '%s' is incompatible with field '%s' of type '%s'",
		name, varType, safeDiagnosticPath(leaf.path), leaf.acceptedTypes.describe(),
	))
}

func safeDiagnosticPath(path string) string {
	const maxPathRunes = 256
	var b strings.Builder
	b.Grow(min(len(path), maxPathRunes))
	count := 0
	for _, r := range path {
		if count >= maxPathRunes {
			b.WriteString("...")
			break
		}
		if r < 0x20 || r == 0x7f {
			b.WriteByte('?')
		} else {
			b.WriteRune(r)
		}
		count++
	}
	return b.String()
}

func inheritContainerConvert(parent, child []string) []string {
	if len(child) > 0 || len(parent) == 0 {
		return child
	}
	var inherited []string
	for _, op := range parent {
		if op == stringsOperation {
			continue
		}
		inherited = append(inherited, op)
	}
	return inherited
}

func modelFieldVariableTypes(model, field string) (variableTypeMask, bool) {
	if _, ok := integerBound(model, field); ok {
		return varTypeInteger, true
	}
	return 0, false
}

func convertVariableTypes(ops []string) (variableTypeMask, bool) {
	var mask variableTypeMask
	constrained := false
	for _, op := range ops {
		switch op {
		case integerType:
			mask |= varTypeInteger
			constrained = true
		case numberType:
			mask |= varTypeInteger | varTypeNumber
			constrained = true
		case booleanType:
			mask |= varTypeBoolean
			constrained = true
		case ramOperation, "limit":
			mask |= varTypeInteger | varTypeString
			constrained = true
		case "duration":
			mask |= varTypeInteger | varTypeNumber | varTypeString
			constrained = true
		case "normalize", "account-vocabulary", "capability", "http-method", enumOperation, vocabularyOperation,
			architectureField, "distribution", "os-version", stringsOperation:
			mask |= varTypeString
			constrained = true
		}
	}
	return mask, constrained
}

func (v *semanticIntentVisitor) destinationTypes(frame semanticIntentFrame, rawSchema map[string]any) (variableTypeMask, error) {
	if mask, ok := modelFieldVariableTypes(frame.parentModel, frame.field); ok {
		return mask, nil
	}
	if mask, ok := convertVariableTypes(frame.policy.Convert); ok {
		return mask, nil
	}
	mask, constrained, err := schemaVariableTypes(&v.model.scopes.w, rawSchema, 0)
	if err != nil {
		return 0, err
	}
	if !constrained {
		return varTypeAll, nil
	}
	return mask, nil
}

func schemaVariableTypes(w *normalizer, schema map[string]any, depth int) (variableTypeMask, bool, error) {
	if depth >= 16 {
		return 0, false, fault.New(fault.Operational, "sdl-explicitness-model", nil)
	}
	if len(schema) == 0 {
		return varTypeAll, false, nil
	}
	if refOnly, ok := schema["x-raes-variable-reference"].(bool); ok && refOnly {
		return 0, false, nil
	}
	if ref := text(schema["$ref"]); ref != "" {
		resolved := resolve(w.parser.schemas[w.id], ref)
		if resolved == nil {
			return 0, false, fault.New(fault.Operational, "sdl-explicitness-model", nil)
		}
		return schemaVariableTypes(w, resolved, depth+1)
	}
	if branches := alternatives(schema); len(branches) > 0 {
		return schemaAlternativesTypes(w, branches, depth)
	}
	if allOf := array(schema["allOf"]); len(allOf) > 0 {
		return schemaAllOfTypes(w, allOf, depth)
	}
	return schemaLeafVariableTypes(schema), schemaHasLeafConstraint(schema), nil
}

func schemaAlternativesTypes(w *normalizer, branches []any, depth int) (variableTypeMask, bool, error) {
	var mask variableTypeMask
	constrained := false
	for _, item := range branches {
		branchMask, branchConstrained, err := schemaVariableTypes(w, object(item), depth+1)
		if err != nil {
			return 0, false, err
		}
		if branchConstrained {
			mask |= branchMask
			constrained = true
		}
	}
	return mask, constrained, nil
}

func schemaAllOfTypes(w *normalizer, allOf []any, depth int) (variableTypeMask, bool, error) {
	mask := varTypeAll
	constrained := false
	for _, item := range allOf {
		branchMask, branchConstrained, err := schemaVariableTypes(w, object(item), depth+1)
		if err != nil {
			return 0, false, err
		}
		if branchConstrained {
			mask &= branchMask
			constrained = true
		}
	}
	if !constrained {
		return varTypeAll, false, nil
	}
	return mask, true, nil
}

func schemaHasLeafConstraint(schema map[string]any) bool {
	if _, hasConst := schema["const"]; hasConst {
		return true
	}
	if len(array(schema["enum"])) > 0 {
		return true
	}
	if _, hasType := schema[termType]; hasType {
		return true
	}
	return schema["properties"] != nil || schema["items"] != nil
}

func schemaLeafVariableTypes(schema map[string]any) variableTypeMask {
	if value, hasConst := schema["const"]; hasConst {
		return literalVariableType(value)
	}
	if values := array(schema["enum"]); len(values) > 0 {
		var mask variableTypeMask
		for _, value := range values {
			mask |= literalVariableType(value)
		}
		return mask
	}
	if rawType, hasType := schema[termType]; hasType {
		return schemaTypeKeyword(rawType)
	}
	if schema["properties"] != nil || schema["items"] != nil {
		return 0
	}
	return varTypeAll
}

func schemaTypeKeyword(raw any) variableTypeMask {
	switch t := raw.(type) {
	case string:
		return jsonSchemaTypeBit(t)
	case []any:
		var mask variableTypeMask
		for _, item := range t {
			if name, ok := item.(string); ok {
				mask |= jsonSchemaTypeBit(name)
			}
		}
		return mask
	default:
		return 0
	}
}

func jsonSchemaTypeBit(name string) variableTypeMask {
	switch name {
	case stringType:
		return varTypeString
	case integerType:
		return varTypeInteger
	case numberType:
		return varTypeInteger | varTypeNumber
	case booleanType:
		return varTypeBoolean
	default:
		return 0
	}
}

func literalVariableType(value any) variableTypeMask {
	switch v := value.(type) {
	case string:
		return varTypeString
	case bool:
		return varTypeBoolean
	case json.Number:
		if strings.ContainsAny(string(v), ".eE") {
			return varTypeInteger | varTypeNumber
		}
		return varTypeInteger
	case float64:
		if v == float64(int64(v)) {
			return varTypeInteger
		}
		return varTypeInteger | varTypeNumber
	default:
		return 0
	}
}

func (m *semanticModel) checkExplicitness(c *semanticCollector) {
	for _, message := range m.intent.errors {
		c.report(semanticOwner{}, message)
	}
}
