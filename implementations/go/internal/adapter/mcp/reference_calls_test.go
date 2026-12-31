package mcp

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v3"
)

// recordedRelease is the release of the recorded reference server.
const recordedRelease = "0.15.0"

// referenceCall is one tool call that the retained reference server recorded.
type referenceCall struct {
	Case      string          `json:"case"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Result    referenceResult `json:"result"`
}

type referenceResult struct {
	IsError bool `json:"is_error"`
	Content []struct {
		Text any `json:"text"`
	} `json:"content"`
}

func referenceCalls(t *testing.T) []referenceCall {
	t.Helper()
	file, err := os.Open("testdata/reference-calls.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	stream, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var calls []referenceCall
	if err := json.NewDecoder(stream).Decode(&calls); err != nil {
		t.Fatal(err)
	}
	return calls
}

// TestToolsReturnTheRecordedResults compares each tool with the recorded
// results of the reference server, which include its completions and references
// at chosen cursors. The record keeps the machine-readable values and no
// diagnostic wording.
func TestToolsReturnTheRecordedResults(t *testing.T) {
	t.Parallel()
	s, err := New(Options{Release: recordedRelease})
	if err != nil {
		t.Fatal(err)
	}
	called := map[string]bool{}
	for _, call := range referenceCalls(t) {
		called[call.Tool] = true
		t.Run(call.Case, func(t *testing.T) {
			t.Parallel()
			got := s.Call(t.Context(), call.Tool, call.Arguments)
			if got.IsError != call.Result.IsError {
				t.Fatalf("Call() error flag = %v, want %v: %s", got.IsError, call.Result.IsError, got.Text)
			}
			if got.IsError {
				return
			}
			if diff := cmp.Diff(call.Result.Content[0].Text, recordedText(got.Text)); diff != "" {
				t.Errorf("Call() result (-recorded +got):\n%s", diff)
			}
		})
	}
	for name := range handlers() {
		if !called[name] {
			t.Errorf("tool %s has no recorded call", name)
		}
	}
}

// recordedText projects a tool text as the recorder did. JSON text keeps its
// machine values, YAML text keeps a mapping or sequence, and prose has none.
func recordedText(text string) any {
	var document any
	if json.Unmarshal([]byte(text), &document) == nil {
		return withoutWording(document, false)
	}
	if yaml.Unmarshal([]byte(text), &document) != nil {
		return nil
	}
	switch document.(type) {
	case map[string]any, []any:
		raw, err := json.Marshal(document)
		if err != nil {
			return err
		}
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		return value
	}
	return nil
}

func withoutWording(value any, diagnostic bool) any {
	switch value := value.(type) {
	case []any:
		for i, item := range value {
			value[i] = withoutWording(item, diagnostic)
		}
	case map[string]any:
		for key, item := range value {
			switch key {
			case "message", "detail", "msg":
				if diagnostic {
					delete(value, key)
					continue
				}
			case "payload":
				continue
			}
			value[key] = withoutWording(item, key == "diagnostics" || key == "source_diagnostics" || key == "advisories")
		}
	}
	return value
}

// TestPlanExactMCPResponseParity checks exact raw MCP response text,
// diagnostic wording, and IsError parity for sdl_plan against pre-change
// baseline responses (not normalized JSON).
func TestPlanExactMCPResponseParity(t *testing.T) {
	t.Parallel()
	s, err := New(Options{Release: recordedRelease})
	if err != nil {
		t.Fatal(err)
	}

	t.Run("valid scenario matches exact baseline JSON text and IsError", func(t *testing.T) {
		t.Parallel()
		args, err := json.Marshal(map[string]any{
			"sdl_content":     "name: flow\nnodes:\n  sw:\n    type: switch\n",
			"parameters_json": "{}",
		})
		if err != nil {
			t.Fatal(err)
		}
		got := s.Call(t.Context(), "sdl_plan", args)
		const expectedValid = `{
  "claim_boundary": "This is a reference-manifest dry run. It supports capability and planning claims, not claims that a live range actually ran.",
  "diagnostics": [],
  "manifest": {
    "backend": "stub",
    "supported_contract_versions": [
      "artifact-requirement-v1",
      "backend-manifest-v2",
      "evaluation-history-event-stream-v1",
      "evaluation-plan-v1",
      "evaluation-result-envelope-v1",
      "experiment-capture-spec-v1",
      "experiment-derived-measure-v1",
      "experiment-evidence-record-v1",
      "experiment-run-v1",
      "operation-receipt-v1",
      "operation-status-v1",
      "orchestration-plan-v1",
      "participant-behavior-history-event-stream-v1",
      "participant-control-evaluation-v1",
      "participant-control-evaluation-v2",
      "participant-control-occurrence-v1",
      "participant-control-selection-v1",
      "participant-control-selection-v2",
      "participant-crossing-occurrence-v1",
      "participant-episode-history-event-stream-v1",
      "participant-episode-state-envelope-v1",
      "participant-execution-binding-v1",
      "participant-execution-control-v1",
      "participant-execution-service-state-v1",
      "participant-flow-control-relation-v1",
      "participant-joint-action-record-v1",
      "participant-lifecycle-event-v1",
      "participant-observation-envelope-v1",
      "participant-outcome-report-v1",
      "participant-resource-budget-event-v1",
      "participant-resource-budget-policy-v1",
      "participant-resource-budget-state-v1",
      "participant-resource-pool-capacity-v1",
      "participant-shared-state-record-v1",
      "participant-time-management-context-v1",
      "proposition-truth-result-v1",
      "provisioning-plan-v1",
      "runtime-snapshot-v1",
      "trial-cleanup-plan-v1",
      "trial-cleanup-receipt-v1",
      "whole-file-v1",
      "workflow-history-event-stream-v1",
      "workflow-result-envelope-v1",
      "workflow-step-dispatch-v1",
      "workflow-step-response-v1"
    ],
    "version": "0.15.0"
  },
  "plan": {
    "diagnostic_count": 0,
    "is_valid": true,
    "operations": {
      "evaluation": {},
      "orchestration": {},
      "provisioning": {
        "create": 1
      }
    },
    "resources": {
      "evaluation": 0,
      "orchestration": 0,
      "provisioning": 1
    },
    "startup_order": {
      "evaluation": [],
      "orchestration": []
    }
  },
  "scenario": {
    "instantiation": {
      "binding_count": 0,
      "import_count": 0,
      "profile": null
    },
    "name": "flow"
  },
  "stages": [
    {
      "detail": "ok",
      "stage": "parse",
      "status": "ok"
    },
    {
      "detail": "ok",
      "stage": "semantic_validation",
      "status": "ok"
    },
    {
      "detail": "ok",
      "stage": "instantiation",
      "status": "ok"
    },
    {
      "detail": "ok",
      "stage": "compilation",
      "status": "ok"
    },
    {
      "detail": "ok",
      "stage": "planning",
      "status": "ok"
    }
  ],
  "status": "planned"
}`
		if got.IsError {
			t.Fatalf("sdl_plan valid IsError = true, want false: %s", got.Text)
		}
		if diff := cmp.Diff(expectedValid, got.Text); diff != "" {
			t.Fatalf("sdl_plan valid raw response mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("parse refusal matches exact baseline text and IsError without input leakage", func(t *testing.T) {
		t.Parallel()
		const marker = "do-not-disclose-42"
		args, err := json.Marshal(map[string]any{
			"sdl_content":     "name: [" + marker + "\n",
			"parameters_json": "{}",
		})
		if err != nil {
			t.Fatal(err)
		}
		got := s.Call(t.Context(), "sdl_plan", args)
		const expectedRefusal = `{
  "diagnostics": [
    {
      "code": "sdl.parse",
      "path": "",
      "range": {
        "end": {
          "column": 1,
          "line": 2
        },
        "start": {
          "column": 1,
          "line": 2
        }
      },
      "severity": "error",
      "stage": "parse"
    }
  ],
  "stage": "parse",
  "status": "invalid"
}`
		if got.IsError {
			t.Fatalf("sdl_plan parse refusal IsError = true, want false: %s", got.Text)
		}
		if diff := cmp.Diff(expectedRefusal, got.Text); diff != "" {
			t.Fatalf("sdl_plan parse refusal raw response mismatch (-want +got):\n%s", diff)
		}
		if strings.Contains(got.Text, marker) {
			t.Fatalf("sdl_plan parse refusal leaked input marker: %q", got.Text)
		}
	})
}
