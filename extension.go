package goxslt

import (
	"fmt"
	"strings"

	"github.com/speedata/goxml"
)

// isExtensionElement reports whether elt is in a namespace that an
// extension-element-prefixes attribute in scope designates (XSLT 3.0 §24.2):
// the attribute without namespace on an XSLT element, xsl:extension-element-
// prefixes on any other element.
func isExtensionElement(elt *goxml.Element) bool {
	uri := elt.Namespaces[elt.Prefix]
	if uri == "" || uri == xslNS {
		return false
	}
	for e := elt; e != nil; {
		isXSL := e.Namespaces[e.Prefix] == xslNS
		for _, a := range e.Attributes() {
			if a.Name != "extension-element-prefixes" {
				continue
			}
			if (isXSL && a.Namespace == "") || (!isXSL && a.Namespace == xslNS) {
				for _, p := range strings.Fields(a.Value) {
					if p == "#default" {
						p = ""
					}
					if e.Namespaces[p] == uri {
						return true
					}
				}
			}
		}
		parent, ok := e.Parent.(*goxml.Element)
		if !ok {
			break
		}
		e = parent
	}
	return false
}

// compileResultElement compiles a non-XSLT element in a sequence constructor:
// an extension element or a literal result element.
func compileResultElement(elt *goxml.Element, expandText bool, namespaces map[string]string) (Instruction, error) {
	if isExtensionElement(elt) {
		return compileExtensionElement(elt, expandText, namespaces)
	}
	return compileLiteralElement(elt, expandText, namespaces)
}

// compileExtensionElement compiles an extension element. goxslt implements no
// extension instructions, so the element is replaced by its xsl:fallback
// children. Without fallback, evaluating it is error XTDE1450.
func compileExtensionElement(elt *goxml.Element, expandText bool, namespaces map[string]string) (Instruction, error) {
	var fallback []Instruction
	found := false
	for _, child := range elt.Children() {
		c, ok := child.(*goxml.Element)
		if !ok || c.Name != "fallback" || c.Namespaces[c.Prefix] != xslNS {
			continue
		}
		found = true
		children, err := compileChildren(c, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		fallback = append(fallback, &XSLSequenceConstructor{Children: inOwnScope(c, children)})
	}
	if !found {
		name := elt.Name
		if elt.Prefix != "" {
			name = elt.Prefix + ":" + elt.Name
		}
		return &unsupportedExtension{name: name, line: elt.Line}, nil
	}
	return &XSLSequenceConstructor{Children: fallback}, nil
}

// unsupportedExtension is an extension element without xsl:fallback.
type unsupportedExtension struct {
	location
	name string
	line int
}

// Execute raises XTDE1450.
func (u *unsupportedExtension) Execute(*TransformContext) error {
	return fmt.Errorf("XTDE1450: extension instruction %s is not available and has no xsl:fallback (line %d)", u.name, u.line)
}
