package goxslt

import (
	"fmt"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// Conditional content construction (XSLT 3.0 §8.4–8.6): xsl:on-empty,
// xsl:on-non-empty and xsl:where-populated.

// XSLConditionalContent is a sequence constructor that contains xsl:on-empty
// or xsl:on-non-empty. compileChildren wraps such a sequence constructor in
// one XSLConditionalContent, because the instructions can only be evaluated
// together: first the ordinary instructions, then, depending on whether their
// result is empty, the xsl:on-empty or the xsl:on-non-empty instructions.
type XSLConditionalContent struct {
	Children []Instruction

	// snapshotVars is set if a variable binding follows an xsl:on-non-empty.
	// Such an xsl:on-non-empty runs with the variables as they were at its
	// position, not after all ordinary instructions.
	snapshotVars bool
}

// wrapConditionalContent checks the placement of xsl:on-empty in a compiled
// sequence constructor and wraps the sequence constructor in an
// XSLConditionalContent if it contains xsl:on-empty or xsl:on-non-empty.
func wrapConditionalContent(instructions []Instruction, parent *goxml.Element) ([]Instruction, error) {
	conditional, snapshot := false, false
	for i, instr := range instructions {
		if s, ok := instr.(*staticContext); ok {
			instr = s.Instructions[0]
		}
		switch instr.(type) {
		case *XSLOnEmpty:
			if i != len(instructions)-1 {
				return nil, fmt.Errorf("XTSE0010: xsl:on-empty must be the last instruction in a sequence constructor (line %d)", parent.Line)
			}
			conditional = true
		case *XSLOnNonEmpty:
			conditional = true
		case *XSLVariable:
			snapshot = snapshot || conditional
		}
	}
	if !conditional {
		return instructions, nil
	}
	return []Instruction{&XSLConditionalContent{Children: instructions, snapshotVars: snapshot}}, nil
}

// Execute evaluates the ordinary instructions into a temporary fragment. If
// their result consists only of vacuous items, the result is that of
// xsl:on-empty, if any. Otherwise it is the result of all instructions except
// xsl:on-empty, in document order.
func (instr *XSLConditionalContent) Execute(ctx *TransformContext) error {
	starts := make([]int, len(instr.Children))
	var snapshots map[int]*goxpath.Context
	list, err := ctx.collectItems(func(list *itemList) error {
		for i, child := range instr.Children {
			starts[i] = len(list.items)
			switch child.(type) {
			case *XSLOnEmpty:
				continue
			case *XSLOnNonEmpty:
				if instr.snapshotVars {
					if snapshots == nil {
						snapshots = make(map[int]*goxpath.Context)
					}
					snapshots[i] = goxpath.CopyContext(ctx.XPath.Ctx)
				}
				continue
			}
			if err := child.Execute(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	items := list.items

	empty := true
	for _, item := range items {
		if !isVacuous(item) {
			empty = false
			break
		}
	}
	if empty {
		if oe, ok := instr.Children[len(instr.Children)-1].(*XSLOnEmpty); ok {
			return oe.run(ctx)
		}
		return nil
	}

	for i, child := range instr.Children {
		switch t := child.(type) {
		case *XSLOnEmpty:
			continue
		case *XSLOnNonEmpty:
			if err := t.runWith(ctx, snapshots[i]); err != nil {
				return err
			}
			continue
		}
		end := len(items)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		for j := starts[i]; j < end; j++ {
			if err := ctx.transferItem(items[j]); err != nil {
				return err
			}
		}
	}
	return nil
}

// isVacuous reports whether an item of a temporary fragment is vacuous for
// xsl:on-empty and xsl:on-non-empty: a zero-length text node or string, or a
// document node without children.
func isVacuous(item goxpath.Item) bool {
	switch t := item.(type) {
	case goxml.CharData:
		return t.Contents == ""
	case *goxml.XMLDocument:
		return len(t.Children()) == 0
	case goxml.XMLNode, *goxpath.XPathMap, *goxpath.XPathFunction, *goxpath.XPathArray:
		return false
	}
	return goxpath.ItemStringvalue(item) == ""
}

// isDeemedEmpty reports whether xsl:where-populated drops an item of a
// temporary fragment: an element or document node without children, or a text node, string,
// attribute, comment or processing instruction whose string value is empty.
func isDeemedEmpty(item goxpath.Item) bool {
	switch t := item.(type) {
	case goxml.CharData:
		return t.Contents == ""
	case *goxml.Element:
		return len(t.Children()) == 0
	case *goxml.XMLDocument:
		return len(t.Children()) == 0
	case *goxml.Attribute:
		return t.Value == ""
	case goxml.Comment:
		return t.Contents == ""
	case goxml.ProcInst:
		return len(t.Inst) == 0
	case *goxpath.XPathArray:
		for _, member := range t.Members {
			for _, m := range member {
				if !isDeemedEmpty(m) {
					return false
				}
			}
		}
		return true
	case goxml.XMLNode, *goxpath.XPathMap, *goxpath.XPathFunction:
		return false
	}
	return goxpath.ItemStringvalue(item) == ""
}

// run evaluates xsl:on-empty: its select expression or its content.
func (instr *XSLOnEmpty) run(ctx *TransformContext) error {
	return ctx.withStaticContext("", instr.DefaultCollation, func() error {
		return runSelectOrChildren(ctx, instr.Select, instr.Children)
	})
}

// run evaluates xsl:on-non-empty: its select expression or its content.
func (instr *XSLOnNonEmpty) run(ctx *TransformContext) error {
	return ctx.withStaticContext("", instr.DefaultCollation, func() error {
		return runSelectOrChildren(ctx, instr.Select, instr.Children)
	})
}

// runWith evaluates xsl:on-non-empty in the XPath context xpctx, if not nil.
func (instr *XSLOnNonEmpty) runWith(ctx *TransformContext, xpctx *goxpath.Context) error {
	if xpctx == nil {
		return instr.run(ctx)
	}
	saved := ctx.XPath.Ctx
	ctx.XPath.Ctx = xpctx
	defer func() { ctx.XPath.Ctx = saved }()
	return instr.run(ctx)
}

func runSelectOrChildren(ctx *TransformContext, sel string, children []Instruction) error {
	if sel != "" {
		return (&XSLSequence{Select: sel}).Execute(ctx)
	}
	for _, child := range children {
		if err := child.Execute(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Execute runs xsl:on-empty outside a conditional sequence constructor. This
// does not happen with compiled stylesheets: compileChildren wraps the
// sequence constructor in an XSLConditionalContent.
func (instr *XSLOnEmpty) Execute(ctx *TransformContext) error {
	return instr.run(ctx)
}

// Execute runs xsl:on-non-empty outside a conditional sequence constructor,
// see XSLOnEmpty.Execute.
func (instr *XSLOnNonEmpty) Execute(ctx *TransformContext) error {
	return instr.run(ctx)
}

// Execute evaluates the content of xsl:where-populated and drops the items
// that are deemed empty.
func (instr *XSLWherePopulated) Execute(ctx *TransformContext) error {
	list, err := ctx.collectItems(func(*itemList) error {
		for _, child := range instr.Children {
			if err := child.Execute(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, item := range list.items {
		if isDeemedEmpty(item) {
			continue
		}
		if err := ctx.transferItem(item); err != nil {
			return err
		}
	}
	return nil
}

// transferItem appends an item of a temporary sequence to the current output.
// Text nodes keep adjacent atomic values apart; namespace nodes become
// namespace bindings of an output element.
func (ctx *TransformContext) transferItem(item goxpath.Item) error {
	switch t := item.(type) {
	case goxml.CharData:
		ctx.appendText(t.Contents)
		return nil
	case goxml.NamespaceNode:
		if elt, ok := ctx.output().(*goxml.Element); ok {
			if elt.Namespaces == nil {
				elt.Namespaces = make(map[string]string)
			}
			elt.Namespaces[t.Prefix] = t.URI
			return nil
		}
	}
	return ctx.appendItem(item)
}
