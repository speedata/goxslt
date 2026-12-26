package goxslt

import (
	"encoding/xml"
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
	return defaultCollation(elt), nil
}

// The default-collation attribute is static and applies to the XPath
// expressions and patterns of its element and the descendants, but not to
// xsl:sort (XSLT 3.0 §3.7.1). prepareDefaultCollation reduces it to one absolute
// URI before anything is compiled. At run time, DefaultCollation of the XPath
// context holds the collation, see withStaticContext.

// defaultCollationAttr returns the default-collation attribute of elt or nil. It
// is in the XSLT namespace on elements that are not XSLT elements.
func defaultCollationAttr(elt *goxml.Element) *goxml.Attribute {
	wantNS := ""
	if elt.Namespaces[elt.Prefix] != xslNS {
		wantNS = xslNS
	}
	for _, attr := range elt.Attributes() {
		if attr.Name == "default-collation" && attr.Namespace == wantNS {
			return attr
		}
	}
	return nil
}

// prepareDefaultCollation replaces the list of URIs in the default-collation
// attribute of elt with the first one that is known, as an absolute URI.
func (cc *compileContext) prepareDefaultCollation(elt *goxml.Element) error {
	attr := defaultCollationAttr(elt)
	if attr == nil {
		return nil
	}
	for _, uri := range strings.Fields(attr.Value) {
		coll, err := resolveCollation(staticBaseURI(cc.moduleURI, elt), uri)
		if err != nil {
			continue
		}
		if coll.URI() != attr.Value {
			elt.SetAttribute(xml.Attr{Name: xml.Name{Space: attr.Namespace, Local: attr.Name}, Value: coll.URI()})
		}
		return nil
	}
	return fmt.Errorf("XTSE0125: default-collation='%s' has no known collation (line %d)", attr.Value, elt.Line)
}

// ownDefaultCollation returns the collation of the default-collation attribute
// of elt, or nil if it has none.
func ownDefaultCollation(elt *goxml.Element) goxpath.Collation {
	attr := defaultCollationAttr(elt)
	if attr == nil {
		return nil
	}
	coll, err := goxpath.ResolveCollation(attr.Value)
	if err != nil {
		return nil // reported by prepareDefaultCollation
	}
	return coll
}

// defaultCollation returns the default collation in effect for elt: that of the
// nearest default-collation attribute, or else the codepoint collation.
func defaultCollation(elt *goxml.Element) goxpath.Collation {
	for e, ok := elt, true; ok && e != nil; e, ok = e.Parent.(*goxml.Element) {
		if coll := ownDefaultCollation(e); coll != nil {
			return coll
		}
	}
	return goxpath.CodepointCollation()
}

// inDefaultCollation returns the content of elt, which is not an instruction,
// such that it runs with the default collation of elt.
func inDefaultCollation(elt *goxml.Element, content []Instruction) []Instruction {
	coll := ownDefaultCollation(elt)
	if coll == nil || len(content) == 0 {
		return content
	}
	return []Instruction{&staticContext{Collation: coll, Instructions: content}}
}
