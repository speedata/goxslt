package goxslt

import (
	"fmt"
	"net/url"
	"path/filepath"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// The static base URI of a stylesheet module is the file URI of the module.
// xml:base attributes change it for their element and its descendants. At run
// time, Store["baseURI"] of the XPath context holds the static base URI of the
// instruction that is executed; static-base-uri(), doc(), document() and
// unparsed-text() use it.

// fileURI returns the file URI for an absolute path.
func fileURI(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// resolveURI resolves ref against the absolute URI base. Without a base, ref
// must be an absolute URI or an absolute path.
func resolveURI(base, ref string) (string, error) {
	r, err := url.Parse(ref)
	if err != nil {
		return "", err
	}
	if base == "" {
		switch {
		case filepath.IsAbs(ref):
			return fileURI(ref), nil
		case r.IsAbs():
			return ref, nil
		}
		return "", fmt.Errorf("no base URI to resolve %q", ref)
	}
	b, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	return b.ResolveReference(r).String(), nil
}

// uriPath returns the path of a file URI. A URI without a scheme is a path.
func uriPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "file":
		return filepath.FromSlash(u.Path), nil
	case "":
		return uri, nil
	}
	return "", fmt.Errorf("cannot read %s: only file URIs are supported", uri)
}

// resolvePath returns the file for ref, relative to the URI base. Without a
// base, a relative ref stays relative to the working directory.
func resolvePath(base, ref string) (string, error) {
	if base == "" {
		if u, err := url.Parse(ref); err == nil && u.Scheme == "file" {
			return uriPath(ref)
		}
		return ref, nil
	}
	uri, err := resolveURI(base, ref)
	if err != nil {
		return "", err
	}
	return uriPath(uri)
}

// xmlBase returns the value of the xml:base attribute of elt.
func xmlBase(elt *goxml.Element) (string, bool) {
	for _, attr := range elt.Attributes() {
		if attr.Name == "base" && attr.Namespace == "http://www.w3.org/XML/1998/namespace" {
			return attr.Value, true
		}
	}
	return "", false
}

// staticBaseURI returns the static base URI of elt in a module with the base
// URI moduleURI: moduleURI changed by the xml:base attributes of elt and its
// ancestors.
func staticBaseURI(moduleURI string, elt *goxml.Element) string {
	var bases []string
	for e, ok := elt, true; ok && e != nil; e, ok = e.Parent.(*goxml.Element) {
		if b, found := xmlBase(e); found {
			bases = append(bases, b)
		}
	}
	uri := moduleURI
	for i := len(bases) - 1; i >= 0; i-- {
		if resolved, err := resolveURI(uri, bases[i]); err == nil {
			uri = resolved
		}
	}
	return uri
}

// staticContext executes instructions of an element that changes the static
// context: with an xml:base or a default-collation attribute or with namespace
// declarations.
type staticContext struct {
	location
	Base         string // the xml:base value, relative to the enclosing base URI, or ""
	Scope        staticScope
	Instructions []Instruction
}

func (s *staticContext) Execute(tc *TransformContext) error {
	return tc.withStaticContext(s.Base, s.Scope, func() error {
		for _, instr := range s.Instructions {
			if err := tc.run(instr); err != nil {
				return err
			}
		}
		return nil
	})
}

// wrapStaticContext gives instr the location of elt and returns it in a
// staticContext if elt changes the static context. xsl:on-empty and xsl:on-non-empty keep their type,
// wrapConditionalContent looks for them.
func wrapStaticContext(elt *goxml.Element, instr Instruction) Instruction {
	if l, ok := instr.(locatable); ok {
		l.setLocation(elementLocation(elt))
	}
	base, _ := xmlBase(elt)
	scope := ownScope(elt)
	if base == "" && scope.isEmpty() {
		return instr
	}
	if elt.Namespaces[elt.Prefix] == xslNS && (elt.Name == "on-empty" || elt.Name == "on-non-empty") {
		return instr
	}
	return &staticContext{Base: base, Scope: scope, Instructions: []Instruction{instr}}
}

// unwrapStaticContext returns the instruction that wrapStaticContext got.
func unwrapStaticContext(instr Instruction) Instruction {
	if s, ok := instr.(*staticContext); ok && len(s.Instructions) == 1 {
		return s.Instructions[0]
	}
	return instr
}

// withStaticContext runs f with the static base URI base, resolved against the
// current one, and with scope. An empty base and a base that cannot be resolved
// leave the current one.
func (tc *TransformContext) withStaticContext(base string, scope staticScope, f func() error) error {
	ctx := tc.XPath.Ctx
	defer scope.enter(ctx)()
	if base == "" {
		return f()
	}
	if ctx.Store == nil {
		ctx.Store = map[any]any{}
	}
	old, had := ctx.Store["baseURI"]
	cur, _ := old.(string)
	uri, err := resolveURI(cur, base)
	if err != nil {
		return f()
	}
	ctx.Store["baseURI"] = uri
	err = f()
	if had {
		ctx.Store["baseURI"] = old
	} else {
		delete(ctx.Store, "baseURI")
	}
	return err
}

// baseURI returns the static base URI in effect.
func (tc *TransformContext) baseURI() string {
	return storeBaseURI(tc.XPath.Ctx)
}

// storeBaseURI returns the static base URI of an XPath context.
func storeBaseURI(ctx *goxpath.Context) string {
	uri, _ := ctx.Store["baseURI"].(string)
	return uri
}
