package parity

import (
	"os"
	"strings"
)

// A conformance report names the digest of each published schema. The recorded
// reports name the digests of the schemas at the time of the recording.
func namesSchemaDigests(c Case) bool {
	return strings.HasPrefix(c.Key(), "cli "+commandConformance+" ")
}

// amendedSchemas maps each recorded digest of a schema that later changed to
// the digest of the current schema.
func amendedSchemas() (map[string]string, error) {
	var digests map[string]string
	err := decodeFile(os.DirFS("."), "amended-schemas.json", &digests)
	return digests, err
}
