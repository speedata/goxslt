package goxslt

import (
	"errors"
	"fmt"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// xsl:evaluate (XSLT 3.0 §10.4) evaluates an XPath expression that is made at
// run time, the target expression. It runs in an XPath context of its own: it
// sees only the variables that the instruction passes, and not the functions
// that XSLT adds to XPath. The bodies of stylesheet functions that it calls run
// as always in the context of the transformation.

// XSLEvaluate corresponds to <xsl:evaluate xpath="...">.
type XSLEvaluate struct {
	XPath            string // XPath expression that returns the target expression
	ContextItem      string // optional XPath expression
	NamespaceContext string // optional XPath expression, returns a node
	WithParams       string // optional XPath expression, returns a map
	BaseURI          *AVT   // nil without the attribute
	SchemaAware      *AVT   // checked, but there are no schemas
	As               *SequenceType
	Params           []XSLWithParam
	paramNames       []string // expanded names of Params
}

// maxEvaluated is the number of target expressions that a transformation keeps
// in parsed form.
const maxEvaluated = 1000

var singleString = &SequenceType{Item: ItemTypeAtomic, Cardinality: CardOne, text: "xs:string", atomic: goxpath.LookupAtomicType("string")}

// xsltFunctions are the functions in the standard namespace that only XSLT
// defines (§G.2). They are not available in the target expression.
var xsltFunctions = map[string]bool{
	"accumulator-after": true, "accumulator-before": true,
	"available-system-properties": true, "copy-of": true, "current": true,
	"current-group": true, "current-grouping-key": true,
	"current-merge-group": true, "current-merge-key": true,
	"current-output-uri": true, "document": true, "element-available": true,
	"function-available": true, "key": true, "regex-group": true,
	"snapshot": true, "stream-available": true, "system-property": true,
	"type-available": true, "unparsed-entity-public-id": true,
	"unparsed-entity-uri": true,
}

func compileEvaluate(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLEvaluate, error) {
	instr := &XSLEvaluate{}
	for _, attr := range elt.Attributes() {
		if attr.Namespace != "" {
			continue
		}
		var err error
		switch attr.Name {
		case "xpath":
			instr.XPath = attr.Value
		case "context-item":
			instr.ContextItem = attr.Value
		case "namespace-context":
			instr.NamespaceContext = attr.Value
		case "with-params":
			instr.WithParams = attr.Value
		case "as":
			instr.As, err = parseSequenceType(attr.Value, patternNamespaces(elt))
		case "base-uri":
			instr.BaseURI, err = parseAVTAttr(attr.Value)
		case "schema-aware":
			instr.SchemaAware, err = parseAVTAttr(attr.Value)
			if err == nil && instr.SchemaAware.isStatic() {
				_, err = booleanAttr(elt, "xsl:evaluate", "schema-aware", false)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("XSLT: xsl:evaluate %s='%s' (line %d): %w", attr.Name, attr.Value, elt.Line, err)
		}
	}
	if instr.XPath == "" {
		return nil, fmt.Errorf("XTSE0010: xsl:evaluate missing xpath attribute (line %d)", elt.Line)
	}

	seen := make(map[string]bool)
	for _, child := range elt.Children() {
		switch c := child.(type) {
		case goxml.CharData:
			if strings.TrimSpace(c.Contents) != "" {
				return nil, fmt.Errorf("XTSE0010: xsl:evaluate must not contain text (line %d)", elt.Line)
			}
		case *goxml.Element:
			if c.Namespaces[c.Prefix] != xslNS || c.Name != "with-param" && c.Name != "fallback" {
				return nil, fmt.Errorf("XTSE0010: %s is not allowed in xsl:evaluate (line %d)", c.Name, c.Line)
			}
			if c.Name != "with-param" {
				continue
			}
			name := expandVariableName(attrValue(c, "name"), c.Namespaces)
			if seen[name] {
				return nil, fmt.Errorf("XTSE0670: xsl:evaluate has two parameters with the name $%s (line %d)", attrValue(c, "name"), c.Line)
			}
			seen[name] = true
			instr.paramNames = append(instr.paramNames, name)
		}
	}
	var err error
	instr.Params, err = compileWithParams(elt, expandText, namespaces)
	return instr, err
}

// parseAVTAttr parses the value of an attribute that differs from an absent one
// also if it is empty.
func parseAVTAttr(value string) (*AVT, error) {
	avt, err := parseAVT(value)
	return &avt, err
}

// isStatic reports whether the AVT has no expressions.
func (avt *AVT) isStatic() bool {
	for _, part := range avt.Parts {
		if part.Expr != "" {
			return false
		}
	}
	return true
}

// Execute evaluates the target expression.
func (instr *XSLEvaluate) Execute(ctx *TransformContext) error {
	value, err := ctx.evalXPath(instr.XPath)
	if err == nil {
		value, err = coerceSequence(singleString, value, "XPTY0004")
	}
	if err != nil {
		return fmt.Errorf("xsl:evaluate xpath='%s': %w", instr.XPath, err)
	}
	target := value.Stringvalue()

	xpCtx, err := instr.context(ctx)
	if err != nil {
		return fmt.Errorf("xsl:evaluate %w", err)
	}
	expr, err := ctx.parseTarget(target)
	if err != nil {
		return fmt.Errorf("XTDE3160: xsl:evaluate: the target expression {%s} is not valid: %w", target, err)
	}
	result, err := expr.Evaluate(xpCtx)
	if isStaticError(err) {
		return fmt.Errorf("XTDE3160: xsl:evaluate: the target expression {%s} is not valid: %w", target, err)
	}
	if err == nil && instr.As != nil {
		result, err = coerceSequence(instr.As, result, "XPTY0004")
	}
	if err == nil {
		err = ctx.appendSequence(result)
	}
	if err != nil {
		return fmt.Errorf("xsl:evaluate, target expression {%s}: %w", target, err)
	}
	return nil
}

// isStaticError reports whether err is a static error of the target expression.
// goxpath finds undeclared variables, unknown functions and prefixes during the
// evaluation. An error from the body of a stylesheet function is wrapped, it
// does not make the target expression invalid.
func isStaticError(err error) bool {
	xerr, ok := err.(*goxpath.XPathError)
	return ok && strings.HasPrefix(xerr.Code, "XPST")
}

// parseTarget parses a target expression. It keeps the result, because the same
// expression is often evaluated for many nodes.
func (ctx *TransformContext) parseTarget(target string) (*goxpath.Expression, error) {
	if expr, ok := ctx.evaluated[target]; ok {
		return expr, nil
	}
	expr, err := goxpath.ParseExpression(target)
	if err != nil {
		return nil, err
	}
	if ctx.evaluated == nil || len(ctx.evaluated) >= maxEvaluated {
		ctx.evaluated = make(map[string]*goxpath.Expression)
	}
	ctx.evaluated[target] = expr
	return expr, nil
}

// context returns the XPath context for the target expression.
func (instr *XSLEvaluate) context(ctx *TransformContext) (*goxpath.Context, error) {
	params, err := instr.params(ctx)
	if err != nil {
		return nil, err
	}

	// The namespaces, the default collation, the base URI and the decimal
	// formats are those of the instruction.
	xpCtx := goxpath.CopyContext(ctx.XPath.Ctx)
	xpCtx.Strict = true
	xpCtx.HideFunction = ctx.hiddenInTarget
	if instr.NamespaceContext != "" {
		value, err := ctx.evalXPath(instr.NamespaceContext)
		if err != nil {
			return nil, fmt.Errorf("namespace-context='%s': %w", instr.NamespaceContext, err)
		}
		node, ok := goxml.XMLNode(nil), false
		if len(value) == 1 {
			node, ok = value[0].(goxml.XMLNode)
		}
		if !ok {
			return nil, fmt.Errorf("namespace-context='%s': XTTE3170: the value must be a single node", instr.NamespaceContext)
		}
		staticScope{Namespaces: withPredefinedNamespaces(inScopeNamespaces(node))}.enter(xpCtx)
	}
	xpCtx.ClearVariables()
	targetNamespaces := xpCtx.Namespaces
	xpCtx.LookupVariable = func(name string) (goxpath.Sequence, bool, error) {
		value, ok := params[expandVariableName(name, targetNamespaces)]
		return value, ok, nil
	}

	delete(xpCtx.Store, currentGroupKey)
	delete(xpCtx.Store, "regex-groups")
	if instr.BaseURI != nil {
		uri, err := ctx.evalAVT(*instr.BaseURI)
		if err != nil {
			return nil, fmt.Errorf("base-uri: %w", err)
		}
		if xpCtx.Store == nil {
			xpCtx.Store = make(map[any]any)
		}
		xpCtx.Store["baseURI"] = uri
	}
	if instr.SchemaAware != nil {
		value, err := ctx.evalAVT(*instr.SchemaAware)
		if err != nil {
			return nil, fmt.Errorf("schema-aware: %w", err)
		}
		switch strings.TrimSpace(value) {
		case "yes", "true", "1", "no", "false", "0":
		default:
			return nil, fmt.Errorf("XTDE0030: schema-aware='%s' is not a valid xs:boolean value", value)
		}
	}

	var item goxpath.Sequence
	if instr.ContextItem != "" {
		if item, err = ctx.evalXPath(instr.ContextItem); err != nil {
			return nil, fmt.Errorf("context-item='%s': %w", instr.ContextItem, err)
		}
		if len(item) > 1 {
			return nil, fmt.Errorf("context-item='%s': XTTE3210: the value must be a single item, got %d", instr.ContextItem, len(item))
		}
	}
	xpCtx.SetContextSequence(item)
	xpCtx.SetCurrentItem(nil)
	xpCtx.Pos = len(item)
	xpCtx.SetSize(len(item))
	return xpCtx, nil
}

// params returns the variables of the target expression by expanded name. Those
// in the with-params map override those of xsl:with-param.
func (instr *XSLEvaluate) params(ctx *TransformContext) (map[string]goxpath.Sequence, error) {
	params := make(map[string]goxpath.Sequence)
	for i, wp := range instr.Params {
		if wp.Tunnel != "" {
			continue // there is no template that could use it
		}
		value, err := ctx.evalBindingIn(wp.scope, wp.Select, wp.Children, wp.As, "XTTE0590")
		if err != nil {
			return nil, fmt.Errorf("xsl:with-param name='%s': %w", wp.Name, err)
		}
		params[instr.paramNames[i]] = value
	}
	if instr.WithParams == "" {
		return params, nil
	}
	value, err := ctx.evalXPath(instr.WithParams)
	if err != nil {
		return nil, fmt.Errorf("with-params='%s': %w", instr.WithParams, err)
	}
	errType := errors.New("XTTE3165: the value must be a single map with keys of type xs:QName")
	if len(value) != 1 {
		return nil, fmt.Errorf("with-params='%s': %w", instr.WithParams, errType)
	}
	m, ok := value[0].(*goxpath.XPathMap)
	if !ok {
		return nil, fmt.Errorf("with-params='%s': %w", instr.WithParams, errType)
	}
	for _, entry := range m.Entries {
		name, ok := entry.Key.(goxpath.XSQName)
		if !ok {
			return nil, fmt.Errorf("with-params='%s': %w", instr.WithParams, errType)
		}
		params[clarkName(name.Namespace, name.Localname)] = entry.Value
	}
	return params, nil
}

// hiddenInTarget reports whether target expressions must not see the function f:
// the functions of XSLT and the private functions of the stylesheet.
func (ctx *TransformContext) hiddenInTarget(f *goxpath.Function) bool {
	return f.Namespace == nsFN && xsltFunctions[f.Name] || ctx.privateFunctions[f]
}

// inScopeNamespaces returns the namespaces in scope for a node by prefix: those
// of the element itself or, for other nodes, of the parent element.
func inScopeNamespaces(node goxml.XMLNode) map[string]string {
	result := make(map[string]string)
	for n := node; n != nil; n = n.GetParent() {
		elt, ok := n.(*goxml.Element)
		if !ok {
			continue
		}
		// The elements of a tree under construction have only the namespaces
		// that they declare themselves.
		for prefix, uri := range elt.Namespaces {
			if _, ok := result[prefix]; !ok {
				result[prefix] = uri
			}
		}
	}
	if result[""] == "" {
		delete(result, "")
	}
	return result
}
