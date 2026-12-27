package goxslt

import (
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/speedata/goxml"
)

// Namespaces of literal result elements (XSLT 3.0 §11.1.3) and
// xsl:namespace-alias (§11.1.4).

// namespaceAlias is what replaces a literal namespace URI in the result.
type namespaceAlias struct {
	prefix string
	uri    string
}

// namespaceAliasDecl is the xsl:namespace-alias declaration with the highest
// import precedence so far for a literal namespace URI.
type namespaceAliasDecl struct {
	alias      namespaceAlias
	precedence int
	conflict   error // XTSE0810, unless a higher precedence overrides the declaration
}

// compileNamespaceAlias adds an xsl:namespace-alias declaration.
func (cc *compileContext) compileNamespaceAlias(elt *goxml.Element) error {
	if len(elt.Children()) > 0 && slices.ContainsFunc(elt.Children(), isSignificant) {
		return fmt.Errorf("XTSE0260: xsl:namespace-alias must be empty (line %d)", elt.Line)
	}
	_, literal, err := aliasNamespace(elt, "stylesheet-prefix")
	if err != nil {
		return err
	}
	prefix, target, err := aliasNamespace(elt, "result-prefix")
	if err != nil {
		return err
	}
	decl := &namespaceAliasDecl{alias: namespaceAlias{prefix, target}, precedence: cc.precedence}
	if old := cc.namespaceAliases[literal]; old != nil && old.precedence == cc.precedence {
		// With the same target, the last declaration determines the prefix.
		decl.conflict = old.conflict
		if old.alias.uri != target && decl.conflict == nil {
			decl.conflict = fmt.Errorf("XTSE0810: xsl:namespace-alias maps the namespace '%s' to both '%s' and '%s' (line %d)", literal, old.alias.uri, target, elt.Line)
		}
	}
	if cc.namespaceAliases == nil {
		cc.namespaceAliases = make(map[string]*namespaceAliasDecl)
	}
	cc.namespaceAliases[literal] = decl
	return nil
}

// isSignificant reports whether an element that must be empty cannot have the
// child n.
func isSignificant(n goxml.XMLNode) bool {
	switch t := n.(type) {
	case *goxml.Element:
		return true
	case goxml.CharData:
		return strings.TrimSpace(t.Contents) != ""
	}
	return false
}

// aliasNamespace returns the prefix in the attribute attr of an
// xsl:namespace-alias element and its namespace.
func aliasNamespace(elt *goxml.Element, attr string) (prefix, uri string, err error) {
	if !hasAttr(elt, attr) {
		return "", "", fmt.Errorf("XTSE0010: xsl:namespace-alias needs the attribute %s (line %d)", attr, elt.Line)
	}
	switch prefix = strings.TrimSpace(attrValue(elt, attr)); prefix {
	case "#default":
		// Without a default namespace, this is no namespace.
		return "", elt.Namespaces[""], nil
	case "xml":
		return prefix, xmlNS, nil
	case "":
		return "", "", fmt.Errorf("XTSE0020: the attribute %s of xsl:namespace-alias is empty (line %d)", attr, elt.Line)
	}
	uri, ok := elt.Namespaces[prefix]
	if !ok {
		return "", "", fmt.Errorf("XTSE0812: xsl:namespace-alias %s='%s': the prefix is not declared (line %d)", attr, prefix, elt.Line)
	}
	return prefix, uri, nil
}

// finishNamespaceAliases checks the declarations and stores the aliases in the
// stylesheet.
func (cc *compileContext) finishNamespaceAliases() error {
	for _, literal := range slices.Sorted(maps.Keys(cc.namespaceAliases)) {
		decl := cc.namespaceAliases[literal]
		if decl.conflict != nil {
			return decl.conflict
		}
		if cc.ss.namespaceAliases == nil {
			cc.ss.namespaceAliases = make(map[string]namespaceAlias)
		}
		cc.ss.namespaceAliases[literal] = decl.alias
	}
	return nil
}

// isAliasTarget reports whether uri is the target namespace URI of an alias.
func (ss *Stylesheet) isAliasTarget(uri string) bool {
	for _, a := range ss.namespaceAliases {
		if a.uri == uri {
			return true
		}
	}
	return false
}

// literalNamespaces are the namespaces that a literal result element copies to
// the result. The maps must not be modified.
type literalNamespaces struct {
	inScope map[string]string // all namespaces in scope, also the excluded ones
	copied  map[string]string // the ones to copy
	// own has those of copied that the surrounding literal result element does
	// not have. The others are in scope in the result anyway.
	own map[string]string
}

// newLiteralNamespaces returns the namespaces of the literal result element elt.
func newLiteralNamespaces(elt *goxml.Element) literalNamespaces {
	excluded := map[string]bool{xslNS: true, xmlNS: true, "": true}
	// outer is the surrounding literal result element or else the root.
	var outer *goxml.Element
	outerIsLiteral := false
	for e := elt; e != nil; {
		isXSL := e.Namespaces[e.Prefix] == xslNS
		for _, a := range e.Attributes() {
			if a.Name != "exclude-result-prefixes" && a.Name != "extension-element-prefixes" || isXSL != (a.Namespace == "") || !isXSL && a.Namespace != xslNS {
				continue
			}
			for p := range strings.FieldsSeq(a.Value) {
				switch p {
				case "#all":
					for _, uri := range e.Namespaces {
						excluded[uri] = true
					}
				case "#default":
					excluded[e.Namespaces[""]] = true
				default:
					excluded[e.Namespaces[p]] = true
				}
			}
		}
		if e != elt && !outerIsLiteral {
			outer, outerIsLiteral = e, !isXSL
		}
		e, _ = e.Parent.(*goxml.Element)
	}
	ns := literalNamespaces{inScope: elt.Namespaces, copied: make(map[string]string)}
	for prefix, uri := range elt.Namespaces {
		if excluded[uri] {
			continue
		}
		ns.copied[prefix] = uri
		if outer != nil && outer.Namespaces[prefix] != uri {
			if ns.own == nil {
				ns.own = make(map[string]string)
			}
			ns.own[prefix] = uri
		}
	}
	return ns
}

// copyNamespaces copies the namespaces of the literal result element instr to
// elt, all of them or only those that are not in scope anyway.
func (ss *Stylesheet) copyNamespaces(elt *goxml.Element, instr *LiteralElement, all bool) {
	namespaces := instr.namespaces.own
	if all {
		namespaces = instr.namespaces.copied
	}
	if ss.namespaceAliases == nil {
		maps.Copy(elt.Namespaces, namespaces)
		return
	}
	for prefix, uri := range namespaces {
		if _, isLiteral := ss.namespaceAliases[uri]; !isLiteral {
			elt.Namespaces[prefix] = uri
		}
	}
	if !all {
		return
	}
	// Target namespaces are copied even if they are excluded.
	for prefix, uri := range instr.namespaces.inScope {
		if uri != "" && uri != xmlNS && ss.isAliasTarget(uri) {
			elt.Namespaces[prefix] = uri
		}
	}
}

// inheritDefaultNamespace makes sure that the names of elt and its descendants
// do not change when elt becomes a child of out, which may have a default
// namespace: an element without prefix and namespace undeclares it, any other
// element passes it on to its children.
func inheritDefaultNamespace(out goxml.Appender, elt *goxml.Element) {
	parent, ok := out.(*goxml.Element)
	if !ok || parent.Namespaces[""] == "" {
		return
	}
	if elt.Namespaces == nil {
		elt.Namespaces = make(map[string]string)
	}
	switch uri, declared := elt.Namespaces[""]; {
	case uri != "":
	case elt.Prefix == "":
		elt.Namespaces[""] = ""
	case !declared:
		elt.Namespaces[""] = parent.Namespaces[""]
	}
}

// declareNamespace adds a namespace declaration to an element under
// construction. If the prefix of the element is not a namespace node itself
// (ctx.freePrefix), the declaration takes the prefix and the element gets
// another one (namespace fixup, XSLT 3.0 §5.7.3).
func (ctx *TransformContext) declareNamespace(elt *goxml.Element, prefix, uri string) error {
	own, declared := elt.Namespaces[prefix]
	switch {
	case own == uri && declared:
		return nil
	case prefix == "" && elt.Prefix == "":
		// The default namespace must not change the name of the element.
		if own == "" {
			return fmt.Errorf("XTDE0440: xsl:namespace declares the default namespace '%s' for the element %s, which is in no namespace", uri, elt.Name)
		}
		if elt != ctx.freePrefix {
			return fmt.Errorf("XTDE0430: xsl:namespace declares the default namespace '%s' for the element %s in the namespace '%s'", uri, elt.Name, own)
		}
	case declared && prefix != "" && (elt != ctx.freePrefix || prefix != elt.Prefix):
		return fmt.Errorf("XTDE0430: xsl:namespace binds the prefix %s of the element %s to both '%s' and '%s'", prefix, elt.Name, own, uri)
	}
	if elt.Namespaces == nil {
		elt.Namespaces = make(map[string]string)
	}
	elt.Namespaces[prefix] = uri
	if declared && prefix == elt.Prefix {
		proposal := "ns"
		if prefix != "" {
			proposal = prefix + "_0"
		}
		elt.Prefix = ""
		elt.Prefix = declareAttributePrefix(elt, proposal, own)
	}
	return nil
}

// setLiteralAttribute sets an attribute of a literal result element. Its
// namespace may have an alias.
func (ss *Stylesheet) setLiteralAttribute(elt *goxml.Element, attr *LiteralAttribute, value string) {
	if ss.namespaceAliases == nil || attr.Namespace == "" {
		elt.SetAttribute(xml.Attr{Name: xml.Name{Local: attr.Name, Space: attr.Namespace}, Value: value})
		return
	}
	prefix, local, ok := strings.Cut(attr.Name, ":")
	if !ok {
		prefix, local = "", attr.Name
	}
	uri := attr.Namespace
	if a, ok := ss.namespaceAliases[uri]; ok {
		prefix, uri = a.prefix, a.uri
	}
	if uri == "" {
		elt.SetAttribute(xml.Attr{Name: xml.Name{Local: local}, Value: value})
		return
	}
	// The prefix may be bound to another namespace on elt.
	prefix = declareAttributePrefix(elt, prefix, uri)
	elt.Append(&goxml.Attribute{Name: local, Prefix: prefix, Namespace: uri, Value: value})
}
