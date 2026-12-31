package contractgen

import (
	"maps"
	"slices"
	"strings"
)

// minCommonFields is the smallest set of identical fields that structs share
// through an embedded struct. A smaller set stays in each struct.
const minCommonFields = 10

// structOpening starts the body of each generated struct.
const structOpening = "struct {\n"

// embedCommonFields declares each large set of common struct fields once. The
// structs embed that set, so their fields and JSON members do not change.
func embedCommonFields(bindings map[string]map[string]string) {
	structs := map[string]map[string]string{}
	for _, declarations := range bindings {
		for name, declaration := range declarations {
			if fields := structFields(declaration); len(fields) >= minCommonFields {
				structs[name] = declarations
			}
		}
	}
	for {
		common, users := largestCommonFields(structs)
		if common == nil {
			return
		}
		body := structOpening + strings.Join(common, "\n") + "\n}\n"
		name := "d" + sum([]byte(body))[:22]
		for _, user := range users {
			declaration := structs[user][user]
			for _, field := range common {
				declaration = strings.Replace(declaration, "\n"+field+"\n", "\n", 1)
			}
			structs[user][user] = strings.Replace(declaration, structOpening, structOpening+name+"\n", 1)
		}
		bindings[sharedBinding][name] = "type " + name + " " + body
		structs[name] = bindings[sharedBinding]
	}
}

// largestCommonFields returns the field set that removes the most repeated
// lines, and the structs that contain it.
func largestCommonFields(structs map[string]map[string]string) ([]string, []string) {
	names := slices.Sorted(maps.Keys(structs))
	fields := map[string][]string{}
	for _, name := range names {
		fields[name] = structFields(structs[name][name])
	}
	var common, users []string
	for i, first := range names {
		for _, second := range names[i+1:] {
			candidate := intersection(fields[first], fields[second])
			if len(candidate) < minCommonFields {
				continue
			}
			holders := slices.DeleteFunc(slices.Clone(names), func(name string) bool {
				return len(intersection(candidate, fields[name])) != len(candidate)
			})
			if len(candidate)*(len(holders)-1) > len(common)*(len(users)-1) {
				common, users = candidate, holders
			}
		}
	}
	return common, users
}

// structFields returns the field lines of a struct declaration.
func structFields(declaration string) []string {
	_, body, found := strings.Cut(declaration, " "+structOpening)
	if !found {
		return nil
	}
	body, _, _ = strings.Cut(body, "\n}")
	return strings.Split(body, "\n")
}

func intersection(first, second []string) []string {
	return slices.DeleteFunc(slices.Clone(first), func(field string) bool { return !slices.Contains(second, field) })
}
