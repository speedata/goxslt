package goxslt

import (
	"slices"

	"github.com/speedata/goxml"
)

// The formal meaning of a pattern P is that a node N matches if it is in the
// result of root(.)//(P). So there must be a context node from which the
// expression P selects N. All axes in patterns point downwards, therefore the
// context nodes are found among N and its ancestors, from right to left. Only the
// rooted patterns select the same nodes from everywhere.

// eachContext calls yield for the context nodes from which p selects node, until
// yield returns true. It reports whether that was the case. If p begins the
// pattern, first is true, and a node without a parent can be selected from
// itself: this is what the specification calls the axis child-or-top.
func eachContext(p Pattern, node goxml.XMLNode, ctx *MatchContext, first bool, yield func(goxml.XMLNode) bool) bool {
	if isRooted(p) {
		return p.Matches(node, ctx) && walkTree(documentRoot(node), true, yield)
	}
	switch p := p.(type) {
	case *AncestorQualifiedPattern:
		return eachContext(p.BasePattern, node, ctx, false, func(step goxml.XMLNode) bool {
			return p.eachUpper(step, func(upper goxml.XMLNode) bool {
				return eachContext(p.UpperPattern, upper, ctx, first, yield)
			})
		})
	case *PredicatePattern:
		// Most predicates have the same result for all context nodes.
		known, ok := false, false
		return eachContext(p.BasePattern, node, ctx, first, func(context goxml.XMLNode) bool {
			if !known {
				var depends bool
				ok, depends = p.holds(node, ctx, func() (int, int) { return p.position(node, context, ctx) })
				known = !depends
			}
			return ok && yield(context)
		})
	case *UnionPattern:
		return slices.ContainsFunc(p.Patterns, func(sub Pattern) bool {
			return eachContext(sub, node, ctx, first, yield)
		})
	case *intersectExceptPattern:
		left, right := p.left, p.right
		if !p.except && isRooted(left) {
			left, right = right, left // fewer context nodes
		}
		return eachContext(left, node, ctx, first, func(context goxml.XMLNode) bool {
			return selects(right, context, node, ctx, first) != p.except && yield(context)
		})
	case *axisPattern:
		return p.test.Matches(node, ctx) && p.eachContext(node, first, yield)
	}

	// A node test on the child or the attribute axis.
	if !p.Matches(node, ctx) {
		return false
	}
	if parent := node.GetParent(); parent != nil {
		return yield(parent)
	}
	return first && yield(node)
}

// selects reports whether p selects node from the context node.
func selects(p Pattern, context, node goxml.XMLNode, ctx *MatchContext, first bool) bool {
	if isRooted(p) {
		return p.Matches(node, ctx)
	}
	return eachContext(p, node, ctx, first, func(n goxml.XMLNode) bool { return sameNode(n, context) })
}

// isStart reports whether the evaluation of a pattern can start at the context
// node: root(.)// leads to all nodes except attributes and namespaces, unless
// these have no parent.
func isStart(context goxml.XMLNode) bool {
	return context.GetParent() == nil || !isAttributeOrNamespace(context)
}

func isAttributeOrNamespace(node goxml.XMLNode) bool {
	switch node.(type) {
	case *goxml.Attribute, goxml.NamespaceNode:
		return true
	}
	return false
}

// isRooted reports whether p does not depend on the context node: it begins with
// a slash, a variable or a function call.
func isRooted(p Pattern) bool {
	switch p := p.(type) {
	case *XPathPattern, *KeyPattern:
		return true
	case *NodeKindTest:
		return p.Kind == NodeDocument // the pattern /, document-node() is an axisPattern
	case *AncestorQualifiedPattern:
		return isRooted(p.UpperPattern)
	case *PredicatePattern:
		return isRooted(p.BasePattern)
	case *UnionPattern:
		return !slices.ContainsFunc(p.Patterns, func(sub Pattern) bool { return !isRooted(sub) })
	case *intersectExceptPattern:
		return isRooted(p.left) && isRooted(p.right)
	}
	return false
}

// hasRootedPart reports whether p can select nodes that are not below the context
// node, such as (b | /a/c).
func hasRootedPart(p Pattern) bool {
	if isRooted(p) {
		return true
	}
	switch p := p.(type) {
	case *AncestorQualifiedPattern:
		return hasRootedPart(p.BasePattern) || hasRootedPart(p.UpperPattern)
	case *PredicatePattern:
		return hasRootedPart(p.BasePattern)
	case *UnionPattern:
		return slices.ContainsFunc(p.Patterns, hasRootedPart)
	case *intersectExceptPattern:
		return hasRootedPart(p.left)
	}
	return false
}

// eachUpper calls yield for the nodes that UpperPattern has to match if step is
// the context node of BasePattern, until yield returns true.
func (p *AncestorQualifiedPattern) eachUpper(step goxml.XMLNode, yield func(goxml.XMLNode) bool) bool {
	if yield(step) {
		return true
	}
	if !p.UseAncestor || isAttributeOrNamespace(step) {
		return false // the axis descendant-or-self has no attributes
	}
	for anc := step.GetParent(); anc != nil; anc = anc.GetParent() {
		if yield(anc) {
			return true
		}
	}
	return false
}

// position returns the position of node in the sequence that BasePattern selects
// from the context node, and the size of the sequence.
func (p *PredicatePattern) position(node, context goxml.XMLNode, ctx *MatchContext) (pos, size int) {
	count := func(n goxml.XMLNode) {
		size++
		if pos == 0 && sameNode(n, node) {
			pos = size
		}
	}
	switch {
	case p.baseExpr != "":
		for _, n := range ctx.evaluateNodes(p.baseExpr, node) {
			count(n)
		}
	case sameNode(node, context) && !selects(p.BasePattern, context, node, ctx, false):
		return 1, 1 // the axis child-or-top
	default:
		eachSelected(p.BasePattern, context, ctx, count)
	}
	return pos, size
}

// eachSelected calls visit for the nodes that p selects from the context node,
// in document order.
func eachSelected(p Pattern, context goxml.XMLNode, ctx *MatchContext, visit func(goxml.XMLNode)) {
	matches := func(node goxml.XMLNode) bool { return selects(p, context, node, ctx, false) }
	visitMatching := func(node goxml.XMLNode) bool {
		if matches(node) {
			visit(node)
		}
		return false
	}
	switch p := p.(type) {
	case *PredicatePattern:
		var nodes []goxml.XMLNode
		eachSelected(p.BasePattern, context, ctx, func(node goxml.XMLNode) { nodes = append(nodes, node) })
		for i, node := range nodes {
			if ok, _ := p.holds(node, ctx, func() (int, int) { return i + 1, len(nodes) }); ok {
				visit(node)
			}
		}
		return
	case *axisPattern:
		p.eachSelected(context, ctx, visit)
		return
	case *AncestorQualifiedPattern, *UnionPattern, *intersectExceptPattern:
	default:
		// The candidates are children or attributes of the context node.
		matches = func(node goxml.XMLNode) bool { return p.Matches(node, ctx) }
	}
	switch kind, ok := childOrAttribute(p); {
	case !ok:
		start := context
		if hasRootedPart(p) {
			// This does not find the nodes of other trees: ($var | b)[2].
			start = documentRoot(context)
		}
		walkTree(start, true, visitMatching)
	case kind == NodeAttribute:
		if elt, ok := context.(*goxml.Element); ok {
			for _, attr := range elt.Attributes() {
				visitMatching(attr)
			}
		}
	default:
		for _, child := range context.Children() {
			visitMatching(child)
		}
	}
}

// childOrAttribute returns NodeAttribute if p selects only attributes of the
// context node and NodeElement if p selects only its children.
func childOrAttribute(p Pattern) (kind NodeKind, ok bool) {
	if isRooted(p) {
		return 0, false
	}
	switch p := p.(type) {
	case *PredicatePattern:
		return childOrAttribute(p.BasePattern)
	case *AncestorQualifiedPattern, *axisPattern:
		return 0, false
	case *intersectExceptPattern:
		return childOrAttribute(p.left)
	case *UnionPattern:
		for i, sub := range p.Patterns {
			k, ok := childOrAttribute(sub)
			if !ok || i > 0 && k != kind {
				return 0, false
			}
			kind = k
		}
		return kind, true
	}
	if p.MatchesNodeKind() == NodeAttribute {
		return NodeAttribute, true
	}
	return NodeElement, true
}

// walkTree calls yield for node and its descendants in document order until
// yield returns true. It reports whether that was the case.
func walkTree(node goxml.XMLNode, attributes bool, yield func(goxml.XMLNode) bool) bool {
	if yield(node) {
		return true
	}
	if elt, ok := node.(*goxml.Element); ok && attributes {
		for _, attr := range elt.Attributes() {
			if yield(attr) {
				return true
			}
		}
	}
	for _, child := range node.Children() {
		if walkTree(child, attributes, yield) {
			return true
		}
	}
	return false
}

// sameNode compares two nodes. Namespace nodes have no identity of their own.
func sameNode(a, b goxml.XMLNode) bool {
	if a.GetID() == b.GetID() {
		return true
	}
	nsA, ok := a.(goxml.NamespaceNode)
	if !ok || nsA.Parent == nil {
		return false
	}
	nsB, ok := b.(goxml.NamespaceNode)
	return ok && nsB.Parent != nil && nsA.Prefix == nsB.Prefix && nsA.Parent.GetID() == nsB.Parent.GetID()
}

// enter sets node as the value of current() if the matching starts with it. The
// result undoes this.
func (ctx *MatchContext) enter(node goxml.XMLNode) func() {
	if ctx == nil || ctx.current != nil {
		return func() {}
	}
	ctx.current = node
	return func() { ctx.current = nil }
}

// suspend must be called before the evaluation of an expression, which can call
// functions that match other patterns. The result undoes this.
func (ctx *MatchContext) suspend() func() {
	current := ctx.current
	ctx.current = nil
	return func() { ctx.current = current }
}

// evaluateNodes returns the nodes in the value of an expression with the context
// node node. An error means that there are none.
func (ctx *MatchContext) evaluateNodes(expr string, node goxml.XMLNode) []goxml.XMLNode {
	if ctx == nil || ctx.XPathEvalSequence == nil {
		return nil
	}
	current := ctx.current
	if current == nil {
		current = node
	}
	defer ctx.suspend()()
	result, err := ctx.XPathEvalSequence(expr, node, current)
	if err != nil {
		return nil
	}
	nodes := make([]goxml.XMLNode, 0, len(result))
	for _, item := range result {
		if n, ok := item.(goxml.XMLNode); ok {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

// --------------------------------------------------------------------------
// axisPattern — a step with an axis other than child and attribute
// --------------------------------------------------------------------------

type axisPattern struct {
	axis stepAxis
	test Pattern
}

func (p *axisPattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	return eachContext(p, node, ctx, true, isStart)
}

func (p *axisPattern) Fingerprint() string       { return p.test.Fingerprint() }
func (p *axisPattern) MatchesNodeKind() NodeKind { return p.test.MatchesNodeKind() }
func (p *axisPattern) DefaultPriority() float64  { return p.test.DefaultPriority() }

// eachContext is the function eachContext for a node that passes the test.
func (p *axisPattern) eachContext(node goxml.XMLNode, first bool, yield func(goxml.XMLNode) bool) bool {
	if p.axis == axisNamespace {
		if parent := node.GetParent(); parent != nil {
			return yield(parent)
		}
		return first && yield(node)
	}
	if p.axis != axisDescendant && yield(node) {
		return true
	}
	if p.axis == axisSelf || isAttributeOrNamespace(node) {
		return false
	}
	for anc := node.GetParent(); anc != nil; anc = anc.GetParent() {
		if yield(anc) {
			return true
		}
	}
	return false
}

// eachSelected is the function eachSelected for this pattern.
func (p *axisPattern) eachSelected(context goxml.XMLNode, ctx *MatchContext, visit func(goxml.XMLNode)) {
	visitMatching := func(node goxml.XMLNode) bool {
		if p.test.Matches(node, ctx) {
			visit(node)
		}
		return false
	}
	switch p.axis {
	case axisSelf:
		visitMatching(context)
	case axisDescendantOrSelf:
		walkTree(context, false, visitMatching)
	case axisDescendant:
		for _, child := range context.Children() {
			walkTree(child, false, visitMatching)
		}
	case axisNamespace:
		for _, node := range ctx.evaluateNodes("namespace::node()", context) {
			visitMatching(node)
		}
	}
}

// --------------------------------------------------------------------------
// intersectExceptPattern — a intersect b, a except b
// --------------------------------------------------------------------------

type intersectExceptPattern struct {
	left, right Pattern
	except      bool
}

func (p *intersectExceptPattern) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	defer ctx.enter(node)()
	if isRooted(p) {
		return p.left.Matches(node, ctx) && p.right.Matches(node, ctx) != p.except
	}
	return eachContext(p, node, ctx, true, isStart)
}

func (p *intersectExceptPattern) Fingerprint() string       { return p.left.Fingerprint() }
func (p *intersectExceptPattern) MatchesNodeKind() NodeKind { return p.left.MatchesNodeKind() }
func (p *intersectExceptPattern) DefaultPriority() float64  { return p.left.DefaultPriority() }

// --------------------------------------------------------------------------
// Node tests
// --------------------------------------------------------------------------

// anyNode is node() on an axis that also has documents or attributes. For the
// other axes see AnyNodeTest.
type anyNode struct{}

func (anyNode) Matches(node goxml.XMLNode, ctx *MatchContext) bool { return true }
func (anyNode) Fingerprint() string                                { return "" }
func (anyNode) MatchesNodeKind() NodeKind                          { return NodeGeneric }
func (anyNode) DefaultPriority() float64                           { return -0.5 }

// namespaceNodeTest matches the namespace nodes with a prefix or "*".
type namespaceNodeTest struct {
	prefix string
}

func (t namespaceNodeTest) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	ns, ok := node.(goxml.NamespaceNode)
	return ok && (t.prefix == "*" || t.prefix == ns.Prefix)
}

func (t namespaceNodeTest) Fingerprint() string       { return "" }
func (t namespaceNodeTest) MatchesNodeKind() NodeKind { return NodeGeneric }
func (t namespaceNodeTest) DefaultPriority() float64 {
	if t.prefix == "*" {
		return -0.5
	}
	return 0
}

// typedTest is a kind test with further conditions, such as element(a, xs:untyped)
// or document-node(element(a)).
type typedTest struct {
	Pattern                           // the test for the name or the kind of node
	matches  func(goxml.XMLNode) bool // nil if there is no other condition
	priority float64
}

func (t *typedTest) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	return t.Pattern.Matches(node, ctx) && (t.matches == nil || t.matches(node))
}

func (t *typedTest) DefaultPriority() float64 { return t.priority }
