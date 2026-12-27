package goxslt

import (
	"fmt"
	"slices"
	"strings"

	"github.com/speedata/goxml"
)

// xsl:copy and xsl:copy-of (XSLT 3.0 §11.9), and the namespaces of the
// constructed elements.
//
// An element under construction has only its own namespaces. It inherits those of
// its parent when the tree is complete, see finishElement. If the parent has
// inherit-namespaces="no", blockNamespaces gives its children an entry with an
// empty URI for each namespace that they must not inherit. Such an entry stands
// for a namespace undeclaration. In a complete tree, only a child of an element
// that has the namespace can have one.

// Execute implements xsl:copy.
func (instr *XSLCopy) Execute(ctx *TransformContext) error {
	item := ctx.currentItem()
	if instr.hasSelect {
		selected, err := ctx.evalXPath(instr.Select)
		if err != nil {
			return fmt.Errorf("xsl:copy select='%s': %w", instr.Select, err)
		}
		switch len(selected) {
		case 0:
			return nil
		case 1:
			item = selected[0]
		default:
			return fmt.Errorf("XTTE3180: xsl:copy select='%s' selects %d items, at most one is allowed", instr.Select, len(selected))
		}
		defer ctx.setFocus(item, 1, 1)()
		defer ctx.clearRule()()
	}
	node, ok := item.(goxml.XMLNode)
	if !ok {
		if item == nil {
			return nil
		}
		return ctx.appendItem(item)
	}
	if doc, ok := node.(*goxml.XMLDocument); ok && doc == nil {
		return nil
	}
	return ctx.shallowCopy(node, !instr.noNamespaces, !instr.noInherit, func() error {
		if _, ok := node.(*goxml.Element); ok {
			if err := ctx.applyAttributeSets(instr.UseAttributeSets); err != nil {
				return err
			}
		}
		return ctx.executeAll(instr.Children)
	})
}

// shallowCopy appends a copy of node to the current output. If it is an element
// or a document node, content writes its content. namespaces tells whether to
// copy the namespaces of an element, inherit whether its content inherits them.
func (ctx *TransformContext) shallowCopy(node goxml.XMLNode, namespaces, inherit bool, content func() error) error {
	switch n := node.(type) {
	case *goxml.XMLDocument:
		return ctx.constructDocument(content)
	case *goxml.Element:
		elt := goxml.NewElement()
		elt.Name, elt.Prefix = n.Name, n.Prefix
		copyNamespaces(elt, n, nil, namespaces)
		if !namespaces {
			// The prefix of the element is not a namespace node, see declareNamespace.
			defer func(prev *goxml.Element) { ctx.freePrefix = prev }(ctx.freePrefix)
			ctx.freePrefix = elt
		}
		return ctx.constructElement(elt, inherit, content)
	}
	return ctx.appendItem(copyNode(node))
}

// constructElement appends elt to the current output. content writes the
// attributes and children.
func (ctx *TransformContext) constructElement(elt *goxml.Element, inherit bool, content func() error) error {
	ctx.output().Append(elt)
	ctx.pushOutput(elt)
	if err := content(); err != nil {
		return err
	}
	ctx.popOutput()
	if !inherit {
		blockNamespaces(elt)
	}
	return nil
}

// Execute implements xsl:copy-of.
func (instr *XSLCopyOf) Execute(ctx *TransformContext) error {
	result, err := ctx.evalXPath(instr.Select)
	if err != nil {
		return fmt.Errorf("xsl:copy-of select='%s': %w", instr.Select, err)
	}
	for _, item := range result {
		if n, ok := item.(goxml.XMLNode); ok {
			item = copyTree(n, nil, !instr.noNamespaces)
		}
		if err := ctx.appendItem(item); err != nil {
			return fmt.Errorf("xsl:copy-of select='%s': %w", instr.Select, err)
		}
	}
	return nil
}

// copyNode returns a deep copy of n. The copy is new: it has no parent and no
// ID.
func copyNode(n goxml.XMLNode) goxml.XMLNode {
	return copyTree(n, nil, true)
}

// copyTree returns a deep copy of n like copyNode. parent is the copy of the
// parent if that is an element, otherwise nil. Without namespaces, the elements
// have only those that their names and attributes need.
func copyTree(n goxml.XMLNode, parent *goxml.Element, namespaces bool) goxml.XMLNode {
	switch t := n.(type) {
	case *goxml.XMLDocument:
		// The copy has the base URI of the original, but no document URI.
		doc := &goxml.XMLDocument{BaseURI: t.BaseURI}
		if doc.BaseURI == "" {
			doc.BaseURI = t.DocumentURI
		}
		for _, child := range t.Children() {
			doc.Append(copyTree(child, nil, namespaces))
		}
		return doc
	case *goxml.Element:
		elt := goxml.NewElement()
		elt.Name = t.Name
		elt.Prefix = t.Prefix
		elt.Line = t.Line
		elt.Pos = t.Pos
		copyNamespaces(elt, t, parent, namespaces)
		for _, attr := range t.Attributes() {
			appendAttribute(elt, attr)
		}
		for _, child := range t.Children() {
			elt.Append(copyTree(child, elt, namespaces))
		}
		if !namespaces {
			// The elements inherit only from the new parent of the tree.
			blockNamespaces(elt)
		}
		return elt
	case *goxml.Attribute:
		attr := *t
		attr.ID = 0
		attr.Parent = nil
		return &attr
	case goxml.CharData:
		t.ID = 0
		t.Parent = nil
		return t
	case goxml.Comment:
		t.ID = 0
		t.Parent = nil
		return t
	case goxml.ProcInst:
		t.ID = 0
		t.Parent = nil
		return t
	case goxml.NamespaceNode:
		t.ID = 0
		t.Parent = nil
		return t
	}
	return n
}

// copyNamespaces gives elt, a copy of src, the namespaces of src or only the one
// of its name. parent is like in copyTree.
func copyNamespaces(elt, src, parent *goxml.Element, all bool) {
	if !all {
		if uri := src.Namespaces[src.Prefix]; uri != "" && uri != xmlNS {
			elt.Namespaces[src.Prefix] = uri
		}
		return
	}
	for prefix, uri := range src.Namespaces {
		// An undeclaration only has an effect below the declaration.
		if uri != "" || parent != nil && parent.Namespaces[prefix] != "" {
			elt.Namespaces[prefix] = uri
		}
	}
}

// blockNamespaces prevents that the children of elt inherit its namespaces.
func blockNamespaces(elt *goxml.Element) {
	for _, child := range elt.Children() {
		c, ok := child.(*goxml.Element)
		if !ok {
			continue
		}
		for prefix, uri := range elt.Namespaces {
			if _, declared := c.Namespaces[prefix]; !declared && uri != "" {
				c.Namespaces[prefix] = ""
			}
		}
	}
}

// inheritNamespaces adds the namespaces of its parent to the new element elt
// (XSLT 3.0 §5.7.1).
func inheritNamespaces(elt, parent *goxml.Element) {
	if elt.Namespaces == nil {
		elt.Namespaces = make(map[string]string)
	}
	for prefix, uri := range parent.Namespaces {
		if _, declared := elt.Namespaces[prefix]; declared || uri == "" {
			continue
		}
		if prefix == "" && elt.Prefix == "" {
			uri = "" // the element is in no namespace
		}
		elt.Namespaces[prefix] = uri
	}
}

// appendAttribute appends a copy of attr to elt and makes sure that its
// namespace is declared.
func appendAttribute(elt *goxml.Element, attr *goxml.Attribute) {
	if attr.Namespace != "" {
		c := *attr
		c.Prefix = declareAttributePrefix(elt, attr.Prefix, attr.Namespace)
		attr = &c
	}
	elt.Append(attr)
}

// checkContentStart returns an error if an attribute or a namespace node cannot
// be added to the content of a node (XSLT 3.0 §5.7.1).
func (ctx *TransformContext) checkContentStart(what string) error {
	switch out := ctx.output().(type) {
	case *goxml.XMLDocument:
		return fmt.Errorf("XTDE0420: a document node cannot contain %s", what)
	case *goxml.Element:
		if len(out.Children()) > 0 {
			return fmt.Errorf("XTDE0410: %s cannot follow the children of the element %s", what, out.Name)
		}
	}
	return nil
}

// isNo reports whether the boolean attribute name of elt has the
// value no.
func isNo(elt *goxml.Element, name string) (bool, error) {
	yes, err := booleanAttr(elt, "xsl:"+elt.Name, name, true)
	return !yes, err
}

// literalNoInherit reports whether a literal result element has
// xsl:inherit-namespaces="no".
func literalNoInherit(elt *goxml.Element) (bool, error) {
	i := slices.IndexFunc(elt.Attributes(), func(a *goxml.Attribute) bool {
		return a.Name == "inherit-namespaces" && a.Namespace == xslNS
	})
	if i < 0 {
		return false, nil
	}
	value := elt.Attributes()[i].Value
	switch {
	case isYes(value):
		return false, nil
	case slices.Contains([]string{"no", "false", "0"}, strings.TrimSpace(value)):
		return true, nil
	}
	return false, fmt.Errorf("XTSE0020: xsl:inherit-namespaces='%s' is not a valid xs:boolean value (line %d)", value, elt.Line)
}
