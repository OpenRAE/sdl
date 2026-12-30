package admission

// sdlBudgetShortagePolicy requires a policy that governs some work. The schema
// closes each record. The semantic checks need the containing specification.
func sdlBudgetShortagePolicy(v any) error {
	return require(at(v, termDefault) != nil || len(array(at(v, "scopes"))) > 0)
}
