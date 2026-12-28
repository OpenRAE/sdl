package authoring

const (
	editionField          = "edition"
	semanticRevisionField = "semantic_revision"
)

type semanticEdition string

const editionProgressiveV2 semanticEdition = progressiveRevision

type selectorKind uint8

const (
	selectorNone selectorKind = iota
	selectorEdition
	selectorSemanticRevision
)

type editionSelection struct {
	kind    selectorKind
	edition semanticEdition
}

func admitSelectedEdition(hasEdition bool, editionVal any, hasRev bool, revVal any) (editionSelection, error) {
	if hasEdition && hasRev {
		return editionSelection{}, invalid()
	}
	if hasEdition {
		if editionVal != progressiveRevision {
			return editionSelection{}, invalid()
		}
		return editionSelection{kind: selectorEdition, edition: editionProgressiveV2}, nil
	}
	if hasRev {
		if revVal != progressiveRevision {
			return editionSelection{}, invalid()
		}
		return editionSelection{kind: selectorSemanticRevision, edition: editionProgressiveV2}, nil
	}
	return editionSelection{kind: selectorNone, edition: editionProgressiveV2}, nil
}

// selectEdition validates source-level language edition selection before
// normalization or default insertion. It rejects simultaneous selectors,
// explicit null values, non-strings, and unsupported editions.
func selectEdition(raw map[string]any) (editionSelection, error) {
	editionVal, hasEdition := raw[editionField]
	revVal, hasRev := raw[semanticRevisionField]
	return admitSelectedEdition(hasEdition, editionVal, hasRev, revVal)
}

// selectMigratedEdition validates language edition selection across both raw
// and key-normalized source maps (for MigrationPolicy "accept"). It rejects
// simultaneous selectors (even if one is null), rejects any null or unknown
// edition (canonical or migrated), and rejects canonical semantic_revision:
// null, while preserving the pinned legacy alias compatibility for migrated
// Semantic-Revision: null when no edition is present.
func selectMigratedEdition(raw, normalized map[string]any) (editionSelection, error) {
	editionVal, hasEdition := normalized[editionField]
	revVal, hasRev := normalized[semanticRevisionField]
	if !hasEdition && hasRev && revVal == nil {
		if _, rawHasRev := raw[semanticRevisionField]; !rawHasRev {
			return editionSelection{kind: selectorNone, edition: editionProgressiveV2}, nil
		}
	}
	return admitSelectedEdition(hasEdition, editionVal, hasRev, revVal)
}

// selectConcreteEdition validates language edition selection on concrete JSON
// payloads (such as instantiated scenarios and snapshots), where schema-null
// absence may appear alongside omitted keys, while rejecting simultaneous
// non-null selectors and unsupported values.
func selectConcreteEdition(payload map[string]any) (editionSelection, error) {
	editionVal, hasEdition := payload[editionField]
	revVal, hasRev := payload[semanticRevisionField]
	return admitSelectedEdition(hasEdition && editionVal != nil, editionVal, hasRev && revVal != nil, revVal)
}

func sameConcreteEdition(parent, child map[string]any) bool {
	parentSel, parentErr := selectConcreteEdition(parent)
	childSel, childErr := selectConcreteEdition(child)
	return parentErr == nil && childErr == nil && parentSel == childSel
}
