package pipeline

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const validScenario = "name: flow\nnodes:\n  sw:\n    type: switch\n"

func TestRunStopsAtTheRequestedPhase(t *testing.T) {
	manifest, err := stub.ManifestWithVersion(stub.DefaultOptions(), "12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for _, through := range []Phase{Parse, SemanticValidation, Instantiation, Compilation, Planning} {
		t.Run(through.String(), func(t *testing.T) {
			result, err := Run(t.Context(), Request{Source: []byte(validScenario), MigrationPolicy: sdl.RejectMigration, Through: through, Manifest: manifest})
			if err != nil {
				t.Fatalf("Run(%v) error = %v", through, err)
			}
			if got := result.Completed[len(result.Completed)-1]; got != through {
				t.Errorf("Run(%v) last completed phase = %v, want %v", through, got, through)
			}
			if slices.ContainsFunc(result.Completed, func(p Phase) bool { return p > through }) {
				t.Errorf("Run(%v) completed %v, want no phase after %v", through, result.Completed, through)
			}
		})
	}
}

func TestRunRefusesAnInvalidRequest(t *testing.T) {
	for _, request := range []Request{
		{Source: []byte(validScenario), MigrationPolicy: sdl.RejectMigration},
		{Source: []byte(validScenario), MigrationPolicy: sdl.RejectMigration, Through: Planning + 1},
		{Source: []byte(validScenario), Through: Parse},
	} {
		_, err := Run(t.Context(), request)
		var failure *Error
		if !errors.As(err, &failure) || failure.Class != Internal {
			t.Errorf("Run(%+v) error = %v, want an internal failure", request, err)
		}
	}
}

func TestRunClassifiesInvalidSourceAtParse(t *testing.T) {
	_, err := Run(t.Context(), Request{Source: []byte("name: [unclosed\n"), MigrationPolicy: sdl.RejectMigration, Through: SemanticValidation})
	var failure *Error
	if !errors.As(err, &failure) || failure.Phase != Parse || failure.Class != Invalid || len(failure.Source) == 0 {
		t.Fatalf("Run() error = %#v, want an invalid parse failure with source findings", err)
	}
}

func TestRunHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Run(ctx, Request{Source: []byte(validScenario), MigrationPolicy: sdl.RejectMigration, Through: Parse})
	var failure *Error
	if !errors.As(err, &failure) || failure.Class != Operational {
		t.Fatalf("Run(canceled) error = %v, want an operational failure", err)
	}
}

func TestClassifyKeepsUnexpectedErrorsInternal(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want Class
	}{
		{"foreign", errors.New("unexpected"), Internal},
		{"invalid input", fault.New(fault.InvalidInput, "sdl-model-invalid", nil), Invalid},
		{"operational", fault.New(fault.Operational, "sdl-source-read", nil), Operational},
	}
	for _, tt := range tests {
		if got := Classify(Compilation, tt.err); got.Class != tt.want || got.Phase != Compilation {
			t.Errorf("Classify(%s) = %v at %v, want %v at compilation", tt.name, got.Class, got.Phase, tt.want)
		}
	}
	first := Classify(Planning, errors.New("x"))
	if again := Classify(Parse, first); again != first {
		t.Errorf("Classify(*Error) = %p, want the same failure %p", again, first)
	}
}

func TestPhaseNames(t *testing.T) {
	want := map[Phase]string{0: "unknown", Parse: "parse", SemanticValidation: "semantic_validation", Instantiation: "instantiation", Compilation: "compilation", Planning: "planning", Planning + 1: "unknown"}
	for phase, name := range want {
		if got := phase.String(); got != name {
			t.Errorf("Phase(%d).String() = %q, want %q", phase, got, name)
		}
	}
}

func TestPlanAuthoredUsesSharedPhases(t *testing.T) {
	manifest, err := stub.ManifestWithVersion(stub.DefaultOptions(), "12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	result, err := PlanAuthored(func() (sdl.Scenario, error) {
		calls++
		return sdl.ParseWithContext(t.Context(), []byte(validScenario), sdl.DefaultParseOptions())
	}, manifest)
	if err != nil {
		t.Fatalf("PlanAuthored() error = %v", err)
	}
	if calls != 1 {
		t.Fatalf("parser called %d times, want 1", calls)
	}
	wantPhases := []Phase{Parse, SemanticValidation, Compilation, Planning}
	if !slices.Equal(result.Completed, wantPhases) {
		t.Fatalf("Completed = %v, want %v", result.Completed, wantPhases)
	}
	if result.Scenario == nil || result.Compilation == nil || !result.Plan.Plan.Valid() {
		t.Fatalf("unexpected PlanAuthored result: scenario=%v compilation=%v valid=%v", result.Scenario != nil, result.Compilation != nil, result.Plan.Plan.Valid())
	}
}

func TestPlanAuthoredPreservesOwnerErrors(t *testing.T) {
	manifest, err := stub.ManifestWithVersion(stub.DefaultOptions(), "12.0.0")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("nil parser returns error without panic", func(t *testing.T) {
		if _, err := PlanAuthored(nil, manifest); err == nil {
			t.Fatal("PlanAuthored(nil, manifest) error = nil, want non-nil")
		}
	})

	t.Run("parse owner error is returned directly", func(t *testing.T) {
		sentinel := errors.New("owner parse failure")
		result, err := PlanAuthored(func() (sdl.Scenario, error) {
			return nil, sentinel
		}, manifest)
		if !errors.Is(err, sentinel) || err != sentinel {
			t.Fatalf("PlanAuthored() error = %v, want exact sentinel", err)
		}
		var pipeErr *Error
		if errors.As(err, &pipeErr) {
			t.Fatalf("PlanAuthored() wrapped owner error as *pipeline.Error: %v", err)
		}
		if len(result.Completed) != 0 {
			t.Fatalf("Completed = %v, want empty", result.Completed)
		}
	})

	t.Run("compilation owner error preserves completed phases", func(t *testing.T) {
		result, err := PlanAuthored(func() (sdl.Scenario, error) {
			return nil, nil
		}, manifest)
		if err == nil {
			t.Fatal("PlanAuthored() with nil scenario succeeded, want compilation error")
		}
		var pipeErr *Error
		if errors.As(err, &pipeErr) {
			t.Fatalf("PlanAuthored() wrapped compilation error as *pipeline.Error: %v", err)
		}
		if !slices.Equal(result.Completed, []Phase{Parse, SemanticValidation}) {
			t.Fatalf("Completed = %v, want [parse semantic_validation]", result.Completed)
		}
	})

	t.Run("invalid manifest error preserves completed phases", func(t *testing.T) {
		result, err := PlanAuthored(func() (sdl.Scenario, error) {
			return sdl.ParseWithContext(t.Context(), []byte(validScenario), sdl.DefaultParseOptions())
		}, binding.BackendManifestV2{})
		if err == nil {
			t.Fatal("PlanAuthored() with empty manifest succeeded, want planning error")
		}
		var pipeErr *Error
		if errors.As(err, &pipeErr) {
			t.Fatalf("PlanAuthored() wrapped planning error as *pipeline.Error: %v", err)
		}
		if !slices.Equal(result.Completed, []Phase{Parse, SemanticValidation, Compilation}) {
			t.Fatalf("Completed = %v, want [parse semantic_validation compilation]", result.Completed)
		}
	})
}
