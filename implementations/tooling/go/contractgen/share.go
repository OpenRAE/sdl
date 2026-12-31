package contractgen

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// sharedBinding names the files that hold the nested types of more than one contract.
const sharedBinding = "shared"

// generatedName matches the name of a nested type.
var generatedName = regexp.MustCompile(`\bd[0-9a-f]{22}\b`)

// binding holds the declarations of one contract, keyed by type name.
type binding struct {
	root         string
	declarations map[string]string
}

// shareDeclarations declares each Go form once. A nested type takes its name
// from its form, or from the root type of the contract that publishes the form.
func shareDeclarations(bindings map[string]binding) map[string]map[string]string {
	roots := rootForms(bindings)
	shared := map[string]string{}
	result := map[string]map[string]string{sharedBinding: shared}
	owners := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(bindings)) {
		source := bindings[id]
		own := map[string]string{}
		result[id] = own
		for old := range source.declarations {
			form := goForm(source.declarations, old, nil)
			name := formName(roots, form)
			if old == source.root {
				own[old] = source.rootDeclaration(roots, name)
				continue
			}
			owner, declared := owners[name]
			switch {
			case name == roots[form]:
				// The contract that publishes this form declares it.
			case !declared:
				owners[name], own[name] = id, source.declaration(roots, old, name)
			case owner != id && owner != sharedBinding:
				shared[name] = result[owner][name]
				delete(result[owner], name)
				owners[name] = sharedBinding
			}
		}
	}
	return result
}

// rootForms maps each struct form that a contract publishes to its root type.
func rootForms(bindings map[string]binding) map[string]string {
	forms := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(bindings)) {
		source := bindings[id]
		form := goForm(source.declarations, source.root, nil)
		if _, published := forms[form]; !published && strings.HasPrefix(form, "{struct ") {
			forms[form] = source.root
		}
	}
	return forms
}

func formName(roots map[string]string, form string) string {
	if root, published := roots[form]; published {
		return root
	}
	return "d" + sum([]byte(form))[:22]
}

// rootDeclaration keeps a separate public type for each contract. A root type
// with the form of an earlier root type refers to that type.
func (b binding) rootDeclaration(roots map[string]string, name string) string {
	if first, published := roots[goForm(b.declarations, b.root, nil)]; published && first != b.root {
		comment, _, _ := strings.Cut(b.declarations[b.root], "\n")
		return comment + "\ntype " + b.root + " " + name + "\n"
	}
	return b.declaration(roots, b.root, b.root)
}

// declaration renames a type and each nested type that it uses.
func (b binding) declaration(roots map[string]string, old, name string) string {
	return generatedName.ReplaceAllStringFunc(b.declarations[old], func(used string) string {
		if used == old {
			return name
		}
		return formName(roots, goForm(b.declarations, used, nil))
	})
}

// goForm writes a type with the form of each type that it uses. A recursive use
// gives the distance to the enclosing type, because that type has no name yet.
func goForm(declarations map[string]string, name string, enclosing []string) string {
	if index := slices.Index(enclosing, name); index >= 0 {
		return "^" + strconv.Itoa(len(enclosing)-index)
	}
	enclosing = append(slices.Clone(enclosing), name)
	_, body, _ := strings.Cut(declarations[name], "type "+name+" ")
	return "{" + generatedName.ReplaceAllStringFunc(body, func(used string) string {
		return goForm(declarations, used, enclosing)
	}) + "}"
}
