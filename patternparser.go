package goxslt

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/speedata/goxpath"
)

// patternParser parses match patterns (XSLT 3.0 §5.5.2). The comments with
// numbers in brackets show the productions of the grammar.
type patternParser struct {
	s          string
	pos        int
	namespaces map[string]string // see patternNamespaces
}

// parseMatchPattern parses the value of an attribute that contains a pattern.
func parseMatchPattern(s string, namespaces map[string]string) (Pattern, error) {
	p := &patternParser{s: s, namespaces: namespaces}
	pat, err := p.pattern()
	if err != nil {
		return nil, err
	}
	if p.skip(); p.pos < len(s) {
		return nil, p.unexpected()
	}
	return pat, nil
}

// [1] Pattern30 ::= PredicatePattern | UnionExprP
// [2] PredicatePattern ::= "." PredicateList
func (p *patternParser) pattern() (Pattern, error) {
	if p.skip(); p.hasPrefix(".") && !p.hasPrefix("..") {
		p.pos++
		return p.predicates(&AnyNodeTest{AnyItem: true}, p.pos)
	}
	return p.unionExpr()
}

// [3] UnionExprP ::= IntersectExceptExprP (("union" | "|") IntersectExceptExprP)*
//
// A union has no nested unions, because each alternative becomes a template rule
// (see addTemplateRule).
func (p *patternParser) unionExpr() (Pattern, error) {
	var alternatives []Pattern
	for {
		pat, err := p.intersectExceptExpr()
		if err != nil {
			return nil, err
		}
		if nested, ok := pat.(*UnionPattern); ok {
			alternatives = append(alternatives, nested.Patterns...)
		} else {
			alternatives = append(alternatives, pat)
		}
		if !p.accept("|") && !p.acceptWord("union") {
			break
		}
	}
	if len(alternatives) == 1 {
		return alternatives[0], nil
	}
	return &UnionPattern{Patterns: alternatives}, nil
}

// [4] IntersectExceptExprP ::= PathExprP (("intersect" | "except") PathExprP)*
func (p *patternParser) intersectExceptExpr() (Pattern, error) {
	left, err := p.pathExpr()
	for err == nil {
		except := p.acceptWord("except")
		if !except && !p.acceptWord("intersect") {
			break
		}
		var right Pattern
		if right, err = p.pathExpr(); err == nil {
			left = &intersectExceptPattern{left: left, right: right, except: except}
		}
	}
	return left, err
}

// [5] PathExprP ::= RootedPath | ("/" RelativePathExprP?) | ("//" RelativePathExprP) | RelativePathExprP
func (p *patternParser) pathExpr() (Pattern, error) {
	start := p.skip()
	root := &NodeKindTest{Kind: NodeDocument}
	switch {
	case p.accept("//"):
		return p.relativePath(root, true)
	case p.accept("/"):
		// "/ union /*" is the path /union/*.
		if !p.atStep() {
			return root, nil
		}
		return p.relativePath(root, false)
	}

	pat, err := p.rootedStep()
	if err != nil {
		return nil, err
	}
	if pat == nil {
		return p.relativePath(nil, false)
	}
	if pat, err = p.predicates(pat, start); err != nil {
		return nil, err
	}
	if p.accept("//") {
		return p.relativePath(pat, true)
	}
	if p.accept("/") {
		return p.relativePath(pat, false)
	}
	return pat, nil
}

// [6] RootedPath ::= (VarRef | FunctionCallP) PredicateList (("/" | "//") RelativePathExprP)?
// [7] FunctionCallP ::= OuterFunctionName ArgumentListP
//
// rootedStep parses the variable or the function call. It returns nil if there
// is none.
func (p *patternParser) rootedStep() (Pattern, error) {
	if p.hasPrefix("$") {
		ref, err := p.argument()
		if err != nil {
			return nil, err
		}
		return newXPathPattern(ref, p.namespaces)
	}

	start := p.pos
	name := p.name()
	if name == "" || !p.accept("(") || isKindTestName(name) {
		p.pos = start
		return nil, nil
	}
	function, ok := p.outerFunction(name)
	if !ok {
		return nil, p.errorf("the function %s() is not allowed in a pattern", name)
	}
	var args []string
	if !p.accept(")") {
		for {
			arg, err := p.argument()
			if err != nil {
				return nil, err
			}
			args = append(args, arg)
			if p.accept(")") {
				break
			}
			if !p.accept(",") {
				return nil, p.unexpected()
			}
		}
	}
	if len(args) < function.minArgs || len(args) > function.maxArgs {
		return nil, p.errorf("wrong number of arguments for %s()", function.name)
	}
	if function.name == "key" && len(args) == 2 && !strings.HasPrefix(args[0], "$") {
		return &KeyPattern{KeyName: expandQName(literalValue(args[0]), p.namespaces), ValueExpr: args[1]}, nil
	}
	return newXPathPattern(function.name+"("+strings.Join(args, ", ")+")", p.namespaces)
}

// patternFunctions are the functions that a pattern can start with.
// [8] OuterFunctionName ::= "doc" | "id" | "element-with-id" | "key" | "root" | URIQualifiedName
var patternFunctions = []patternFunction{
	{"doc", 1, 1}, {"id", 1, 2}, {"element-with-id", 1, 2}, {"key", 2, 3}, {"root", 0, 0},
}

type patternFunction struct {
	name             string
	minArgs, maxArgs int
}

func (p *patternParser) outerFunction(name string) (patternFunction, bool) {
	const fnNS = "http://www.w3.org/2005/xpath-functions"
	local := name
	if rest, ok := strings.CutPrefix(name, "Q{"); ok {
		var uri string
		if uri, local, _ = strings.Cut(rest, "}"); strings.TrimSpace(uri) != fnNS {
			return patternFunction{}, false
		}
	} else if prefix, rest, ok := strings.Cut(name, ":"); ok {
		uri, declared := p.namespaces[prefix]
		if !declared {
			uri = predefinedNamespaces[prefix]
		}
		if local = rest; uri != fnNS {
			return patternFunction{}, false
		}
	}
	i := slices.IndexFunc(patternFunctions, func(f patternFunction) bool { return f.name == local })
	if i < 0 {
		return patternFunction{}, false
	}
	return patternFunctions[i], true
}

// [10] ArgumentP ::= VarRef | Literal
//
// argument returns the argument as XPath expression.
func (p *patternParser) argument() (string, error) {
	p.skip()
	start := p.pos
	switch c := p.peek(); {
	case c == '$':
		p.pos++
		p.skip()
		name := p.name()
		if name == "" {
			return "", p.unexpected()
		}
		return "$" + name, nil
	case c == '"' || c == '\'':
		if !p.stringLiteral() {
			return "", p.errorf("unterminated string literal")
		}
		return p.s[start:p.pos], nil
	case c >= '0' && c <= '9' || c == '.':
		digits := func() {
			for c := p.peek(); c >= '0' && c <= '9' || c == '.'; c = p.peek() {
				p.pos++
			}
		}
		digits()
		if p.hasPrefix("e") || p.hasPrefix("E") {
			p.pos++
			if p.hasPrefix("+") || p.hasPrefix("-") {
				p.pos++
			}
			digits()
		}
		return p.s[start:p.pos], nil
	}
	return "", p.errorf("the argument of a function must be a variable or a literal")
}

// literalValue returns the value of a string literal. Other arguments remain
// as they are.
func literalValue(arg string) string {
	if quote := arg[:1]; quote == `"` || quote == "'" {
		return strings.ReplaceAll(arg[1:len(arg)-1], quote+quote, quote)
	}
	return arg
}

// [11] RelativePathExprP ::= StepExprP (("/" | "//") StepExprP)*
//
// The path is relative to upper. Without upper, its first step is the start of
// the pattern.
func (p *patternParser) relativePath(upper Pattern, useAncestor bool) (Pattern, error) {
	for {
		step, err := p.step(upper == nil)
		if err != nil {
			return nil, err
		}
		if upper == nil {
			upper = step
		} else {
			upper = &AncestorQualifiedPattern{BasePattern: step, UpperPattern: upper, UseAncestor: useAncestor}
		}
		if useAncestor = p.accept("//"); !useAncestor && !p.accept("/") {
			return upper, nil
		}
	}
}

// atStep reports whether a step can start here.
func (p *patternParser) atStep() bool {
	start := p.skip()
	defer func() { p.pos = start }()
	return p.hasPrefix("@") || p.hasPrefix("*") || p.hasPrefix("(") || p.name() != ""
}

// [12] StepExprP ::= PostfixExprP | AxisStepP
// [13] PostfixExprP ::= ParenthesizedExprP PredicateList
// [14] ParenthesizedExprP ::= "(" UnionExprP ")"
// [15] AxisStepP ::= ForwardStepP PredicateList
func (p *patternParser) step(first bool) (Pattern, error) {
	start := p.skip()
	var pat Pattern
	var err error
	if p.accept("(") {
		if pat, err = p.unionExpr(); err == nil && !p.accept(")") {
			err = p.unexpected()
		}
	} else {
		pat, err = p.forwardStep(first)
	}
	if err != nil {
		return nil, err
	}
	return p.predicates(pat, start)
}

// predicates parses the predicates of base, whose text begins at start.
func (p *patternParser) predicates(base Pattern, start int) (Pattern, error) {
	for {
		p.skip()
		text := p.s[start:p.pos]
		if !p.accept("[") {
			return base, nil
		}
		expr, ok := p.until(']')
		if !ok {
			return nil, p.errorf("] is missing")
		}
		if err := checkPatternPrefixes(expr, p.namespaces); err != nil {
			return nil, p.syntaxError(err)
		}
		predicate := &PredicatePattern{BasePattern: base, PredicateExpr: expr}
		if isRooted(base) {
			predicate.baseExpr = text
		}
		base = predicate
	}
}

// stepAxis is the axis of a step of a pattern.
type stepAxis int

const (
	axisDefault stepAxis = iota // no axis in the pattern: child for most node tests
	axisChild
	axisAttribute
	axisSelf
	axisDescendant
	axisDescendantOrSelf
	axisNamespace
)

// [17] ForwardAxisP
var patternAxes = map[string]stepAxis{
	"child": axisChild, "attribute": axisAttribute, "self": axisSelf, "descendant": axisDescendant,
	"descendant-or-self": axisDescendantOrSelf, "namespace": axisNamespace,
}

// [16] ForwardStepP ::= (ForwardAxisP NodeTest) | AbbrevForwardStep
//
// A step with the child or the attribute axis is represented by its node test.
func (p *patternParser) forwardStep(first bool) (Pattern, error) {
	axis := axisDefault
	if p.accept("@") {
		axis = axisAttribute
	} else {
		start := p.pos
		if name := p.name(); name != "" && p.accept("::") {
			var ok bool
			if axis, ok = patternAxes[name]; !ok {
				return nil, p.errorf("the axis %s is not allowed in a pattern", name)
			}
		} else {
			p.pos = start
		}
	}

	p.skip()
	if p.hasPrefix("*") {
		p.pos++
		name := "*"
		if p.hasPrefix(":") && !p.hasPrefix("::") {
			p.pos++
			local := p.ncName()
			if local == "" {
				return nil, p.unexpected()
			}
			name += ":" + local
		}
		return p.nameTest(axis, name)
	}
	name := p.name()
	if name == "" {
		return nil, p.unexpected()
	}
	if !p.accept("(") {
		return p.nameTest(axis, name)
	}
	if !isKindTestName(name) {
		return nil, p.errorf("a call of %s() is only allowed at the beginning of a path", name)
	}
	arg, ok := p.until(')')
	if !ok {
		return nil, p.errorf(") is missing")
	}
	return p.kindTest(axis, name, strings.TrimSpace(withoutComments(arg)), first)
}

func (p *patternParser) nameTest(axis stepAxis, name string) (Pattern, error) {
	switch axis {
	case axisDefault, axisChild:
		return parseNameTest(name, NodeElement, p.namespaces)
	case axisAttribute:
		return parseNameTest(name, NodeAttribute, p.namespaces)
	case axisNamespace:
		return &axisPattern{axis, namespaceNodeTest{prefix: name}}, nil
	}
	test, err := parseNameTest(name, NodeElement, p.namespaces)
	if err != nil {
		return nil, err
	}
	return &axisPattern{axis, test}, nil
}

func isKindTestName(name string) bool {
	switch name {
	case "node", "text", "comment", "processing-instruction", "element", "attribute", "document-node",
		"schema-element", "schema-attribute", "namespace-node":
		return true
	}
	return false
}

// kindTest returns the step with a kind test. first is true at the beginning of
// a relative path, where document-node() is the context node.
func (p *patternParser) kindTest(axis stepAxis, name, arg string, first bool) (Pattern, error) {
	test, err := p.nodeTest(name, arg)
	if err != nil {
		return nil, err
	}
	kind := test.MatchesNodeKind()
	if axis == axisDefault {
		switch {
		case kind == NodeAttribute:
			axis = axisAttribute
		case name == "namespace-node":
			axis = axisNamespace
		case kind == NodeDocument && first:
			axis = axisSelf
		default:
			axis = axisChild
		}
	}
	switch axis {
	case axisChild:
		if name == "node" {
			return &AnyNodeTest{}, nil
		}
		if kind == NodeDocument || kind == NodeAttribute || name == "namespace-node" {
			return emptyPattern{}, nil
		}
		return test, nil
	case axisAttribute:
		if name == "node" {
			return &WildcardTest{Kind: NodeAttribute}, nil
		}
		if kind != NodeAttribute {
			return emptyPattern{}, nil
		}
		return test, nil
	case axisNamespace:
		if name != "node" && name != "namespace-node" {
			return emptyPattern{}, nil
		}
		return &axisPattern{axis, namespaceNodeTest{prefix: "*"}}, nil
	}
	return &axisPattern{axis, test}, nil
}

// nodeTest parses a kind test with the argument arg.
func (p *patternParser) nodeTest(name, arg string) (Pattern, error) {
	switch name {
	case "schema-element", "schema-attribute":
		// There are no schemas, so only the name counts.
		kind := NodeElement
		if name == "schema-attribute" {
			kind = NodeAttribute
		}
		if arg == "" || arg == "*" {
			return nil, p.errorf("%s() needs a name", name)
		}
		test, err := parseNameTest(arg, kind, p.namespaces)
		if err != nil {
			return nil, err
		}
		return &typedTest{Pattern: test, priority: 0.25}, nil
	case "processing-instruction":
		if arg == "" {
			return &NodeKindTest{Kind: NodeProcessingInstruction}, nil
		}
		target := literalValue(arg)
		if isNCName(arg) || target != arg && !strings.ContainsAny(target, `'"`) {
			return &PINameTest{Name: strings.TrimSpace(target)}, nil
		}
		return nil, p.errorf("invalid name of a processing instruction: %s", arg)
	}

	// This also checks the argument.
	matches, err := parseKindTest(name+"("+arg+")", p.namespaces)
	if err != nil {
		return nil, p.syntaxError(err)
	}
	switch name {
	case "node":
		return anyNode{}, nil
	case "text":
		return &NodeKindTest{Kind: NodeText}, nil
	case "comment":
		return &NodeKindTest{Kind: NodeComment}, nil
	case "namespace-node":
		return namespaceNodeTest{prefix: "*"}, nil
	case "document-node":
		test := &NodeKindTest{Kind: NodeDocument}
		if arg == "" {
			return test, nil
		}
		inner, elementArg, _ := strings.Cut(strings.TrimSuffix(arg, ")"), "(")
		element, err := p.nodeTest(strings.TrimSpace(inner), strings.TrimSpace(elementArg))
		if err != nil {
			return nil, err
		}
		return &typedTest{Pattern: test, matches: matches, priority: element.DefaultPriority()}, nil
	}

	kind := NodeElement
	if name == "attribute" {
		kind = NodeAttribute
	}
	nodeName, _, hasType := strings.Cut(arg, ",")
	if nodeName = strings.TrimSpace(nodeName); nodeName == "" {
		nodeName = "*"
	}
	test, err := parseNameTest(nodeName, kind, p.namespaces)
	if err != nil || !hasType {
		return test, err
	}
	priority := 0.25
	if nodeName == "*" {
		priority = 0
	}
	return &typedTest{Pattern: test, matches: matches, priority: priority}, nil
}

// --------------------------------------------------------------------------
// Tokens
// --------------------------------------------------------------------------

func (p *patternParser) errorf(format string, args ...any) error {
	return fmt.Errorf("XTSE0340: invalid pattern %s: %s", p.s, fmt.Sprintf(format, args...))
}

// syntaxError returns err, but a syntax error in an XPath expression or a kind
// test is a syntax error of the pattern.
func (p *patternParser) syntaxError(err error) error {
	if text, ok := strings.CutPrefix(err.Error(), "XPST0003: "); ok {
		return p.errorf("%s", text)
	}
	return err
}

func (p *patternParser) unexpected() error {
	if p.pos >= len(p.s) {
		return p.errorf("unexpected end")
	}
	return p.errorf("unexpected %q", p.s[p.pos:])
}

// peek returns the next byte or 0 at the end.
func (p *patternParser) peek() byte {
	if p.pos >= len(p.s) {
		return 0
	}
	return p.s[p.pos]
}

func (p *patternParser) hasPrefix(prefix string) bool {
	return strings.HasPrefix(p.s[p.pos:], prefix)
}

// skip skips whitespace and comments and returns the new position.
func (p *patternParser) skip() int {
	for {
		switch c := p.peek(); {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			p.pos++
		case p.hasPrefix("(:"):
			start := p.pos
			if !p.comment() {
				p.pos = start
				return start
			}
		default:
			return p.pos
		}
	}
}

// comment skips a comment, which can contain comments. It reports whether the
// comment has an end.
func (p *patternParser) comment() bool {
	for depth := 0; p.pos < len(p.s); {
		switch {
		case p.hasPrefix("(:"):
			depth++
			p.pos += 2
		case p.hasPrefix(":)"):
			depth--
			p.pos += 2
			if depth == 0 {
				return true
			}
		default:
			p.pos++
		}
	}
	return false
}

// stringLiteral skips a string literal and reports whether it has an end. A
// doubled quote in a literal looks like two literals.
func (p *patternParser) stringLiteral() bool {
	quote := p.s[p.pos]
	for p.pos < len(p.s) && p.s[p.pos] == quote {
		end := strings.IndexByte(p.s[p.pos+1:], quote)
		if end < 0 {
			return false
		}
		p.pos += end + 2
	}
	return true
}

// until returns the text up to the bracket or parenthesis that closes the
// current one and skips both.
func (p *patternParser) until(closing byte) (string, bool) {
	start, depth := p.pos, 0
	for p.pos < len(p.s) {
		switch c := p.s[p.pos]; {
		case c == '"' || c == '\'':
			if !p.stringLiteral() {
				return "", false
			}
			continue
		case p.hasPrefix("(:"):
			if !p.comment() {
				return "", false
			}
			continue
		case p.hasPrefix("Q{"):
			if end := strings.IndexByte(p.s[p.pos:], '}'); end > 0 {
				p.pos += end
			}
		case c == '[' || c == '(':
			depth++
		case c == ']' || c == ')':
			if depth == 0 {
				p.pos++
				return p.s[start : p.pos-1], c == closing
			}
			depth--
		}
		p.pos++
	}
	return "", false
}

// withoutComments replaces the comments in s, which has no string literals with
// comments, by spaces.
func withoutComments(s string) string {
	if !strings.Contains(s, "(:") {
		return s
	}
	var sb strings.Builder
	p := &patternParser{s: s}
	for p.pos < len(s) {
		if p.hasPrefix("(:") && p.comment() {
			sb.WriteByte(' ')
			continue
		}
		sb.WriteByte(s[p.pos])
		p.pos++
	}
	return sb.String()
}

// accept skips whitespace, comments and the symbol and reports whether it is
// there.
func (p *patternParser) accept(symbol string) bool {
	p.skip()
	if !p.hasPrefix(symbol) {
		return false
	}
	p.pos += len(symbol)
	return true
}

// acceptWord is like accept for an operator that is a name.
func (p *patternParser) acceptWord(word string) bool {
	start := p.skip()
	if p.ncName() == word {
		return true
	}
	p.pos = start
	return false
}

// name reads an EQName or a wildcard like p:* or Q{uri}*. It returns "" if
// there is none.
func (p *patternParser) name() string {
	start := p.pos
	if p.hasPrefix("Q{") {
		end := strings.IndexByte(p.s[p.pos:], '}')
		if end < 0 {
			return ""
		}
		p.pos += end + 1
	} else {
		if p.ncName() == "" {
			return ""
		}
		if !p.hasPrefix(":") || p.hasPrefix("::") {
			return p.s[start:p.pos]
		}
		p.pos++
	}
	if p.hasPrefix("*") {
		p.pos++
	} else if p.ncName() == "" {
		p.pos = start
		return ""
	}
	return p.s[start:p.pos]
}

func (p *patternParser) ncName() string {
	start := p.pos
	for p.pos < len(p.s) {
		r, size := utf8.DecodeRuneInString(p.s[p.pos:])
		if !isNCNameRune(r, p.pos == start) {
			break
		}
		p.pos += size
	}
	return p.s[start:p.pos]
}

// checkPatternPrefixes raises XPST0081 for an undeclared prefix in a name test
// of an XPath expression in a pattern, and XPST0003 for a syntax error. This has
// to happen at compile time: when a pattern is matched, an error only means that
// the node does not match.
func checkPatternPrefixes(expr string, namespaces map[string]string) error {
	known := maps.Clone(predefinedNamespaces)
	maps.Copy(known, namespaces)
	err := goxpath.CheckNameTests(expr, known)
	switch code, _ := goxpath.XPathErrorCode(err); code {
	case "XPST0081", "XPST0003":
		return err
	}
	return nil
}
