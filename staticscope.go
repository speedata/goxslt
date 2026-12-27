package goxslt

import (
	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// staticScope is the part of the static context that is the same for all XPath
// expressions of an element: the namespaces, with the xpath-default-namespace,
// and the default collation. For the base URI, which depends on the place of
// execution, see withStaticContext.
//
// A declaration (a template, a function, ...) has a complete scope, see
// declarationScope. The elements in it only have what they change, see ownScope.
type staticScope struct {
	// Namespaces has the prefixes for Context.Namespaces and under "" the
	// Context.DefaultElementNamespace, nil means unchanged.
	// Transformations share the map, so it must not be modified.
	Namespaces map[string]string
	// Collation is the default collation, nil means unchanged.
	Collation goxpath.Collation
}

// predefinedNamespaces are the prefixes that are known without a declaration.
var predefinedNamespaces = goxpath.NewContext(nil).Namespaces

// declarationScope returns the scope of a top-level element.
func declarationScope(elt *goxml.Element) staticScope {
	return staticScope{Namespaces: xpathNamespaces(elt), Collation: defaultCollation(elt)}
}

// ownScope returns what elt changes in the scope of its parent.
func ownScope(elt *goxml.Element) staticScope {
	s := staticScope{Collation: ownDefaultCollation(elt)}
	if changesNamespaces(elt) {
		s.Namespaces = xpathNamespaces(elt)
	}
	return s
}

func (s staticScope) isEmpty() bool {
	return s.Namespaces == nil && s.Collation == nil
}

// enter makes s the current scope of ctx. The returned function restores the
// previous one.
func (s staticScope) enter(ctx *goxpath.Context) func() {
	namespaces, elementNS, coll := ctx.Namespaces, ctx.DefaultElementNamespace, ctx.DefaultCollation
	if s.Namespaces != nil {
		ctx.Namespaces = s.Namespaces
		ctx.DefaultElementNamespace = s.Namespaces[""]
	}
	if s.Collation != nil {
		ctx.DefaultCollation = s.Collation
	}
	return func() {
		ctx.Namespaces, ctx.DefaultElementNamespace, ctx.DefaultCollation = namespaces, elementNS, coll
	}
}

// xpathNamespaces returns the namespaces for the XPath expressions of elt.
func xpathNamespaces(elt *goxml.Element) map[string]string {
	return withPredefinedNamespaces(patternNamespaces(elt))
}

// withPredefinedNamespaces adds the prefixes that are known without a
// declaration to namespaces and returns it.
func withPredefinedNamespaces(namespaces map[string]string) map[string]string {
	for prefix, uri := range predefinedNamespaces {
		if _, ok := namespaces[prefix]; !ok {
			namespaces[prefix] = uri
		}
	}
	return namespaces
}

// changesNamespaces reports whether xpathNamespaces returns something else for
// elt than for its parent. The default namespace does not matter for XPath, only
// the xpath-default-namespace.
func changesNamespaces(elt *goxml.Element) bool {
	parent, ok := elt.Parent.(*goxml.Element)
	if !ok {
		return true
	}
	if _, ok := ownXPathDefaultNamespace(elt); ok {
		return true
	}
	// Namespaces has all namespaces in scope. A prefix cannot be undeclared.
	for prefix, uri := range elt.Namespaces {
		if prefix == "" {
			continue
		}
		if inherited, ok := parent.Namespaces[prefix]; !ok || inherited != uri {
			return true
		}
	}
	return false
}

// inOwnScope returns the content of elt, which is not an instruction, such that
// it runs in the scope of elt.
func inOwnScope(elt *goxml.Element, content []Instruction) []Instruction {
	scope := ownScope(elt)
	if scope.isEmpty() || len(content) == 0 {
		return content
	}
	return []Instruction{&staticContext{Scope: scope, Instructions: content}}
}
