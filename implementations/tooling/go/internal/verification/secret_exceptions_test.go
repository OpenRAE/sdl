package verification

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	genericSecretRule = "generic-api-key"
	architectureModel = "implementations/architecture.json"
)

type secretFinding struct {
	File      string `json:"File"`
	StartLine int    `json:"StartLine"`
	RuleID    string `json:"RuleID"`
}

// scanSecrets runs the locked scanner with the repository configuration.
func scanSecrets(t *testing.T, binary string, files map[string]string) map[string]bool {
	t.Helper()
	config, err := filepath.Abs("../../../../../.gitleaks.toml")
	if err != nil {
		t.Fatal(err)
	}
	root, report := t.TempDir(), filepath.Join(t.TempDir(), "report.json")
	for name, content := range files {
		write(t, root, name, content)
	}
	cmd := exec.CommandContext(t.Context(), binary, "dir", "--config", config, "--no-banner", "--redact", // #nosec G204 G702 -- The caller supplies the admitted scanner.
		"--log-level", "error", "--report-format", "json", "--report-path", report, root)
	err = cmd.Run()
	if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("scanner = %v, want findings", err)
	}
	data, err := os.ReadFile(report) // #nosec G304 -- A file of this test.
	if err != nil {
		t.Fatal(err)
	}
	var findings []secretFinding
	if err = json.Unmarshal(data, &findings); err != nil {
		t.Fatal(err)
	}
	observed := map[string]bool{}
	for _, item := range findings {
		name, err := filepath.Rel(root, item.File)
		if err != nil {
			t.Fatal(err)
		}
		observed[fmt.Sprintf("%s:%d %s", filepath.ToSlash(name), item.StartLine, item.RuleID)] = true
	}
	return observed
}

// Each scanner exception admits one public field in one file. The same field
// in another file and another secret in the same file stay findings.
func TestSecretScanExceptionsStayNarrow(t *testing.T) {
	binary := os.Getenv("RAES_GITLEAKS_BINARY")
	if !filepath.IsAbs(binary) {
		t.Skip("requires an explicitly admitted Gitleaks binary")
	}
	checksum := strings.Repeat("0123456789abcdef", 4)
	// These canaries give no access. The source keeps them in parts, so no
	// literal has the shape of a credential.
	generic := strings.Join([]string{"Ab9x", "Q7mR", "4vN2", "kL8p", "W6zT"}, "")
	cloud := strings.Join([]string{"AKIA", "QW7R", "TM3P", "X5NH", "Z2VS"}, "")
	for _, tc := range []struct{ name, path, field string }{
		{"api snapshot", architectureModel, `"existing_api_sha256": "%s"`},
		{"public API record", architectureModel, `"docs/decisions/issue-1825-public-go-api.md": "%s"`},
		{"validator decision", architectureModel, `"docs/decisions/issue-1788-validator-key-decision.md": "%s"`},
		{"API proposal", architectureModel, `"docs/decisions/issue-1796-public-api-proposal.md": "%s"`},
		{"transport proposal", architectureModel, `"docs/decisions/issue-1797-runtime-transport-api-proposal.md": "%s"`},
		{"random stream vector", "contracts/fixtures/random-stream-vectors/vector.json", `"stream_key_hex": "%s"`},
		{"random stream answer", "implementations/go/internal/base/randstream/randstream_test.go", `zeroKey = "%s"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkSecretException(t, binary, tc.path, fmt.Sprintf(tc.field, checksum)+"\n", generic, cloud)
			if tc.path == architectureModel {
				other := strings.NewReplacer("existing", "not_existing", "/issue", "/not-issue").Replace(tc.field)
				if !scanSecrets(t, binary, map[string]string{tc.path: fmt.Sprintf(other, checksum) + "\n"})[tc.path+":1 "+genericSecretRule] {
					t.Error("the scanner does not report a field with a longer name")
				}
			}
		})
	}
}

func checkSecretException(t *testing.T, binary, path, admitted, generic, cloud string) {
	t.Helper()
	others := []string{"other.json", "not-" + path}
	if !strings.HasPrefix(path, "contracts/") { // That exception covers each file of the vector directory.
		others = append(others, path+".bak")
	}
	files := map[string]string{path: admitted + `"api_key": "` + generic + "\"\n" + `"access_id": "` + cloud + "\"\n"}
	want := []string{path + ":2 " + genericSecretRule, path + ":3 aws-access-token"}
	for _, name := range others {
		files[name] = admitted
		want = append(want, name+":1 "+genericSecretRule)
	}
	observed := scanSecrets(t, binary, files)
	if observed[path+":1 "+genericSecretRule] {
		t.Error("the scanner refuses the public field")
	}
	for _, finding := range want {
		if !observed[finding] {
			t.Errorf("the scanner does not report %s: %v", finding, observed)
		}
	}
}

// Gitleaks reads a large file in parts. It ends a part at an empty line, or
// after 25,000 more bytes without one. An empty line before each public digest
// keeps the full field in one part, so the exact scanner exception matches it.
func TestPublicDigestsStayInOneScannerPart(t *testing.T) {
	const lookahead = 25_000
	model, err := os.ReadFile("../../../../architecture.json")
	if err != nil {
		t.Fatal(err)
	}
	fields := regexp.MustCompile(`"[^"\n]*(?:api|key)[^"\n]*": "[0-9a-f]{64}"`).FindAllIndex(model, -1)
	if len(fields) == 0 {
		t.Fatal("the architecture model has no public digest")
	}
	for _, field := range fields {
		if !bytes.Contains(model[max(0, field[1]-lookahead):field[0]], []byte("\n\n")) {
			t.Errorf("line %d: add an empty line before this section of the architecture model",
				bytes.Count(model[:field[0]], []byte("\n"))+1)
		}
	}
}
