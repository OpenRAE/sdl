package admission_test

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestEditionContracts(t *testing.T) {
	v, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	const validDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	const authoredDigest = `{"algorithm":"sha256","profile":"raes-sdl-semantic/v2","value":"` + validDigest + `"}`
	const instScenario = `{"edition":"raes-progressive-semantics/v2","name":"ed-contract","instantiation_provenance":{"authored_digest":` + authoredDigest + `}}`
	cases := []struct {
		contract string
		body     string
	}{
		{"sdl-authoring-input-v1", `{"edition":"raes-progressive-semantics/v2","name":"ed-contract"}`},
		{"instantiated-scenario-v1", instScenario},
		{"instantiated-scenario-snapshot-v1", `{"profile":"raes-sdl-instantiated-snapshot/v2","scenario":` + instScenario + `}`},
		{"instantiated-scenario-snapshot-v2", `{"profile":"raes-sdl-instantiated-snapshot/v3","scenario":` + instScenario + `}`},
	}
	for _, tc := range cases {
		t.Run(tc.contract, func(t *testing.T) {
			data := []byte(tc.body)
			if err := v.CheckPortable(tc.contract, data, ingress.Limits{MaxBytes: len(data), MaxDepth: 32}); err != nil {
				t.Fatalf("CheckPortable(%s, valid edition) failed: %v", tc.contract, err)
			}
		})
	}
}

func TestEditionContractRefusals(t *testing.T) {
	v, err := admission.New()
	if err != nil {
		t.Fatal(err)
	}
	const validDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	const authoredDigest = `{"algorithm":"sha256","profile":"raes-sdl-semantic/v2","value":"` + validDigest + `"}`
	cases := []struct {
		name     string
		contract string
		body     string
	}{
		{"authoring unknown edition", "sdl-authoring-input-v1", `{"edition":"unknown/v1","name":"ed-bad"}`},
		{"authoring non-string edition", "sdl-authoring-input-v1", `{"edition":123,"name":"ed-bad"}`},
		{"authoring simultaneous selectors", "sdl-authoring-input-v1", `{"edition":"raes-progressive-semantics/v2","semantic_revision":"raes-progressive-semantics/v2","name":"ed-both"}`},
		{"instantiated unknown edition", "instantiated-scenario-v1", `{"edition":"unknown/v1","name":"ed-bad","instantiation_provenance":{"authored_digest":` + authoredDigest + `}}`},
		{"instantiated simultaneous selectors", "instantiated-scenario-v1", `{"edition":"raes-progressive-semantics/v2","semantic_revision":"raes-progressive-semantics/v2","name":"ed-both","instantiation_provenance":{"authored_digest":` + authoredDigest + `}}`},
		{"snapshot-v2 unknown edition", "instantiated-scenario-snapshot-v2", `{"profile":"raes-sdl-instantiated-snapshot/v3","scenario":{"edition":"unknown/v1","name":"ed-bad","instantiation_provenance":{"authored_digest":` + authoredDigest + `}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.body)
			if err := v.CheckPortable(tc.contract, data, ingress.Limits{MaxBytes: len(data), MaxDepth: 32}); err == nil {
				t.Fatalf("CheckPortable(%s) succeeded, want refusal", tc.name)
			}
		})
	}
}
