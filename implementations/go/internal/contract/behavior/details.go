package behavior

import (
	"encoding/json"
	"slices"
	"strings"
)

// Details holds the references of an observation. Errors describes each
// reference list that is not valid.
type Details struct {
	Visible, Disclosed, Evidence, Unsupported, Errors []string
	Present                                           bool
}

// UnmarshalJSON reads the known reference lists and records the other fields.
func (d *Details) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*d = Details{}
	for _, list := range []struct {
		name   string
		target *[]string
	}{{"visible_refs", &d.Visible}, {"disclosed_refs", &d.Disclosed}, {"evidence_refs", &d.Evidence}} {
		value, present := fields[list.name]
		delete(fields, list.name)
		if !present {
			continue
		}
		refs, message := detailRefs(value)
		if message != "" {
			d.Errors = append(d.Errors, "observation details field '"+list.name+"' "+message)
		}
		*list.target = refs
		d.Present = d.Present || message != "" || len(refs) > 0
	}
	for name := range fields {
		d.Unsupported = append(d.Unsupported, name)
	}
	slices.Sort(d.Unsupported)
	d.Present = d.Present || len(d.Unsupported) > 0
	return nil
}

func detailRefs(data json.RawMessage) ([]string, string) {
	var values []any
	if json.Unmarshal(data, &values) != nil || values == nil {
		return nil, "must be a list of strings"
	}
	refs := make([]string, 0, len(values))
	for _, value := range values {
		text, _ := value.(string)
		if text == "" {
			return nil, "must contain only non-empty strings"
		}
		refs = append(refs, text)
	}
	if !distinct(refs) {
		return nil, "must not contain duplicate refs"
	}
	return refs, ""
}

// DetailViolations describes details that the record cannot have and
// reference lists that are not valid.
func (r Record) DetailViolations() []string {
	var messages []string
	if r.Details.Present && r.Type != observed {
		messages = append(messages, "participant behavior details are only allowed on observation_emitted events")
	}
	if len(r.Details.Unsupported) > 0 {
		messages = append(messages, "observation details may only contain visible_refs, disclosed_refs, evidence_refs; unsupported fields: "+strings.Join(r.Details.Unsupported, ", "))
	}
	return append(messages, r.Details.Errors...)
}
