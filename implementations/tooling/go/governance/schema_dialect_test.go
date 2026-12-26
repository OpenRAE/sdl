package governance

import (
	"strconv"
	"testing"
)

func dialectOf(t *testing.T, dialect string) string {
	t.Helper()
	value, err := decodeJSON([]byte(`{"$schema":`+strconv.Quote(dialect)+`}`), 1024, true)
	if err != nil {
		t.Fatal(err)
	}
	return candidateDialect(value, false)
}

func TestCandidateDialectKeepsOnlyKnownIdentifiers(t *testing.T) {
	for _, dialect := range []string{"http://json-schema.org/draft-07/schema#", "https://json-schema.org/draft/2020-12/schema"} {
		if got := dialectOf(t, dialect); got != dialect {
			t.Errorf("candidateDialect(%s) = %s", dialect, got)
		}
	}
	for _, dialect := range []string{"", "ftp://json-schema.org/draft-07/schema", "json-schema.org/draft-07/schema", "https://example.test/draft-07/schema", "https://json-schema.org/draft-07/schema/x"} {
		if got := dialectOf(t, dialect); got != defaultMetaschema {
			t.Errorf("candidateDialect(%q) = %s, want the default", dialect, got)
		}
	}
}
