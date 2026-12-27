package goxslt

import (
	"encoding/xml"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// Before a stylesheet is compiled, prepareModule walks through all of its
// modules in stylesheet tree order (XSLT 3.0 §3.13). It loads the imported and
// included modules, evaluates the static variables and parameters, and removes
// the elements whose use-when attribute is false. It also gives the XSLT
// elements the attributes that their shadow attributes stand for. The order
// matters: a static variable is visible after its declaration, also in the
// modules that are imported or included later.

// module is a stylesheet module loaded by an xsl:import or xsl:include.
type module struct {
	doc  *goxml.XMLDocument
	path string
	uri  string
}

// staticVar is the value of a static variable or parameter.
type staticVar struct {
	value   goxpath.Sequence
	isParam bool
	level   int // stylesheet level of the declaration
}

// prepareModule prepares the stylesheet module doc with the base URI
// cc.moduleURI and the modules it imports and includes. It changes doc.
func (cc *compileContext) prepareModule(doc *goxml.XMLDocument) error {
	root, err := doc.Root()
	if err != nil {
		return nil // reported by compileStylesheet
	}
	include, err := cc.prepareAttributes(root)
	if err != nil {
		return err
	}
	if !include {
		// The module stays, but it is empty.
		root.RemoveChildren(func(goxml.XMLNode) bool { return true })
		return nil
	}
	return cc.prepareChildren(root, true)
}

// prepareChildren prepares the attributes of the descendants of elt and removes
// the elements that use-when excludes.
// topLevel is true if the children of elt are declarations.
func (cc *compileContext) prepareChildren(elt *goxml.Element, topLevel bool) error {
	excluded := map[goxml.XMLNode]bool{}
	for _, child := range elt.Children() {
		c, ok := child.(*goxml.Element)
		if !ok || topLevel && isFutureDeclaration(c) {
			continue
		}
		include, err := cc.prepareAttributes(c)
		if err != nil {
			return err
		}
		if !include {
			excluded[c] = true
			continue
		}
		if err := cc.prepareChildren(c, false); err != nil {
			return err
		}
		if c.Namespaces[c.Prefix] != xslNS {
			continue
		}
		switch c.Name {
		case "import", "include":
			if topLevel {
				err = cc.loadModule(c)
			}
		case "variable", "param":
			err = cc.declareStatic(c, topLevel)
		}
		if err != nil {
			return err
		}
	}
	if len(excluded) == 0 {
		return nil
	}
	// Whitespace text nodes are stripped before elements are excluded.
	// Otherwise they would be merged with the text on the other side.
	strip := !preservesSpace(elt)
	elt.RemoveChildren(func(n goxml.XMLNode) bool {
		if cd, ok := n.(goxml.CharData); ok {
			return strip && strings.Trim(cd.Contents, " \t\r\n") == ""
		}
		c, ok := n.(*goxml.Element)
		return ok && excluded[c]
	})
	return nil
}

// isFutureDeclaration reports whether the top-level element elt is an unknown
// XSLT element with forwards compatible behavior. It is ignored with all its
// attributes, also use-when (XSLT 3.0 §3.10).
func isFutureDeclaration(elt *goxml.Element) bool {
	if elt.Namespaces[elt.Prefix] != xslNS || effectiveVersion(elt) <= 3 {
		return false
	}
	switch elt.Name {
	case "accumulator", "attribute-set", "character-map", "decimal-format", "expose",
		"function", "global-context-item", "import", "import-schema", "include", "key",
		"mode", "namespace-alias", "output", "param", "preserve-space", "strip-space",
		"template", "use-package", "variable":
		return false
	}
	return true
}

// preservesSpace reports whether xml:space="preserve" is in effect for elt.
func preservesSpace(elt *goxml.Element) bool {
	for e, ok := elt, true; ok && e != nil; e, ok = e.Parent.(*goxml.Element) {
		for _, attr := range e.Attributes() {
			if attr.Namespace == xmlNS && attr.Name == "space" {
				return attr.Value == "preserve"
			}
		}
	}
	return false
}

// prepareAttributes evaluates the use-when attribute of elt and, unless it
// excludes elt, the shadow attributes and default-collation. It returns the value of use-when.
func (cc *compileContext) prepareAttributes(elt *goxml.Element) (bool, error) {
	isUseWhen := func(name string) bool { return name == "use-when" }
	if err := cc.expandShadows(elt, isUseWhen); err != nil {
		return false, err
	}
	include, err := cc.useWhen(elt)
	if err != nil || !include {
		return false, err
	}
	if err := cc.expandShadows(elt, func(name string) bool { return !isUseWhen(name) }); err != nil {
		return false, err
	}
	return true, cc.prepareDefaultCollation(elt)
}

// expandShadows evaluates the shadow attributes of the XSLT element elt (XSLT
// 3.0 §3.13.2) whose names without the underscore are selected. The shadow
// attribute _name is a static attribute value template. Its value becomes the
// value of the attribute name, also if elt has that attribute already. On other
// elements, attributes with an underscore have no special meaning.
func (cc *compileContext) expandShadows(elt *goxml.Element, selected func(name string) bool) error {
	if elt.Namespaces[elt.Prefix] != xslNS {
		return nil
	}
	for _, attr := range elt.Attributes() {
		name, ok := strings.CutPrefix(attr.Name, "_")
		if !ok || attr.Namespace != "" || name == "" || strings.HasPrefix(name, "_") || !selected(name) {
			continue
		}
		value, err := cc.evalStaticAVT(elt, attr.Value)
		if err != nil {
			return fmt.Errorf("XSLT: xsl:%s %s='%s' (line %d): %w", elt.Name, attr.Name, attr.Value, elt.Line, err)
		}
		elt.SetAttribute(xml.Attr{Name: xml.Name{Local: name}, Value: value})
	}
	return nil
}

// evalStaticAVT evaluates an attribute value template with static expressions
// that belongs to elt, see evalStatic.
func (cc *compileContext) evalStaticAVT(elt *goxml.Element, s string) (string, error) {
	avt, err := parseAVT(s)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, part := range avt.Parts {
		if part.Expr == "" {
			sb.WriteString(part.Text)
			continue
		}
		seq, err := cc.evalStatic(elt, part.Expr)
		if err != nil {
			return "", err
		}
		sb.WriteString(joinSimpleContent(seq, " "))
	}
	return sb.String(), nil
}

// useWhen returns the effective value of the use-when attribute of elt, which
// is in the XSLT namespace on elements that are not XSLT elements.
func (cc *compileContext) useWhen(elt *goxml.Element) (bool, error) {
	isXSL := elt.Namespaces[elt.Prefix] == xslNS
	include, misplaced := true, false
	for _, attr := range elt.Attributes() {
		if attr.Name != "use-when" {
			continue
		}
		switch {
		case isXSL && attr.Namespace == xslNS:
			misplaced = true
		case isXSL && attr.Namespace == "", !isXSL && attr.Namespace == xslNS:
			seq, err := cc.evalStatic(elt, attr.Value)
			if err == nil {
				include, err = goxpath.BooleanValue(seq)
			}
			if err != nil {
				return false, fmt.Errorf("XSLT: use-when='%s' (line %d): %w", attr.Value, elt.Line, err)
			}
		}
	}
	if include && misplaced {
		return false, fmt.Errorf("XTSE0090: attribute use-when of xsl:%s must not be in the XSLT namespace (line %d)", elt.Name, elt.Line)
	}
	return include, nil
}

// evalStatic evaluates a static expression that belongs to elt. There is no
// context item, and the only variables are the static ones declared so far.
func (cc *compileContext) evalStatic(elt *goxml.Element, expr string) (goxpath.Sequence, error) {
	xp := &goxpath.Parser{Ctx: goxpath.NewContext(nil)}
	namespaces := patternNamespaces(elt)
	maps.Copy(xp.Ctx.Namespaces, namespaces)
	xp.Ctx.DefaultElementNamespace = namespaces[""]
	xp.Ctx.Strict = true
	xp.Ctx.Store = map[any]any{}
	if uri := staticBaseURI(cc.moduleURI, elt); uri != "" {
		xp.Ctx.Store["baseURI"] = uri
	}
	for name, v := range cc.static {
		xp.SetVariable(name, v.value)
	}
	if err := cc.checkStatic(elt, expr); err != nil {
		return nil, err
	}
	return xp.Evaluate(expr)
}

// checkStatic raises XPST0008 if a static expression that belongs to elt uses a
// variable that is not static or not declared yet.
func (cc *compileContext) checkStatic(elt *goxml.Element, expr string) error {
	free, err := goxpath.FreeVariables(expr)
	if err != nil {
		return err
	}
	for _, name := range free {
		canonical, ok := canonicalVariableName(name, elt.Namespaces)
		if _, declared := cc.static[canonical]; !ok || !declared {
			return goxpath.NewXPathError("XPST0008", fmt.Sprintf("the static variable $%s is not declared at this point", name))
		}
	}
	return nil
}

// loadModule loads and prepares the module that the xsl:import or xsl:include
// elt refers to.
func (cc *compileContext) loadModule(elt *goxml.Element) error {
	href := attrValue(elt, "href")
	if href == "" {
		return fmt.Errorf("XSLT: xsl:%s missing href attribute (line %d)", elt.Name, elt.Line)
	}
	path, uri, err := cc.resolveHref(elt, href)
	if err != nil {
		return err
	}
	if cc.visited[path] {
		return fmt.Errorf("XSLT: circular import/include detected: %s", path)
	}
	cc.visited[path] = true
	defer delete(cc.visited, path)

	doc, err := parseXMLFile(path)
	if err == nil {
		doc, err = expandSimplified(doc)
	}
	if err != nil {
		return fmt.Errorf("XSLT: xsl:%s href=%q: %w", elt.Name, href, err)
	}
	cc.loaded[elt] = &module{doc: doc, path: path, uri: uri}

	savedModuleURI := cc.moduleURI
	defer func() { cc.moduleURI = savedModuleURI }()
	cc.moduleURI = uri
	if elt.Name == "import" {
		// An imported module starts a stylesheet level of its own.
		savedLevels := cc.levels
		defer func() { cc.levels = savedLevels }()
		cc.lastLevel++
		cc.levels = append(slices.Clone(cc.levels), cc.lastLevel)
	}
	if err := cc.prepareModule(doc); err != nil {
		return fmt.Errorf("XSLT: in %s: %w", href, err)
	}
	return nil
}

// declareStatic evaluates the xsl:variable or xsl:param elt if it is static.
func (cc *compileContext) declareStatic(elt *goxml.Element, topLevel bool) error {
	static, err := booleanAttr(elt, "xsl:"+elt.Name, "static", false)
	if err != nil || !static {
		return err
	}
	if !topLevel {
		return fmt.Errorf("XTSE0090: only a global xsl:%s can be static (line %d)", elt.Name, elt.Line)
	}
	isParam := elt.Name == "param"
	name, err := variableName(elt)
	if err != nil {
		return err
	}
	for _, child := range elt.Children() {
		if cd, ok := child.(goxml.CharData); ok && strings.TrimSpace(cd.Contents) == "" {
			continue
		}
		switch child.(type) {
		case goxml.Comment, goxml.ProcInst:
			continue
		}
		return fmt.Errorf("XTSE0010: the static %s $%s must be empty (line %d)", elt.Name, name, elt.Line)
	}

	level := cc.levels[len(cc.levels)-1]
	prev, declared := cc.static[name]
	if declared && prev.level != level && slices.Contains(cc.levels, prev.level) {
		return nil // the earlier declaration has the higher import precedence
	}
	value, err := cc.staticValue(elt, name, isParam)
	if err != nil {
		return err
	}
	if declared {
		if prev.level == level {
			return fmt.Errorf("XTSE0630: $%s is declared twice with the same import precedence (line %d)", name, elt.Line)
		}
		if prev.isParam != isParam || !reflect.DeepEqual(prev.value, value) {
			return fmt.Errorf("XTSE3450: the static %s $%s is inconsistent with its declaration in an imported module (line %d)", elt.Name, name, elt.Line)
		}
	}
	cc.static[name] = staticVar{value: value, isParam: isParam, level: level}
	return nil
}

// staticValue returns the value of the static variable or parameter elt.
func (cc *compileContext) staticValue(elt *goxml.Element, name string, isParam bool) (goxpath.Sequence, error) {
	sel, hasSelect := "", false
	for _, attr := range elt.Attributes() {
		if attr.Name == "select" && attr.Namespace == "" {
			sel, hasSelect = attr.Value, true
		}
	}
	var as *SequenceType
	var err error
	if s := attrValue(elt, "as"); s != "" {
		if as, err = parseSequenceType(s, patternNamespaces(elt)); err != nil {
			return nil, fmt.Errorf("XSLT: xsl:%s name='%s' as='%s': %w", elt.Name, name, s, err)
		}
	}
	required := false
	code := "XTTE0570"
	if isParam {
		code = "XTTE0590"
		if required, err = booleanAttr(elt, "xsl:param", "required", false); err != nil {
			return nil, err
		}
		if required && hasSelect {
			return nil, fmt.Errorf("XTSE0010: required parameter $%s must not have a default value (line %d)", name, elt.Line)
		}
	}

	var value goxpath.Sequence
	supplied, ok := suppliedParam(cc.opts.StaticParameters, name, strings.TrimSpace(attrValue(elt, "name")))
	switch {
	case isParam && ok:
		value = as.externalValue(supplied)
	case required:
		return nil, missingParamError("XTDE0050", name)
	case hasSelect:
		if value, err = cc.evalStatic(elt, sel); err != nil {
			return nil, fmt.Errorf("XSLT: static %s $%s select='%s' (line %d): %w", elt.Name, name, sel, elt.Line, err)
		}
	case !isParam:
		return nil, fmt.Errorf("XTSE0010: the static variable $%s needs a select attribute (line %d)", name, elt.Line)
	case as == nil:
		value = goxpath.Sequence{""}
	default:
		code = "XTDE0700"
	}
	if as != nil {
		if value, err = coerceSequence(as, value, code); err != nil {
			return nil, fmt.Errorf("static %s $%s: %w", elt.Name, name, err)
		}
	}
	return value, nil
}

// markStatic stores the value of a static declaration in decl, so that the
// transformation sees the same value as the use-when attributes.
func (cc *compileContext) markStatic(elt *goxml.Element, decl *GlobalDecl) {
	if !isYes(attrValue(elt, "static")) {
		return
	}
	if v, ok := cc.static[declName(*decl)]; ok {
		decl.Static, decl.Value = true, v.value
	}
}

// checkStaticParam reports an error if the value of a static parameter for the
// transformation is not the one the stylesheet was compiled with.
func (ss *Stylesheet) checkStaticParam(p *TemplateParam, params map[string]goxpath.Sequence) error {
	value, ok := suppliedParam(params, p.Name, p.written)
	if !ok {
		return nil
	}
	if compiled, ok := suppliedParam(ss.staticParams, p.Name, p.written); ok && reflect.DeepEqual(compiled, value) {
		return nil
	}
	return fmt.Errorf("XSLT: $%s is a static parameter, its value must be set in CompileOptions.StaticParameters", p.written)
}
