package goxslt

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// xsl:number (XSLT 3.0 §12). The numbering sequences are in goxpath
// (NumberFormat).

// XSLNumber writes a formatted number.
type XSLNumber struct {
	location
	Select   string  // XPath expression selecting the node to count from (default: context node)
	Value    string  // XPath expression for the numbers, they are not counted
	Level    string  // "single" (default), "multiple", "any"
	CountPat Pattern // nodes to count (nil means nodes like the selected one)
	FromPat  Pattern // where to start counting (nil means the root)

	Format            *AVT // nil if there is no such attribute, as for the others
	Lang              *AVT
	LetterValue       *AVT
	Ordinal           *AVT
	StartAt           *AVT
	GroupingSeparator *AVT
	GroupingSize      *AVT

	BackwardsCompatible bool // XSLT 1.0 behavior: only the first item of the value, NaN is no error
}

// numberAVTs returns the attributes that are attribute value templates.
func (instr *XSLNumber) numberAVTs() map[string]**AVT {
	return map[string]**AVT{
		"format": &instr.Format, "lang": &instr.Lang, "letter-value": &instr.LetterValue,
		"ordinal": &instr.Ordinal, "start-at": &instr.StartAt,
		"grouping-separator": &instr.GroupingSeparator, "grouping-size": &instr.GroupingSize,
	}
}

func compileNumber(elt *goxml.Element) (*XSLNumber, error) {
	instr := &XSLNumber{Level: "single", BackwardsCompatible: effectiveVersion(elt) < 2}
	avts := instr.numberAVTs()
	for _, attr := range elt.Attributes() {
		if attr.Namespace != "" {
			continue
		}
		var err error
		switch attr.Name {
		case "value":
			instr.Value = attr.Value
			for _, other := range []string{"select", "level", "count", "from"} {
				if hasAttr(elt, other) {
					return nil, fmt.Errorf("XTSE0975: xsl:number must not have both value and %s (line %d)", other, elt.Line)
				}
			}
		case "select":
			instr.Select = attr.Value
		case "level":
			instr.Level = strings.TrimSpace(attr.Value)
			if !slices.Contains([]string{"single", "multiple", "any"}, instr.Level) {
				return nil, fmt.Errorf("XTSE0020: xsl:number level='%s' is not single, multiple or any (line %d)", attr.Value, elt.Line)
			}
		case "count":
			instr.CountPat, err = parseMatchPattern(attr.Value, patternNamespaces(elt))
		case "from":
			instr.FromPat, err = parseMatchPattern(attr.Value, patternNamespaces(elt))
		default:
			avt := avts[attr.Name]
			if avt == nil {
				continue
			}
			if *avt, err = parseAVTAttr(attr.Value); err == nil && (*avt).isStatic() {
				if checkNumberAttribute(attr.Name, attr.Value) != nil {
					err = fmt.Errorf("XTSE0020: invalid value (line %d)", elt.Line)
				}
			}
		}
		if err != nil {
			return nil, fmt.Errorf("XSLT: xsl:number %s='%s': %w", attr.Name, attr.Value, err)
		}
	}
	return instr, nil
}

var (
	startAtRegexp  = regexp.MustCompile(`^-?[0-9]+(\s+-?[0-9]+)*$`)
	languageRegexp = regexp.MustCompile(`^([a-zA-Z]{1,8}(-[a-zA-Z0-9]{1,8})*)?$`) // xs:language or empty
	integerRegexp  = regexp.MustCompile(`^[-+]?[0-9]+$`)
)

// checkNumberAttribute raises XTDE0030 if the effective value of an attribute is
// not valid.
func checkNumberAttribute(name, value string) error {
	value = strings.TrimSpace(value)
	valid := true
	switch name {
	case "lang":
		valid = languageRegexp.MatchString(value)
	case "letter-value":
		valid = value == "alphabetic" || value == "traditional"
	case "start-at":
		valid = startAtRegexp.MatchString(value)
	case "grouping-size":
		valid = integerRegexp.MatchString(value)
	}
	if !valid {
		return fmt.Errorf("XTDE0030: xsl:number: invalid value '%s' of %s", value, name)
	}
	return nil
}

// Execute writes the number as a text node.
func (instr *XSLNumber) Execute(ctx *TransformContext) error {
	values := make(map[string]string)
	for name, avt := range instr.numberAVTs() {
		if *avt == nil {
			continue
		}
		value, err := ctx.evalAVT(**avt)
		if err != nil {
			return fmt.Errorf("xsl:number %s: %w", name, err)
		}
		if err = checkNumberAttribute(name, value); err != nil {
			return err
		}
		values[name] = value
	}
	numbers, err := instr.numbers(ctx)
	if err != nil {
		return err
	}
	rebase(numbers, strings.Fields(values["start-at"]))

	format := goxpath.NumberFormat{Language: strings.TrimSpace(values["lang"])}
	switch strings.TrimSpace(values["ordinal"]) {
	case "", "no", "false", "0":
	default:
		format.Ordinal = true
	}
	// One of the two attributes alone has no effect.
	if instr.GroupingSeparator != nil && instr.GroupingSize != nil {
		format.GroupingSeparator = values["grouping-separator"]
		// A size out of the range has the same effect as no grouping.
		format.GroupingSize, _ = strconv.Atoi(strings.TrimSpace(values["grouping-size"]))
	}
	picture := "1"
	if instr.Format != nil {
		picture = values["format"]
	}
	if text := formatNumbers(numbers, picture, format); text != "" {
		ctx.output().Append(goxml.CharData{Contents: text})
	}
	return nil
}

// numbers returns the place marker: the numbers that are to be formatted, with
// nil for NaN.
func (instr *XSLNumber) numbers(ctx *TransformContext) ([]*big.Int, error) {
	if instr.Value != "" {
		return instr.numbersOfValue(ctx)
	}
	node := ctx.CurrentNode
	if instr.Select != "" {
		selected, err := ctx.evalXPath(instr.Select)
		if err != nil {
			return nil, fmt.Errorf("xsl:number select='%s': %w", instr.Select, err)
		}
		if len(selected) == 1 {
			node, _ = selected[0].(goxml.XMLNode)
		}
		if len(selected) != 1 || node == nil {
			return nil, fmt.Errorf("XTTE1000: xsl:number select='%s': the value must be a single node", instr.Select)
		}
	} else if node == nil || ctx.CurrentItem != nil {
		return nil, fmt.Errorf("XTTE0990: xsl:number: the context item is not a node")
	}

	count := instr.CountPat
	if count == nil {
		count = defaultCountPattern(node)
	}
	counter := nodeCounter{count, instr.FromPat, ctx.MatchCtx}
	var counted []int
	switch instr.Level {
	case "multiple":
		counted = counter.multiple(node)
	case "any":
		counted = counter.any(node)
	default:
		counted = counter.single(node)
	}
	numbers := make([]*big.Int, len(counted))
	for i, n := range counted {
		numbers[i] = big.NewInt(int64(n))
	}
	return numbers, nil
}

// numbersOfValue returns the numbers of the value attribute.
func (instr *XSLNumber) numbersOfValue(ctx *TransformContext) ([]*big.Int, error) {
	value, err := ctx.evalXPath(instr.Value)
	if err == nil {
		value, err = anyAtomicType.Convert(value)
	}
	if err != nil {
		return nil, fmt.Errorf("xsl:number value='%s': %w", instr.Value, err)
	}
	if instr.BackwardsCompatible {
		if len(value) == 0 {
			return []*big.Int{nil}, nil
		}
		value = value[:1]
	}
	numbers := make([]*big.Int, len(value))
	for i, item := range value {
		n, ok := integerOf(item)
		if ok && n.Sign() < 0 || !ok && !instr.BackwardsCompatible {
			return nil, fmt.Errorf("XTDE0980: xsl:number value='%s': '%s' is not a number that is zero or more", instr.Value, goxpath.ItemStringvalue(item))
		}
		numbers[i] = n
	}
	return numbers, nil
}

// integerOf rounds an atomic value. It returns nil if there is no such integer.
func integerOf(item goxpath.Item) (*big.Int, bool) {
	switch v := item.(type) {
	case int:
		return big.NewInt(int64(v)), true
	case goxpath.XSInteger:
		return big.NewInt(int64(v.V)), true
	case bool:
		if v {
			return big.NewInt(1), true
		}
		return new(big.Int), true
	}
	f, err := goxpath.NumberValue(goxpath.Sequence{item})
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, false
	}
	// The shortest decimal number, so 1e100 is a one and 100 zeros.
	return new(big.Int).SetString(strconv.FormatFloat(math.Floor(f+0.5), 'f', -1, 64), 10)
}

// rebase adds the values of the start-at attribute to the numbers, which start
// at one. The last value is for all following numbers.
func rebase(numbers []*big.Int, startAt []string) {
	if len(startAt) == 0 {
		return
	}
	for i, n := range numbers {
		start, ok := new(big.Int).SetString(startAt[min(i, len(startAt)-1)], 10)
		if ok && n != nil {
			n.Add(n, start).Sub(n, big.NewInt(1))
		}
	}
}

// --------------------------------------------------------------------------
// Counting
// --------------------------------------------------------------------------

// defaultCountPattern creates a pattern matching nodes with the same name and
// type as the given node.
func defaultCountPattern(node goxml.XMLNode) Pattern {
	switch n := node.(type) {
	case *goxml.Element:
		return &NameTest{LocalName: n.Name, NamespaceURI: n.Namespaces[n.Prefix], Kind: NodeElement}
	case goxml.CharData:
		return &NodeKindTest{Kind: NodeText}
	case goxml.Comment:
		return &NodeKindTest{Kind: NodeComment}
	case goxml.ProcInst:
		return &PINameTest{Name: n.Target}
	case *goxml.Attribute:
		return &NameTest{LocalName: n.Name, NamespaceURI: n.Namespace, Kind: NodeAttribute}
	default:
		return &NodeKindTest{Kind: NodeKindOf(node)}
	}
}

// nodeCounter counts the nodes that match the pattern count, starting at a node
// that matches from.
type nodeCounter struct {
	count, from Pattern
	ctx         *MatchContext
}

// startsAt reports whether the counting starts at node: it matches from or is
// the root.
func (c *nodeCounter) startsAt(node goxml.XMLNode) bool {
	return node.GetParent() == nil || c.from != nil && c.from.Matches(node, c.ctx)
}

// ancestors returns the nodes to count among node and its ancestors, up to the
// first one where the counting starts. The innermost node comes first.
func (c *nodeCounter) ancestors(node goxml.XMLNode) []goxml.XMLNode {
	var counted []goxml.XMLNode
	for ; node != nil; node = node.GetParent() {
		if c.count.Matches(node, c.ctx) {
			counted = append(counted, node)
		}
		if c.startsAt(node) {
			break
		}
	}
	return counted
}

func (c *nodeCounter) single(node goxml.XMLNode) []int {
	if ancestors := c.ancestors(node); len(ancestors) > 0 {
		return []int{c.siblingNumber(ancestors[0])}
	}
	return nil
}

func (c *nodeCounter) multiple(node goxml.XMLNode) []int {
	var numbers []int
	for _, ancestor := range c.ancestors(node) {
		numbers = append(numbers, c.siblingNumber(ancestor))
	}
	slices.Reverse(numbers)
	return numbers
}

// any counts node, its ancestors and all nodes before it, back to the last one
// where the counting starts.
func (c *nodeCounter) any(node goxml.XMLNode) []int {
	n := 0
	visitPreceding(node, func(node goxml.XMLNode) bool {
		if c.count.Matches(node, c.ctx) {
			n++
		}
		return c.startsAt(node)
	})
	if n == 0 {
		return nil
	}
	return []int{n}
}

// visitPreceding visits node, its ancestors and all nodes before it in reverse
// document order, until visit returns true.
func visitPreceding(node goxml.XMLNode, visit func(goxml.XMLNode) bool) {
	for ; node != nil && !visit(node); node = node.GetParent() {
		for _, sibling := range slices.Backward(precedingSiblings(node)) {
			if visitBackward(sibling, visit) {
				return
			}
		}
	}
}

// visitBackward visits the node and its descendants in reverse document order,
// until visit returns true.
func visitBackward(node goxml.XMLNode, visit func(goxml.XMLNode) bool) bool {
	for _, child := range slices.Backward(node.Children()) {
		if visitBackward(child, visit) {
			return true
		}
	}
	return visit(node)
}

// precedingSiblings returns the siblings before node in document order. An
// attribute has none.
func precedingSiblings(node goxml.XMLNode) []goxml.XMLNode {
	parent := node.GetParent()
	if parent == nil {
		return nil
	}
	switch node.(type) {
	case *goxml.Attribute, goxml.NamespaceNode:
		return nil
	}
	siblings := parent.Children()
	id := node.GetID()
	return siblings[:max(0, slices.IndexFunc(siblings, func(n goxml.XMLNode) bool { return n.GetID() == id }))]
}

// documentRoot returns the root of the tree that contains node.
func documentRoot(node goxml.XMLNode) goxml.XMLNode {
	for parent := node.GetParent(); parent != nil; parent = node.GetParent() {
		node = parent
	}
	return node
}

// siblingNumber returns one plus the number of preceding siblings to count.
func (c *nodeCounter) siblingNumber(node goxml.XMLNode) int {
	n := 1
	for _, sibling := range precedingSiblings(node) {
		if c.count.Matches(sibling, c.ctx) {
			n++
		}
	}
	return n
}

// --------------------------------------------------------------------------
// Formatting
// --------------------------------------------------------------------------

// splitFormat splits the value of the format attribute into the format tokens
// (letters and digits) and the separators before, between and after them. There
// is one more separator than there are tokens.
func splitFormat(format string) (separators, tokens []string) {
	start, inToken := 0, false
	for i, r := range format {
		if isToken := unicode.IsLetter(r) || unicode.IsNumber(r); isToken != inToken {
			if inToken {
				tokens = append(tokens, format[start:i])
			} else {
				separators = append(separators, format[start:i])
			}
			start, inToken = i, isToken
		}
	}
	if inToken {
		return append(separators, ""), append(tokens, format[start:])
	}
	return append(separators, format[start:]), tokens
}

// formatNumbers writes the numbers according to the value of the format
// attribute, such as "1.1 ". A number that is nil is NaN.
func formatNumbers(numbers []*big.Int, picture string, format goxpath.NumberFormat) string {
	separators, tokens := splitFormat(picture)
	if len(tokens) == 0 { // the only separator is prefix and suffix
		tokens = []string{"1"}
		separators = []string{picture, picture}
	}
	var sb strings.Builder
	sb.WriteString(separators[0])
	for i, n := range numbers {
		token := min(i, len(tokens)-1)
		if i > 0 {
			if token == 0 {
				sb.WriteByte('.')
			} else {
				sb.WriteString(separators[token])
			}
		}
		if n == nil {
			sb.WriteString("NaN")
		} else {
			sb.WriteString(format.Format(n, tokens[token]))
		}
	}
	sb.WriteString(separators[len(tokens)])
	return sb.String()
}
