package goxslt

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// resolveCollation returns the collation with the given URI, which may be
// relative to baseURI.
func resolveCollation(baseURI, uri string) (goxpath.Collation, error) {
	uri = strings.TrimSpace(uri)
	if u, err := url.Parse(uri); err == nil && !u.IsAbs() && baseURI != "" {
		if uri, err = resolveURI(baseURI, uri); err != nil {
			return nil, err
		}
	}
	return goxpath.ResolveCollation(uri)
}

// keyCollation returns the effective collation of an xsl:key declaration.
func (cc *compileContext) keyCollation(elt *goxml.Element) (goxpath.Collation, error) {
	for _, attr := range elt.Attributes() {
		if attr.Name == "collation" && attr.Namespace == "" {
			coll, err := resolveCollation(staticBaseURI(cc.moduleURI, elt), attr.Value)
			if err != nil {
				return nil, fmt.Errorf("XTSE1210: xsl:key collation (line %d): %w", elt.Line, err)
			}
			return coll, nil
		}
	}
	return cc.defaultCollation(elt)
}

// defaultCollation returns the default collation for the XSLT element elt: the
// first known URI in the default-collation attribute of the nearest element
// that has one, or else the codepoint collation (XSLT 3.0 §3.7.1).
func (cc *compileContext) defaultCollation(elt *goxml.Element) (goxpath.Collation, error) {
	for e, ok := elt, true; ok && e != nil; e, ok = e.Parent.(*goxml.Element) {
		wantNS := ""
		if e.Namespaces[e.Prefix] != xslNS {
			wantNS = xslNS
		}
		for _, attr := range e.Attributes() {
			if attr.Name != "default-collation" || attr.Namespace != wantNS {
				continue
			}
			for _, uri := range strings.Fields(attr.Value) {
				if coll, err := resolveCollation(staticBaseURI(cc.moduleURI, e), uri); err == nil {
					return coll, nil
				}
			}
			return nil, fmt.Errorf("XTSE0125: default-collation='%s' has no known collation (line %d)", attr.Value, e.Line)
		}
	}
	return goxpath.CodepointCollation(), nil
}
