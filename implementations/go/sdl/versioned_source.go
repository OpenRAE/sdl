package sdl

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

const (
	// CurrentSemanticRevision is the only semantic revision that this language reads.
	CurrentSemanticRevision = "raes-progressive-semantics/v2"
	// VersionedSourceProfile names the canonical identity of a versioned source.
	VersionedSourceProfile = "raes-versioned-sdl/v1"

	versionedContract                = "sdl-authoring-input-v1"
	versionedSourceFault             = "sdl-versioned-source"
	semanticRevisionUnsupportedFault = "sdl-semantic-revision-unsupported"
	editionField                     = "edition"
	semanticRevisionField            = "semantic_revision"
)

// RevisionSelection is the provenance that a caller holds for a source. An
// empty field means that the caller supplies no value. Source without a carried
// revision needs both fields.
type RevisionSelection struct {
	SemanticRevision string
	SourceDigest     string
}

// VersionedSource joins an exact source with its selected interpretation.
type VersionedSource struct {
	SemanticRevision string
	SourceDigest     string
	ContractID       string
	Scenario         Scenario
}

// FormattedSource holds formatted source and its new provenance.
type FormattedSource struct {
	Content          []byte
	SemanticRevision string
	SourceDigest     string
}

// ReadVersionedSource admits source under the current semantic revision. It
// refuses older and unknown revisions. Use Migrate for an older source.
func ReadVersionedSource(content []byte, selection RevisionSelection, limits Limits) (VersionedSource, error) {
	options := DefaultParseOptions()
	options.Limits = limits
	if err := options.Validate(); err != nil {
		return VersionedSource{}, err
	}
	decoderOptions := source.DefaultOptions()
	decoderOptions.Limits = nativeLimits(limits)
	decoderOptions.RequireMapping = true
	decoded, err := source.Decode(content, decoderOptions)
	if err != nil {
		return VersionedSource{}, publicSourceError(err)
	}
	fields, _ := decoded.Value().(map[string]any)
	identity := digest.SHA256(content)
	carried, carriedPresent, err := carriedVersionSelector(fields)
	if err != nil {
		return VersionedSource{}, err
	}
	if err = checkRevisionSelection(carried, carriedPresent, selection, identity); err != nil {
		return VersionedSource{}, err
	}
	if !carriedPresent {
		if content, err = carryRevision(content, options); err != nil {
			return VersionedSource{}, err
		}
	}
	scenario, err := Parse(content, options)
	if err != nil {
		return VersionedSource{}, err
	}
	return VersionedSource{SemanticRevision: CurrentSemanticRevision, SourceDigest: identity, ContractID: versionedContract, Scenario: scenario}, nil
}

func carriedVersionSelector(fields map[string]any) (any, bool, error) {
	editionVal, hasEdition := fields[editionField]
	revVal, hasRev := fields[semanticRevisionField]
	if hasEdition && hasRev {
		return nil, true, fault.New(fault.InvalidInput, semanticRevisionUnsupportedFault, nil)
	}
	if hasEdition {
		return editionVal, true, nil
	}
	if hasRev {
		return revVal, true, nil
	}
	return nil, false, nil
}

func checkRevisionSelection(carried any, carriedPresent bool, selection RevisionSelection, identity string) error {
	selected := carried
	switch {
	case !carriedPresent:
		selected = selection.SemanticRevision
	case carried != CurrentSemanticRevision:
		return fault.New(fault.InvalidInput, semanticRevisionUnsupportedFault, nil)
	case selection.SemanticRevision != "" && carried != selection.SemanticRevision:
		return fault.New(fault.InvalidInput, "sdl-semantic-revision-disagreement", nil)
	}
	if selected != CurrentSemanticRevision {
		return fault.New(fault.InvalidInput, semanticRevisionUnsupportedFault, nil)
	}
	if selection.SourceDigest == "" {
		if !carriedPresent {
			return fault.New(fault.InvalidInput, "sdl-source-digest-missing", nil)
		}
		return nil
	}
	if selection.SourceDigest != identity {
		return fault.New(fault.InvalidInput, "sdl-source-digest-mismatch", nil)
	}
	return nil
}

// carryRevision returns the authored fields of content with the current revision.
func carryRevision(content []byte, options ParseOptions) ([]byte, error) {
	authored, err := AuthoredScenario(content, options)
	if err != nil {
		return nil, err
	}
	fields, err := authoredFields(authored)
	if err != nil {
		return nil, err
	}
	fields[semanticRevisionField] = json.RawMessage(`"` + CurrentSemanticRevision + `"`)
	carried, err := json.Marshal(fields)
	if err != nil {
		return nil, fault.New(fault.Operational, versionedSourceFault, nil)
	}
	return carried, nil
}

func authoredFields(scenario Scenario) (map[string]json.RawMessage, error) {
	owned, err := nativeScenario(scenario)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(owned.document.JSON(), &fields); err != nil {
		return nil, fault.New(fault.Operational, versionedSourceFault, nil)
	}
	return fields, nil
}

// CanonicalBytes returns the RFC 8785 identity of the selected interpretation.
// This identity stays separate from the source digest.
func (document VersionedSource) CanonicalBytes() ([]byte, error) {
	payload, err := authoredFields(document.Scenario)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(map[string]any{
		"profile": VersionedSourceProfile, semanticRevisionField: document.SemanticRevision,
		"contract_id": document.ContractID, "payload": payload,
	})
	if err != nil {
		return nil, fault.New(fault.Operational, versionedSourceFault, nil)
	}
	canonical, err := canonjson.JCS(encoded)
	if err != nil {
		return nil, fault.New(fault.InvalidInput, "sdl-canonical-domain", nil)
	}
	return canonical, nil
}

// FormatVersionedSource formats content within its selected revision and binds
// a new source digest. It reads the formatted source again before it returns.
func FormatVersionedSource(content []byte, selection RevisionSelection, limits Limits) (FormattedSource, error) {
	document, err := ReadVersionedSource(content, selection, limits)
	if err != nil {
		return FormattedSource{}, err
	}
	formatted, err := RenderSource(context.Background(), document.Scenario)
	if err != nil {
		return FormattedSource{}, err
	}
	result := FormattedSource{Content: formatted, SemanticRevision: document.SemanticRevision, SourceDigest: digest.SHA256(formatted)}
	rebound := RevisionSelection{SemanticRevision: result.SemanticRevision, SourceDigest: result.SourceDigest}
	if _, err = ReadVersionedSource(formatted, rebound, limits); err != nil {
		return FormattedSource{}, err
	}
	return result, nil
}
