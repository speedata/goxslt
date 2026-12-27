package goxslt

import (
	"strconv"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// --------------------------------------------------------------------------
// NameTest — matches element or attribute by local name + optional namespace
// --------------------------------------------------------------------------

// NameTest matches an element or attribute by local name (and optionally
// namespace URI). Corresponds to patterns like match="book" or match="svg:rect".
type NameTest struct {
	LocalName    string
	NamespaceURI string // empty = no namespace
	Kind         NodeKind
}

func (p *NameTest) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	switch p.Kind {
	case NodeElement:
		elt, ok := node.(*goxml.Element)
		return ok && elt.Name == p.LocalName && elt.Namespaces[elt.Prefix] == p.NamespaceURI
	case NodeAttribute:
		attr, ok := node.(*goxml.Attribute)
		return ok && attr.Name == p.LocalName && attr.Namespace == p.NamespaceURI
	}
	return false
}

func (p *NameTest) Fingerprint() string       { return p.LocalName }
func (p *NameTest) MatchesNodeKind() NodeKind { return p.Kind }
func (p *NameTest) DefaultPriority() float64  { return 0.0 }

// --------------------------------------------------------------------------
// NodeKindTest — matches any node of a given kind (text(), comment(), etc.)
// --------------------------------------------------------------------------

type NodeKindTest struct {
	Kind NodeKind
}

func (p *NodeKindTest) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	return NodeKindOf(node) == p.Kind
}

func (p *NodeKindTest) Fingerprint() string       { return "" }
func (p *NodeKindTest) MatchesNodeKind() NodeKind { return p.Kind }
func (p *NodeKindTest) DefaultPriority() float64  { return -0.5 }

// --------------------------------------------------------------------------
// AnyNodeTest — matches any node (match="node()" and match=".")
// --------------------------------------------------------------------------

type AnyNodeTest struct {
	AnyItem bool // the pattern ".", which also matches items that are not nodes
}

func (p *AnyNodeTest) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	if p.AnyItem {
		return true
	}
	// node() in a match pattern matches element, text, comment, PI — but NOT
	// attributes, namespace nodes, or the document node.
	switch node.(type) {
	case *goxml.Attribute, goxml.NamespaceNode, *goxml.XMLDocument:
		return false
	default:
		return true
	}
}
func (p *AnyNodeTest) Fingerprint() string       { return "" }
func (p *AnyNodeTest) MatchesNodeKind() NodeKind { return NodeGeneric }
func (p *AnyNodeTest) DefaultPriority() float64 {
	if p.AnyItem {
		return -1
	}
	return -0.5
}

// isItemPattern reports whether p is the pattern ".", with or without
// predicates.
func isItemPattern(p Pattern) bool {
	switch t := p.(type) {
	case *AnyNodeTest:
		return t.AnyItem
	case *PredicatePattern:
		return isItemPattern(t.BasePattern)
	}
	return false
}

// --------------------------------------------------------------------------
// WildcardTest — matches any element or any attribute (match="*")
// --------------------------------------------------------------------------

type WildcardTest struct {
	Kind NodeKind // NodeElement or NodeAttribute
}

func (p *WildcardTest) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	return NodeKindOf(node) == p.Kind
}

func (p *WildcardTest) Fingerprint() string       { return "" }
func (p *WildcardTest) MatchesNodeKind() NodeKind { return p.Kind }
func (p *WildcardTest) DefaultPriority() float64  { return -0.5 }

// --------------------------------------------------------------------------
// NamespaceWildcardTest — matches elements/attributes in a namespace (ns:*)
// --------------------------------------------------------------------------

type NamespaceWildcardTest struct {
	NamespaceURI string
	Kind         NodeKind
}

func (p *NamespaceWildcardTest) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	switch p.Kind {
	case NodeElement:
		elt, ok := node.(*goxml.Element)
		if !ok {
			return false
		}
		return elt.Namespaces[elt.Prefix] == p.NamespaceURI
	case NodeAttribute:
		attr, ok := node.(*goxml.Attribute)
		if !ok {
			return false
		}
		return attr.Namespace == p.NamespaceURI
	}
	return false
}

func (p *NamespaceWildcardTest) Fingerprint() string       { return "" }
func (p *NamespaceWildcardTest) MatchesNodeKind() NodeKind { return p.Kind }
func (p *NamespaceWildcardTest) DefaultPriority() float64  { return -0.25 }

// --------------------------------------------------------------------------
// emptyPattern — a pattern that matches no node, such as child::attribute()
// --------------------------------------------------------------------------

type emptyPattern struct{}

func (emptyPattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool { return false }
func (emptyPattern) Fingerprint() string                                { return "" }
func (emptyPattern) MatchesNodeKind() NodeKind                          { return NodeGeneric }
func (emptyPattern) DefaultPriority() float64                           { return -0.5 }

// --------------------------------------------------------------------------
// LocalWildcardTest — *:local, a local name in any namespace
// --------------------------------------------------------------------------

type LocalWildcardTest struct {
	LocalName string
	Kind      NodeKind
}

func (p *LocalWildcardTest) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	switch p.Kind {
	case NodeElement:
		elt, ok := node.(*goxml.Element)
		return ok && elt.Name == p.LocalName
	case NodeAttribute:
		attr, ok := node.(*goxml.Attribute)
		return ok && attr.Name == p.LocalName
	}
	return false
}

func (p *LocalWildcardTest) Fingerprint() string       { return p.LocalName }
func (p *LocalWildcardTest) MatchesNodeKind() NodeKind { return p.Kind }
func (p *LocalWildcardTest) DefaultPriority() float64  { return -0.25 }

// --------------------------------------------------------------------------
// AncestorQualifiedPattern — path patterns like match="book/title" or
// match="chapter//para"
// --------------------------------------------------------------------------

type AncestorQualifiedPattern struct {
	BasePattern  Pattern // for the node itself (e.g. "title")
	UpperPattern Pattern // for the parent/ancestor (e.g. "book")
	UseAncestor  bool    // false = parent only (/), true = any ancestor (//)
}

func (p *AncestorQualifiedPattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	defer ctx.enter(node)()
	return eachContext(p.BasePattern, node, ctx, false, func(step goxml.XMLNode) bool {
		return p.eachUpper(step, func(upper goxml.XMLNode) bool { return p.UpperPattern.Matches(upper, ctx) })
	})
}

func (p *AncestorQualifiedPattern) Fingerprint() string       { return p.BasePattern.Fingerprint() }
func (p *AncestorQualifiedPattern) MatchesNodeKind() NodeKind { return p.BasePattern.MatchesNodeKind() }
func (p *AncestorQualifiedPattern) DefaultPriority() float64  { return 0.5 }

// --------------------------------------------------------------------------
// PredicatePattern — base pattern + predicate filter (match="book[@lang='en']")
// --------------------------------------------------------------------------

type PredicatePattern struct {
	BasePattern   Pattern
	PredicateExpr string // XPath expression from the match pattern
	PredicateFunc func(node goxml.XMLNode, ctx *MatchContext) bool

	baseExpr string // BasePattern as XPath expression if it is rooted, see isRooted
}

func (p *PredicatePattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	defer ctx.enter(node)()
	switch {
	case isItemPattern(p):
		// The item is a sequence of its own.
		if !p.BasePattern.Matches(node, ctx) {
			return false
		}
		ok, _ := p.holds(node, ctx, func() (int, int) { return 1, 1 })
		return ok
	case isRooted(p):
		if !p.BasePattern.Matches(node, ctx) {
			return false
		}
		ok, _ := p.holds(node, ctx, func() (int, int) { return p.position(node, nil, ctx) })
		return ok
	}
	return eachContext(p, node, ctx, true, isStart)
}

// holds reports whether the predicate is true for node. The function position
// returns the position of node in the sequence to be filtered and its size, it
// is called if the predicate depends on it. An error means that the node does
// not match.
func (p *PredicatePattern) holds(node goxml.XMLNode, ctx *MatchContext, position func() (pos, size int)) (ok, depends bool) {
	if want, err := strconv.Atoi(strings.TrimSpace(p.PredicateExpr)); err == nil {
		pos, _ := position()
		return pos == want, true
	}
	if p.PredicateExpr == "" || ctx == nil || ctx.xpath == nil {
		return p.PredicateFunc == nil || p.PredicateFunc(node, ctx), false
	}

	// The position takes time, few predicates need it.
	pos, size := 1, 1
	hasPosition := strings.Contains(p.PredicateExpr, "position") || strings.Contains(p.PredicateExpr, "last")
	if hasPosition {
		pos, size = position()
	}
	xpCtx := ctx.xpath.Ctx
	oldPos, oldSize := xpCtx.Pos, xpCtx.Size()
	xpCtx.Pos = pos
	xpCtx.SetSize(size)
	xpCtx.SetContextSequence(goxpath.Sequence{node})
	xpCtx.SetCurrentItem(ctx.current)
	resume := ctx.suspend()
	result, err := ctx.xpath.Evaluate(p.PredicateExpr)
	resume()
	xpCtx.Pos = oldPos
	xpCtx.SetSize(oldSize)
	if err != nil {
		return false, hasPosition
	}
	if len(result) == 1 {
		if want, ok := goxpath.ToFloat64(result[0]); ok {
			if !hasPosition {
				pos, _ = position()
			}
			return float64(pos) == want, true
		}
	}
	matches, err := goxpath.BooleanValue(result)
	return err == nil && matches, hasPosition
}

func (p *PredicatePattern) Fingerprint() string       { return p.BasePattern.Fingerprint() }
func (p *PredicatePattern) MatchesNodeKind() NodeKind { return p.BasePattern.MatchesNodeKind() }
func (p *PredicatePattern) DefaultPriority() float64 {
	if isItemPattern(p.BasePattern) {
		return 1
	}
	return 0.5
}

// --------------------------------------------------------------------------
// UnionPattern — match="a | b"
// --------------------------------------------------------------------------

// UnionPattern matches if any sub-pattern matches. In XSLT, union patterns
// are typically split into separate rules during compilation (each branch gets
// its own Rule with the same template but different Part numbers). This type
// is provided for cases where you want to keep them together.
type UnionPattern struct {
	Patterns []Pattern
}

func (p *UnionPattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	for _, sub := range p.Patterns {
		if sub.Matches(node, ctx) {
			return true
		}
	}
	return false
}

func (p *UnionPattern) Fingerprint() string { return "" }

func (p *UnionPattern) MatchesNodeKind() NodeKind {
	if len(p.Patterns) == 0 {
		return NodeGeneric
	}
	kind := p.Patterns[0].MatchesNodeKind()
	for _, sub := range p.Patterns[1:] {
		if sub.MatchesNodeKind() != kind {
			return NodeGeneric
		}
	}
	return kind
}

// DefaultPriority is only used for a union in a larger pattern, such as
// (a|b) except c. Otherwise each alternative has a priority of its own, see
// addTemplateRule.
func (p *UnionPattern) DefaultPriority() float64 {
	priority := -0.5
	for _, sub := range p.Patterns {
		priority = max(priority, sub.DefaultPriority())
	}
	return priority
}

// --------------------------------------------------------------------------
// KeyPattern — matches nodes that are in the result of a key() call
// --------------------------------------------------------------------------

// KeyPattern matches a node if it appears in the result of
// key(KeyName, ValueExpr). Used for match="key('k', 'val')" patterns.
type KeyPattern struct {
	KeyName   string // expanded key name
	ValueExpr string // second argument (string literal or XPath expression)
}

func (p *KeyPattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	if ctx == nil || ctx.KeyLookup == nil {
		return false
	}
	defer ctx.suspend()()
	nodes := ctx.KeyLookup(p.KeyName, p.ValueExpr, node)
	nodeID := node.GetID()
	for _, n := range nodes {
		if n.GetID() == nodeID {
			return true
		}
	}
	return false
}

func (p *KeyPattern) Fingerprint() string       { return "" }
func (p *KeyPattern) MatchesNodeKind() NodeKind { return NodeGeneric }
func (p *KeyPattern) DefaultPriority() float64  { return 0.5 }

// --------------------------------------------------------------------------
// XPathPattern — matches by evaluating an XPath expression (e.g. id(), doc())
// --------------------------------------------------------------------------

type XPathPattern struct {
	Expr       string
	Namespaces map[string]string
}

func newXPathPattern(expr string, namespaces map[string]string) (Pattern, error) {
	if err := checkPatternPrefixes(expr, namespaces); err != nil {
		return nil, err
	}
	return &XPathPattern{Expr: expr, Namespaces: namespaces}, nil
}

func (p *XPathPattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	for _, n := range ctx.evaluateNodes(p.Expr, node) {
		if sameNode(n, node) {
			return true
		}
	}
	return false
}

func (p *XPathPattern) Fingerprint() string       { return "" }
func (p *XPathPattern) MatchesNodeKind() NodeKind { return NodeGeneric }
func (p *XPathPattern) DefaultPriority() float64  { return 0.5 }

// --------------------------------------------------------------------------
// PINameTest — matches processing-instruction by target name
// --------------------------------------------------------------------------

type PINameTest struct {
	Name string // target name to match
}

func (p *PINameTest) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	pi, ok := node.(goxml.ProcInst)
	if !ok {
		return false
	}
	return pi.Target == p.Name
}

func (p *PINameTest) Fingerprint() string       { return p.Name }
func (p *PINameTest) MatchesNodeKind() NodeKind { return NodeProcessingInstruction }
func (p *PINameTest) DefaultPriority() float64  { return 0.0 }
