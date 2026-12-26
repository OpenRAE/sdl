package release

import (
	"path/filepath"
	"testing"
)

func TestNativeReviewedReleaseProfile(t *testing.T) {
	checkout, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	root, err := openDirectory(checkout)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	profile, err := loadProfile(root)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Repository != "OpenRAE/sdl" || profile.Binary != "raes-mcp" || len(profile.Targets) != 1 {
		t.Errorf("profile=%v", profile)
	}
	want := producer{Issuer: "https://token.actions.githubusercontent.com", Repository: "OpenRAE/sdl", WorkflowRef: "OpenRAE/sdl/.github/workflows/go-release.yml@refs/heads/main"}
	if len(profile.Producers) != 1 || profile.Producers[0] != want {
		t.Errorf("producers=%v", profile.Producers)
	}
}
