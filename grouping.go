package goxslt

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// currentGroupKey is the key in the Store of the XPath context for the current
// group, a *itemGroup. There is none outside of xsl:for-each-group.
const currentGroupKey = "current-group"

// itemGroup is a group of an xsl:for-each-group instruction (XSLT 3.0 §14).
type itemGroup struct {
	items  goxpath.Sequence
	key    goxpath.Sequence // the grouping key of the first item
	hasKey bool             // false for groups made by patterns
}

func init() {
	goxpath.RegisterFunction(&goxpath.Function{
		Name:      "current-group",
		Namespace: nsFN,
		F: func(ctx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			if g, _ := ctx.Store[currentGroupKey].(*itemGroup); g != nil {
				return g.items, nil
			}
			return nil, goxpath.NewXPathError("XTDE1061", "there is no current group")
		},
		DynamicCallError: "XTDE1061",
	})
	goxpath.RegisterFunction(&goxpath.Function{
		Name:      "current-grouping-key",
		Namespace: nsFN,
		F: func(ctx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			if g, _ := ctx.Store[currentGroupKey].(*itemGroup); g != nil && g.hasKey {
				return g.key, nil
			}
			return nil, goxpath.NewXPathError("XTDE1071", "there is no current grouping key")
		},
		DynamicCallError: "XTDE1071",
	})
}

// setCurrentGroup sets the current group in the current XPath context, which
// is nil if there is none, and returns a function that restores the old one.
func (ctx *TransformContext) setCurrentGroup(g *itemGroup) func() {
	xpCtx := ctx.XPath.Ctx
	if xpCtx.Store == nil {
		xpCtx.Store = make(map[any]any)
	}
	prev := xpCtx.Store[currentGroupKey]
	xpCtx.Store[currentGroupKey] = g
	return func() { xpCtx.Store[currentGroupKey] = prev }
}

// setFocus sets the context item, position and size, and returns a function
// that restores the old ones.
func (ctx *TransformContext) setFocus(item goxpath.Item, pos, size int) func() {
	xpCtx := ctx.XPath.Ctx
	prevNode, prevItem := ctx.CurrentNode, ctx.CurrentItem
	prevPos, prevSize := xpCtx.Pos, xpCtx.Size()
	if node, ok := item.(goxml.XMLNode); ok {
		ctx.CurrentNode, ctx.CurrentItem = node, nil
	} else {
		ctx.CurrentItem = item
	}
	xpCtx.Pos = pos
	xpCtx.SetSize(size)
	return func() {
		ctx.CurrentNode, ctx.CurrentItem = prevNode, prevItem
		xpCtx.Pos = prevPos
		xpCtx.SetSize(prevSize)
	}
}

func (instr *XSLForEachGroup) Execute(ctx *TransformContext) error {
	population, err := ctx.evalXPath(instr.Select)
	if err != nil {
		return fmt.Errorf("xsl:for-each-group select='%s': %w", instr.Select, err)
	}

	var groups []*itemGroup
	switch {
	case instr.GroupStartingPat != nil:
		for _, item := range population {
			if len(groups) == 0 || ctx.matchesItem(instr.GroupStartingPat, item) {
				groups = append(groups, &itemGroup{})
			}
			g := groups[len(groups)-1]
			g.items = append(g.items, item)
		}
	case instr.GroupEndingPat != nil:
		ended := true
		for _, item := range population {
			if ended {
				groups = append(groups, &itemGroup{})
			}
			g := groups[len(groups)-1]
			g.items = append(g.items, item)
			ended = ctx.matchesItem(instr.GroupEndingPat, item)
		}
	default:
		if groups, err = instr.groupByKey(ctx, population); err != nil {
			return err
		}
	}

	if len(instr.Sorts) > 0 {
		firstItems := make(goxpath.Sequence, len(groups))
		for i, g := range groups {
			firstItems[i] = g.items[0]
		}
		order, err := ctx.sortOrder(firstItems, instr.Sorts, func(i int) { ctx.setCurrentGroup(groups[i]) })
		if err != nil {
			return err
		}
		sorted := make([]*itemGroup, len(groups))
		for i, idx := range order {
			sorted[i] = groups[idx]
		}
		groups = sorted
	}

	for i, g := range groups {
		if err := instr.executeGroup(ctx, g, i+1, len(groups)); err != nil {
			return err
		}
	}
	return nil
}

func (instr *XSLForEachGroup) executeGroup(ctx *TransformContext, g *itemGroup, pos, size int) error {
	defer ctx.setCurrentGroup(g)()
	defer ctx.setFocus(g.items[0], pos, size)()
	return ctx.executeAll(instr.Children)
}

// groupByKey makes the groups for group-by and group-adjacent.
func (instr *XSLForEachGroup) groupByKey(ctx *TransformContext, population goxpath.Sequence) ([]*itemGroup, error) {
	if len(population) == 0 {
		return nil, nil
	}
	coll, err := instr.collation(ctx)
	if err != nil {
		return nil, err
	}
	adjacent := instr.GroupAdjacent != ""
	attr, expr := "group-by", instr.GroupBy
	if adjacent {
		attr, expr = "group-adjacent", instr.GroupAdjacent
	}

	var groups []*itemGroup
	byKey := make(map[string]*itemGroup)
	prevKey := ""
	for i, item := range population {
		value, err := ctx.groupingKey(expr, item, i+1, len(population))
		if err != nil {
			return nil, fmt.Errorf("xsl:for-each-group %s='%s': %w", attr, expr, err)
		}
		var keys []goxpath.Sequence
		switch {
		case instr.Composite:
			keys = []goxpath.Sequence{value}
		case adjacent && len(value) != 1:
			return nil, fmt.Errorf("XTTE1100: xsl:for-each-group group-adjacent='%s' has %d items instead of one", expr, len(value))
		default:
			for _, k := range value {
				keys = append(keys, goxpath.Sequence{k})
			}
		}
		seen := make(map[string]bool, len(keys))
		for _, key := range keys {
			k := compositeKey(key, coll)
			if seen[k] {
				continue
			}
			seen[k] = true
			g := byKey[k]
			if g == nil || adjacent && k != prevKey {
				g = &itemGroup{key: key, hasKey: true}
				byKey[k] = g
				groups = append(groups, g)
			}
			g.items = append(g.items, item)
			prevKey = k
		}
	}
	return groups, nil
}

// groupingKey evaluates a group-by or group-adjacent expression for an item of
// the population. The result is atomized, and xs:untypedAtomic is cast to
// xs:string.
func (ctx *TransformContext) groupingKey(expr string, item goxpath.Item, pos, size int) (goxpath.Sequence, error) {
	defer ctx.setFocus(item, pos, size)()
	value, err := ctx.evalXPath(expr)
	if err != nil {
		return nil, err
	}
	if value, err = anyAtomicType.Convert(value); err != nil {
		return nil, err
	}
	for i, k := range value {
		if u, ok := k.(goxpath.XSUntypedAtomic); ok {
			value[i] = string(u)
		}
	}
	return value, nil
}

// anyAtomicType atomizes in Convert and accepts all atomic values.
var anyAtomicType = goxpath.LookupAtomicType("anyAtomicType")

// collation returns the collation for the grouping keys.
func (instr *XSLForEachGroup) collation(ctx *TransformContext) (goxpath.Collation, error) {
	if len(instr.Collation.Parts) == 0 {
		return ctx.XPath.Ctx.Collation(), nil
	}
	uri, err := ctx.evalAVT(instr.Collation)
	if err != nil {
		return nil, fmt.Errorf("xsl:for-each-group collation: %w", err)
	}
	uri = strings.TrimSpace(uri)
	if u, err := url.Parse(uri); err == nil && !u.IsAbs() && ctx.baseURI() != "" {
		if uri, err = resolveURI(ctx.baseURI(), uri); err != nil {
			return nil, fmt.Errorf("XTDE1110: xsl:for-each-group collation: %w", err)
		}
	}
	coll, err := goxpath.ResolveCollation(uri)
	if err != nil {
		return nil, fmt.Errorf("XTDE1110: xsl:for-each-group collation: %w", err)
	}
	return coll, nil
}

// matchesItem reports whether the item matches the pattern. Values that are
// not nodes only match patterns that start with a dot, such as .[. > 3].
func (ctx *TransformContext) matchesItem(p Pattern, item goxpath.Item) bool {
	if node, ok := item.(goxml.XMLNode); ok {
		return p.Matches(node, ctx.MatchCtx)
	}
	switch t := p.(type) {
	case *AnyNodeTest:
		return t.AnyItem
	case *UnionPattern:
		for _, sub := range t.Patterns {
			if ctx.matchesItem(sub, item) {
				return true
			}
		}
	case *PredicatePattern:
		if !ctx.matchesItem(t.BasePattern, item) {
			return false
		}
		defer ctx.setFocus(item, 1, 1)()
		// The predicate can be a number, the position. An error means that
		// the item does not match.
		result, err := ctx.evalXPath(".[" + t.PredicateExpr + "]")
		return err == nil && len(result) > 0
	}
	return false
}
