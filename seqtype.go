package goxslt

import (
	"fmt"
	"math"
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
)

// Cardinality specifies how many items are expected.
type Cardinality int

const (
	CardOne        Cardinality = iota // exactly 1
	CardZeroOrOne                     // ?
	CardZeroOrMore                    // *
	CardOneOrMore                     // +
)

// SequenceType represents a parsed XSLT/XPath sequence type declaration
// such as "xs:integer", "node()*", or "xs:string?".
type SequenceType struct {
	Item        ItemType
	Cardinality Cardinality
}

// parseSequenceType parses a sequence type string like "xs:integer",
// "node()*", or "xs:string?" into a SequenceType.
func parseSequenceType(s string) (*SequenceType, error) {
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
		return &SequenceType{Item: ItemTypeItem, Cardinality: CardZeroOrMore}, nil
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

	switch s {
	case "item()":
		st.Item = ItemTypeItem
	case "node()":
		st.Item = ItemTypeNode
	case "element()":
		st.Item = ItemTypeElement
	case "xs:string":
		st.Item = ItemTypeString
	case "xs:integer":
		st.Item = ItemTypeInteger
	case "xs:double":
		st.Item = ItemTypeDouble
	case "xs:boolean":
		st.Item = ItemTypeBoolean
	default:
		if strings.HasPrefix(s, "map(") && strings.HasSuffix(s, ")") {
			st.Item = ItemTypeMap
		} else if strings.HasPrefix(s, "array(") && strings.HasSuffix(s, ")") {
			st.Item = ItemTypeArray
		} else if strings.HasPrefix(s, "element(") || strings.HasPrefix(s, "attribute(") {
			// Accept element(...) and attribute(...) leniently as generic item().
			st.Item = ItemTypeItem
		} else if strings.HasPrefix(s, "function(") {
			// Accept function(...) leniently.
			st.Item = ItemTypeItem
		} else if s == "text()" || s == "comment()" || s == "processing-instruction()" || s == "document-node()" || s == "namespace-node()" {
			st.Item = ItemTypeNode
		} else if strings.HasPrefix(s, "document-node(") {
			// document-node(element(...)) etc.
			st.Item = ItemTypeNode
		} else if strings.HasPrefix(s, "schema-element(") || strings.HasPrefix(s, "schema-attribute(") {
			st.Item = ItemTypeItem
		} else if strings.HasPrefix(s, "xs:") || strings.HasPrefix(s, "xsd:") || strings.HasPrefix(s, "Q{") {
			// Accept other xs:* types and EQName types leniently.
			st.Item = ItemTypeItem
		} else if strings.Contains(s, ":") {
			// Accept prefixed types (user-defined, e.g. my:partNumberType) leniently.
			st.Item = ItemTypeItem
		} else {
			return nil, fmt.Errorf("unsupported sequence type: %s", s)
		}
	}

	return st, nil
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
// It returns the coerced sequence or an error if the value cannot be converted.
func coerceSequence(st *SequenceType, seq goxpath.Sequence) (goxpath.Sequence, error) {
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
	case CardZeroOrMore:
		// any count is fine
	}

	if n == 0 {
		return seq, nil
	}

	// Coerce each item.
	result := make(goxpath.Sequence, n)
	for i, item := range seq {
		coerced, err := coerceItem(st.Item, item)
		if err != nil {
			return nil, err
		}
		result[i] = coerced
	}
	return result, nil
}

func coerceItem(typ ItemType, item any) (any, error) {
	if doc, ok := item.(*goxml.XMLDocument); ok {
		switch typ {
		case ItemTypeInteger, ItemTypeDouble, ItemTypeBoolean:
			// The function conversion rules atomize the node.
			item = goxml.CharData{Contents: strings.TrimSpace(doc.Stringvalue())}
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
	case ItemTypeItem:
		return item, nil

	case ItemTypeNode:
		if _, ok := item.(goxml.XMLNode); ok {
			return item, nil
		}
		// Wrap atomic values as text nodes.
		if s, ok := item.(string); ok {
			return goxml.CharData{Contents: s}, nil
		}
		return nil, fmt.Errorf("expected node(), got %T", item)

	case ItemTypeElement:
		if _, ok := item.(*goxml.Element); ok {
			return item, nil
		}
		// If given a document node, extract the root element.
		if doc, ok := item.(*goxml.XMLDocument); ok {
			for _, child := range doc.Children() {
				if elt, ok := child.(*goxml.Element); ok {
					return elt, nil
				}
			}
		}
		return nil, fmt.Errorf("expected element(), got %T", item)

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
	case goxml.CharData:
		return parseStringAsInteger(v.Contents)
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
	case goxml.CharData:
		f, err := strconv.ParseFloat(strings.TrimSpace(v.Contents), 64)
		if err != nil {
			return nil, fmt.Errorf("cannot convert %q to xs:double", v.Contents)
		}
		return f, nil
	case *goxml.Element:
		// Extract text content and convert to double.
		sv := goxpath.ItemStringvalue(item)
		f, err := strconv.ParseFloat(strings.TrimSpace(sv), 64)
		if err != nil {
			return nil, fmt.Errorf("cannot convert %T to xs:double", item)
		}
		return f, nil
	default:
		return nil, fmt.Errorf("cannot convert %T to xs:double", item)
	}
}

func coerceBoolean(item any) (any, error) {
	// Text nodes and strings are cast by their lexical form.
	text, isText := item.(string)
	if cd, ok := item.(goxml.CharData); ok {
		text, isText = cd.Contents, true
	}
	if isText {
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
