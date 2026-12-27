package goxslt

import (
	"encoding/xml"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/speedata/goxml"
)

// expandSimplified returns the standard stylesheet module that the simplified
// stylesheet module doc is equivalent to (XSLT 3.0 §3.8): its literal result
// element becomes the content of a template rule that matches the document
// node. Other modules are returned as they are. The element is moved out of
// doc.
func expandSimplified(doc *goxml.XMLDocument) (*goxml.XMLDocument, error) {
	root, err := doc.Root()
	if err != nil || root.Namespaces[root.Prefix] == xslNS {
		return doc, nil // a missing root element is reported by compileStylesheet
	}
	var version, excluded string
	found := false
	prefix := ""
	for _, attr := range root.Attributes() {
		if attr.Namespace != xslNS {
			continue
		}
		switch attr.Name {
		case "version":
			version, prefix, found = attr.Value, attr.Prefix, true
		case "exclude-result-prefixes":
			excluded = attr.Value
		}
	}
	if !found {
		return nil, fmt.Errorf("XTSE0150: the root element %s is neither xsl:stylesheet nor a literal result element with an xsl:version attribute (line %d)", root.Name, root.Line)
	}
	if _, err := strconv.ParseFloat(strings.TrimSpace(version), 64); err != nil {
		return nil, fmt.Errorf("XTSE0110: xsl:version='%s' is not a number (line %d)", version, root.Line)
	}

	newElement := func(name string, attrs ...string) *goxml.Element {
		elt := goxml.NewElement()
		elt.Name, elt.Prefix, elt.Line = name, prefix, root.Line
		maps.Copy(elt.Namespaces, root.Namespaces)
		elt.Namespaces[prefix] = xslNS
		for i := 0; i < len(attrs); i += 2 {
			elt.SetAttribute(xml.Attr{Name: xml.Name{Local: attrs[i]}, Value: attrs[i+1]})
		}
		return elt
	}
	// The stylesheet element decides which namespaces are copied to the result.
	stylesheet := newElement("stylesheet", "version", version, "exclude-result-prefixes", excluded)
	template := newElement("template", "match", "/")
	template.Append(root)
	stylesheet.Append(template)
	expanded := &goxml.XMLDocument{DocumentURI: doc.DocumentURI, BaseURI: doc.BaseURI}
	expanded.Append(stylesheet)
	return expanded, nil
}
