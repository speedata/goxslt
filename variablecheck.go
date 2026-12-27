package goxslt

import (
	"fmt"
	"path"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// Check of the variable references (XPST0008). checkVariables walks through the
// compiled modules once more, with the variables that are in scope for each
// element (XSLT 3.0 §9.9). So an undeclared variable is an error also in a part
// of the stylesheet that is never executed. During the transformation, goxpath
// treats an undeclared variable as the empty sequence.

// xslAttributes names the attributes of an XSLT element that contain XPath.
type xslAttributes struct {
	expressions string
	patterns    string
	templates   string // attribute value templates
}

const (
	sortAttributes   = "lang order collation stable case-order data-type"
	outputAVTs       = "format href method allow-duplicate-names build-tree byte-order-mark cdata-section-elements doctype-public doctype-system encoding escape-uri-attributes html-version include-content-type indent item-separator json-node-output-method media-type normalization-form omit-xml-declaration parameter-document standalone suppress-indentation undeclare-prefixes output-version"
	numberAttributes = "format lang letter-value ordinal start-at grouping-separator grouping-size"
)

// xslElements are the XSLT elements that can contain XPath expressions, itself
// or in their content.
var xslElements = map[string]xslAttributes{
	"accumulator":            {expressions: "initial-value"},
	"accumulator-rule":       {expressions: "select", patterns: "match"},
	"analyze-string":         {expressions: "select", templates: "regex flags"},
	"apply-imports":          {},
	"apply-templates":        {expressions: "select"},
	"assert":                 {expressions: "test select", templates: "error-code"},
	"attribute":              {expressions: "select", templates: "name namespace separator"},
	"attribute-set":          {},
	"break":                  {expressions: "select"},
	"call-template":          {},
	"catch":                  {expressions: "select"},
	"choose":                 {},
	"comment":                {expressions: "select"},
	"context-item":           {},
	"copy":                   {expressions: "select"},
	"copy-of":                {expressions: "select"},
	"document":               {},
	"element":                {templates: "name namespace"},
	"evaluate":               {expressions: "xpath context-item namespace-context with-params", templates: "base-uri schema-aware"},
	"for-each":               {expressions: "select"},
	"for-each-group":         {expressions: "select group-by group-adjacent", patterns: "group-starting-with group-ending-with", templates: "collation"},
	"fork":                   {},
	"function":               {},
	"if":                     {expressions: "test"},
	"iterate":                {expressions: "select"},
	"key":                    {expressions: "use", patterns: "match"},
	"map":                    {},
	"map-entry":              {expressions: "key select"},
	"matching-substring":     {},
	"merge":                  {},
	"merge-action":           {},
	"merge-key":              {expressions: "select", templates: sortAttributes},
	"merge-source":           {expressions: "for-each-item for-each-source select"},
	"message":                {expressions: "select", templates: "terminate error-code"},
	"namespace":              {expressions: "select", templates: "name"},
	"next-iteration":         {},
	"next-match":             {},
	"non-matching-substring": {},
	"number":                 {expressions: "value select", patterns: "count from", templates: numberAttributes},
	"on-completion":          {expressions: "select"},
	"on-empty":               {expressions: "select"},
	"on-non-empty":           {expressions: "select"},
	"otherwise":              {},
	"param":                  {expressions: "select"},
	"perform-sort":           {expressions: "select"},
	"processing-instruction": {expressions: "select", templates: "name"},
	"result-document":        {templates: outputAVTs},
	"sequence":               {expressions: "select"},
	"sort":                   {expressions: "select", templates: sortAttributes},
	"source-document":        {templates: "href"},
	"template":               {patterns: "match"},
	"text":                   {},
	"try":                    {expressions: "select"},
	"value-of":               {expressions: "select", templates: "separator"},
	"variable":               {expressions: "select"},
	"when":                   {expressions: "test"},
	"where-populated":        {},
	"with-param":             {expressions: "select"},
}

type xpathKind int

const (
	xpathExpression xpathKind = iota
	xpathPattern
	xpathTemplate // attribute value template
)

// xpathAttributes has the kinds of the attributes in xslElements by the names of
// the element and the attribute.
var xpathAttributes = func() map[string]map[string]xpathKind {
	all := make(map[string]map[string]xpathKind, len(xslElements))
	for name, attrs := range xslElements {
		kinds := make(map[string]xpathKind)
		for kind, names := range map[xpathKind]string{
			xpathExpression: attrs.expressions, xpathPattern: attrs.patterns, xpathTemplate: attrs.templates,
		} {
			for attr := range strings.FieldsSeq(names) {
				kinds[attr] = kind
			}
		}
		all[name] = kinds
	}
	return all
}()

// variableScope is the innermost local variable in scope, followed by the others.
// nil means that there are only the global variables.
type variableScope struct {
	name  string // see variableName
	outer *variableScope
}

func (s *variableScope) has(name string) bool {
	for ; s != nil; s = s.outer {
		if s.name == name {
			return true
		}
	}
	return false
}

// errorScope adds the variables that xsl:catch declares.
func errorScope(scope *variableScope) *variableScope {
	for _, local := range errorVariables {
		scope = &variableScope{errorVariable(local), scope}
	}
	return scope
}

// variableChecker checks the declarations of a module.
type variableChecker struct {
	globals map[string]bool
	// declaring is the global variable whose declaration is checked. It is not
	// visible there.
	declaring string
	imported  bool // the module is not the main module
}

// checkVariables raises XPST0008 for each reference to a variable that is not
// declared or not in scope.
func (cc *compileContext) checkVariables() error {
	globals := make(map[string]bool, len(cc.ss.GlobalDecls))
	for _, d := range cc.ss.GlobalDecls {
		globals[declName(d)] = true
	}
	for _, root := range cc.modules {
		for _, child := range root.Children() {
			if elt, ok := child.(*goxml.Element); ok && elt.Namespaces[elt.Prefix] == xslNS && elt.Name == "use-package" {
				return nil // packages are not supported, their variables are unknown
			}
		}
	}
	for i, root := range cc.modules {
		expandText := isYes(attrValue(root, "expand-text"))
		for _, child := range root.Children() {
			elt, ok := child.(*goxml.Element)
			if !ok || elt.Namespaces[elt.Prefix] != xslNS || isFutureDeclaration(elt) {
				continue
			}
			switch elt.Name {
			case "accumulator", "attribute-set", "function", "key", "param", "template", "variable":
			default:
				continue
			}
			vc := &variableChecker{globals: globals, imported: i > 0}
			if elt.Name == "param" || elt.Name == "variable" {
				vc.declaring, _ = variableName(elt)
			}
			if err := vc.checkElement(elt, nil, expandText); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkElement checks the attributes and the content of elt, which is in the
// given scope. expandText is the value of expand-text for its parent.
func (vc *variableChecker) checkElement(elt *goxml.Element, scope *variableScope, expandText bool) error {
	isXSL := elt.Namespaces[elt.Prefix] == xslNS
	kinds, known := xpathAttributes[elt.Name]
	if isXSL && !known || !isXSL && isExtensionElement(elt) {
		// Only xsl:fallback counts.
		for _, child := range elt.Children() {
			if c, ok := child.(*goxml.Element); ok && isFallback(c) {
				if err := vc.checkContent(c, scope, ownExpandText(c, expandText)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	expandText = ownExpandText(elt, expandText)
	for _, attr := range elt.Attributes() {
		kind := xpathTemplate
		if isXSL {
			var ok bool
			if kind, ok = kinds[attr.Name]; !ok || attr.Namespace != "" {
				continue
			}
		} else if attr.Namespace == xslNS {
			continue
		}
		attrScope := scope
		if isXSL && elt.Name == "accumulator-rule" && kind == xpathExpression {
			attrScope = &variableScope{"value", scope} // not for the pattern
		}
		exprs := []string{attr.Value}
		if kind == xpathTemplate {
			exprs = templateExpressions(attr.Value)
		}
		for _, expr := range exprs {
			if err := vc.checkExpression(expr, elt, attrScope, fmt.Sprintf(" %s='%s'", attr.Name, attr.Value)); err != nil {
				return err
			}
		}
	}
	if isXSL && elt.Name == "accumulator-rule" {
		scope = &variableScope{"value", scope}
	}
	return vc.checkContent(elt, scope, expandText)
}

// checkContent checks the children of elt. A variable is visible to the
// following siblings of its declaration, except xsl:fallback and xsl:catch.
func (vc *variableChecker) checkContent(elt *goxml.Element, scope *variableScope, expandText bool) error {
	inner := scope
	for _, child := range elt.Children() {
		switch c := child.(type) {
		case goxml.CharData:
			if !expandText {
				continue
			}
			for _, expr := range templateExpressions(c.Contents) {
				if err := vc.checkExpression(expr, elt, inner, ", text value template"); err != nil {
					return err
				}
			}
		case *goxml.Element:
			isXSL := c.Namespaces[c.Prefix] == xslNS
			childScope := inner
			if isXSL && c.Name == "fallback" {
				continue
			}
			if isXSL && c.Name == "catch" {
				childScope = errorScope(scope)
			}
			if err := vc.checkElement(c, childScope, expandText); err != nil {
				return err
			}
			if isXSL && (c.Name == "variable" || c.Name == "param") {
				if name, err := variableName(c); err == nil {
					inner = &variableScope{name, inner}
				}
			}
		}
	}
	return nil
}

// checkExpression checks the variables in an XPath expression or a pattern of
// elt. Syntax errors are reported elsewhere.
func (vc *variableChecker) checkExpression(expr string, elt *goxml.Element, scope *variableScope, where string) error {
	if !strings.Contains(expr, "$") {
		return nil // do not parse what is perhaps never evaluated
	}
	free, err := goxpath.FreeVariables(expr)
	if err != nil {
		return nil
	}
	for _, name := range free {
		canonical, ok := canonicalVariableName(name, elt.Namespaces)
		code, problem := "XPST0008", "is not declared or not in scope"
		switch {
		case !ok:
			code, problem = "XPST0081", "has an undeclared namespace prefix"
		case scope.has(canonical):
			continue
		case canonical == vc.declaring:
			problem = "is not visible in its own declaration"
		case vc.globals[canonical]:
			continue
		}
		eltName := elt.Name
		if elt.Prefix != "" {
			eltName = elt.Prefix + ":" + elt.Name
		}
		place := fmt.Sprintf("line %d", elt.Line)
		if module := moduleOf(elt); vc.imported && module != "" {
			place += " of " + path.Base(module)
		}
		return fmt.Errorf("%s: %s%s: the variable $%s %s (%s)", code, eltName, where, name, problem, place)
	}
	return nil
}

// templateExpressions returns the expressions in an attribute or text value
// template, none if the template has a syntax error.
func templateExpressions(s string) []string {
	if !strings.Contains(s, "$") {
		return nil
	}
	avt, err := parseAVT(s)
	if err != nil {
		return nil
	}
	var exprs []string
	for _, part := range avt.Parts {
		if part.Expr != "" {
			exprs = append(exprs, part.Expr)
		}
	}
	return exprs
}

func isFallback(elt *goxml.Element) bool {
	return elt.Name == "fallback" && elt.Namespaces[elt.Prefix] == xslNS
}

// ownExpandText returns the value of expand-text for the content of elt.
// inherited is the value for its parent.
func ownExpandText(elt *goxml.Element, inherited bool) bool {
	isXSL := elt.Namespaces[elt.Prefix] == xslNS
	for _, attr := range elt.Attributes() {
		if attr.Name == "expand-text" && (isXSL && attr.Namespace == "" || !isXSL && attr.Namespace == xslNS) {
			return isYes(attr.Value)
		}
	}
	return inherited
}
