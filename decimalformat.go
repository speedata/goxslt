package goxslt

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// decimalFormatDecl collects the xsl:decimal-format declarations with one name.
type decimalFormatDecl struct {
	displayName string // for error messages
	attrs       map[string]decimalFormatAttr
}

// decimalFormatAttr is the value of an attribute with the highest import
// precedence so far.
type decimalFormatAttr struct {
	value      string
	precedence int
	conflict   error // XTSE1290, unless a higher precedence overrides the value
}

// decimalFormatChars returns the properties of df that are single characters by
// the name of their attribute.
func decimalFormatChars(df *goxpath.DecimalFormat) map[string]*rune {
	return map[string]*rune{
		"decimal-separator":  &df.DecimalSeparator,
		"grouping-separator": &df.GroupingSeparator,
		"minus-sign":         &df.MinusSign,
		"percent":            &df.Percent,
		"per-mille":          &df.PerMille,
		"zero-digit":         &df.ZeroDigit,
		"digit":              &df.Digit,
		"pattern-separator":  &df.PatternSeparator,
		"exponent-separator": &df.ExponentSeparator,
	}
}

// compileDecimalFormat adds an xsl:decimal-format declaration to the ones with
// the same name. The attributes are merged one by one (XSLT 3.0 §5.4.1).
func (cc *compileContext) compileDecimalFormat(elt *goxml.Element) error {
	key, displayName := "", "the unnamed decimal format"
	chars := decimalFormatChars(goxpath.DefaultDecimalFormat())
	values := make(map[string]string)
	for _, attr := range elt.Attributes() {
		if attr.Namespace != "" {
			continue
		}
		_, isChar := chars[attr.Name]
		switch {
		case attr.Name == "name":
			var err error
			if key, err = decimalFormatKey(attr.Value, elt); err != nil {
				return err
			}
			displayName = "the decimal format " + strings.TrimSpace(attr.Value)
		case isChar:
			// White space is significant, it can be the grouping separator.
			if utf8.RuneCountInString(attr.Value) != 1 {
				return fmt.Errorf("XTSE0020: xsl:decimal-format %s='%s' must be a single character (line %d)", attr.Name, attr.Value, elt.Line)
			}
			if r, _ := utf8.DecodeRuneInString(attr.Value); attr.Name == "zero-digit" && !isZeroDigit(r) {
				return fmt.Errorf("XTSE1295: xsl:decimal-format zero-digit='%s' is not a digit with the value zero (line %d)", attr.Value, elt.Line)
			}
			values[attr.Name] = attr.Value
		case attr.Name == "infinity" || attr.Name == "NaN":
			values[attr.Name] = attr.Value
		}
	}

	decl := cc.decimalFormats[key]
	if decl == nil {
		decl = &decimalFormatDecl{displayName: displayName, attrs: make(map[string]decimalFormatAttr)}
		if cc.decimalFormats == nil {
			cc.decimalFormats = make(map[string]*decimalFormatDecl)
		}
		cc.decimalFormats[key] = decl
	}
	for name, value := range values {
		old, ok := decl.attrs[name]
		switch {
		case !ok || old.precedence < cc.precedence:
			decl.attrs[name] = decimalFormatAttr{value: value, precedence: cc.precedence}
		case old.precedence == cc.precedence && old.value != value && old.conflict == nil:
			old.conflict = fmt.Errorf("XTSE1290: %s has the conflicting values '%s' and '%s' for %s (line %d)", displayName, old.value, value, name, elt.Line)
			decl.attrs[name] = old
		}
	}
	return nil
}

// decimalFormatKey expands the name of a decimal format to the key for
// goxpath.Context.SetDecimalFormat.
func decimalFormatKey(name string, elt *goxml.Element) (string, error) {
	name = strings.TrimSpace(name)
	uri, local := "", name
	if rest, ok := strings.CutPrefix(name, "Q{"); ok {
		if uri, local, ok = strings.Cut(rest, "}"); !ok {
			local = ""
		}
		uri = strings.TrimSpace(uri)
	} else if prefix, rest, ok := strings.Cut(name, ":"); ok {
		if !isNCName(prefix) || !isNCName(rest) {
			local = ""
		} else if uri, ok = elt.Namespaces[prefix]; !ok {
			return "", fmt.Errorf("XTSE0280: xsl:decimal-format name='%s': the prefix is not declared (line %d)", name, elt.Line)
		} else {
			local = rest
		}
	}
	if !isNCName(local) {
		return "", fmt.Errorf("XTSE0020: xsl:decimal-format name='%s' is not an EQName (line %d)", name, elt.Line)
	}
	if uri == "" {
		return local, nil
	}
	return uri + " " + local, nil
}

func isNCName(s string) bool {
	for i, r := range s {
		if !isNCNameRune(r, i == 0) {
			return false
		}
	}
	return s != ""
}

func isNCNameRune(r rune, first bool) bool {
	return r == '_' || unicode.IsLetter(r) || !first && (r == '-' || r == '.' || r == '·' || unicode.In(r, unicode.Nd, unicode.M))
}

// isZeroDigit reports whether r is a decimal digit with the value zero. The
// decimal digits of Unicode come in contiguous runs from zero to nine.
func isZeroDigit(r rune) bool {
	if !unicode.Is(unicode.Nd, r) {
		return false
	}
	before := 0
	for unicode.Is(unicode.Nd, r-rune(before)-1) {
		before++
	}
	return before%10 == 0
}

// finishDecimalFormats checks the merged declarations and stores the decimal
// formats in the stylesheet.
func (cc *compileContext) finishDecimalFormats() error {
	for _, key := range slices.Sorted(maps.Keys(cc.decimalFormats)) {
		decl := cc.decimalFormats[key]
		df := goxpath.DefaultDecimalFormat()
		chars := decimalFormatChars(df)
		for _, name := range slices.Sorted(maps.Keys(decl.attrs)) {
			attr := decl.attrs[name]
			if attr.conflict != nil {
				return attr.conflict
			}
			switch name {
			case "infinity":
				df.Infinity = attr.value
			case "NaN":
				df.NaN = attr.value
			default:
				*chars[name], _ = utf8.DecodeRuneInString(attr.value)
			}
		}
		if err := checkDistinctChars(decl.displayName, chars); err != nil {
			return err
		}
		if cc.ss.decimalFormats == nil {
			cc.ss.decimalFormats = make(map[string]*goxpath.DecimalFormat)
		}
		cc.ss.decimalFormats[key] = df
	}
	return nil
}

// checkDistinctChars reports an error if two characters with a meaning in
// picture strings are equal. The digits from zero to nine count as well (XQuery
// and XPath Functions and Operators 3.1 §4.7.1), the minus sign does not.
func checkDistinctChars(displayName string, chars map[string]*rune) error {
	zero := *chars["zero-digit"]
	seen := make(map[rune]string)
	for _, name := range []string{"decimal-separator", "grouping-separator", "percent", "per-mille", "digit", "pattern-separator", "exponent-separator"} {
		r := *chars[name]
		other, ok := seen[r]
		if r >= zero && r < zero+10 {
			other, ok = "the digits", true
		}
		if ok {
			return fmt.Errorf("XTSE1300: %s uses the character '%c' for both %s and %s", displayName, r, other, name)
		}
		seen[r] = name
	}
	return nil
}
