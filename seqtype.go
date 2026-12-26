package goxslt

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// ItemType identifies the expected type of an item in a SequenceType declaration.
type ItemType int

const (
	ItemTypeItem    ItemType = iota // item()
	ItemTypeNode                    // node()
	ItemTypeElement                 // element()
	ItemTypeString                  // xs:string
	ItemTypeInteger                 // xs:integer
	ItemTypeDouble                  // xs:double
	ItemTypeBoolean                 // xs:boolean
	ItemTypeMap                     // map(*)
	ItemTypeArray                   // array(*)
	ItemTypeAtomic                  // all other atomic types
)

// Cardinality specifies how many items are expected.
type Cardinality int

const (
	CardOne        Cardinality = iota // exactly 1
	CardZeroOrOne                     // ?
	CardZeroOrMore                    // *
	CardOneOrMore                     // +
	CardZero                          // empty-sequence()
)

// SequenceType represents a parsed XSLT/XPath sequence type declaration
// such as "xs:integer", "node()*", or "xs:string?".
type SequenceType struct {
	Item        ItemType
	Cardinality Cardinality

	text string                   // item type as written, for error messages
	kind func(goxml.XMLNode) bool // node test of ItemTypeNode and ItemTypeElement

	atomic *goxpath.AtomicType // type of ItemTypeAtomic
}

// parseSequenceType parses a sequence type string like "xs:integer",
// "element(row)*", or "xs:string?" into a SequenceType. Names in kind tests are
// resolved with namespaces, see patternNamespaces.
func parseSequenceType(s string, namespaces map[string]string) (*SequenceType, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("empty sequence type")
	}

	// Strip XPath comments: (: ... :)
	for strings.Contains(s, "(:") {
		start := strings.Index(s, "(:")
		end := strings.Index(s[start+2:], ":)")
		if end < 0 {
			break
		}
		s = s[:start] + s[start+2+end+2:]
	}
	s = strings.TrimSpace(s)

	// Handle empty-sequence()
	if s == "empty-sequence()" {
		return &SequenceType{Item: ItemTypeItem, Cardinality: CardZero, text: s}, nil
	}

	st := &SequenceType{}

	// Check for trailing occurrence indicator (but not inside parentheses).
	last := s[len(s)-1]
	// Make sure the last char is not part of a function-like type: e.g., element()
	switch last {
	case '?':
		st.Cardinality = CardZeroOrOne
		s = s[:len(s)-1]
	case '*':
		// Distinguish closing-paren types (map(*), array(*), etc.) from CardZeroOrMore.
		if !strings.HasSuffix(s, "*)") {
			st.Cardinality = CardZeroOrMore
			s = s[:len(s)-1]
		}
	case '+':
		st.Cardinality = CardOneOrMore
		s = s[:len(s)-1]
	default:
		st.Cardinality = CardOne
	}
	s = strings.TrimSpace(s)

	// [105] ParenthesizedItemType
	for strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	st.text = s

	kind, err := parseKindTest(s, namespaces)
	if err != nil {
		return nil, err
	}
	if kind != nil {
		st.Item, st.kind = ItemTypeNode, kind
		if strings.HasPrefix(s, "element") {
			st.Item = ItemTypeElement
		}
		return st, nil
	}

	switch {
	case s == "item()":
		st.Item = ItemTypeItem
	case strings.HasPrefix(s, "function("), strings.HasPrefix(s, "schema-element("), strings.HasPrefix(s, "schema-attribute("):
		// Accepted, but not checked. A function type can end with its result type.
		st.Item = ItemTypeItem
	case !strings.HasSuffix(s, ")"):
		if err := st.setAtomicType(s, namespaces); err != nil {
			return nil, err
		}
	case strings.HasPrefix(s, "map("):
		st.Item = ItemTypeMap
	case strings.HasPrefix(s, "array("):
		st.Item = ItemTypeArray
	default:
		return nil, fmt.Errorf("unsupported sequence type: %s", s)
	}

	return st, nil
}

// setAtomicType sets the item type to the atomic type name, a QName or an EQName.
// There are no schemas, so only the built-in types are known.
func (st *SequenceType) setAtomicType(name string, namespaces map[string]string) error {
	ns, local := namespaces[""], name
	if rest, ok := strings.CutPrefix(name, "Q{"); ok {
		ns, local, _ = strings.Cut(rest, "}")
	} else if prefix, rest, ok := strings.Cut(name, ":"); ok {
		if ns, ok = namespaces[prefix]; !ok && prefix == "xs" {
			ns = xsNS // predeclared, as in XPath expressions
		} else if !ok {
			return fmt.Errorf("XTSE0280: undeclared namespace prefix %q in type %s", prefix, name)
		}
		local = rest
	}
	if ns == xsNS {
		st.atomic = goxpath.LookupAtomicType(local)
	}
	if st.atomic == nil {
		return fmt.Errorf("XPST0051: unknown type %s", name)
	}
	switch local {
	case "string":
		st.Item = ItemTypeString
	case "integer":
		st.Item = ItemTypeInteger
	case "double":
		st.Item = ItemTypeDouble
	case "boolean":
		st.Item = ItemTypeBoolean
	default:
		st.Item = ItemTypeAtomic
	}
	return nil
}

// parseKindTest parses a kind test other than schema-element() and
// schema-attribute(). It returns nil if s is not a kind test. Unlike in a match
// pattern, node() includes document nodes and attributes.
func parseKindTest(s string, namespaces map[string]string) (func(goxml.XMLNode) bool, error) {
	name, arg, ok := strings.Cut(s, "(")
	if !ok || !strings.HasSuffix(arg, ")") {
		return nil, nil
	}
	name, arg = strings.TrimSpace(name), strings.TrimSpace(arg[:len(arg)-1])
	ofKind := func(kind NodeKind) func(goxml.XMLNode) bool {
		return func(n goxml.XMLNode) bool { return NodeKindOf(n) == kind }
	}

	switch name {
	case "element":
		// Nodes are never validated, so there are no other types than the untyped ones.
		return parseNameAndType(arg, NodeElement, namespaces, "untyped", "anyType")
	case "attribute":
		return parseNameAndType(arg, NodeAttribute, namespaces, "untypedAtomic", "anyAtomicType", "anySimpleType", "anyType")
	case "document-node":
		if arg == "" || strings.HasPrefix(arg, "schema-element") {
			return ofKind(NodeDocument), nil
		}
		if !strings.HasPrefix(arg, "element") {
			return nil, fmt.Errorf("XPST0003: invalid argument of document-node(): %s", arg)
		}
		element, err := parseKindTest(arg, namespaces)
		if err != nil {
			return nil, err
		}
		if element == nil {
			return nil, fmt.Errorf("XPST0003: invalid argument of document-node(): %s", arg)
		}
		return func(n goxml.XMLNode) bool { return isDocumentOf(n, element) }, nil
	case "processing-instruction":
		if arg == "" {
			return ofKind(NodeProcessingInstruction), nil
		}
		target := strings.TrimSpace(strings.Trim(arg, `'"`))
		return func(n goxml.XMLNode) bool {
			pi, ok := n.(goxml.ProcInst)
			return ok && pi.Target == target
		}, nil
	}

	var test func(goxml.XMLNode) bool
	switch name {
	case "node":
		test = func(goxml.XMLNode) bool { return true }
	case "text":
		test = ofKind(NodeText)
	case "comment":
		test = ofKind(NodeComment)
	case "namespace-node":
		test = func(n goxml.XMLNode) bool {
			_, ok := n.(goxml.NamespaceNode)
			return ok
		}
	default:
		return nil, nil
	}
	if arg != "" {
		return nil, fmt.Errorf("XPST0003: %s() has no argument, got %s", name, arg)
	}
	return test, nil
}

// parseNameAndType parses the argument of element() and attribute():
// (NameOrWildcard ("," TypeName "?"?)?)?. Nodes are never validated against a
// schema, so a type name matches either all nodes (if its local name is in
// untyped) or none.
func parseNameAndType(arg string, kind NodeKind, namespaces map[string]string, untyped ...string) (func(goxml.XMLNode) bool, error) {
	name, typeName, hasType := strings.Cut(arg, ",")
	name = strings.TrimSpace(name)
	if name == "" && !hasType {
		name = "*"
	}
	local := name
	if strings.HasPrefix(name, "Q{") {
		_, local, _ = strings.Cut(name, "}")
	}
	if name != "*" && (local == "" || strings.ContainsAny(local, "*(){}@/ ")) {
		return nil, fmt.Errorf("XPST0003: invalid name %q in kind test", name)
	}
	if hasType {
		typeName = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(typeName), "?"))
		if typeName == "" {
			return nil, fmt.Errorf("XPST0003: type name expected in kind test")
		}
		if !slices.Contains(untyped, typeName[strings.LastIndexAny(typeName, ":}")+1:]) {
			return func(goxml.XMLNode) bool { return false }, nil
		}
	}
	test, err := parseNameTest(name, kind, namespaces)
	if err != nil {
		return nil, err
	}
	return func(n goxml.XMLNode) bool { return test.Matches(n, nil) }, nil
}

// isDocumentOf reports whether n is a document node with exactly one element
// child, which satisfies element, and no text node children.
func isDocumentOf(n goxml.XMLNode, element func(goxml.XMLNode) bool) bool {
	doc, ok := n.(*goxml.XMLDocument)
	if !ok {
		return false
	}
	elements := 0
	for _, child := range doc.Children() {
		switch child.(type) {
		case *goxml.Element:
			elements++
			if !element(child) {
				return false
			}
		case goxml.CharData:
			return false
		}
	}
	return elements == 1
}

// describeItem returns the type of item for error messages.
func describeItem(item any) string {
	switch t := item.(type) {
	case *goxml.Element:
		return "element(" + expandedName(t.Namespaces[t.Prefix], t.Name) + ")"
	case *goxml.Attribute:
		return "attribute(" + expandedName(t.Namespace, t.Name) + ")"
	case *goxml.XMLDocument:
		return "document-node()"
	case goxml.CharData:
		return "text()"
	case goxml.Comment:
		return "comment()"
	case goxml.ProcInst:
		return "processing-instruction(" + t.Target + ")"
	case goxml.NamespaceNode:
		return "namespace-node()"
	case *goxpath.XPathMap:
		return "map(*)"
	case *goxpath.XPathArray:
		return "array(*)"
	case *goxpath.XPathFunction:
		return "function(*)"
	}
	return goxpath.TypeIDOf(item)
}

func expandedName(ns, local string) string {
	if ns == "" {
		return local
	}
	return "Q{" + ns + "}" + local
}

// atomicZeroValue returns the zero value for string types.
// Only xs:string gets a zero value ("") since empty output from xsl:value-of
// is a common pattern in XSLT stylesheets with as="xs:string" functions.
func atomicZeroValue(typ ItemType) (any, bool) {
	if typ == ItemTypeString {
		return "", true
	}
	return nil, false
}

// coerceSequence validates and coerces a sequence to match the declared type.
// It returns the coerced sequence or an error with the given code if the value
// cannot be converted.
func coerceSequence(st *SequenceType, seq goxpath.Sequence, code string) (goxpath.Sequence, error) {
	result, err := st.coerce(seq)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", code, err)
	}
	return result, nil
}

// externalValue prepares a parameter value that comes from the caller of the
// transformation. Callers often have strings only, such as the command line. So
// a string is converted to an atomic type like xs:date as if it was untyped.
func (st *SequenceType) externalValue(seq goxpath.Sequence) goxpath.Sequence {
	if st == nil || st.Item != ItemTypeAtomic {
		return seq
	}
	result := make(goxpath.Sequence, len(seq))
	for i, item := range seq {
		if s, ok := item.(string); ok && !st.atomic.Matches(item) {
			item = goxpath.XSUntypedAtomic(s)
		}
		result[i] = item
	}
	return result
}

func (st *SequenceType) coerce(seq goxpath.Sequence) (goxpath.Sequence, error) {
	if st.Item == ItemTypeAtomic {
		// Atomization can change the number of items.
		var err error
		if seq, err = st.atomic.Convert(seq); err != nil {
			return nil, err
		}
	}

	// Check cardinality.
	n := len(seq)
	switch st.Cardinality {
	case CardOne:
		if n == 0 {
			// For atomic types, supply the zero value instead of erroring.
			// This matches common XSLT stylesheet patterns where a function
			// body may produce no output (e.g. xsl:value-of with empty select).
			if zv, ok := atomicZeroValue(st.Item); ok {
				return goxpath.Sequence{zv}, nil
			}
			return nil, fmt.Errorf("expected exactly 1 item, got 0")
		}
		if n != 1 {
			return nil, fmt.Errorf("expected exactly 1 item, got %d", n)
		}
	case CardZeroOrOne:
		if n > 1 {
			return nil, fmt.Errorf("expected 0 or 1 items, got %d", n)
		}
	case CardOneOrMore:
		if n == 0 {
			return nil, fmt.Errorf("expected at least 1 item, got 0")
		}
	case CardZero:
		if n > 0 {
			return nil, fmt.Errorf("expected the empty sequence, got %d items", n)
		}
	case CardZeroOrMore:
		// any count is fine
	}

	if n == 0 {
		return seq, nil
	}

	// Coerce each item.
	result := make(goxpath.Sequence, n)
	for i, item := range seq {
		coerced, err := st.coerceItem(item)
		if err != nil {
			return nil, err
		}
		result[i] = coerced
	}
	return result, nil
}

func (st *SequenceType) coerceItem(item any) (any, error) {
	typ := st.Item
	if _, ok := item.(goxml.XMLNode); ok {
		switch typ {
		case ItemTypeInteger, ItemTypeDouble, ItemTypeBoolean:
			// The function conversion rules atomize the node.
			item = strings.TrimSpace(goxpath.ItemStringvalue(item))
		}
	}
	switch typ {
	case ItemTypeInteger, ItemTypeDouble, ItemTypeBoolean:
		switch v := item.(type) {
		case goxpath.XSString:
			item = v.V
		case goxpath.XSUntypedAtomic:
			item = string(v)
		case goxpath.XSDecimal:
			// A fraction does not get lost silently.
			if f := float64(v); typ != ItemTypeInteger || f == math.Trunc(f) {
				item = f
			}
		}
	}
	switch typ {
	case ItemTypeItem, ItemTypeAtomic: // atomic types: see coerce
		return item, nil

	case ItemTypeNode, ItemTypeElement:
		if n, ok := item.(goxml.XMLNode); ok && st.kind(n) {
			return item, nil
		}
		return nil, fmt.Errorf("expected %s, got %s", st.text, describeItem(item))

	case ItemTypeString:
		return coerceString(item)

	case ItemTypeInteger:
		return coerceInteger(item)

	case ItemTypeDouble:
		return coerceDouble(item)

	case ItemTypeBoolean:
		return coerceBoolean(item)

	case ItemTypeMap:
		if _, ok := item.(*goxpath.XPathMap); ok {
			return item, nil
		}
		return nil, fmt.Errorf("expected map(*), got %T", item)

	case ItemTypeArray:
		if _, ok := item.(*goxpath.XPathArray); ok {
			return item, nil
		}
		return nil, fmt.Errorf("expected array(*), got %T", item)

	default:
		return nil, fmt.Errorf("unknown item type %d", typ)
	}
}

func coerceString(item any) (any, error) {
	switch v := item.(type) {
	case string:
		return v, nil
	case float64:
		if v == math.Trunc(v) && !math.IsInf(v, 0) && !math.IsNaN(v) {
			return strconv.FormatInt(int64(v), 10), nil
		}
		return strconv.FormatFloat(v, 'g', -1, 64), nil
	case int:
		return strconv.Itoa(v), nil
	case bool:
		if v {
			return "true", nil
		}
		return "false", nil
	case goxml.XMLNode:
		sv, err := goxpath.StringValue(goxpath.Sequence{item})
		if err != nil {
			return nil, err
		}
		return sv, nil
	default:
		return goxpath.ItemStringvalue(item), nil
	}
}

func coerceInteger(item any) (any, error) {
	switch v := item.(type) {
	case int:
		return v, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("cannot convert %v to xs:integer", v)
		}
		return int(v), nil
	case goxpath.XSInteger:
		return v.V, nil
	case goxpath.XSDouble:
		return int(v), nil
	case goxpath.XSFloat:
		return int(v), nil
	case string:
		return parseStringAsInteger(v)
	case bool:
		if v {
			return 1, nil
		}
		return 0, nil
	default:
		return nil, fmt.Errorf("cannot convert %T to xs:integer", item)
	}
}

func parseStringAsInteger(s string) (any, error) {
	s = strings.TrimSpace(s)
	if i, err := strconv.Atoi(s); err == nil {
		return i, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil, fmt.Errorf("cannot convert %q to xs:integer", s)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("cannot convert %q to xs:integer", s)
	}
	return int(f), nil
}

func coerceDouble(item any) (any, error) {
	switch v := item.(type) {
	case float64:
		return v, nil
	case int:
		return float64(v), nil
	case goxpath.XSDouble:
		return float64(v), nil
	case goxpath.XSFloat:
		return float64(v), nil
	case goxpath.XSInteger:
		return float64(v.V), nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return nil, fmt.Errorf("cannot convert %q to xs:double", v)
		}
		return f, nil
	case bool:
		if v {
			return 1.0, nil
		}
		return 0.0, nil
	default:
		return nil, fmt.Errorf("cannot convert %T to xs:double", item)
	}
}

func coerceBoolean(item any) (any, error) {
	// Strings are cast by their lexical form.
	if text, ok := item.(string); ok {
		switch strings.TrimSpace(text) {
		case "true", "1":
			return true, nil
		case "false", "0":
			return false, nil
		default:
			return nil, fmt.Errorf("cannot convert %q to xs:boolean", text)
		}
	}
	// Use goxpath.BooleanValue for single-item sequences.
	b, err := goxpath.BooleanValue(goxpath.Sequence{item})
	if err != nil {
		return nil, fmt.Errorf("cannot convert %T to xs:boolean", item)
	}
	return b, nil
}
