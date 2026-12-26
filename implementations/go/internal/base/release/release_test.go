package release_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/base/release"
)

// TestVersionMatchesTheReleaseManifest keeps the Go version on the release
// that Release Please records. The record is empty until the first Go release.
func TestVersionMatchesTheReleaseManifest(t *testing.T) {
	raw, err := os.ReadFile("../../../../../.release-please-manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var releases map[string]string
	if err = json.Unmarshal(raw, &releases); err != nil {
		t.Fatal(err)
	}
	recorded, released := releases["."]
	if got := release.Version(); released && got != recorded {
		t.Fatalf("Version() = %q, release manifest = %q", got, recorded)
	}
	if !released && len(releases) != 0 {
		t.Fatalf("release manifest has no root package: %v", releases)
	}
}
