package goxslt

import (
	"maps"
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
	case *goxml.Attribute, *goxml.XMLDocument:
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
	if ctx != nil && ctx.current == nil {
		ctx.current = node
		defer func() { ctx.current = nil }()
	}
	if !p.BasePattern.Matches(node, ctx) {
		return false
	}
	parent := node.GetParent()
	if parent == nil {
		return false
	}
	if !p.UseAncestor {
		return p.UpperPattern.Matches(parent, ctx)
	}
	for anc := parent; anc != nil; anc = anc.GetParent() {
		if p.UpperPattern.Matches(anc, ctx) {
			return true
		}
	}
	return false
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
}

func (p *PredicatePattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	if ctx != nil && ctx.current == nil {
		ctx.current = node
		defer func() { ctx.current = nil }()
	}
	if !p.BasePattern.Matches(node, ctx) {
		return false
	}
	if p.PredicateExpr != "" {
		// Handle numeric positional predicates: [N] means position()=N
		// among siblings that match the base pattern.
		if want, err := strconv.Atoi(strings.TrimSpace(p.PredicateExpr)); err == nil {
			pos, _ := p.position(node, ctx)
			return pos == want
		}
		if ctx != nil && ctx.xpath != nil {
			return p.evaluate(node, ctx)
		}
	}
	if p.PredicateFunc != nil {
		return p.PredicateFunc(node, ctx)
	}
	return true
}

// evaluate evaluates the predicate. An error means that the node does not
// match.
func (p *PredicatePattern) evaluate(node goxml.XMLNode, ctx *MatchContext) bool {
	xpCtx, current := ctx.xpath.Ctx, ctx.current
	oldPos, oldSize := xpCtx.Pos, xpCtx.Size()
	defer func() {
		ctx.current = current
		xpCtx.Pos = oldPos
		xpCtx.SetSize(oldSize)
	}()
	// The position takes time, few predicates need it.
	pos, size := 1, 1
	hasPosition := strings.Contains(p.PredicateExpr, "position") || strings.Contains(p.PredicateExpr, "last")
	if hasPosition {
		pos, size = p.position(node, ctx)
	}
	xpCtx.Pos = pos
	xpCtx.SetSize(size)
	xpCtx.SetContextSequence(goxpath.Sequence{node})
	xpCtx.SetCurrentItem(current)
	ctx.current = nil // the predicate can call functions that match other patterns
	result, err := ctx.xpath.Evaluate(p.PredicateExpr)
	if err != nil {
		return false
	}
	if len(result) == 1 {
		if want, ok := goxpath.ToFloat64(result[0]); ok {
			if !hasPosition {
				ctx.current = current
				pos, _ = p.position(node, ctx)
			}
			return float64(pos) == want
		}
	}
	matches, err := goxpath.BooleanValue(result)
	return err == nil && matches
}

// position returns the position of node among the children of its parent (for
// an attribute: the attributes of the element) that match the base pattern, and
// their number.
func (p *PredicatePattern) position(node goxml.XMLNode, ctx *MatchContext) (pos, size int) {
	parent := node.GetParent()
	if parent == nil || isItemPattern(p.BasePattern) {
		return 1, 1 // the item is a sequence of its own
	}
	siblings := parent.Children()
	if elt, ok := parent.(*goxml.Element); ok {
		if _, isAttr := node.(*goxml.Attribute); isAttr {
			siblings = nil
			for _, attr := range elt.Attributes() {
				siblings = append(siblings, attr)
			}
		}
	}
	nodeID := node.GetID()
	for _, sibling := range siblings {
		if p.BasePattern.Matches(sibling, ctx) {
			size++
			if sibling.GetID() == nodeID {
				pos = size
			}
		}
	}
	return pos, size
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

func (p *UnionPattern) DefaultPriority() float64 { return -0.5 }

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
	nodes := ctx.KeyLookup(p.KeyName, p.ValueExpr)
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

// checkPatternPrefixes raises XPST0081 for an undeclared prefix in a name test
// of an XPath expression in a pattern. This has to happen at compile time: when
// a pattern is matched, an error only means that the node does not match.
func checkPatternPrefixes(expr string, namespaces map[string]string) error {
	known := maps.Clone(predefinedNamespaces)
	maps.Copy(known, namespaces)
	err := goxpath.CheckNameTests(expr, known)
	if code, _ := goxpath.XPathErrorCode(err); code == "XPST0081" {
		return err
	}
	return nil
}

func (p *XPathPattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	if ctx == nil || ctx.XPathEvalSequence == nil {
		return false
	}
	result, err := ctx.XPathEvalSequence(p.Expr, node)
	if err != nil {
		return false
	}
	nodeID := node.GetID()
	for _, item := range result {
		if n, ok := item.(goxml.XMLNode); ok && n.GetID() == nodeID {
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
