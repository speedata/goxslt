package goxslt

import (
	"maps"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// Construction of trees. The nodes that instructions create have no ID while
// their tree is under construction. When the tree is complete, or when a
// temporary fragment is about to become a sequence, finishTree gives them IDs
// in document order: XPath needs these for "is", "<<", union and the sorting
// of path results. So a node without an ID is new and may be moved, and a node
// with an ID is part of a finished tree and must not be changed.

// finishTree gives the new nodes in doc IDs in document order.
func finishTree(doc *goxml.XMLDocument) {
	if doc.ID == 0 {
		doc.ID = goxml.NewID()
	}
	finishNodes(doc.Children())
}

func finishNodes(nodes []goxml.XMLNode) {
	for i, n := range nodes {
		if n.GetID() != 0 {
			continue
		}
		switch t := n.(type) {
		case *goxml.XMLDocument:
			finishTree(t)
		case *goxml.Element:
			t.ID = goxml.NewID()
			finishNodes(t.Children())
		case *goxml.Attribute:
			t.ID = goxml.NewID()
		case goxml.CharData:
			t.ID = goxml.NewID()
			nodes[i] = t
		case goxml.Comment:
			t.ID = goxml.NewID()
			nodes[i] = t
		case goxml.ProcInst:
			t.ID = goxml.NewID()
			nodes[i] = t
		}
	}
}

// finishedItems returns the children of a temporary fragment as a sequence.
func finishedItems(fragDoc *goxml.XMLDocument) goxpath.Sequence {
	finishTree(fragDoc)
	var seq goxpath.Sequence
	for _, child := range fragDoc.Children() {
		seq = append(seq, child)
	}
	return seq
}

// copyNode returns a deep copy of n. The copy is new: it has no parent and no
// ID.
func copyNode(n goxml.XMLNode) goxml.XMLNode {
	switch t := n.(type) {
	case *goxml.XMLDocument:
		doc := &goxml.XMLDocument{}
		for _, child := range t.Children() {
			doc.Append(copyNode(child))
		}
		return doc
	case *goxml.Element:
		elt := goxml.NewElement()
		elt.Name = t.Name
		elt.Prefix = t.Prefix
		elt.Line = t.Line
		elt.Pos = t.Pos
		maps.Copy(elt.Namespaces, t.Namespaces)
		for _, attr := range t.Attributes() {
			elt.Append(attr)
		}
		for _, child := range t.Children() {
			elt.Append(copyNode(child))
		}
		return elt
	case *goxml.Attribute:
		attr := *t
		attr.ID = 0
		attr.Parent = nil
		return &attr
	case goxml.CharData:
		t.ID = 0
		return t
	case goxml.Comment:
		t.ID = 0
		return t
	case goxml.ProcInst:
		t.ID = 0
		return t
	}
	return n
}

// appendNode appends a node to the current output. In the content of a node,
// a document node is replaced by its children, and nodes of finished trees
// are copied (XSLT 3.0 §5.7.1). In a fragment that stands for a sequence, the
// node keeps its identity and its parent.
func (ctx *TransformContext) appendNode(n goxml.XMLNode) {
	out := ctx.output()
	if !ctx.isNodeContent(out) {
		if elt, ok := n.(*goxml.Element); ok && elt.ID != 0 {
			parent := elt.Parent
			out.Append(elt)
			elt.Parent = parent
			return
		}
		out.Append(n)
		return
	}
	if doc, ok := n.(*goxml.XMLDocument); ok {
		for _, child := range doc.Children() {
			ctx.appendNode(child)
		}
		return
	}
	if n.GetID() != 0 {
		n = copyNode(n)
	}
	out.Append(n)
}

// constructDocument runs body to construct the content of a document node. In
// the content of another node, the children of the document node would replace
// it, so body writes to the current output directly.
func (ctx *TransformContext) constructDocument(body func() error) error {
	if ctx.isNodeContent(ctx.output()) {
		return body()
	}
	doc := &goxml.XMLDocument{}
	ctx.contentDocs[doc] = true
	ctx.pushOutput(doc)
	err := body()
	ctx.popOutput()
	delete(ctx.contentDocs, doc)
	if err != nil {
		return err
	}
	ctx.appendNode(doc)
	return nil
}

// Execute implements xsl:document.
func (instr *XSLDocument) Execute(ctx *TransformContext) error {
	return ctx.constructDocument(func() error {
		return ctx.executeAll(instr.Children)
	})
}

func (ctx *TransformContext) executeAll(instructions []Instruction) error {
	for _, instr := range instructions {
		if err := instr.Execute(ctx); err != nil {
			return err
		}
	}
	return nil
}
