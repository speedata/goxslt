package goxslt

import (
	"fmt"
	"strings"

	"github.com/speedata/goxml"
)

const (
	xmlNS   = "http://www.w3.org/XML/1998/namespace"
	xmlnsNS = "http://www.w3.org/2000/xmlns/"
)

// spaceRule is one NameTest of an xsl:strip-space or xsl:preserve-space
// declaration.
type spaceRule struct {
	ns, local       string // empty if the corresponding any field is set
	anyNS, anyLocal bool
	strip           bool // xsl:strip-space, not xsl:preserve-space
	precedence      int
	priority        float64
}

// matches reports whether the NameTest matches an element name.
func (r *spaceRule) matches(ns, local string) bool {
	return (r.anyNS || r.ns == ns) && (r.anyLocal || r.local == local)
}

// sameNameTest reports whether r and o match the same set of names.
func (r *spaceRule) sameNameTest(o *spaceRule) bool {
	return r.ns == o.ns && r.local == o.local && r.anyNS == o.anyNS && r.anyLocal == o.anyLocal
}

// compileSpaceRules compiles a top-level xsl:strip-space or
// xsl:preserve-space declaration.
func (cc *compileContext) compileSpaceRules(elt *goxml.Element) error {
	var elements string
	found := false
	for _, attr := range elt.Attributes() {
		// The value may be empty, so attrValue is not enough.
		if attr.Namespace == "" && attr.Name == "elements" {
			elements, found = attr.Value, true
		}
	}
	if !found {
		return fmt.Errorf("XTSE0010: xsl:%s missing elements attribute (line %d)", elt.Name, elt.Line)
	}
	defaultNS := xpathDefaultNamespace(elt)
	for token := range strings.FieldsSeq(elements) {
		rule, err := parseSpaceNameTest(token, elt.Namespaces, defaultNS)
		if err != nil {
			return fmt.Errorf("%w in xsl:%s elements='%s' (line %d)", err, elt.Name, elements, elt.Line)
		}
		rule.strip = elt.Name == "strip-space"
		rule.precedence = cc.precedence
		for i := range cc.ss.SpaceRules {
			other := &cc.ss.SpaceRules[i]
			if other.strip != rule.strip && other.precedence == rule.precedence && other.sameNameTest(&rule) {
				return fmt.Errorf("XTSE0270: '%s' appears in both xsl:strip-space and xsl:preserve-space (line %d)", token, elt.Line)
			}
		}
		cc.ss.SpaceRules = append(cc.ss.SpaceRules, rule)
	}
	return nil
}

// xpathDefaultNamespace returns the xpath-default-namespace in effect for the
// top-level XSLT element elt.
func xpathDefaultNamespace(elt *goxml.Element) string {
	for e, ok := elt, true; ok && e != nil; e, ok = e.Parent.(*goxml.Element) {
		for _, attr := range e.Attributes() {
			if attr.Namespace == "" && attr.Name == "xpath-default-namespace" {
				return attr.Value
			}
		}
	}
	return ""
}

// parseSpaceNameTest parses *, prefix:*, *:local, Q{uri}*, Q{uri}local or a
// QName and sets the default priority. Names without a prefix are in the
// namespace defaultNS.
func parseSpaceNameTest(token string, namespaces map[string]string, defaultNS string) (spaceRule, error) {
	var rule spaceRule
	invalid := fmt.Errorf("XTSE0020: invalid name test '%s'", token)
	if token == "*" {
		return spaceRule{anyNS: true, anyLocal: true, priority: -0.5}, nil
	}

	local := token
	if rest, ok := strings.CutPrefix(token, "Q{"); ok {
		uri, after, found := strings.Cut(rest, "}")
		if !found || strings.Contains(uri, "{") {
			return rule, invalid
		}
		rule.ns, local = uri, after
	} else if prefix, after, ok := strings.Cut(token, ":"); ok {
		local = after
		switch prefix {
		case "":
			return rule, invalid
		case "*":
			rule.anyNS = true
		case "xml":
			rule.ns = xmlNS
		default:
			uri, bound := namespaces[prefix]
			if !bound {
				return rule, fmt.Errorf("XTSE0280: undeclared namespace prefix '%s'", prefix)
			}
			rule.ns = uri
		}
	} else {
		rule.ns = defaultNS
	}

	if local == "*" && !rule.anyNS {
		rule.anyLocal = true
	} else if local == "" || strings.ContainsAny(local, "*:{}") {
		return rule, invalid
	} else {
		rule.local = local
	}
	if rule.anyNS || rule.anyLocal {
		rule.priority = -0.25
	}
	return rule, nil
}

// stripsSpace reports whether whitespace-only text nodes are removed from the
// children of elt, leaving xml:space aside. Of the rules that match, the one
// with the highest import precedence, then the highest priority wins, then the
// last one.
func (ss *Stylesheet) stripsSpace(elt *goxml.Element) bool {
	if len(ss.SpaceRules) == 0 {
		return false
	}
	ns := elt.Namespaces[elt.Prefix]
	var best *spaceRule
	for i := range ss.SpaceRules {
		r := &ss.SpaceRules[i]
		if !r.matches(ns, elt.Name) {
			continue
		}
		if best == nil || r.precedence > best.precedence ||
			r.precedence == best.precedence && r.priority >= best.priority {
			best = r
		}
	}
	return best != nil && best.strip
}

// stripSpace removes whitespace-only text nodes from the children of the
// elements the stylesheet strips (XSLT 3.0 §4.3), unless xml:space="preserve"
// is in scope. n is a document or an element, preserve is the xml:space
// setting of its parent.
func (ss *Stylesheet) stripSpace(n goxml.XMLNode, preserve bool) {
	if elt, ok := n.(*goxml.Element); ok {
		for _, attr := range elt.Attributes() {
			if attr.Namespace == xmlNS && attr.Name == "space" {
				switch attr.Value {
				case "preserve":
					preserve = true
				case "default":
					preserve = false
				}
			}
		}
		if !preserve && ss.stripsSpace(elt) {
			elt.RemoveChildren(isWhitespaceText)
		}
	}
	for _, child := range n.Children() {
		if elt, ok := child.(*goxml.Element); ok {
			ss.stripSpace(elt, preserve)
		}
	}
}

// isWhitespaceText reports whether n is a text node that consists only of the
// XML whitespace characters. Others, such as the no-break space, count as text.
func isWhitespaceText(n goxml.XMLNode) bool {
	var contents string
	switch t := n.(type) {
	case goxml.CharData:
		contents = t.Contents
	case *goxml.CharData:
		contents = t.Contents
	default:
		return false
	}
	return isXMLSpace(contents)
}

// isXMLSpace reports whether s consists only of the XML whitespace characters.
func isXMLSpace(s string) bool {
	return strings.Trim(s, " \t\r\n") == ""
}
