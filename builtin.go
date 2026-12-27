package goxslt

import (
	"fmt"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// Built-in template rules (XSLT 3.0 §6.7). The attribute on-no-match of xsl:mode
// selects one of these sets. The rules apply to items without a matching
// template rule.

// BuiltInRuleSet defines the fallback behavior when no user template matches.
type BuiltInRuleSet interface {
	Process(node goxml.XMLNode, ctx *TransformContext) error
}

// itemRuleSet is implemented by the rule sets that do not treat the items other
// than nodes like TextOnlyCopyRuleSet.
type itemRuleSet interface {
	processItem(item goxpath.Item, ctx *TransformContext) error
}

// builtInRules returns the rules for a value of on-no-match.
func builtInRules(onNoMatch string) BuiltInRuleSet {
	switch onNoMatch {
	case "shallow-copy":
		return &ShallowCopyRuleSet{}
	case "deep-copy":
		return &deepCopyRuleSet{}
	case "shallow-skip":
		return &shallowSkipRuleSet{}
	case "deep-skip":
		return &deepSkipRuleSet{}
	case "fail":
		return &failRuleSet{}
	}
	return &TextOnlyCopyRuleSet{}
}

// applyBuiltIn applies the templates of the current mode to nodes, with the
// parameters of the built-in rule.
func (ctx *TransformContext) applyBuiltIn(nodes []goxml.XMLNode) error {
	return ctx.ApplyTemplatesWithParams(ctx.CurrentMode, nodes, ctx.builtInParams)
}

// applyToMembers applies the templates of the current mode to the members of an
// array.
func (ctx *TransformContext) applyToMembers(array *goxpath.XPathArray) error {
	var members goxpath.Sequence
	for _, member := range array.Members {
		members = append(members, member...)
	}
	return ctx.applyTemplates(ctx.CurrentMode, members, ctx.builtInParams)
}

// applyToContent applies the templates of the current mode first to the
// attributes of elt and then to its children.
func (ctx *TransformContext) applyToContent(elt *goxml.Element) error {
	attrs := elt.Attributes()
	if len(attrs) > 0 {
		nodes := make([]goxml.XMLNode, len(attrs))
		for i, attr := range attrs {
			nodes[i] = attr
		}
		if err := ctx.applyBuiltIn(nodes); err != nil {
			return err
		}
	}
	return ctx.applyBuiltIn(elt.Children())
}

// TextOnlyCopyRuleSet has the default rules, on-no-match="text-only-copy".
type TextOnlyCopyRuleSet struct{}

func (b *TextOnlyCopyRuleSet) Process(node goxml.XMLNode, ctx *TransformContext) error {
	switch n := node.(type) {
	case *goxml.XMLDocument, *goxml.Element:
		return ctx.applyBuiltIn(n.Children())
	case goxml.CharData:
		ctx.appendText(n.Contents)
	case *goxml.Attribute:
		ctx.appendText(n.Value)
	}
	return nil
}

func (b *TextOnlyCopyRuleSet) processItem(item goxpath.Item, ctx *TransformContext) error {
	switch t := item.(type) {
	case *goxpath.XPathArray:
		return ctx.applyToMembers(t)
	case *goxpath.XPathMap, *goxpath.XPathFunction:
		return nil
	}
	ctx.appendText(goxpath.ItemStringvalue(item))
	return nil
}

// ShallowCopyRuleSet has the rules for on-no-match="shallow-copy".
type ShallowCopyRuleSet struct{}

func (b *ShallowCopyRuleSet) Process(node goxml.XMLNode, ctx *TransformContext) error {
	return ctx.shallowCopy(node, true, true, func() error {
		if elt, ok := node.(*goxml.Element); ok {
			return ctx.applyToContent(elt)
		}
		return ctx.applyBuiltIn(node.Children())
	})
}

func (b *ShallowCopyRuleSet) processItem(item goxpath.Item, ctx *TransformContext) error {
	return ctx.appendItem(item)
}

// deepCopyRuleSet has the rules for on-no-match="deep-copy".
type deepCopyRuleSet struct{}

func (b *deepCopyRuleSet) Process(node goxml.XMLNode, ctx *TransformContext) error {
	return ctx.appendItem(copyNode(node))
}

func (b *deepCopyRuleSet) processItem(item goxpath.Item, ctx *TransformContext) error {
	return ctx.appendItem(item)
}

// shallowSkipRuleSet has the rules for on-no-match="shallow-skip".
type shallowSkipRuleSet struct{}

func (b *shallowSkipRuleSet) Process(node goxml.XMLNode, ctx *TransformContext) error {
	switch n := node.(type) {
	case *goxml.XMLDocument:
		return ctx.applyBuiltIn(n.Children())
	case *goxml.Element:
		return ctx.applyToContent(n)
	}
	return nil
}

func (b *shallowSkipRuleSet) processItem(item goxpath.Item, ctx *TransformContext) error {
	if array, ok := item.(*goxpath.XPathArray); ok {
		return ctx.applyToMembers(array)
	}
	return nil
}

// deepSkipRuleSet has the rules for on-no-match="deep-skip".
type deepSkipRuleSet struct{}

func (b *deepSkipRuleSet) Process(node goxml.XMLNode, ctx *TransformContext) error {
	if doc, ok := node.(*goxml.XMLDocument); ok {
		return ctx.applyBuiltIn(doc.Children())
	}
	return nil
}

func (b *deepSkipRuleSet) processItem(goxpath.Item, *TransformContext) error { return nil }

// failRuleSet has the rules for on-no-match="fail".
type failRuleSet struct{}

func (b *failRuleSet) Process(node goxml.XMLNode, ctx *TransformContext) error {
	what := "node"
	switch n := node.(type) {
	case *goxml.XMLDocument:
		what = "document node"
	case *goxml.Element:
		what = "element " + n.Name
	case *goxml.Attribute:
		what = "attribute " + n.Name
	case goxml.CharData:
		what = "text node"
	case goxml.Comment:
		what = "comment"
	case goxml.ProcInst:
		what = "processing instruction " + n.Target
	}
	return noMatchError(what, ctx)
}

func (b *failRuleSet) processItem(item goxpath.Item, ctx *TransformContext) error {
	return noMatchError("atomic value, map, array or function", ctx)
}

func noMatchError(what string, ctx *TransformContext) error {
	return fmt.Errorf("XTDE0555: no template rule of %s matches the %s, and the mode has on-no-match=\"fail\"", ctx.CurrentMode.label(), what)
}

// processBuiltIn runs the built-in rule of the current mode for the item. The
// rule passes the parameters on to the templates it applies (§6.7).
func (ctx *TransformContext) processBuiltIn(mode *Mode, item goxpath.Item, values map[string]goxpath.Sequence) error {
	if mode.BuiltInRules == nil {
		return nil
	}
	saved := ctx.builtInParams
	ctx.builtInParams = values
	defer func() { ctx.builtInParams = saved }()
	if node, ok := item.(goxml.XMLNode); ok {
		return mode.BuiltInRules.Process(node, ctx)
	}
	if rules, ok := mode.BuiltInRules.(itemRuleSet); ok {
		return rules.processItem(item, ctx)
	}
	return (&TextOnlyCopyRuleSet{}).processItem(item, ctx)
}
