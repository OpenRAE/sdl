package behavior

import (
	"encoding/json"
	"testing"
)

const contract, boundary = contractPrefix + "query", boundaryPrefix + "query"

func attempt() Record {
	return Record{Type: attempted, Timestamp: "t", Participant: "p", Episode: "e", Instance: "a", Action: new(contract), Actor: new("agent")}
}

func transition() Record {
	return Record{Type: transitioned, Timestamp: "t", Participant: "p", Episode: "e", Instance: "a", Action: new(contract), Transition: new("query"), Digest: new("state")}
}

func observation() Record {
	return Record{
		Type: observed, Timestamp: "t", Participant: "p", Episode: "e", Instance: "a", Action: new(contract), Boundary: new(boundary), Status: new(terminal), Digest: new("state"),
		Result: &Result{
			Status: "succeeded", Participant: "p", Episode: "e", Instance: "a", Action: contract, Point: "a:after",
			Preconditions: []Precondition{{ID: "ready", Status: "satisfied", Participant: "p", Episode: "e", Action: contract, Point: "a:before"}},
			Effects:       []Effect{{ID: "answer", Class: "intended_effect", Description: "answer", EvidenceRefs: []string{"evidence"}}},
		},
	}
}

func TestRecordRules(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		record Record
		change func(*Record)
		want   bool
	}{
		"attempt":                     {attempt(), func(*Record) {}, true},
		"transition":                  {transition(), func(*Record) {}, true},
		"observation":                 {observation(), func(*Record) {}, true},
		"record without contract":     {observation(), func(r *Record) { r.Action = nil }, true},
		"no instance":                 {attempt(), func(r *Record) { r.Instance = "" }, false},
		"other contract form":         {attempt(), func(r *Record) { r.Action = new("query") }, false},
		"attempt without actor":       {attempt(), func(r *Record) { r.Actor = nil }, false},
		"attempt with result":         {attempt(), func(r *Record) { r.Result = observation().Result }, false},
		"attempt with status":         {attempt(), func(r *Record) { r.Status = new(terminal) }, false},
		"transition without digest":   {transition(), func(r *Record) { r.Digest = nil }, false},
		"transition with result":      {transition(), func(r *Record) { r.Result = observation().Result }, false},
		"observation without status":  {observation(), func(r *Record) { r.Status = nil }, false},
		"observation without digest":  {observation(), func(r *Record) { r.Digest = nil }, false},
		"observation of other bounds": {observation(), func(r *Record) { r.Boundary = new("query") }, false},
		"result of other participant": {observation(), func(r *Record) { r.Participant = "q" }, false},
		"result of other contract":    {observation(), func(r *Record) { r.Action = new(contract + "2") }, false},
		"unknown type":                {attempt(), func(r *Record) { r.Type = "other" }, false},
	} {
		c.change(&c.record)
		if got := c.record.Valid(); got != c.want {
			t.Errorf("%s: valid = %v, want %v", name, got, c.want)
		}
	}
}

func TestResultRules(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*Result)
		want   bool
	}{
		"succeeded":             {func(*Result) {}, true},
		"distinct measurements": {func(r *Result) { r.ResourceMeasurements = []Measurement{{"a"}, {"b"}} }, true},
		"failed":                {func(r *Result) { r.Status, r.Failure, r.Effects = "failed", new("target"), nil }, true},
		"blocked": {func(r *Result) {
			r.Status, r.Failure, r.Preconditions[0].Status = "rejected", new("target"), "unsatisfied"
		}, true},
		"point of other action":     {func(r *Result) { r.Point = "b:after" }, false},
		"no precondition":           {func(r *Result) { r.Preconditions = nil }, false},
		"precondition participant":  {func(r *Result) { r.Preconditions[0].Participant = "q" }, false},
		"precondition episode":      {func(r *Result) { r.Preconditions[0].Episode = "f" }, false},
		"precondition contract":     {func(r *Result) { r.Preconditions[0].Action = contract + "2" }, false},
		"precondition point":        {func(r *Result) { r.Preconditions[0].Point = "b:before" }, false},
		"repeated precondition":     {func(r *Result) { r.Preconditions = append(r.Preconditions, r.Preconditions[0]) }, false},
		"unsatisfied success":       {func(r *Result) { r.Preconditions[0].Status = "unsatisfied" }, false},
		"no effect record":          {func(r *Result) { r.Effects = nil }, false},
		"repeated effect":           {func(r *Result) { r.Effects = append(r.Effects, r.Effects[0]) }, false},
		"effect without reference":  {func(r *Result) { r.Effects[0].EvidenceRefs = nil }, false},
		"effect without text":       {func(r *Result) { r.Effects[0].Description = "" }, false},
		"repeated reference":        {func(r *Result) { r.EvidenceRefs = []string{"x", "x"} }, false},
		"repeated measurement":      {func(r *Result) { r.ResourceMeasurements = []Measurement{{"a"}, {"a"}} }, false},
		"measurement without state": {func(r *Result) { r.ResourceMeasurements = []Measurement{{""}} }, false},
		"success with failure":      {func(r *Result) { r.Failure = new("target") }, false},
		"failure without class":     {func(r *Result) { r.Status = "failed" }, false},
		"accepted at the end":       {func(r *Result) { r.Status = accepted }, false},
	} {
		record := observation()
		c.change(record.Result)
		if got := record.Valid(); got != c.want {
			t.Errorf("%s: valid = %v, want %v", name, got, c.want)
		}
	}
}

func TestActionRules(t *testing.T) {
	t.Parallel()
	orphan, other := observation(), transition()
	orphan.Status, other.Digest = new(orphaned), new("other")
	for name, c := range map[string]struct {
		records              []Record
		valid                bool
		conflict, unfinished bool
	}{
		"completed":            {[]Record{attempt(), transition(), observation()}, true, false, false},
		"orphaned":             {[]Record{attempt(), orphan}, true, false, false},
		"unfinished":           {[]Record{attempt()}, false, false, true},
		"changed state":        {[]Record{attempt(), transition()}, false, false, true},
		"no attempt":           {[]Record{transition(), observation()}, false, false, false},
		"no transition":        {[]Record{attempt(), observation()}, false, false, false},
		"two attempts":         {[]Record{attempt(), attempt()}, false, true, false},
		"two transitions":      {[]Record{attempt(), transition(), transition()}, false, true, false},
		"two observations":     {[]Record{attempt(), transition(), observation(), observation()}, false, true, false},
		"other state":          {[]Record{attempt(), other, observation()}, false, true, false},
		"repeated transitions": {[]Record{attempt(), transition(), transition(), observation()}, false, true, false},
	} {
		got := CheckAction(c.records)
		if (got.Message == "") != c.valid || got.Conflict != c.conflict || got.Unfinished != c.unfinished {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestRecordConsistency(t *testing.T) {
	t.Parallel()
	claim := func(status string) Outcome {
		return Outcome{
			ID: "outcome", Rule: rulePrefix + "end", Participant: "p", Episode: "e", Point: "a:after", EvidenceRefs: []string{"evidence"}, Limitations: []string{"one run"},
			Sources: []OutcomeSource{{ID: "episode", Layer: "participant_episode_status", Ref: "e", Observed: status}},
			Targets: []OutcomeTarget{{ID: "end", Layer: "scenario_meaning", Ref: "end", Interpreted: "end", EvidenceRefs: []string{"evidence"}, Limitations: []string{"one run"}}},
		}
	}
	for name, c := range map[string]struct {
		details  string
		outcomes []Outcome
		statuses []string
		want     bool
	}{
		"details":           {`{"visible_refs":["a","b"],"evidence_refs":[ ]}`, nil, nil, true},
		"repeated detail":   {`{"visible_refs":["a","a"]}`, nil, nil, false},
		"empty detail":      {`{"visible_refs":[""]}`, nil, nil, false},
		"detail type":       {`{"disclosed_refs":"a"}`, nil, nil, false},
		"unknown detail":    {`{"note":"a"}`, nil, nil, false},
		"episode status":    {`{}`, []Outcome{claim("completed")}, []string{"completed"}, true},
		"no episode end":    {`{}`, []Outcome{claim("completed")}, nil, false},
		"other episode end": {`{}`, []Outcome{claim("completed")}, []string{"timed_out"}, false},
	} {
		record := observation()
		record.Outcomes = c.outcomes
		if err := json.Unmarshal([]byte(c.details), &record.Details); err != nil {
			t.Fatal(err)
		}
		if got := record.Consistent(c.statuses); got != c.want {
			t.Errorf("%s: consistent = %v, want %v", name, got, c.want)
		}
	}
	early := attempt()
	if early.Details.Evidence, early.Details.Present = []string{"a"}, true; early.Consistent(nil) {
		t.Error("an attempt with details is consistent")
	}
}
