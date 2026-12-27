package goxslt

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

const xslNS = "http://www.w3.org/1999/XSL/Transform"

const xsNS = "http://www.w3.org/2001/XMLSchema"

// variableRefersToSelf checks if an XPath expression references $name.
// This is a simple scan that looks for $name followed by a non-identifier character
// (or end of string), to detect self-referencing global variables (XPST0008).
func variableRefersToSelf(name, expr string) bool {
	prefix := "$" + name
	for i := 0; i < len(expr); i++ {
		idx := strings.Index(expr[i:], prefix)
		if idx < 0 {
			return false
		}
		pos := i + idx + len(prefix)
		if pos >= len(expr) {
			return true // $name at end of expression
		}
		ch := expr[pos]
		// If next char is not a valid name character, it's a reference.
		if !isXPathNameChar(ch) {
			return true
		}
		i = i + idx + 1
	}
	return false
}

// isXPathNameChar returns true if ch can continue an XPath name.
func isXPathNameChar(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') ||
		(ch >= '0' && ch <= '9') || ch == '_' || ch == '-' || ch == '.' || ch == ':'
}

// compileContext holds state during stylesheet compilation, including
// import precedence tracking, cycle detection, and base path for href resolution.
// allModeRule stores a template rule declared with mode="#all" so it can be
// retroactively added to modes that are created after the rule was compiled.
type allModeRule struct {
	pattern     Pattern
	body        *TemplateBody
	precedence  int
	priority    float64
	hasPriority bool
	seq         int
}

// addAllModeRules adds the templates with mode="#all" seen so far to mode.
func (cc *compileContext) addAllModeRules(mode *Mode) {
	for _, r := range cc.allModeRules {
		addTemplateRule(mode, r)
	}
}

// addTemplateRule adds a template rule to mode. The alternatives of a union
// pattern become rules of their own, with their own default priority unless
// the template has a priority attribute.
func addTemplateRule(mode *Mode, r allModeRule) {
	up, ok := r.pattern.(*UnionPattern)
	if !ok {
		mode.AddRule(r.pattern, r.body, r.precedence, r.priority, r.seq, 0)
		return
	}
	for i, sub := range up.Patterns {
		priority := r.priority
		if !r.hasPriority {
			priority = sub.DefaultPriority()
		}
		mode.AddRule(sub, r.body, r.precedence, priority, r.seq, i)
	}
}

type compileContext struct {
	ss           *Stylesheet
	seq          int
	precedence   int // current import precedence level
	opts         CompileOptions
	static       map[string]staticVar       // static variables and parameters declared so far
	loaded       map[*goxml.Element]*module // modules by their xsl:import or xsl:include
	levels       []int                      // stylesheet levels of the module being prepared, see declareStatic
	lastLevel    int                        // last level given to an imported module
	visited      map[string]bool            // modules on the current import/include chain → cycle detection
	moduleURI    string                     // base URI of the current module, "" if unknown
	expandText   bool                       // current expand-text setting (XSLT 3.0 TVT)
	allModeRules []allModeRule              // templates with mode="#all"
	attrSetRefs  []attrSetRef               // use-attribute-sets references, checked at the end
	modules      []*goxml.Element           // root elements of the modules, for checkCallParams
	importsFrom  int                        // lowest precedence that a module imported by the current one can have

	decimalFormats map[string]*decimalFormatDecl // xsl:decimal-format declarations by key, see decimalFormatKey
}

// CompileOptions configures the compilation of a stylesheet.
type CompileOptions struct {
	// StaticParameters are the values of the static parameters (xsl:param with
	// static="yes") by name. Names that no static parameter has are ignored.
	StaticParameters map[string]goxpath.Sequence
}

// Compile parses an XSLT stylesheet (already parsed as a goxml document) and
// returns a Stylesheet ready for transformation.
// Import/include directives cannot be resolved without a file path; use
// CompileFile for stylesheets that use xsl:import or xsl:include.
func Compile(xsltDoc *goxml.XMLDocument) (*Stylesheet, error) {
	return CompileWithOptions(xsltDoc, CompileOptions{})
}

// CompileWithOptions is like Compile with configurable options.
func CompileWithOptions(xsltDoc *goxml.XMLDocument, opts CompileOptions) (*Stylesheet, error) {
	return compile(xsltDoc, "", opts)
}

// compile compiles the main module xsltDoc from the file absPath, which is ""
// if it is unknown.
func compile(xsltDoc *goxml.XMLDocument, absPath string, opts CompileOptions) (*Stylesheet, error) {
	ss := &Stylesheet{
		DefaultMode:    NewMode("", &TextOnlyCopyRuleSet{}),
		Modes:          make(map[string]*Mode),
		Output:         OutputProperties{Method: "xml"},
		NamedTemplates: make(map[string]*TemplateBody),
		Functions:      make(map[string]*FunctionDef),
		Namespaces:     make(map[string]string),
		staticParams:   opts.StaticParameters,
		outputs:        map[string]*outputDefinition{"": newOutputDefinition()},
		characterMaps:  make(map[string]*characterMap),
	}
	ss.Modes[""] = ss.DefaultMode

	cc := &compileContext{
		ss:          ss,
		precedence:  1,
		importsFrom: 1,
		opts:        opts,
		static:      make(map[string]staticVar),
		loaded:      make(map[*goxml.Element]*module),
		levels:      []int{0},
		visited:     make(map[string]bool),
	}
	if absPath != "" {
		cc.visited[absPath] = true
		cc.moduleURI = fileURI(absPath)
	}

	// Preparing the module removes elements. The document belongs to the
	// caller, and document('') returns it unchanged.
	prepared, err := expandSimplified(copyNode(xsltDoc).(*goxml.XMLDocument))
	if err != nil {
		return nil, err
	}
	if err := cc.prepareModule(prepared); err != nil {
		return nil, err
	}
	if err := cc.compileStylesheet(prepared); err != nil {
		return nil, err
	}

	ss.UndeclaredMode = NewMode("", &TextOnlyCopyRuleSet{})
	cc.addAllModeRules(ss.UndeclaredMode)
	if err := cc.finishAttributeSets(); err != nil {
		return nil, err
	}
	if err := cc.checkCallParams(); err != nil {
		return nil, err
	}
	if root, err := prepared.Root(); err == nil {
		ss.version1 = effectiveVersion(root) == 1
	}
	if err := cc.finishOutput(); err != nil {
		return nil, err
	}
	if err := cc.finishDecimalFormats(); err != nil {
		return nil, err
	}
	finalizeStylesheet(ss)

	return ss, nil
}

// finalizeStylesheet computes rankings after compilation and removes overridden
// global declarations.
func finalizeStylesheet(ss *Stylesheet) {
	ss.DefaultMode.ComputeRankings()
	ss.UndeclaredMode.ComputeRankings()
	for _, m := range ss.Modes {
		m.ComputeRankings()
	}
	dropOverriddenDecls(ss)
}

// dropOverriddenDecls removes the global declarations that a later one with the
// same name overrides. Imported modules come before the importing one, so the
// last declaration has the highest import precedence.
func dropOverriddenDecls(ss *Stylesheet) {
	last := make(map[string]int, len(ss.GlobalDecls))
	for i, d := range ss.GlobalDecls {
		last[declName(d)] = i
	}
	var kept []GlobalDecl
	for i, d := range ss.GlobalDecls {
		if last[declName(d)] == i {
			kept = append(kept, d)
		}
	}
	ss.GlobalDecls = kept
}

func declName(d GlobalDecl) string {
	if d.IsParam {
		return d.Param.Name
	}
	return d.Var.Name
}

// CompileFile compiles an XSLT stylesheet from a file path, enabling
// xsl:import and xsl:include resolution via relative href attributes.
func CompileFile(xsltPath string) (*Stylesheet, error) {
	return CompileFileWithOptions(xsltPath, CompileOptions{})
}

// CompileFileWithOptions is like CompileFile with configurable options.
func CompileFileWithOptions(xsltPath string, opts CompileOptions) (*Stylesheet, error) {
	absPath, err := filepath.Abs(xsltPath)
	if err != nil {
		return nil, fmt.Errorf("XSLT: cannot resolve path %q: %w", xsltPath, err)
	}

	xsltDoc, err := parseXMLFile(absPath)
	if err != nil {
		return nil, err
	}

	ss, err := compile(xsltDoc, absPath, opts)
	if err != nil {
		return nil, err
	}
	ss.BasePath = filepath.Dir(absPath)
	ss.BaseURI = fileURI(absPath)
	ss.StylesheetDoc = xsltDoc

	return ss, nil
}

// parseXMLFile opens and parses an XML file.
func parseXMLFile(path string) (*goxml.XMLDocument, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("XSLT: %w", err)
	}
	defer f.Close()
	doc, err := goxml.Parse(f)
	if err != nil {
		return nil, fmt.Errorf("XSLT: error parsing %s: %w", path, err)
	}
	if abs, err := filepath.Abs(path); err == nil {
		doc.DocumentURI = fileURI(abs)
	}
	return doc, nil
}

// resolveHref resolves the href of xsl:import or xsl:include elt against the
// static base URI of elt and returns the file and its URI.
func (cc *compileContext) resolveHref(elt *goxml.Element, href string) (path, uri string, err error) {
	if uri, err = resolveURI(staticBaseURI(cc.moduleURI, elt), href); err != nil {
		return "", "", fmt.Errorf("XSLT: xsl:%s href=%q: %w (use CompileFile instead of Compile)", elt.Name, href, err)
	}
	if path, err = uriPath(uri); err != nil {
		return "", "", fmt.Errorf("XSLT: xsl:%s href=%q: %w", elt.Name, href, err)
	}
	// The same file always has the same module URI.
	return path, fileURI(path), nil
}

// compileStylesheet compiles a single stylesheet document into cc.ss.
func (cc *compileContext) compileStylesheet(xsltDoc *goxml.XMLDocument) error {
	root, err := xsltDoc.Root()
	if err != nil {
		return fmt.Errorf("XSLT: %w", err)
	}

	// The root is an XSLT element, see expandSimplified.
	if root.Name != "stylesheet" && root.Name != "transform" && root.Name != "package" {
		return fmt.Errorf("XSLT: root element is xsl:%s, expected xsl:stylesheet or xsl:transform", root.Name)
	}

	cc.modules = append(cc.modules, root)

	// Read expand-text from root element (XSLT 3.0 Text Value Templates).
	if isYes(attrValue(root, "expand-text")) {
		cc.expandText = true
	}

	// Copy namespace declarations from the root element so that
	// functions and XPath expressions can resolve prefixes.
	maps.Copy(cc.ss.Namespaces, root.Namespaces)

	// Build result namespaces: all stylesheet namespaces except XSL namespace
	// and those listed in exclude-result-prefixes.
	excluded := make(map[string]bool)
	if erp := attrValue(root, "exclude-result-prefixes"); erp != "" {
		if erp == "#all" {
			for prefix := range root.Namespaces {
				excluded[prefix] = true
			}
		} else {
			for p := range strings.FieldsSeq(erp) {
				if p == "#default" {
					excluded[""] = true
				} else {
					excluded[p] = true
				}
			}
		}
	}
	cc.ss.ResultNamespaces = make(map[string]string)
	for prefix, uri := range root.Namespaces {
		if uri == xslNS {
			continue
		}
		if excluded[prefix] {
			continue
		}
		cc.ss.ResultNamespaces[prefix] = uri
	}

	children := root.Children()

	// Phase 1: process xsl:import elements. They have a lower precedence than
	// all other declarations and can be anywhere among them (XSLT 3.0 §3.11).
	for _, child := range children {
		elt, ok := child.(*goxml.Element)
		if !ok || elt.Namespaces[elt.Prefix] != xslNS || elt.Name != "import" {
			continue
		}
		if err := cc.processImport(elt); err != nil {
			return err
		}
	}

	// Phase 2: process all other top-level elements.
	for _, child := range children {
		elt, ok := child.(*goxml.Element)
		if !ok {
			continue
		}
		eltNS := elt.Namespaces[elt.Prefix]
		if eltNS != xslNS {
			continue
		}
		cc.collectAttributeSetRefs(elt)

		switch elt.Name {
		case "import":
			// Already processed in phase 1.
			continue
		case "include":
			if err := cc.processInclude(elt); err != nil {
				return err
			}
		case "template":
			if err := cc.compileTemplate(elt); err != nil {
				return err
			}
		case "output":
			if err := cc.compileOutput(elt); err != nil {
				return err
			}
		case "character-map":
			if err := cc.compileCharacterMap(elt); err != nil {
				return err
			}
		case "decimal-format":
			if err := cc.compileDecimalFormat(elt); err != nil {
				return err
			}
		case "function":
			if err := cc.compileFunction(elt); err != nil {
				return err
			}
		case "attribute-set":
			if err := cc.compileAttributeSet(elt); err != nil {
				return err
			}
		case "strip-space", "preserve-space":
			if err := cc.compileSpaceRules(elt); err != nil {
				return err
			}
		case "param":
			p, err := compileParam(elt, cc.expandText, cc.ss.Namespaces)
			if err != nil {
				return err
			}
			if err := rejectTunnelParams([]TemplateParam{p}, "the stylesheet"); err != nil {
				return err
			}
			cc.ss.GlobalParams = append(cc.ss.GlobalParams, p)
			cc.ss.GlobalDecls = append(cc.ss.GlobalDecls, GlobalDecl{IsParam: true, Param: &cc.ss.GlobalParams[len(cc.ss.GlobalParams)-1], BaseURI: staticBaseURI(cc.moduleURI, elt), scope: declarationScope(elt)})
			cc.markStatic(elt, &cc.ss.GlobalDecls[len(cc.ss.GlobalDecls)-1])
		case "variable":
			v, err := compileVariable(elt)
			if err != nil {
				return err
			}
			// XPST0008: A global variable must not reference itself in its own select expression.
			if v.Select != "" && variableRefersToSelf(v.Name, v.Select) {
				return fmt.Errorf("XPST0008: global variable $%s references itself in its own definition (line %d)", v.Name, elt.Line)
			}
			cc.ss.GlobalVars = append(cc.ss.GlobalVars, *v)
			cc.ss.GlobalDecls = append(cc.ss.GlobalDecls, GlobalDecl{IsParam: false, Var: &cc.ss.GlobalVars[len(cc.ss.GlobalVars)-1], BaseURI: staticBaseURI(cc.moduleURI, elt), scope: declarationScope(elt)})
			cc.markStatic(elt, &cc.ss.GlobalDecls[len(cc.ss.GlobalDecls)-1])
		case "key":
			name := attrValue(elt, "name")
			if name == "" {
				return fmt.Errorf("XSLT: xsl:key missing name attribute (line %d)", elt.Line)
			}
			matchStr := attrValue(elt, "match")
			if matchStr == "" {
				return fmt.Errorf("XSLT: xsl:key missing match attribute (line %d)", elt.Line)
			}
			expandText := cc.expandText
			if et := attrValue(elt, "expand-text"); et != "" {
				expandText = isYes(et)
			}
			children, err := compileChildren(elt, expandText, cc.ss.Namespaces)
			if err != nil {
				return err
			}
			// XTSE1205: the key value comes either from use or from the content.
			use := attrValue(elt, "use")
			if use != "" && len(children) > 0 {
				return fmt.Errorf("XTSE1205: xsl:key must not have both a use attribute and content (line %d)", elt.Line)
			}
			if use == "" && len(children) == 0 {
				return fmt.Errorf("XTSE1205: xsl:key needs a use attribute or content (line %d)", elt.Line)
			}
			pat, err := parseMatchPattern(matchStr, patternNamespaces(elt))
			if err != nil {
				return fmt.Errorf("XSLT: xsl:key match='%s': %w", matchStr, err)
			}
			composite, err := booleanAttr(elt, "xsl:key", "composite", false)
			if err != nil {
				return err
			}
			coll, err := cc.keyCollation(elt)
			if err != nil {
				return err
			}
			expandedName := expandQName(name, elt.Namespaces)
			// All xsl:key declarations with the same name must have the same
			// effective collation and value for the composite attribute.
			for _, existing := range cc.ss.Keys {
				if existing.Name != expandedName {
					continue
				}
				if existing.Collation.URI() != coll.URI() {
					return fmt.Errorf("XTSE1220: xsl:key declarations with name '%s' have different collations (line %d)", name, elt.Line)
				}
				if existing.Composite != composite {
					return fmt.Errorf("XTSE1222: xsl:key declarations with name '%s' have inconsistent composite attribute (line %d)", name, elt.Line)
				}
			}
			cc.ss.Keys = append(cc.ss.Keys, KeyDefinition{
				Name:                expandedName,
				Match:               pat,
				Use:                 use,
				Children:            children,
				Composite:           composite,
				Collation:           coll,
				BackwardsCompatible: effectiveVersion(elt) < 2,
				BaseURI:             staticBaseURI(cc.moduleURI, elt),
				scope:               declarationScope(elt),
			})
		case "mode":
			name := attrValue(elt, "name")
			onNoMatch := attrValue(elt, "on-no-match")
			// Validate warning-on-no-match attribute (XTSE0020).
			if _, err := booleanAttr(elt, "xsl:mode", "warning-on-no-match", true); err != nil {
				return err
			}
			// Determine built-in rule set.
			var builtIn BuiltInRuleSet
			switch onNoMatch {
			case "shallow-copy":
				builtIn = &ShallowCopyRuleSet{}
			default:
				builtIn = &TextOnlyCopyRuleSet{}
			}
			// Get or create the mode.
			if name == "" || name == "#default" || name == "#unnamed" {
				cc.ss.DefaultMode.BuiltInRules = builtIn
			} else {
				if m, ok := cc.ss.Modes[name]; ok {
					m.BuiltInRules = builtIn
				} else {
					m := NewMode(name, builtIn)
					cc.ss.Modes[name] = m
					cc.addAllModeRules(m)
				}
			}
		}
	}

	return nil
}

// processImport handles an xsl:import element. The imported stylesheet gets
// a lower precedence than the importing one.
func (cc *compileContext) processImport(elt *goxml.Element) error {
	href, mod := attrValue(elt, "href"), cc.loaded[elt]

	// Save current state.
	savedModuleURI := cc.moduleURI

	// Imported stylesheet gets the current (lower) precedence.
	savedImportsFrom := cc.importsFrom
	cc.importsFrom = cc.precedence
	cc.moduleURI = mod.uri
	if err := cc.compileStylesheet(mod.doc); err != nil {
		return fmt.Errorf("XSLT: in imported %s: %w", href, err)
	}

	// After import: bump precedence so the importing stylesheet gets a higher
	// one. The imported stylesheet may have raised it with its own imports.
	cc.precedence++
	cc.importsFrom = savedImportsFrom
	cc.moduleURI = savedModuleURI
	return nil
}

// processInclude handles an xsl:include element. The included stylesheet gets
// the same precedence as the including one.
func (cc *compileContext) processInclude(elt *goxml.Element) error {
	href, mod := attrValue(elt, "href"), cc.loaded[elt]

	// Save and restore the module URI; precedence stays the same.
	savedModuleURI := cc.moduleURI
	cc.moduleURI = mod.uri
	if err := cc.compileStylesheet(mod.doc); err != nil {
		return fmt.Errorf("XSLT: in included %s: %w", href, err)
	}
	cc.moduleURI = savedModuleURI
	return nil
}

// FunctionDef holds a compiled xsl:function definition.
type FunctionDef struct {
	Namespace string          // resolved namespace URI
	LocalName string          // function name without prefix
	Params    []TemplateParam // positional parameters
	Body      *TemplateBody   // compiled body
	As        *SequenceType   // optional return type declaration
	Public    bool            // visibility="public" or "final": xsl:evaluate can call it
}

// Stylesheet holds the compiled XSLT stylesheet.
type Stylesheet struct {
	DefaultMode      *Mode
	Modes            map[string]*Mode
	UndeclaredMode   *Mode                        // templates with mode="#all", for modes no template or xsl:mode names
	Output           OutputProperties             // the unnamed output definition
	outputs          map[string]*outputDefinition // by expanded name, "" is the unnamed one
	characterMaps    map[string]*characterMap     // by expanded name
	version1         bool                         // the main module has version="1.0"
	NamedTemplates   map[string]*TemplateBody
	Functions        map[string]*FunctionDef     // key = "namespace localname#arity"
	Keys             []KeyDefinition             // xsl:key declarations
	Namespaces       map[string]string           // prefix → URI from root element
	ResultNamespaces map[string]string           // prefix → URI to propagate to output elements
	GlobalParams     []TemplateParam             // top-level xsl:param declarations
	GlobalVars       []XSLVariable               // top-level xsl:variable declarations
	GlobalDecls      []GlobalDecl                // params and variables in declaration order
	BasePath         string                      // directory of the main module, "" if unknown
	BaseURI          string                      // static base URI of the main module, "" if unknown
	StylesheetDoc    *goxml.XMLDocument          // parsed stylesheet document (for document(''))
	staticParams     map[string]goxpath.Sequence // CompileOptions.StaticParameters
	AttributeSets    map[string]*AttributeSet    // xsl:attribute-set declarations by expanded name
	SpaceRules       []spaceRule                 // xsl:strip-space and xsl:preserve-space in declaration order

	decimalFormats map[string]*goxpath.DecimalFormat // by key, see decimalFormatKey
}

// GlobalDecl represents a top-level parameter or variable in declaration order.
type GlobalDecl struct {
	IsParam bool
	Param   *TemplateParam
	Var     *XSLVariable
	BaseURI string      // static base URI of the declaration
	scope   staticScope // namespaces and default collation of the declaration
	Static  bool        // static="yes": Value has been computed during compilation
	Value   goxpath.Sequence
}

// templateName returns the name attribute of an xsl:template or
// xsl:call-template. The names in the XSLT namespace, like
// xsl:initial-template, have the prefix xsl, whatever prefix elt uses.
func templateName(elt *goxml.Element) string {
	name := attrValue(elt, "name")
	if local, ok := strings.CutPrefix(name, "Q{"+xslNS+"}"); ok {
		return "xsl:" + local
	}
	if prefix, local, ok := strings.Cut(name, ":"); ok && elt.Namespaces[prefix] == xslNS {
		return "xsl:" + local
	}
	return name
}

func (cc *compileContext) compileTemplate(elt *goxml.Element) error {
	matchAttr := attrValue(elt, "match")
	nameAttr := templateName(elt)
	if strings.HasPrefix(nameAttr, "xsl:") && nameAttr != "xsl:initial-template" {
		return fmt.Errorf("XTSE0080: the name of xsl:template name='%s' is in the XSLT namespace (line %d)", nameAttr, elt.Line)
	}
	modeAttr := attrValue(elt, "mode")

	if matchAttr == "" && nameAttr == "" {
		return fmt.Errorf("XSLT: xsl:template has neither match nor name attribute (line %d)", elt.Line)
	}

	body, err := compileTemplateBody(elt, cc.expandText, cc.ss.Namespaces)
	if err != nil {
		return err
	}
	body.Name = nameAttr
	body.label = "name='" + nameAttr + "'"
	if nameAttr == "" {
		body.label = "match='" + matchAttr + "'"
	}
	body.importsFrom = cc.importsFrom
	body.BaseURI = staticBaseURI(cc.moduleURI, elt)
	body.scope = declarationScope(elt)

	// Parse optional as attribute for return type checking.
	if asStr := attrValue(elt, "as"); asStr != "" {
		asType, asErr := parseSequenceType(asStr, patternNamespaces(elt))
		if asErr != nil {
			return fmt.Errorf("XSLT: xsl:template name='%s' as='%s': %w", nameAttr, asStr, asErr)
		}
		body.As = asType
	}

	// Register named template (higher precedence wins).
	if nameAttr != "" {
		cc.ss.NamedTemplates[nameAttr] = body
	}

	if matchAttr != "" {
		pattern, err := parseMatchPattern(matchAttr, patternNamespaces(elt))
		if err != nil {
			return fmt.Errorf("XSLT: error parsing match='%s': %w", matchAttr, err)
		}

		priority := pattern.DefaultPriority()
		p := attrValue(elt, "priority")
		if p != "" {
			if _, err := fmt.Sscanf(p, "%f", &priority); err != nil {
				return fmt.Errorf("XSLT: invalid priority '%s'", p)
			}
		}
		rule := allModeRule{pattern, body, cc.precedence, priority, p != "", cc.seq}

		// Multi-mode: mode="a b #default" registers the template in all listed modes.
		modeNames := []string{""}
		if modeAttr != "" {
			modeNames = strings.Fields(modeAttr)
		}

		addToMode := func(mode *Mode) { addTemplateRule(mode, rule) }

		for _, mn := range modeNames {
			if mn == "#all" {
				// Register in default mode and all named modes.
				// Also remember for later so new modes get it too.
				addToMode(cc.ss.DefaultMode)
				for _, m := range cc.ss.Modes {
					addToMode(m)
				}
				cc.allModeRules = append(cc.allModeRules, rule)
				continue
			}
			if mn == "" || mn == "#default" || mn == "#unnamed" {
				addToMode(cc.ss.DefaultMode)
			} else {
				mode, ok := cc.ss.Modes[mn]
				if !ok {
					mode = NewMode(mn, &TextOnlyCopyRuleSet{})
					cc.ss.Modes[mn] = mode
					cc.addAllModeRules(mode)
				}
				addToMode(mode)
			}
		}
		cc.seq++
	}

	return nil
}

// compileChildren compiles the children of an XSLT element into instructions.
// expandText controls whether text nodes are parsed as Text Value Templates.
func compileChildren(parent *goxml.Element, expandText bool, namespaces ...map[string]string) ([]Instruction, error) {
	var ns map[string]string
	if len(namespaces) > 0 {
		ns = namespaces[0]
	}
	var instructions []Instruction

	for _, child := range parent.Children() {
		switch n := child.(type) {
		case goxml.CharData:
			text := n.Contents
			// Skip whitespace-only text nodes between XSLT instructions.
			if strings.TrimSpace(text) == "" {
				continue
			}
			lt := &LiteralText{Text: text}
			if expandText {
				avt, err := parseAVT(text)
				if err != nil {
					return nil, fmt.Errorf("XSLT: error in text value template: %w", err)
				}
				lt.TVT = &avt
			}
			instructions = append(instructions, lt)

		case *goxml.Element:
			childNS := n.Namespaces[n.Prefix]
			if childNS == xslNS {
				instr, err := compileXSLInstruction(n, expandText, ns)
				if err != nil {
					return nil, err
				}
				if instr != nil {
					instructions = append(instructions, wrapStaticContext(n, instr))
				}
			} else {
				// Literal result element or extension element.
				instr, err := compileResultElement(n, expandText, ns)
				if err != nil {
					return nil, err
				}
				instructions = append(instructions, wrapStaticContext(n, instr))
			}
		}
	}

	return wrapConditionalContent(instructions, parent)
}

func compileXSLInstruction(elt *goxml.Element, expandText bool, namespaces map[string]string) (Instruction, error) {
	// Any XSL element can override expand-text for its subtree.
	if et := attrValue(elt, "expand-text"); et != "" {
		expandText = isYes(et)
	}
	switch elt.Name {
	case "apply-templates":
		sel := attrValue(elt, "select")
		mode := attrValue(elt, "mode")
		sorts, err := extractSorts(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		withParams, err := compileWithParams(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLApplyTemplates{Select: sel, Mode: mode, Sorts: sorts, WithParams: withParams}, nil

	case "next-match", "apply-imports":
		withParams, err := compileWithParams(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		if elt.Name == "next-match" {
			return &XSLNextMatch{WithParams: withParams}, nil
		}
		return &XSLApplyImports{WithParams: withParams}, nil

	case "value-of":
		sel := attrValue(elt, "select")
		var children []Instruction
		if sel == "" {
			var err error
			children, err = compileChildren(elt, expandText, namespaces)
			if err != nil {
				return nil, err
			}
		}
		var sep *string
		for _, attr := range elt.Attributes() {
			if attr.Name == "separator" && attr.Namespace == "" {
				v := attr.Value
				sep = &v
				break
			}
		}
		return &XSLValueOf{Select: sel, Children: children, Separator: sep}, nil

	case "for-each":
		sel := attrValue(elt, "select")
		if sel == "" {
			return nil, fmt.Errorf("XSLT: xsl:for-each missing select attribute (line %d)", elt.Line)
		}
		sorts, err := extractSorts(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLForEach{Select: sel, Sorts: sorts, Children: children}, nil

	case "iterate":
		sel := attrValue(elt, "select")
		if sel == "" {
			return nil, fmt.Errorf("XSLT: xsl:iterate missing select attribute (line %d)", elt.Line)
		}
		return compileIterate(elt, sel, expandText, namespaces)

	case "next-iteration":
		return compileNextIteration(elt, expandText, namespaces)

	case "break":
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLBreak{Children: children}, nil

	case "if":
		test := attrValue(elt, "test")
		if test == "" {
			return nil, fmt.Errorf("XSLT: xsl:if missing test attribute (line %d)", elt.Line)
		}
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLIf{Test: test, Children: children}, nil

	case "text":
		// xsl:text can have its own expand-text attribute
		localExpand := expandText
		if et := attrValue(elt, "expand-text"); et != "" {
			localExpand = isYes(et)
		}
		var sb strings.Builder
		for _, child := range elt.Children() {
			if cd, ok := child.(goxml.CharData); ok {
				sb.WriteString(cd.Contents)
			}
		}
		text := sb.String()
		xslText := &XSLText{Text: text}
		if localExpand {
			avt, err := parseAVT(text)
			if err != nil {
				return nil, fmt.Errorf("XSLT: error in xsl:text value template: %w", err)
			}
			xslText.TVT = &avt
		}
		return xslText, nil

	case "copy-of":
		sel := attrValue(elt, "select")
		if sel == "" {
			return nil, fmt.Errorf("XSLT: xsl:copy-of missing select attribute (line %d)", elt.Line)
		}
		// inherit-namespaces is validated but not yet honoured.
		if _, err := booleanAttr(elt, "xsl:copy-of", "inherit-namespaces", true); err != nil {
			return nil, err
		}
		return &XSLCopyOf{Select: sel}, nil

	case "choose":
		return compileChoose(elt, expandText, namespaces)

	case "variable", "param":
		return compileVariable(elt, expandText)

	case "copy":
		// inherit-namespaces is validated but not yet honoured.
		if _, err := booleanAttr(elt, "xsl:copy", "inherit-namespaces", true); err != nil {
			return nil, err
		}
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLCopy{
			UseAttributeSets: parseAttributeSetNames(attrValue(elt, "use-attribute-sets"), elt.Namespaces),
			Children:         children,
		}, nil

	case "attribute":
		return compileAttribute(elt, expandText, namespaces)

	case "call-template":
		return compileCallTemplate(elt, expandText, namespaces)

	case "sequence":
		sel := attrValue(elt, "select")
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		if !hasAttr(elt, "select") {
			return &XSLSequenceConstructor{Children: children}, nil
		}
		if len(children) > 0 {
			return nil, fmt.Errorf("XTSE3185: xsl:sequence must not have both a select attribute and content (line %d)", elt.Line)
		}
		if strings.TrimSpace(sel) == "" {
			return nil, fmt.Errorf("XPST0003: the select attribute of xsl:sequence is empty (line %d)", elt.Line)
		}
		return &XSLSequence{Select: sel}, nil

	case "evaluate":
		return compileEvaluate(elt, expandText, namespaces)

	case "element":
		return compileElement(elt, expandText, namespaces)

	case "comment":
		return compileComment(elt, expandText, namespaces)

	case "processing-instruction":
		return compileProcessingInstruction(elt, expandText, namespaces)

	case "message":
		return compileMessage(elt, expandText, namespaces)

	case "number":
		return compileNumber(elt, namespaces)

	case "map":
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLMap{Children: children}, nil

	case "map-entry":
		key := attrValue(elt, "key")
		if key == "" {
			return nil, fmt.Errorf("XSLT: xsl:map-entry missing key attribute (line %d)", elt.Line)
		}
		sel := attrValue(elt, "select")
		var children []Instruction
		if sel == "" {
			var err error
			children, err = compileChildren(elt, expandText, namespaces)
			if err != nil {
				return nil, err
			}
		}
		return &XSLMapEntry{Key: key, Select: sel, Children: children}, nil

	case "for-each-group":
		sel := attrValue(elt, "select")
		if sel == "" {
			return nil, fmt.Errorf("XSLT: xsl:for-each-group missing select attribute (line %d)", elt.Line)
		}
		groupBy := attrValue(elt, "group-by")
		groupAdjacent := attrValue(elt, "group-adjacent")
		groupStartingWith := attrValue(elt, "group-starting-with")
		groupEndingWith := attrValue(elt, "group-ending-with")
		count := 0
		for _, v := range []string{groupBy, groupAdjacent, groupStartingWith, groupEndingWith} {
			if v != "" {
				count++
			}
		}
		if count != 1 {
			return nil, fmt.Errorf("XTSE1080: xsl:for-each-group must have exactly one of the attributes group-by, group-adjacent, group-starting-with and group-ending-with (line %d)", elt.Line)
		}
		composite, err := booleanAttr(elt, "xsl:for-each-group", "composite", false)
		if err != nil {
			return nil, err
		}
		if groupBy == "" && groupAdjacent == "" {
			for _, attr := range elt.Attributes() {
				if attr.Namespace == "" && (attr.Name == "collation" || attr.Name == "composite") {
					return nil, fmt.Errorf("XTSE1090: xsl:for-each-group must not have a %s attribute without group-by or group-adjacent (line %d)", attr.Name, elt.Line)
				}
			}
		}
		var collation AVT
		if v := attrValue(elt, "collation"); v != "" {
			if collation, err = parseAVT(v); err != nil {
				return nil, err
			}
		}
		var groupStartingPat, groupEndingPat Pattern
		if groupStartingWith != "" {
			var patErr error
			groupStartingPat, patErr = parseMatchPattern(groupStartingWith, patternNamespaces(elt))
			if patErr != nil {
				return nil, fmt.Errorf("XSLT: xsl:for-each-group group-starting-with (line %d): %w", elt.Line, patErr)
			}
		}
		if groupEndingWith != "" {
			var patErr error
			groupEndingPat, patErr = parseMatchPattern(groupEndingWith, patternNamespaces(elt))
			if patErr != nil {
				return nil, fmt.Errorf("XSLT: xsl:for-each-group group-ending-with (line %d): %w", elt.Line, patErr)
			}
		}
		sorts, err := extractSorts(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLForEachGroup{Select: sel, GroupBy: groupBy, GroupAdjacent: groupAdjacent, GroupStartingPat: groupStartingPat, GroupEndingPat: groupEndingPat, Composite: composite, Collation: collation, Sorts: sorts, Children: children}, nil

	case "result-document":
		return compileResultDocument(elt, expandText, namespaces)

	case "source-document":
		return compileSourceDocument(elt, expandText, namespaces)

	case "analyze-string":
		return compileAnalyzeString(elt, expandText, namespaces)

	case "matching-substring", "non-matching-substring":
		// Handled by the parent (analyze-string).
		return nil, nil

	case "perform-sort":
		sel := attrValue(elt, "select")
		sorts, err := extractSorts(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		var children []Instruction
		if sel == "" {
			// Validate: xsl:sort elements must come before other children (XTSE0010).
			seenNonSort := false
			for _, child := range elt.Children() {
				childElt, ok := child.(*goxml.Element)
				if !ok {
					continue
				}
				childNS := childElt.Namespaces[childElt.Prefix]
				if childNS == xslNS && childElt.Name == "sort" {
					if seenNonSort {
						return nil, fmt.Errorf("XTSE0010: xsl:sort elements must come before other children in xsl:perform-sort (line %d)", childElt.Line)
					}
				} else {
					seenNonSort = true
				}
			}
			children, err = compileChildren(elt, expandText, namespaces)
			if err != nil {
				return nil, err
			}
		}
		return &XSLPerformSort{Select: sel, Sorts: sorts, Children: children}, nil

	case "sort":
		// xsl:sort is handled by the parent (for-each / apply-templates / perform-sort).
		return nil, nil

	case "with-param":
		// xsl:with-param is handled by the parent (call-template).
		return nil, nil

	case "try":
		return compileTry(elt, expandText, namespaces)

	case "catch":
		// Handled by the parent (try).
		return nil, nil

	case "fork":
		// xsl:fork executes children sequentially (non-streaming).
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLSequenceConstructor{Children: children}, nil

	case "where-populated":
		// Execute children; if the result is empty, discard it.
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLWherePopulated{Children: children}, nil

	case "on-empty", "on-non-empty":
		// Evaluated by the enclosing XSLConditionalContent, see compileChildren.
		sel := attrValue(elt, "select")
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		if sel != "" && len(children) > 0 {
			return nil, fmt.Errorf("XTSE3185: xsl:%s must not have both a select attribute and content (line %d)", elt.Name, elt.Line)
		}
		scope := ownScope(elt)
		if elt.Name == "on-empty" {
			return &XSLOnEmpty{Select: sel, Children: children, scope: scope}, nil
		}
		return &XSLOnNonEmpty{Select: sel, Children: children, scope: scope}, nil

	case "fallback":
		// xsl:fallback in a supported instruction is ignored. The fallback of
		// an unknown instruction is compiled in the default case below.
		return nil, nil

	case "namespace":
		return compileNamespace(elt, expandText, namespaces)

	case "context-item":
		// Declaration, not executable. Metadata for template validation.
		return nil, nil

	case "document":
		// xsl:document creates a document node.
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		return &XSLDocument{Children: children}, nil

	default:
		// Forwards-compatible mode: compile xsl:fallback children if present.
		var fallbackChildren []Instruction
		for _, child := range elt.Children() {
			childElt, ok := child.(*goxml.Element)
			if !ok {
				continue
			}
			if childElt.Name == "fallback" && childElt.Namespaces[childElt.Prefix] == xslNS {
				children, err := compileChildren(childElt, expandText, namespaces)
				if err != nil {
					return nil, err
				}
				fallbackChildren = append(fallbackChildren, inOwnScope(childElt, children)...)
			}
		}
		if len(fallbackChildren) > 0 {
			return &XSLSequenceConstructor{Children: fallbackChildren}, nil
		}
		return nil, fmt.Errorf("XSLT: unsupported instruction xsl:%s (line %d)", elt.Name, elt.Line)
	}
}

func compileChoose(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLChoose, error) {
	choose := &XSLChoose{}
	for _, child := range elt.Children() {
		childElt, ok := child.(*goxml.Element)
		if !ok {
			continue
		}
		childNS := childElt.Namespaces[childElt.Prefix]
		if childNS != xslNS {
			continue
		}
		switch childElt.Name {
		case "when":
			test := attrValue(childElt, "test")
			if test == "" {
				return nil, fmt.Errorf("XSLT: xsl:when missing test attribute (line %d)", childElt.Line)
			}
			children, err := compileChildren(childElt, expandText, namespaces)
			if err != nil {
				return nil, err
			}
			choose.When = append(choose.When, XSLWhen{Test: test, Children: children, scope: ownScope(childElt)})
		case "otherwise":
			children, err := compileChildren(childElt, expandText, namespaces)
			if err != nil {
				return nil, err
			}
			choose.Otherwise = inOwnScope(childElt, children)
		}
	}
	if len(choose.When) == 0 {
		return nil, fmt.Errorf("XSLT: xsl:choose must have at least one xsl:when (line %d)", elt.Line)
	}
	return choose, nil
}

func compileVariable(elt *goxml.Element, expandTexts ...bool) (*XSLVariable, error) {
	et := false
	if len(expandTexts) > 0 {
		et = expandTexts[0]
	}
	name := attrValue(elt, "name")
	if name == "" {
		return nil, fmt.Errorf("XSLT: xsl:variable missing name attribute (line %d)", elt.Line)
	}
	sel := attrValue(elt, "select")
	var children []Instruction
	if sel == "" {
		var err error
		children, err = compileChildren(elt, et)
		if err != nil {
			return nil, err
		}
	}
	var asType *SequenceType
	if asStr := attrValue(elt, "as"); asStr != "" {
		var err error
		asType, err = parseSequenceType(asStr, patternNamespaces(elt))
		if err != nil {
			return nil, fmt.Errorf("XSLT: xsl:variable name='%s' as='%s': %w", name, asStr, err)
		}
	}
	return &XSLVariable{Name: name, Select: sel, Children: children, As: asType}, nil
}

func compileLiteralElement(elt *goxml.Element, expandText bool, namespaces ...map[string]string) (*LiteralElement, error) {
	var ns map[string]string
	if len(namespaces) > 0 {
		ns = namespaces[0]
	}

	// Check for xsl:expand-text attribute on literal elements
	for _, attr := range elt.Attributes() {
		if attr.Name == "expand-text" && attr.Namespace == xslNS {
			expandText = isYes(attr.Value)
			break
		}
	}

	var attrs []LiteralAttribute
	var useAttributeSets []string
	for _, attr := range elt.Attributes() {
		if attr.Name == "use-attribute-sets" && attr.Namespace == xslNS {
			useAttributeSets = parseAttributeSetNames(attr.Value, elt.Namespaces)
			continue
		}
		// Skip xmlns declarations and xsl:expand-text.
		if attr.Name == "xmlns" || strings.HasPrefix(attr.Name, "xmlns:") {
			continue
		}
		if attr.Name == "expand-text" && attr.Namespace == xslNS {
			continue
		}
		// Skip all other xsl: namespace attributes on literal result elements
		// (e.g. xsl:xpath-default-namespace, xsl:exclude-result-prefixes, xsl:use-attribute-sets).
		if attr.Namespace == xslNS {
			continue
		}
		avt, err := parseAVT(attr.Value)
		if err != nil {
			return nil, fmt.Errorf("XSLT: error parsing AVT in attribute %s: %w", attr.Name, err)
		}
		attrName := attr.Name
		if attr.Prefix != "" {
			attrName = attr.Prefix + ":" + attr.Name
		}
		attrs = append(attrs, LiteralAttribute{Name: attrName, Namespace: attr.Namespace, Value: avt})
	}

	children, err := compileChildren(elt, expandText, ns)
	if err != nil {
		return nil, err
	}

	return &LiteralElement{
		Name:             elt.Name,
		Namespace:        elt.Namespaces[elt.Prefix],
		Prefix:           elt.Prefix,
		Attributes:       attrs,
		UseAttributeSets: useAttributeSets,
		Children:         children,
	}, nil
}

// compileTemplateBody separates leading xsl:param elements from
// instructions and returns a TemplateBody.
func compileTemplateBody(elt *goxml.Element, expandText bool, namespaces ...map[string]string) (*TemplateBody, error) {
	var ns map[string]string
	if len(namespaces) > 0 {
		ns = namespaces[0]
	}

	// xsl:template can have its own expand-text attribute
	if et := attrValue(elt, "expand-text"); et != "" {
		expandText = isYes(et)
	}

	var params []TemplateParam
	var instructions []Instruction

	pastParams := false
	for _, child := range elt.Children() {
		switch n := child.(type) {
		case goxml.CharData:
			text := n.Contents
			if strings.TrimSpace(text) == "" {
				continue
			}
			pastParams = true
			lt := &LiteralText{Text: text}
			if expandText {
				avt, err := parseAVT(text)
				if err != nil {
					return nil, fmt.Errorf("XSLT: error in text value template: %w", err)
				}
				lt.TVT = &avt
			}
			instructions = append(instructions, lt)
		case *goxml.Element:
			childNS := n.Namespaces[n.Prefix]
			if childNS == xslNS && n.Name == "param" && !pastParams {
				p, err := compileParam(n, expandText, ns)
				if err != nil {
					return nil, err
				}
				params = append(params, p)
			} else {
				pastParams = true
				if childNS == xslNS {
					instr, err := compileXSLInstruction(n, expandText, ns)
					if err != nil {
						return nil, err
					}
					if instr != nil {
						instructions = append(instructions, wrapStaticContext(n, instr))
					}
				} else {
					instr, err := compileResultElement(n, expandText, ns)
					if err != nil {
						return nil, err
					}
					instructions = append(instructions, wrapStaticContext(n, instr))
				}
			}
		}
	}

	instructions, err := wrapConditionalContent(instructions, elt)
	if err != nil {
		return nil, err
	}
	return &TemplateBody{
		Params:       params,
		Instructions: instructions,
	}, nil
}

// compileAttribute compiles an xsl:attribute element.
func compileAttribute(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLAttribute, error) {
	nameStr := attrValue(elt, "name")
	if nameStr == "" {
		return nil, fmt.Errorf("XSLT: xsl:attribute missing name attribute (line %d)", elt.Line)
	}
	nameAVT, err := parseAVT(nameStr)
	if err != nil {
		return nil, fmt.Errorf("XSLT: error parsing name AVT in xsl:attribute: %w", err)
	}

	var nsAVT AVT
	for _, attr := range elt.Attributes() {
		if attr.Name != "namespace" || attr.Namespace != "" {
			continue
		}
		if nsAVT, err = parseAVT(attr.Value); err != nil {
			return nil, fmt.Errorf("XSLT: error parsing namespace AVT in xsl:attribute: %w", err)
		}
		if len(nsAVT.Parts) == 0 {
			// namespace="" is not the same as no namespace attribute.
			nsAVT.Parts = []AVTPart{{}}
		}
	}

	sel := attrValue(elt, "select")
	var children []Instruction
	if sel == "" {
		children, err = compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
	}
	var sepAVT *AVT
	for _, attr := range elt.Attributes() {
		if attr.Name == "separator" && attr.Namespace == "" {
			avt, err := parseAVT(attr.Value)
			if err != nil {
				return nil, fmt.Errorf("XSLT: error parsing separator AVT in xsl:attribute: %w", err)
			}
			sepAVT = &avt
			break
		}
	}
	return &XSLAttribute{Name: nameAVT, Namespace: nsAVT, Select: sel, Children: children, Separator: sepAVT, namespaces: elt.Namespaces}, nil
}

// compileParam compiles an xsl:param element.
func compileParam(elt *goxml.Element, expandText bool, namespaces map[string]string) (TemplateParam, error) {
	p := TemplateParam{Name: attrValue(elt, "name"), Select: attrValue(elt, "select"), scope: ownScope(elt)}
	if p.Name == "" {
		return p, fmt.Errorf("XSLT: xsl:param missing name attribute (line %d)", elt.Line)
	}
	var err error
	if p.Tunnel, err = tunnelName(elt); err != nil {
		return p, err
	}
	if p.Required, err = booleanAttr(elt, "xsl:param", "required", false); err != nil {
		return p, err
	}
	if p.Select == "" {
		if p.Children, err = compileChildren(elt, expandText, namespaces); err != nil {
			return p, err
		}
	}
	if as := attrValue(elt, "as"); as != "" {
		if p.As, err = parseSequenceType(as, patternNamespaces(elt)); err != nil {
			return p, fmt.Errorf("XSLT: xsl:param name='%s' as='%s': %w", p.Name, as, err)
		}
	}
	if p.Required && (p.Select != "" || len(p.Children) > 0) {
		return p, fmt.Errorf("XTSE0010: required parameter $%s must not have a default value (line %d)", p.Name, elt.Line)
	}
	return p, nil
}

// compileWithParams compiles the xsl:with-param children of elt.
func compileWithParams(elt *goxml.Element, expandText bool, namespaces map[string]string) ([]XSLWithParam, error) {
	var withParams []XSLWithParam
	for _, child := range elt.Children() {
		childElt, ok := child.(*goxml.Element)
		if !ok || childElt.Namespaces[childElt.Prefix] != xslNS || childElt.Name != "with-param" {
			continue
		}
		wp := XSLWithParam{Name: attrValue(childElt, "name"), Select: attrValue(childElt, "select"), scope: ownScope(childElt)}
		if wp.Name == "" {
			return nil, fmt.Errorf("XSLT: xsl:with-param missing name attribute (line %d)", childElt.Line)
		}
		var err error
		if wp.Tunnel, err = tunnelName(childElt); err != nil {
			return nil, err
		}
		if wp.Select == "" {
			if wp.Children, err = compileChildren(childElt, expandText, namespaces); err != nil {
				return nil, err
			}
		}
		if as := attrValue(childElt, "as"); as != "" {
			if wp.As, err = parseSequenceType(as, patternNamespaces(childElt)); err != nil {
				return nil, fmt.Errorf("XSLT: xsl:with-param name='%s' as='%s': %w", wp.Name, as, err)
			}
		}
		withParams = append(withParams, wp)
	}
	return withParams, nil
}

// compileCallTemplate compiles an xsl:call-template element.
func compileCallTemplate(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLCallTemplate, error) {
	name := templateName(elt)
	if name == "" {
		return nil, fmt.Errorf("XSLT: xsl:call-template missing name attribute (line %d)", elt.Line)
	}

	withParams, err := compileWithParams(elt, expandText, namespaces)
	if err != nil {
		return nil, err
	}

	return &XSLCallTemplate{Name: name, WithParams: withParams}, nil
}

// compileIterate compiles an xsl:iterate element.
func compileIterate(elt *goxml.Element, sel string, expandText bool, namespaces map[string]string) (*XSLIterate, error) {
	var params []TemplateParam
	var onCompletion []Instruction
	var bodyChildren []Instruction

	pastParams := false
	for _, child := range elt.Children() {
		switch n := child.(type) {
		case goxml.CharData:
			trimmed := strings.TrimSpace(n.Contents)
			if trimmed == "" {
				continue
			}
			pastParams = true
			lt := &LiteralText{Text: n.Contents}
			if expandText {
				avt, err := parseAVT(n.Contents)
				if err != nil {
					return nil, fmt.Errorf("XSLT: error in text value template: %w", err)
				}
				lt.TVT = &avt
			}
			bodyChildren = append(bodyChildren, lt)
		case *goxml.Element:
			childNS := n.Namespaces[n.Prefix]
			if childNS == xslNS && n.Name == "param" && !pastParams {
				p, err := compileParam(n, expandText, namespaces)
				if err != nil {
					return nil, err
				}
				params = append(params, p)
			} else if childNS == xslNS && n.Name == "on-completion" {
				pastParams = true
				if sel := attrValue(n, "select"); sel != "" {
					onCompletion = []Instruction{&XSLSequence{Select: sel}}
				} else {
					var err error
					onCompletion, err = compileChildren(n, expandText, namespaces)
					if err != nil {
						return nil, err
					}
				}
				onCompletion = inOwnScope(n, onCompletion)
			} else if childNS == xslNS && n.Name == "fallback" {
				// xsl:fallback is ignored when the processor supports the instruction.
				pastParams = true
			} else {
				pastParams = true
				if childNS == xslNS {
					instr, err := compileXSLInstruction(n, expandText, namespaces)
					if err != nil {
						return nil, err
					}
					if instr != nil {
						bodyChildren = append(bodyChildren, wrapStaticContext(n, instr))
					}
				} else {
					instr, err := compileResultElement(n, expandText, namespaces)
					if err != nil {
						return nil, err
					}
					bodyChildren = append(bodyChildren, wrapStaticContext(n, instr))
				}
			}
		}
	}

	bodyChildren, err := wrapConditionalContent(bodyChildren, elt)
	if err != nil {
		return nil, err
	}
	if err := rejectTunnelParams(params, "xsl:iterate"); err != nil {
		return nil, err
	}
	return &XSLIterate{Select: sel, Params: params, Children: bodyChildren, OnCompletion: onCompletion}, nil
}

// compileNextIteration compiles an xsl:next-iteration element.
func compileNextIteration(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLNextIteration, error) {
	withParams, err := compileWithParams(elt, expandText, namespaces)
	if err != nil {
		return nil, err
	}
	return &XSLNextIteration{WithParams: withParams}, nil
}

func (cc *compileContext) compileFunction(elt *goxml.Element) error {
	name := attrValue(elt, "name")
	if name == "" {
		return fmt.Errorf("XSLT: xsl:function missing name attribute (line %d)", elt.Line)
	}

	// Parse function name: either Q{uri}local (EQName) or prefix:local (QName).
	var ns, localName string
	if strings.HasPrefix(name, "Q{") {
		closeBrace := strings.Index(name, "}")
		if closeBrace < 0 {
			return fmt.Errorf("XSLT: xsl:function name '%s': malformed EQName (line %d)", name, elt.Line)
		}
		ns = name[2:closeBrace]
		localName = name[closeBrace+1:]
	} else if before, after, ok := strings.Cut(name, ":"); ok {
		prefix := before
		localName = after
		var ok bool
		ns, ok = elt.Namespaces[prefix]
		if !ok {
			ns, ok = cc.ss.Namespaces[prefix]
		}
		if !ok {
			return fmt.Errorf("XSLT: xsl:function name '%s': cannot resolve prefix '%s' (line %d)", name, prefix, elt.Line)
		}
	} else {
		return fmt.Errorf("XSLT: xsl:function name '%s' must be in a namespace (line %d)", name, elt.Line)
	}

	var asType *SequenceType
	if asStr := attrValue(elt, "as"); asStr != "" {
		var parseErr error
		asType, parseErr = parseSequenceType(asStr, patternNamespaces(elt))
		if parseErr != nil {
			return fmt.Errorf("XSLT: xsl:function name='%s' as='%s': %w", name, asStr, parseErr)
		}
	}

	body, err := compileTemplateBody(elt, cc.expandText, cc.ss.Namespaces)
	if err != nil {
		return err
	}
	body.BaseURI = staticBaseURI(cc.moduleURI, elt)
	body.scope = declarationScope(elt)

	if err := rejectTunnelParams(body.Params, "function "+name); err != nil {
		return err
	}

	public := false
	switch v := strings.TrimSpace(attrValue(elt, "visibility")); v {
	case "public", "final":
		public = true
	case "", "private", "abstract":
	default:
		return fmt.Errorf("XTSE0020: xsl:function visibility='%s' is not public, private, final or abstract (line %d)", v, elt.Line)
	}

	// Functions with different numbers of parameters are different functions.
	cc.ss.Functions[fmt.Sprintf("%s %s#%d", ns, localName, len(body.Params))] = &FunctionDef{
		Namespace: ns,
		LocalName: localName,
		Params:    body.Params,
		Body:      body,
		As:        asType,
		Public:    public,
	}
	return nil
}

// parseAVT parses an Attribute Value Template string into an AVT.
// For example: "Hello {name}, welcome to {city}!" → parts with mixed text/expr.
func parseAVT(s string) (AVT, error) {
	var parts []AVTPart
	i := 0
	for i < len(s) {
		switch s[i] {
		case '{':
			if i+1 < len(s) && s[i+1] == '{' {
				// Escaped {{ → literal {
				parts = appendTextPart(parts, "{")
				i += 2
			} else {
				// Find matching }
				depth := 0
				inString := false
				stringChar := byte(0)
				inComment := 0 // nesting depth of XPath comments (: :)
				empty := true  // only whitespace and comments so far
				j := i + 1
				for j < len(s) {
					ch := s[j]
					if inString {
						if ch == stringChar {
							inString = false
						}
					} else if inComment > 0 {
						if ch == ':' && j+1 < len(s) && s[j+1] == ')' {
							inComment--
							j++
						} else if ch == '(' && j+1 < len(s) && s[j+1] == ':' {
							inComment++
							j++
						}
					} else {
						if ch == '(' && j+1 < len(s) && s[j+1] == ':' {
							inComment++
							j += 2
							continue
						}
						if ch != '}' && !strings.ContainsRune(" \t\r\n", rune(ch)) {
							empty = false
						}
						switch ch {
						case '\'', '"':
							inString = true
							stringChar = ch
						case '(':
							depth++
						case ')':
							if depth > 0 {
								depth--
							}
						case '{':
							depth++
						case '}':
							if depth == 0 {
								goto found
							}
							depth--
						}
					}
					j++
				}
				return AVT{}, fmt.Errorf("unterminated '{' in AVT: %s", s)
			found:
				expr := strings.TrimSpace(s[i+1 : j])
				// The expression may be omitted (XSLT 3.0, 5.6.1), XPath does
				// not allow empty expressions.
				if !empty {
					parts = append(parts, AVTPart{Expr: expr})
				}
				i = j + 1
			}
		case '}':
			if i+1 < len(s) && s[i+1] == '}' {
				// Escaped }} → literal }
				parts = appendTextPart(parts, "}")
				i += 2
			} else {
				return AVT{}, fmt.Errorf("unmatched '}' in AVT: %s", s)
			}
		default:
			// Collect static text
			j := i + 1
			for j < len(s) && s[j] != '{' && s[j] != '}' {
				j++
			}
			parts = appendTextPart(parts, s[i:j])
			i = j
		}
	}

	// Optimize: if no parts, return a single empty text part.
	if len(parts) == 0 {
		parts = []AVTPart{{Text: ""}}
	}
	return AVT{Parts: parts}, nil
}

// appendTextPart appends text to the last text part or creates a new one.
func appendTextPart(parts []AVTPart, text string) []AVTPart {
	if len(parts) > 0 && parts[len(parts)-1].Expr == "" {
		parts[len(parts)-1].Text += text
		return parts
	}
	return append(parts, AVTPart{Text: text})
}

// extractSorts extracts xsl:sort children from the element and returns SortKeys.
// The xsl:sort children are consumed and will be skipped by compileChildren.
func extractSorts(elt *goxml.Element, expandText bool, namespaces map[string]string) ([]SortKey, error) {
	var sorts []SortKey
	for _, child := range elt.Children() {
		childElt, ok := child.(*goxml.Element)
		if !ok {
			continue
		}
		childNS := childElt.Namespaces[childElt.Prefix]
		if childNS != xslNS || childElt.Name != "sort" {
			continue
		}
		sortExpandText := expandText
		if et := attrValue(childElt, "expand-text"); et != "" {
			sortExpandText = isYes(et)
		}
		children, err := compileChildren(childElt, sortExpandText, namespaces)
		if err != nil {
			return nil, err
		}
		sel := attrValue(childElt, "select")
		if sel != "" && len(children) > 0 {
			return nil, fmt.Errorf("XTSE1015: xsl:sort must not have both a select attribute and content (line %d)", childElt.Line)
		}
		if sel == "" && len(children) == 0 {
			sel = "."
		}
		orderStr := attrValue(childElt, "order")
		if orderStr == "" {
			orderStr = "ascending"
		}
		orderAVT, err := parseAVT(orderStr)
		if err != nil {
			return nil, err
		}
		dataTypeStr := attrValue(childElt, "data-type")
		dataTypeExplicit := dataTypeStr != ""
		if dataTypeStr == "" {
			dataTypeStr = "text"
		}
		dataTypeAVT, err := parseAVT(dataTypeStr)
		if err != nil {
			return nil, err
		}
		lang := attrValue(childElt, "lang")
		caseOrderStr := attrValue(childElt, "case-order")
		var caseOrderAVT AVT
		if caseOrderStr != "" {
			caseOrderAVT, err = parseAVT(caseOrderStr)
			if err != nil {
				return nil, err
			}
		}
		stable := attrValue(childElt, "stable")
		collation := attrValue(childElt, "collation")
		sorts = append(sorts, SortKey{
			Select: sel, Children: children, Order: orderAVT, DataType: dataTypeAVT,
			DataTypeExplicit: dataTypeExplicit,
			Lang:             lang, CaseOrder: caseOrderAVT, Stable: stable, Collation: collation,
			scope: ownScope(childElt),
		})
	}
	return sorts, nil
}

// --------------------------------------------------------------------------
// Match pattern parser (MVP: handles /, name, name/name, *, text(), node(),
// comment(), a|b, and simple patterns with //)
// --------------------------------------------------------------------------

func parseMatchPattern(s string, namespaces map[string]string) (Pattern, error) {
	s = strings.TrimSpace(s)

	// Union pattern: "a | b" or "a union b" (predicate-aware split)
	if parts := splitTopLevelOn(s, '|'); len(parts) > 1 {
		var patterns []Pattern
		for _, p := range parts {
			pat, err := parseMatchPattern(p, namespaces)
			if err != nil {
				return nil, err
			}
			patterns = append(patterns, pat)
		}
		return &UnionPattern{Patterns: patterns}, nil
	}
	// "union" keyword as synonym for "|"
	if parts := splitTopLevelKeyword(s, "union"); len(parts) > 1 {
		var patterns []Pattern
		for _, p := range parts {
			pat, err := parseMatchPattern(p, namespaces)
			if err != nil {
				return nil, err
			}
			patterns = append(patterns, pat)
		}
		return &UnionPattern{Patterns: patterns}, nil
	}

	// "except" and "intersect" patterns (XSLT 3.0): delegate to XPath-based matching.
	if parts := splitTopLevelKeyword(s, "except"); len(parts) > 1 {
		return newXPathPattern("("+s+")", namespaces)
	}
	if parts := splitTopLevelKeyword(s, "intersect"); len(parts) > 1 {
		return newXPathPattern("("+s+")", namespaces)
	}

	// Document root: "/"
	if s == "/" {
		return &NodeKindTest{Kind: NodeDocument}, nil
	}

	// A pattern with an axis other than child and attribute outside of the
	// predicates: by definition, a node matches if it is in root(.)//(P).
	if hasOtherAxis(s) {
		return newXPathPattern("root(.)//("+s+")", namespaces)
	}

	// Path pattern: "a/b" or "a//b" (predicate-aware check).
	// But skip if this is a simple EQName (Q{uri}name) where the '/' is inside the URI.
	if containsTopLevel(s, '/') && !isEQNameOnly(s) {
		return parsePathPattern(s, namespaces)
	}

	// Simple pattern
	return parseSimplePattern(s, namespaces)
}

func parsePathPattern(s string, namespaces map[string]string) (Pattern, error) {
	// Handle "//" (ancestor) vs "/" (parent)
	// Split from the right to build bottom-up, predicate-aware.
	useAncestor := false
	var upperStr, baseStr string

	idx, isDouble := lastTopLevelSlash(s)
	if idx >= 0 {
		if isDouble {
			upperStr = strings.TrimSpace(s[:idx])
			baseStr = strings.TrimSpace(s[idx+2:])
			useAncestor = true
		} else {
			upperStr = strings.TrimSpace(s[:idx])
			baseStr = strings.TrimSpace(s[idx+1:])
			useAncestor = false
		}
	}

	if baseStr == "" {
		return nil, fmt.Errorf("empty base in path pattern: %s", s)
	}

	basePat, err := parseSimplePattern(baseStr, namespaces)
	if err != nil {
		return nil, err
	}

	// If upper is empty (e.g. "/book"), it means child of document.
	if upperStr == "" {
		return &AncestorQualifiedPattern{
			BasePattern:  basePat,
			UpperPattern: &NodeKindTest{Kind: NodeDocument},
			UseAncestor:  false,
		}, nil
	}

	// Upper may itself be a path.
	upperPat, err := parseMatchPattern(upperStr, namespaces)
	if err != nil {
		return nil, err
	}

	return &AncestorQualifiedPattern{
		BasePattern:  basePat,
		UpperPattern: upperPat,
		UseAncestor:  useAncestor,
	}, nil
}

func parseSimplePattern(s string, namespaces map[string]string) (Pattern, error) {
	s = strings.TrimSpace(s)

	// Check for parenthesized pattern before splitting predicates,
	// because (a[p]|b[q]) would be mis-split by splitPredicates.
	if len(s) > 2 && s[0] == '(' && findMatchingParen(s) == len(s)-1 {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		return parseMatchPattern(inner, namespaces)
	}

	// Split off predicates: "book[@lang='en']" → base="book", preds=["@lang='en'"]
	base, predicates := splitPredicates(s)

	pat, err := parseBasePattern(base, namespaces)
	if err != nil {
		return nil, err
	}

	// Wrap in PredicatePattern for each predicate (innermost first).
	for _, pred := range predicates {
		if err := checkPatternPrefixes(pred, namespaces); err != nil {
			return nil, err
		}
		pat = &PredicatePattern{
			BasePattern:   pat,
			PredicateExpr: pred,
		}
	}

	return pat, nil
}

func parseBasePattern(s string, namespaces map[string]string) (Pattern, error) {
	s = strings.TrimSpace(s)

	// The child axis is the default, but it has no attributes and no
	// document nodes.
	if rest, ok := strings.CutPrefix(s, "child::"); ok {
		pat, err := parseBasePattern(rest, namespaces)
		if err != nil {
			return nil, err
		}
		if k := pat.MatchesNodeKind(); k == NodeDocument || k == NodeAttribute {
			return emptyPattern{}, nil
		}
		return pat, nil
	}
	if rest, ok := strings.CutPrefix(s, "attribute::"); ok {
		rest = strings.TrimSpace(rest)
		switch {
		case rest == "node()":
			return &WildcardTest{Kind: NodeAttribute}, nil
		case strings.HasPrefix(rest, "attribute("):
			return parseBasePattern(rest, namespaces)
		case strings.HasSuffix(rest, ")"):
			// Other kind tests select no attributes.
			return emptyPattern{}, nil
		}
		return parseNameTest(rest, NodeAttribute, namespaces)
	}

	switch s {
	case "*":
		return &WildcardTest{Kind: NodeElement}, nil
	case "node()":
		return &AnyNodeTest{}, nil
	case "text()":
		return &NodeKindTest{Kind: NodeText}, nil
	case "comment()":
		return &NodeKindTest{Kind: NodeComment}, nil
	case "processing-instruction()":
		return &NodeKindTest{Kind: NodeProcessingInstruction}, nil
	case ".":
		return &AnyNodeTest{AnyItem: true}, nil
	}

	// processing-instruction(name) pattern: match PI by target name.
	if strings.HasPrefix(s, "processing-instruction(") && strings.HasSuffix(s, ")") {
		inner := strings.TrimSpace(s[23 : len(s)-1])
		// Remove surrounding quotes if present: processing-instruction('name') or processing-instruction("name")
		if len(inner) >= 2 && ((inner[0] == '\'' && inner[len(inner)-1] == '\'') || (inner[0] == '"' && inner[len(inner)-1] == '"')) {
			inner = inner[1 : len(inner)-1]
		}
		if inner == "" {
			return &NodeKindTest{Kind: NodeProcessingInstruction}, nil
		}
		return &PINameTest{Name: inner}, nil
	}

	// Parenthesized expression: (a|b), (a|b|c), etc. — treat as union pattern.
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		return parseMatchPattern(inner, namespaces)
	}

	// Q{uri}name — EQName pattern.
	if strings.HasPrefix(s, "Q{") && strings.Index(s, "}") > 1 {
		return parseNameTest(s, NodeElement, namespaces)
	}

	// key() pattern: key('name', expr)
	if strings.HasPrefix(s, "key(") {
		return parseKeyPattern(s, namespaces)
	}

	// id() pattern: id('value') — match node by ID
	if strings.HasPrefix(s, "id(") {
		return newXPathPattern(s, namespaces)
	}

	// element-with-id() pattern
	if strings.HasPrefix(s, "element-with-id(") {
		return newXPathPattern(s, namespaces)
	}

	// doc() / document() pattern — function-based match
	if strings.HasPrefix(s, "doc(") || strings.HasPrefix(s, "document(") {
		return newXPathPattern(s, namespaces)
	}

	// root() pattern
	if strings.HasPrefix(s, "root(") {
		return newXPathPattern(s, namespaces)
	}

	// element() / element(*) / element(name) pattern
	if strings.HasPrefix(s, "element(") && strings.HasSuffix(s, ")") {
		inner := strings.TrimSpace(s[8 : len(s)-1])
		if inner == "" || inner == "*" {
			return &WildcardTest{Kind: NodeElement}, nil
		}
		// element(name) or element(ns:name) — ignore optional type annotation after comma
		if name, typeName, ok := strings.Cut(inner, ","); ok {
			if err := checkTypePrefix(strings.TrimSpace(typeName), namespaces); err != nil {
				return nil, err
			}
			inner = strings.TrimSpace(name)
		}
		return parseNameTest(inner, NodeElement, namespaces)
	}

	// attribute() / attribute(*) / attribute(name) pattern
	if strings.HasPrefix(s, "attribute(") && strings.HasSuffix(s, ")") {
		inner := strings.TrimSpace(s[10 : len(s)-1])
		if inner == "" || inner == "*" {
			return &WildcardTest{Kind: NodeAttribute}, nil
		}
		if name, typeName, ok := strings.Cut(inner, ","); ok {
			if err := checkTypePrefix(strings.TrimSpace(typeName), namespaces); err != nil {
				return nil, err
			}
			inner = strings.TrimSpace(name)
		}
		return parseNameTest(inner, NodeAttribute, namespaces)
	}

	// document-node() pattern — with optional element/schema-element qualifier
	if strings.HasPrefix(s, "document-node(") && strings.HasSuffix(s, ")") {
		inner := strings.TrimSpace(s[14 : len(s)-1])
		if inner == "" {
			return &NodeKindTest{Kind: NodeDocument}, nil
		}
		// document-node(element(...)) or document-node(schema-element(...))
		// For now, match any document node (schema-aware matching not supported).
		if _, err := parseKindTest(s, namespaces); err != nil {
			return nil, err
		}
		return &NodeKindTest{Kind: NodeDocument}, nil
	}

	// schema-element(name) — treat leniently as element name test
	if strings.HasPrefix(s, "schema-element(") && strings.HasSuffix(s, ")") {
		inner := strings.TrimSpace(s[15 : len(s)-1])
		if inner == "" {
			return &WildcardTest{Kind: NodeElement}, nil
		}
		return parseNameTest(inner, NodeElement, namespaces)
	}

	// Attribute pattern: @name or @*
	if strings.HasPrefix(s, "@") {
		return parseNameTest(strings.TrimSpace(s[1:]), NodeAttribute, namespaces)
	}

	// Variable reference pattern: $var — matches if node is in the variable's value (XSLT 3.0).
	if strings.HasPrefix(s, "$") {
		return newXPathPattern(s, namespaces)
	}

	// Keywords used as element names: "and", "or", "union", etc.
	// These are valid XML element names.

	// Element name test, possibly with a prefix or a wildcard.
	if strings.Contains(s, ":") || isValidName(s) {
		return parseNameTest(s, NodeElement, namespaces)
	}

	return nil, fmt.Errorf("unsupported match pattern: %s", s)
}

// hasOtherAxis reports whether the pattern s has an axis other than child and
// attribute outside of predicates and string literals.
func hasOtherAxis(s string) bool {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '[':
			depth++
		case c == ']':
			depth--
		case depth == 0 && c == ':' && i+1 < len(s) && s[i+1] == ':':
			start := i
			for start > 0 && (s[start-1] >= 'a' && s[start-1] <= 'z' || s[start-1] == '-') {
				start--
			}
			if axis := s[start:i]; axis != "child" && axis != "attribute" {
				return true
			}
			i++
		}
	}
	return false
}

// parseNameTest parses a name test of a pattern: *, *:local, prefix:*,
// prefix:local, Q{uri}*, Q{uri}local or local. An element name without a
// prefix is in the namespace namespaces[""], the xpath-default-namespace,
// an attribute name without a prefix is in no namespace.
func parseNameTest(name string, kind NodeKind, namespaces map[string]string) (Pattern, error) {
	if name == "*" {
		return &WildcardTest{Kind: kind}, nil
	}
	var nsURI, local string
	switch {
	case strings.HasPrefix(name, "Q{"):
		end := strings.Index(name, "}")
		if end < 0 {
			return nil, fmt.Errorf("unsupported match pattern: %s", name)
		}
		nsURI, local = strings.TrimSpace(name[2:end]), name[end+1:]
	case strings.HasPrefix(name, "*:"):
		return &LocalWildcardTest{LocalName: name[2:], Kind: kind}, nil
	case strings.Contains(name, ":"):
		var prefix string
		prefix, local, _ = strings.Cut(name, ":")
		var ok bool
		if nsURI, ok = namespaces[prefix]; !ok && prefix == "xml" {
			nsURI, ok = "http://www.w3.org/XML/1998/namespace", true
		}
		if !ok || prefix == "" {
			return nil, fmt.Errorf("XTSE0280: undeclared namespace prefix %q", prefix)
		}
	default:
		local = name
		if kind == NodeElement {
			nsURI = namespaces[""]
		}
	}
	if local == "*" {
		return &NamespaceWildcardTest{NamespaceURI: nsURI, Kind: kind}, nil
	}
	return &NameTest{LocalName: local, NamespaceURI: nsURI, Kind: kind}, nil
}

// effectiveVersion returns the effective version of an XSLT element: the
// version attribute of the element or its nearest ancestor (XSLT 3.0 §3.9). It
// is 3 if there is none.
func effectiveVersion(elt *goxml.Element) float64 {
	for e, ok := elt, true; ok && e != nil; e, ok = e.Parent.(*goxml.Element) {
		if v, err := strconv.ParseFloat(strings.TrimSpace(attrValue(e, "version")), 64); err == nil {
			return v
		}
	}
	return 3
}

// patternNamespaces returns the namespaces for the patterns of the XSLT
// element elt: the namespaces in scope at elt, and under the key "" the
// xpath-default-namespace in effect instead of the default namespace.
func patternNamespaces(elt *goxml.Element) map[string]string {
	namespaces := maps.Clone(elt.Namespaces)
	if namespaces == nil {
		namespaces = map[string]string{}
	}
	delete(namespaces, "")
	for e, ok := elt, true; ok && e != nil; e, ok = e.Parent.(*goxml.Element) {
		if uri, found := ownXPathDefaultNamespace(e); found {
			if uri != "" {
				namespaces[""] = uri
			}
			return namespaces
		}
	}
	return namespaces
}

// ownXPathDefaultNamespace returns the value of the xpath-default-namespace
// attribute of elt. The attribute is in no namespace on XSLT elements, and in
// the XSLT namespace on literal result elements.
func ownXPathDefaultNamespace(elt *goxml.Element) (string, bool) {
	wantNS := ""
	if elt.Namespaces[elt.Prefix] != xslNS {
		wantNS = xslNS
	}
	for _, attr := range elt.Attributes() {
		if attr.Name == "xpath-default-namespace" && attr.Namespace == wantNS {
			return attr.Value, true
		}
	}
	return "", false
}

// isEQNameOnly returns true if s is a simple Q{uri}local EQName (with no path steps).
func isEQNameOnly(s string) bool {
	if !strings.HasPrefix(s, "Q{") {
		return false
	}
	_, after, ok := strings.Cut(s, "}")
	if !ok {
		return false
	}
	// After the }, there should be just a local name (no / outside the Q{...}).
	rest := after
	return !strings.Contains(rest, "/")
}

func isValidName(s string) bool {
	if s == "" {
		return false
	}
	for i, ch := range s {
		if i == 0 {
			if !isNameStartChar(ch) {
				return false
			}
		} else {
			if !isNameChar(ch) {
				return false
			}
		}
	}
	return true
}

func isNameStartChar(ch rune) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isNameChar(ch rune) bool {
	return isNameStartChar(ch) || (ch >= '0' && ch <= '9') || ch == '-' || ch == '.'
}

// attrValue returns the value of a named attribute, or "" if not present.
func attrValue(elt *goxml.Element, name string) string {
	for _, attr := range elt.Attributes() {
		if attr.Name == name {
			return attr.Value
		}
	}
	return ""
}

// hasAttr reports whether elt has the attribute name in no namespace.
func hasAttr(elt *goxml.Element, name string) bool {
	for _, attr := range elt.Attributes() {
		if attr.Name == name && attr.Namespace == "" {
			return true
		}
	}
	return false
}

// booleanAttr returns the effective value of an XSLT attribute whose permitted
// values are the xs:boolean lexical forms yes|no|true|false|1|0, or def if the
// attribute is absent. Leading and trailing whitespace is stripped (XSLT 3.0
// section 3.8); any other value is a static error (XTSE0020). instr is the
// instruction name used in the error message, e.g. "xsl:element".
func booleanAttr(elt *goxml.Element, instr, name string, def bool) (bool, error) {
	v, present := "", false
	for _, attr := range elt.Attributes() {
		if attr.Name == name && attr.Namespace == "" {
			v, present = attr.Value, true
		}
	}
	if !present {
		return def, nil
	}
	switch strings.TrimSpace(v) {
	case "yes", "true", "1":
		return true, nil
	case "no", "false", "0":
		return false, nil
	default:
		return false, fmt.Errorf("XTSE0020: %s %s='%s' is not a valid xs:boolean value (line %d)", instr, name, v, elt.Line)
	}
}

// isYes reports whether a yes-or-no attribute value means yes.
func isYes(v string) bool {
	switch strings.TrimSpace(v) {
	case "yes", "true", "1":
		return true
	}
	return false
}

// expandQName expands a prefixed QName to Clark notation {uri}local using the
// given namespace mapping. Unprefixed names are returned unchanged.
func expandQName(name string, namespaces map[string]string) string {
	if before, after, ok := strings.Cut(name, ":"); ok {
		prefix := before
		local := after
		if ns, ok := namespaces[prefix]; ok {
			return clarkName(ns, local)
		}
	}
	return name
}

// expandVariableName is like expandQName for the EQName of a variable or
// parameter, which can also have the form Q{uri}local.
func expandVariableName(name string, namespaces map[string]string) string {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "Q{") {
		return strings.TrimPrefix(name[1:], "{}")
	}
	return expandQName(name, namespaces)
}

// clarkName returns {uri}local, or local for a name in no namespace.
func clarkName(uri, local string) string {
	if uri == "" {
		return local
	}
	return "{" + uri + "}" + local
}

// compileElement compiles an xsl:element instruction.
func compileElement(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLElement, error) {
	nameStr := attrValue(elt, "name")
	if nameStr == "" {
		return nil, fmt.Errorf("XSLT: xsl:element missing name attribute (line %d)", elt.Line)
	}
	nameAVT, err := parseAVT(nameStr)
	if err != nil {
		return nil, fmt.Errorf("XSLT: error parsing name AVT in xsl:element: %w", err)
	}
	var nsAVT AVT
	if nsStr := attrValue(elt, "namespace"); nsStr != "" {
		nsAVT, err = parseAVT(nsStr)
		if err != nil {
			return nil, fmt.Errorf("XSLT: error parsing namespace AVT in xsl:element: %w", err)
		}
	}
	// inherit-namespaces is validated but not yet honoured.
	if _, err := booleanAttr(elt, "xsl:element", "inherit-namespaces", true); err != nil {
		return nil, err
	}
	children, err := compileChildren(elt, expandText, namespaces)
	if err != nil {
		return nil, err
	}
	return &XSLElement{
		Name:             nameAVT,
		Namespace:        nsAVT,
		UseAttributeSets: parseAttributeSetNames(attrValue(elt, "use-attribute-sets"), elt.Namespaces),
		Children:         children,
	}, nil
}

// compileNamespace compiles an xsl:namespace instruction.
func compileNamespace(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLNamespace, error) {
	if !hasAttr(elt, "name") {
		return nil, fmt.Errorf("XTSE0010: xsl:namespace missing name attribute (line %d)", elt.Line)
	}
	// The name is empty for the default namespace.
	nameAVT, err := parseAVT(attrValue(elt, "name"))
	if err != nil {
		return nil, fmt.Errorf("XSLT: error parsing name AVT in xsl:namespace: %w", err)
	}
	sel := attrValue(elt, "select")
	var children []Instruction
	if sel == "" {
		children, err = compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
	}
	return &XSLNamespace{Name: nameAVT, Select: sel, Children: children}, nil
}

// compileComment compiles an xsl:comment instruction.
func compileComment(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLComment, error) {
	sel := attrValue(elt, "select")
	var children []Instruction
	if sel == "" {
		var err error
		children, err = compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
	}
	return &XSLComment{Select: sel, Children: children}, nil
}

// compileProcessingInstruction compiles an xsl:processing-instruction instruction.
func compileProcessingInstruction(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLProcessingInstruction, error) {
	nameStr := attrValue(elt, "name")
	if nameStr == "" {
		return nil, fmt.Errorf("XSLT: xsl:processing-instruction missing name attribute (line %d)", elt.Line)
	}
	nameAVT, err := parseAVT(nameStr)
	if err != nil {
		return nil, fmt.Errorf("XSLT: error parsing name AVT in xsl:processing-instruction: %w", err)
	}
	sel := attrValue(elt, "select")
	var children []Instruction
	if sel == "" {
		children, err = compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
	}
	return &XSLProcessingInstruction{Name: nameAVT, Select: sel, Children: children}, nil
}

// compileMessage compiles an xsl:message instruction.
func compileMessage(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLMessage, error) {
	terminateStr := strings.TrimSpace(attrValue(elt, "terminate"))
	terminate := terminateStr == "yes" || terminateStr == "true" || terminateStr == "1"
	sel := attrValue(elt, "select")
	var children []Instruction
	if sel == "" {
		var err error
		children, err = compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
	}
	return &XSLMessage{Terminate: terminate, Select: sel, Children: children}, nil
}

// compileNumber compiles an xsl:number instruction.
func compileNumber(elt *goxml.Element, namespaces map[string]string) (*XSLNumber, error) {
	level := attrValue(elt, "level")
	if level == "" {
		level = "single"
	}
	format := attrValue(elt, "format")
	if format == "" {
		format = "1"
	}
	n := &XSLNumber{
		Select: attrValue(elt, "select"),
		Value:  attrValue(elt, "value"),
		Count:  attrValue(elt, "count"),
		From:   attrValue(elt, "from"),
		Level:  level,
		Format: format,
	}
	if n.Count != "" {
		pat, err := parseMatchPattern(n.Count, patternNamespaces(elt))
		if err != nil {
			return nil, fmt.Errorf("XSLT: xsl:number count='%s': %w", n.Count, err)
		}
		n.CountPat = pat
	}
	if n.From != "" {
		pat, err := parseMatchPattern(n.From, patternNamespaces(elt))
		if err != nil {
			return nil, fmt.Errorf("XSLT: xsl:number from='%s': %w", n.From, err)
		}
		n.FromPat = pat
	}
	return n, nil
}

// compileResultDocument compiles an xsl:result-document instruction.
func compileResultDocument(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLResultDocument, error) {
	hrefStr := attrValue(elt, "href")
	var hrefAVT AVT
	if hrefStr != "" {
		var err error
		hrefAVT, err = parseAVT(hrefStr)
		if err != nil {
			return nil, fmt.Errorf("XSLT: error parsing href AVT in xsl:result-document: %w", err)
		}
	}
	children, err := compileChildren(elt, expandText, namespaces)
	if err != nil {
		return nil, err
	}
	instr := &XSLResultDocument{Href: hrefAVT, Children: children, namespaces: elt.Namespaces, output: make(map[string]AVT)}
	if format := attrValue(elt, "format"); format != "" {
		if instr.Format, err = parseAVT(format); err != nil {
			return nil, fmt.Errorf("XSLT: error parsing format AVT in xsl:result-document: %w", err)
		}
	}
	for _, attr := range elt.Attributes() {
		name := attr.Name
		if name == "output-version" {
			name = "version"
		} else if name == "version" {
			continue
		}
		isDocument := name == "parameter-document"
		if attr.Namespace != "" || !isDocument && !slices.Contains(outputAttributes, name) {
			continue
		}
		avt := AVT{Parts: []AVTPart{}}
		if name == "use-character-maps" { // not an attribute value template
			instr.characterMaps = attr.Value
			continue
		}
		if attr.Value != "" {
			if avt, err = parseAVT(attr.Value); err != nil {
				return nil, fmt.Errorf("XSLT: error parsing %s AVT in xsl:result-document: %w", name, err)
			}
		}
		if isDocument {
			instr.parameterDocument = avt
		} else {
			instr.output[name] = avt
		}
	}
	return instr, nil
}

// compileSourceDocument compiles an xsl:source-document instruction.
func compileSourceDocument(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLSourceDocument, error) {
	hrefStr := attrValue(elt, "href")
	if hrefStr == "" {
		return nil, fmt.Errorf("XSLT: xsl:source-document missing href attribute (line %d)", elt.Line)
	}
	hrefAVT, err := parseAVT(hrefStr)
	if err != nil {
		return nil, fmt.Errorf("XSLT: error parsing href AVT in xsl:source-document: %w", err)
	}
	children, err := compileChildren(elt, expandText, namespaces)
	if err != nil {
		return nil, err
	}
	return &XSLSourceDocument{Href: hrefAVT, Children: children}, nil
}

// compileTry compiles an xsl:try instruction with its xsl:catch children.
func compileTry(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLTry, error) {
	tryInstr := &XSLTry{
		Select: attrValue(elt, "select"),
	}

	// Build a virtual element containing only the non-catch children for the try body.
	// Then compile catch clauses separately.
	for _, child := range elt.Children() {
		childElt, ok := child.(*goxml.Element)
		if !ok {
			continue
		}
		childNS := childElt.Namespaces[childElt.Prefix]
		if childNS == xslNS && childElt.Name == "catch" {
			errors := attrValue(childElt, "errors")
			if errors == "" {
				errors = "*"
			}
			catchChildren, err := compileChildren(childElt, expandText, namespaces)
			if err != nil {
				return nil, err
			}
			tryInstr.Catches = append(tryInstr.Catches, XSLCatch{
				Errors:   errors,
				Children: catchChildren,
				Select:   attrValue(childElt, "select"),

				scope: ownScope(childElt),
			})
		}
	}

	// Compile the try body: all children except xsl:catch and xsl:fallback.
	// We use compileChildren which handles text nodes, literal elements, and XSL instructions.
	// Since compileChildren processes all children and xsl:catch returns nil from
	// compileXSLInstruction, we can just use compileChildren directly.
	if tryInstr.Select == "" {
		children, err := compileChildren(elt, expandText, namespaces)
		if err != nil {
			return nil, err
		}
		tryInstr.Children = children
	}

	return tryInstr, nil
}

// compileAnalyzeString compiles an xsl:analyze-string instruction.
func compileAnalyzeString(elt *goxml.Element, expandText bool, namespaces map[string]string) (*XSLAnalyzeString, error) {
	sel := attrValue(elt, "select")
	if sel == "" {
		return nil, fmt.Errorf("XSLT: xsl:analyze-string missing select attribute (line %d)", elt.Line)
	}
	regexStr := attrValue(elt, "regex")
	if regexStr == "" {
		return nil, fmt.Errorf("XSLT: xsl:analyze-string missing regex attribute (line %d)", elt.Line)
	}
	regexAVT, err := parseAVT(regexStr)
	if err != nil {
		return nil, fmt.Errorf("XSLT: error parsing regex AVT in xsl:analyze-string: %w", err)
	}
	var flagsAVT AVT
	if flagsStr := attrValue(elt, "flags"); flagsStr != "" {
		flagsAVT, err = parseAVT(flagsStr)
		if err != nil {
			return nil, fmt.Errorf("XSLT: error parsing flags AVT in xsl:analyze-string: %w", err)
		}
	}

	instr := &XSLAnalyzeString{
		Select: sel,
		Regex:  regexAVT,
		Flags:  flagsAVT,
	}

	for _, child := range elt.Children() {
		childElt, ok := child.(*goxml.Element)
		if !ok {
			continue
		}
		childNS := childElt.Namespaces[childElt.Prefix]
		if childNS != xslNS {
			continue
		}
		switch childElt.Name {
		case "matching-substring":
			children, err := compileChildren(childElt, expandText, namespaces)
			if err != nil {
				return nil, err
			}
			instr.Matching = inOwnScope(childElt, children)
		case "non-matching-substring":
			children, err := compileChildren(childElt, expandText, namespaces)
			if err != nil {
				return nil, err
			}
			instr.NonMatching = inOwnScope(childElt, children)
		}
	}

	return instr, nil
}

// --------------------------------------------------------------------------
// Predicate-aware helpers for pattern parsing
// --------------------------------------------------------------------------

// splitPredicates splits "name[p1][p2]" into ("name", ["p1", "p2"]).
// String literals inside predicates are handled correctly.
func splitPredicates(s string) (string, []string) {
	// Find first '[' not inside a string literal.
	firstBracket := -1
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' || ch == '"' {
			i++
			for i < len(s) && s[i] != ch {
				i++
			}
			continue
		}
		if ch == '[' {
			firstBracket = i
			break
		}
	}
	if firstBracket < 0 {
		return s, nil
	}

	base := s[:firstBracket]
	rest := s[firstBracket:]

	var preds []string
	for len(rest) > 0 {
		if rest[0] != '[' {
			break
		}
		end := findMatchingBracket(rest)
		if end < 0 {
			return s, nil // unmatched bracket
		}
		preds = append(preds, rest[1:end])
		rest = rest[end+1:]
	}

	return strings.TrimSpace(base), preds
}

// findMatchingBracket returns the index of the ']' matching the '[' at position 0.
// Returns -1 if not found.
func findMatchingBracket(s string) int {
	if len(s) == 0 || s[0] != '[' {
		return -1
	}
	depth := 0
	inStr := false
	var strCh byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr {
			if ch == strCh {
				inStr = false
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inStr = true
			strCh = ch
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// findMatchingParen returns the index of the ')' matching the '(' at position 0.
// Returns -1 if not found.
func findMatchingParen(s string) int {
	if len(s) == 0 || s[0] != '(' {
		return -1
	}
	depth := 0
	inStr := false
	var strCh byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr {
			if ch == strCh {
				inStr = false
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inStr = true
			strCh = ch
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// parseKeyPattern parses "key('name', expr)" into a KeyPattern.
func parseKeyPattern(s string, namespaces map[string]string) (*KeyPattern, error) {
	// s starts with "key(" — find matching ")"
	inner := s[3:] // starts with "("
	end := findMatchingParen(inner)
	if end < 0 {
		return nil, fmt.Errorf("unmatched '(' in key pattern: %s", s)
	}
	if end+3 != len(s)-1 {
		// Trailing content after ) — shouldn't happen for a base pattern
		// (path continuations are handled by parsePathPattern)
		trail := strings.TrimSpace(s[end+4:])
		if trail != "" {
			return nil, fmt.Errorf("unexpected content after key() pattern: %s", trail)
		}
	}
	content := inner[1:end] // content between ( and )

	// Split on top-level comma to get two arguments
	args := splitTopLevelOn(content, ',')
	if len(args) != 2 {
		return nil, fmt.Errorf("key() pattern requires exactly 2 arguments, got %d: %s", len(args), s)
	}

	// First argument: key name (string literal)
	keyNameRaw := strings.TrimSpace(args[0])
	keyName, err := stripStringLiteral(keyNameRaw)
	if err != nil {
		return nil, fmt.Errorf("key() first argument must be a string literal: %s", keyNameRaw)
	}
	expandedName := expandQName(keyName, namespaces)

	// Second argument: value expression (kept as-is for runtime evaluation)
	valueExpr := strings.TrimSpace(args[1])
	if err := checkPatternPrefixes(valueExpr, namespaces); err != nil {
		return nil, err
	}

	return &KeyPattern{
		KeyName:   expandedName,
		ValueExpr: valueExpr,
	}, nil
}

// stripStringLiteral removes surrounding quotes from a string literal ('...' or "...").
func stripStringLiteral(s string) (string, error) {
	if len(s) >= 2 {
		if (s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"') {
			return s[1 : len(s)-1], nil
		}
	}
	return "", fmt.Errorf("not a string literal: %s", s)
}

// splitTopLevelKeyword splits s on a keyword (e.g. "union", "except", "intersect")
// at the top level, where the keyword is surrounded by whitespace and not inside
// brackets, parentheses, or string literals. After a slash, the keyword is
// a name test.
func splitTopLevelKeyword(s string, keyword string) []string {
	kw := " " + keyword + " "
	var parts []string
	depth := 0
	inStr := false
	var strCh byte
	start := 0
	// Pad s with spaces for boundary matching.
	padded := " " + s + " "
	for i := 0; i < len(padded); i++ {
		ch := padded[i]
		if inStr {
			if ch == strCh {
				inStr = false
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inStr = true
			strCh = ch
		case '[', '(':
			depth++
		case ']', ')':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && i+len(kw) <= len(padded) && padded[i:i+len(kw)] == kw {
				// After a slash the keyword is a name: "/ union /*" is /union/*.
				if strings.HasSuffix(strings.TrimSpace(s[start:max(i-1, start)]), "/") {
					continue
				}
				// i is offset by 1 from original s due to padding.
				parts = append(parts, s[start:i-1])
				start = i - 1 + len(kw) - 2 // skip keyword + spaces in original s
				i += len(kw) - 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

// splitTopLevelOn splits s on the given separator byte at the top level
// (not inside [...] brackets, (...) parentheses, or string literals).
func splitTopLevelOn(s string, sep byte) []string {
	var parts []string
	depth := 0
	inStr := false
	var strCh byte
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr {
			if ch == strCh {
				inStr = false
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inStr = true
			strCh = ch
		case '[', '(':
			depth++
		case ']', ')':
			if depth > 0 {
				depth--
			}
		default:
			if ch == sep && depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

// containsTopLevel checks if s contains ch at the top level.
func containsTopLevel(s string, ch byte) bool {
	depth := 0
	inStr := false
	var strCh byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			if c == strCh {
				inStr = false
			}
			continue
		}
		switch c {
		case '\'', '"':
			inStr = true
			strCh = c
		case '[', '(':
			depth++
		case ']', ')':
			if depth > 0 {
				depth--
			}
		default:
			if c == ch && depth == 0 {
				return true
			}
		}
	}
	return false
}

// lastTopLevelSlash finds the last '/' or '//' at the top level.
// Returns (index, isDouble). index is -1 if not found.
func lastTopLevelSlash(s string) (int, bool) {
	depth := 0
	inStr := false
	var strCh byte
	lastIdx := -1
	lastDouble := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr {
			if ch == strCh {
				inStr = false
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inStr = true
			strCh = ch
		case '[', '(':
			depth++
		case ']', ')':
			if depth > 0 {
				depth--
			}
		case '/':
			if depth == 0 {
				if i+1 < len(s) && s[i+1] == '/' {
					lastIdx = i
					lastDouble = true
					i++ // skip second '/'
				} else {
					lastIdx = i
					lastDouble = false
				}
			}
		}
	}
	return lastIdx, lastDouble
}
