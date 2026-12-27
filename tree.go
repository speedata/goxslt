package goxslt

import "github.com/speedata/goxml"

// Construction of trees. The nodes that instructions create have no ID while
// their tree is under construction. When the tree is complete, or when a
// temporary fragment is about to become a sequence, finishTree gives them IDs
// in document order and the inherited namespaces. XPath needs the IDs for "is", "<<", union and the sorting
// of path results. So a node without an ID is new and may be moved, and a node
// with an ID is part of a finished tree and must not be changed.

// finishTree gives the new nodes in doc IDs in document order.
func finishTree(doc *goxml.XMLDocument) {
	if doc.ID == 0 {
		doc.ID = goxml.NewID()
	}
	finishNodes(doc.Children())
}

// finishElement gives the content of a new element IDs and the namespaces that
// it inherits.
func finishElement(elt *goxml.Element) {
	for _, child := range elt.Children() {
		if c, ok := child.(*goxml.Element); ok && c.ID == 0 {
			inheritNamespaces(c, elt)
		}
	}
	finishNodes(elt.Children())
}

func finishNodes(nodes []goxml.XMLNode) {
	for i, n := range nodes {
		nodes[i] = finishNode(n)
	}
}

// finishNode gives a new node and its descendants IDs. It returns the node,
// because some node types are values.
func finishNode(n goxml.XMLNode) goxml.XMLNode {
	if n.GetID() != 0 {
		return n
	}
	switch t := n.(type) {
	case *goxml.XMLDocument:
		finishTree(t)
	case *goxml.Element:
		t.ID = goxml.NewID()
		finishElement(t)
	case *goxml.Attribute:
		t.ID = goxml.NewID()
	case goxml.CharData:
		t.ID = goxml.NewID()
		return t
	case goxml.Comment:
		t.ID = goxml.NewID()
		return t
	case goxml.ProcInst:
		t.ID = goxml.NewID()
		return t
	case goxml.NamespaceNode:
		t.ID = goxml.NewID()
		return t
	}
	return n
}

// appendNode appends a node to the current output. In the content of a node,
// a document node is replaced by its children, nodes of finished trees are
// copied, zero-length text nodes are dropped, and attributes and namespace nodes
// must come before the children (XSLT 3.0 §5.7.1). In a sequence of items, the
// node keeps its identity and its parent.
func (ctx *TransformContext) appendNode(n goxml.XMLNode) error {
	out := ctx.output()
	if !ctx.isNodeContent(out) {
		out.Append(n)
		return nil
	}
	switch t := n.(type) {
	case *goxml.XMLDocument:
		// Even an empty document node separates atomic values.
		delete(ctx.lastAtomic, out)
		for _, child := range t.Children() {
			if err := ctx.appendNode(child); err != nil {
				return err
			}
		}
		return nil
	case *goxml.Attribute:
		if err := ctx.checkContentStart("the attribute " + t.Name); err != nil {
			return err
		}
		appendAttribute(out.(*goxml.Element), t)
		return nil
	case goxml.NamespaceNode:
		if err := ctx.checkContentStart("a namespace node"); err != nil {
			return err
		}
		return ctx.declareNamespace(out.(*goxml.Element), t.Prefix, t.URI)
	case goxml.CharData:
		ctx.appendText(t.Contents)
		return nil
	}
	if n.GetID() != 0 {
		n = copyNode(n)
	}
	out.Append(n)
	return nil
}

// constructDocument appends a document node, whose content body writes, to the
// current output. In the content of another node, its children replace it.
func (ctx *TransformContext) constructDocument(body func() error) error {
	doc := &goxml.XMLDocument{BaseURI: ctx.baseURI()}
	ctx.pushOutput(doc)
	err := body()
	ctx.popOutput()
	if err != nil {
		return err
	}
	return ctx.appendNode(doc)
}

// Execute implements xsl:document.
func (instr *XSLDocument) Execute(ctx *TransformContext) error {
	return ctx.constructDocument(func() error {
		return ctx.executeAll(instr.Children)
	})
}
