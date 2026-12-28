package authoring

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

// ExplicitnessRecord describes authored intent without carrying its value or
// granting realization, execution, or observation authority.
type ExplicitnessRecord struct {
	Path           string   `json:"path"`
	Classification string   `json:"classification"`
	Provenance     string   `json:"provenance"`
	Reason         string   `json:"reason"`
	Variables      []string `json:"variables"`
}

// Explicitness returns independent metadata copies for an admitted document.
// A constructed or zero document has no admitted classification records.
func (d *Document) Explicitness() map[string]ExplicitnessRecord {
	result := map[string]ExplicitnessRecord{}
	if !d.Validated() || d.semantic.intent == nil {
		return result
	}
	if d.Instantiated() {
		var phase struct {
			Provenance concreteProvenance `json:"instantiation_provenance"`
		}
		if json.Unmarshal(d.data, &phase) != nil {
			return result
		}
		for _, record := range phase.Provenance.Explicitness {
			variables := make([]string, len(record.Parameters))
			for i, parameter := range record.Parameters {
				variables[i] = strings.Join(parameter, ".")
			}
			result[record.Path] = ExplicitnessRecord{Path: record.Path, Classification: record.Classification, Provenance: record.Provenance, Reason: record.Reason, Variables: variables}
		}
		return result
	}
	for path, record := range d.semantic.intent.records {
		record.Variables = slices.Clone(record.Variables)
		result[path] = record
	}
	return result
}

type semanticIntentFrame struct {
	data               any
	schema             map[string]any
	pointer, path      string
	parentModel, field string
	tokens             []string
	policy             scalarPolicy
	variableDefinition bool
	atomic             bool
}
type semanticIntentVisitor struct {
	model      *semanticModel
	records    map[string]ExplicitnessRecord
	paths      []string
	errors     []string
	references []semanticString
	sentinels  map[string]bool
	omitted    map[string]bool
}

func (m *semanticModel) loadIntent() error {
	if m.intent != nil {
		return nil
	}
	visitor := &semanticIntentVisitor{model: m, records: map[string]ExplicitnessRecord{}, sentinels: map[string]bool{}, omitted: map[string]bool{}}
	root := semanticIntentFrame{data: m.root, schema: m.parser.schemas[m.document.contract], pointer: "#"}
	if _, err := visitor.visit(root); err != nil {
		return err
	}
	m.intent = visitor
	return nil
}

//nolint:nilnil // The root has no classification record; absence is a successful walk.
func (v *semanticIntentVisitor) visit(frame semanticIntentFrame) (*ExplicitnessRecord, error) {
	rawSchema := frame.schema
	frame.schema, frame.pointer = v.model.scopes.schema(frame.schema, frame.pointer, frame.data)
	switch data := frame.data.(type) {
	case map[string]any:
		return v.mapping(frame, data)
	case []any:
		if !frame.policy.ExplicitnessAtomic && !frame.atomic {
			return v.sequence(frame, data)
		}
		atomicFrame := frame
		atomicFrame.atomic = true
		if _, err := v.sequence(atomicFrame, data); err != nil {
			return nil, err
		}
		if frame.atomic {
			return nil, nil
		}
	}
	if frame.path == "" {
		return nil, nil
	} // Root models have no classification record.
	return v.scalar(frame, rawSchema)
}

//nolint:nilnil // Atomic descendants emit no explicitness record; absence is a successful walk.
func (v *semanticIntentVisitor) mapping(frame semanticIntentFrame, data map[string]any) (*ExplicitnessRecord, error) {
	presentation, model := v.model.parser.lookupLayout(v.model.document.contract, frame.pointer)
	keys := v.model.keys(frame.tokens...)
	if model {
		keys = intentSuppliedFields(presentation, data)
	}
	exactExtension, err := mappingExactExtension(frame)
	if err != nil {
		return nil, err
	}
	var children []ExplicitnessRecord
	for _, field := range keys {
		record, err := v.mappingChild(frame, presentation, field, data[field], exactExtension)
		if err != nil {
			return nil, err
		}
		if record != nil {
			children = append(children, *record)
		}
	}
	if frame.atomic {
		return nil, nil
	}
	return v.container(frame.path, children), nil
}

func mappingExactExtension(frame semanticIntentFrame) (bool, error) {
	if frame.atomic {
		return false, nil
	}
	return intentExactExtension(frame)
}

func (v *semanticIntentVisitor) mappingChild(frame semanticIntentFrame, presentation layout, field string, value any, exactExtension bool) (*ExplicitnessRecord, error) {
	child, err := v.childFrame(frame, presentation, field, value)
	if err != nil {
		return nil, err
	}
	if !frame.atomic && intentOmitted(presentation, field, value) {
		v.omitted[child.path] = true
	}
	record, err := v.visit(child)
	if err != nil {
		return nil, err
	}
	if record != nil && exactExtension && field == "record_type" && len(record.Variables) == 0 {
		record.Classification = exactTerm
		record.Reason = "owning model supplies exact extension identity"
		v.record(*record)
	}
	return record, nil
}
func intentSuppliedFields(presentation layout, data map[string]any) []string {
	var keys []string
	for _, field := range presentation.Fields {
		if _, supplied := data[field]; supplied {
			keys = append(keys, field)
		}
	}
	return keys
}

// intentOmitted reports whether the constructor drops a supplied empty value.
// The concrete scenario does not carry that value or its classification.
func intentOmitted(presentation layout, field string, data any) bool {
	if members, mapping := data.(map[string]any); mapping && len(members) == 0 {
		data = ordered{}
	}
	return omitted(data, presentation.Omit[field])
}

func (v *semanticIntentVisitor) childFrame(frame semanticIntentFrame, presentation layout, field string, data any) (semanticIntentFrame, error) {
	name := modelFieldName(presentation, field)
	path := name
	if frame.path != "" {
		path = frame.path + "." + name
	}
	schema, err := v.model.scopes.w.propertySchema(frame.schema, field)
	if err != nil {
		return semanticIntentFrame{}, fault.New(fault.Operational, "sdl-explicitness-model", nil)
	}
	policy, known := presentation.Scalar[field]
	if !known {
		policy = childPolicy(frame.policy.Values)
		policy.Convert = inheritContainerConvert(frame.policy.Convert, policy.Convert)
	}
	childPointer := frame.pointer + "/additionalProperties"
	if _, declared := object(frame.schema["properties"])[field]; declared {
		childPointer = frame.pointer + "/properties/" + jsonpointer.EscapeToken(field)
	}
	child := semanticIntentFrame{
		data:               data,
		schema:             schema,
		pointer:            childPointer,
		path:               path,
		parentModel:        strings.TrimPrefix(frame.pointer, "#/$defs/"),
		field:              field,
		tokens:             appendPath(frame.tokens, field),
		policy:             policy,
		variableDefinition: frame.variableDefinition || len(frame.tokens) == 0 && field == variablesSection,
		atomic:             frame.atomic,
	}
	return child, nil
}

//nolint:nilnil // Atomic descendants emit no explicitness record; absence is a successful walk.
func (v *semanticIntentVisitor) sequence(frame semanticIntentFrame, data []any) (*ExplicitnessRecord, error) {
	children := make([]ExplicitnessRecord, 0, len(data))
	itemPolicy := childPolicy(frame.policy.Items)
	itemPolicy.Convert = inheritContainerConvert(frame.policy.Convert, itemPolicy.Convert)
	for i, item := range data {
		child := semanticIntentFrame{data: item, schema: object(frame.schema["items"]), pointer: frame.pointer + "/items", path: frame.path + "[" + strconv.Itoa(i) + "]", tokens: appendPath(frame.tokens, strconv.Itoa(i)), policy: itemPolicy, variableDefinition: frame.variableDefinition, atomic: frame.atomic}
		record, err := v.visit(child)
		if err != nil {
			return nil, err
		}
		if record != nil {
			children = append(children, *record)
		}
	}
	if frame.atomic {
		return nil, nil
	}
	return v.container(frame.path, children), nil
}
func (v *semanticIntentVisitor) container(path string, children []ExplicitnessRecord) *ExplicitnessRecord {
	if path == "" {
		return nil
	}
	record := ExplicitnessRecord{Path: path, Classification: exactTerm, Provenance: authorDeclared, Reason: "authored empty structure", Variables: []string{}}
	if len(children) > 0 {
		record.Reason = "derived from child declarations"
	}
	variables := map[string]bool{}
	for _, child := range children {
		if intentRank(child.Classification) < intentRank(record.Classification) {
			record.Classification = child.Classification
		}
		for _, name := range child.Variables {
			variables[name] = true
		}
	}
	for name := range variables {
		record.Variables = append(record.Variables, name)
	}
	slices.Sort(record.Variables)
	v.record(record)
	return &record
}
func intentRank(classification string) int {
	switch classification {
	case openTerm:
		return 0
	case "constrained":
		return 1
	default:
		return 2
	}
}
func (v *semanticIntentVisitor) scalar(frame semanticIntentFrame, rawSchema map[string]any) (*ExplicitnessRecord, error) {
	if frame.atomic {
		return nil, v.atomicScalar(frame, rawSchema)
	}
	record := ExplicitnessRecord{Path: frame.path, Classification: exactTerm, Provenance: authorDeclared, Reason: "authored concrete value", Variables: []string{}}
	if text, ok := frame.data.(string); ok {
		if err := v.scalarText(frame, rawSchema, text, &record); err != nil {
			return nil, err
		}
	}
	v.record(record)
	return &record, nil
}

func (v *semanticIntentVisitor) atomicScalar(frame semanticIntentFrame, rawSchema map[string]any) error {
	text, ok := frame.data.(string)
	if !ok || len(semanticVariableNames(text)) == 0 {
		return nil
	}
	return v.appendPlaceholderReference(frame, rawSchema, text, true)
}

func (v *semanticIntentVisitor) scalarText(frame semanticIntentFrame, rawSchema map[string]any, text string, record *ExplicitnessRecord) error {
	record.Variables = append(record.Variables, semanticVariableNames(text)...)
	if err := v.appendPlaceholderReference(frame, rawSchema, text, len(record.Variables) > 0); err != nil {
		return err
	}
	if len(record.Variables) > 0 {
		record.Classification = "constrained"
		record.Reason = v.variableReason(frame.path, record.Variables)
		return nil
	}
	if slices.Contains(frame.policy.ExplicitnessEnums, text) {
		if text == "unknown" || text == "other" {
			v.sentinels[jsonpointer.FromTokens(frame.tokens)] = true
		}
		record.Classification = openTerm
		record.Reason = "open taxonomy sentinel"
	}
	return nil
}

func (v *semanticIntentVisitor) appendPlaceholderReference(frame semanticIntentFrame, rawSchema map[string]any, text string, hasVariables bool) error {
	ref := semanticString{path: frame.path, value: text, variableDefinition: frame.variableDefinition, atomic: frame.atomic}
	if hasVariables && !frame.variableDefinition {
		accepted, err := v.destinationTypes(frame, rawSchema)
		if err != nil {
			return err
		}
		ref.acceptedTypes = accepted
		ref.typed = true
	}
	v.references = append(v.references, ref)
	return nil
}

func (v *semanticIntentVisitor) record(record ExplicitnessRecord) {
	if _, present := v.records[record.Path]; !present {
		v.paths = append(v.paths, record.Path)
	}
	v.records[record.Path] = record
}
func (v *semanticIntentVisitor) variableReason(path string, names []string) string {
	var parts, missing []string
	for _, name := range names {
		variable, known := v.model.variationVariables[name]
		switch {
		case !known:
			parts = append(parts, name+": undefined")
			missing = append(missing, name)
		case len(variable.Allowed) > 0:
			parts = append(parts, name+": allowed_values")
		default:
			parts = append(parts, name+": type "+variable.Type)
		}
	}
	if len(missing) > 0 {
		v.errors = append(v.errors, fmt.Sprintf("Cannot classify explicitness for '%s': undefined variable(s) %s", path, strings.Join(missing, ", ")))
	}
	return strings.Join(parts, "; ")
}
func intentExactExtension(frame semanticIntentFrame) (bool, error) {
	if frame.pointer != "#/$defs/DnsResourceRecordSet" {
		return false, nil
	}
	// This is the reference's single exact-extension hook. It consumes only
	// the declared DNS type-code field through a closed typed projection.
	var rrset struct {
		TypeCode semanticInteger `json:"type_code"`
	}
	data, err := json.Marshal(frame.data)
	if err != nil || json.Unmarshal(data, &rrset) != nil {
		return false, fault.New(fault.Operational, "sdl-explicitness-model", nil)
	}
	return rrset.TypeCode.integer != nil, nil
}
