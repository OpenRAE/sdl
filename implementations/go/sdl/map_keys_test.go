package sdl_test

import "testing"

// A map key that is not a portable identifier is refused with its value.
func TestParseRefusesNonportableMapKeys(t *testing.T) {
	for _, test := range []struct {
		name   string
		path   []string
		member string
	}{
		{"owners", []string{"resource_budget", "owners"}, ""},
		{"dimensions", []string{"resource_budget", "dimensions"}, "tokens"},
		{"action candidates", []string{"action_candidates"}, "portal_login"},
	} {
		for _, prefix := range []string{"_", "-"} {
			code := "sdl.model.invalid"
			if prefix == "-" && test.name == "action candidates" {
				// The source stage reads a key of this map as a field name.
				code = "sdl.noncanonical_field"
			}
			t.Run(test.name+" "+prefix, func(t *testing.T) {
				scenario, specification := shortageScenario(t, "")
				section := shortageMember(specification, append([]string{"autonomous_execution"}, test.path...)...)
				section[prefix+"bad"] = shortageDoc{"nonsense": true}
				requireShortageCode(t, scenario, code)

				// A valid value does not make the key valid.
				delete(section, prefix+"bad")
				if test.member != "" {
					section[prefix+test.member] = section[test.member]
					requireShortageCode(t, scenario, code)
				}
			})
		}
	}
}
