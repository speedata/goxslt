package goxslt

import (
	"fmt"
	"slices"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// AttributeSet is a named attribute set (XSLT 3.0 section 10.2). All
// xsl:attribute-set declarations with the same expanded name form one
// attribute set.
type AttributeSet struct {
	Name  string              // expanded name: local or {uri}local
	Decls []*AttributeSetDecl // in evaluation order: lowest import precedence first, then declaration order
}

// AttributeSetDecl is a single xsl:attribute-set declaration.
type AttributeSetDecl struct {
	UseAttributeSets []string          // expanded names from use-attribute-sets
	Attributes       []Instruction     // compiled xsl:attribute children
	BaseURI          string            // static base URI of the declaration
	DefaultCollation goxpath.Collation // default collation of the declaration
	precedence       int
	line             int
}

// attrSetRef records a use-attribute-sets reference for the static check
// XTSE0710 at the end of compilation.
type attrSetRef struct {
	name string
	line int
}

// parseAttributeSetNames splits a use-attribute-sets value into expanded
// names. Names may be prefixed QNames, resolved with namespaces, or EQNames
// of the form Q{uri}local.
func parseAttributeSetNames(value string, namespaces map[string]string) []string {
	var names []string
	for name := range strings.FieldsSeq(value) {
		names = append(names, expandAttributeSetName(name, namespaces))
	}
	return names
}

// expandAttributeSetName expands one attribute set name to {uri}local, or
// returns the local name if it has no namespace.
func expandAttributeSetName(name string, namespaces map[string]string) string {
	if rest, ok := strings.CutPrefix(name, "Q{"); ok {
		uri, local, found := strings.Cut(rest, "}")
		if found {
			if uri == "" {
				return local
			}
			return "{" + uri + "}" + local
		}
	}
	return expandQName(name, namespaces)
}

// compileAttributeSet compiles a top-level xsl:attribute-set declaration.
func (cc *compileContext) compileAttributeSet(elt *goxml.Element) error {
	name := attrValue(elt, "name")
	if name == "" {
		return fmt.Errorf("XTSE0010: xsl:attribute-set missing name attribute (line %d)", elt.Line)
	}
	if _, err := booleanAttr(elt, "xsl:attribute-set", "streamable", false); err != nil {
		return err
	}
	expandText := cc.expandText
	if et := attrValue(elt, "expand-text"); et != "" {
		expandText = isYes(et)
	}

	decl := &AttributeSetDecl{
		UseAttributeSets: parseAttributeSetNames(attrValue(elt, "use-attribute-sets"), elt.Namespaces),
		precedence:       cc.precedence,
		line:             elt.Line,
		BaseURI:          staticBaseURI(cc.moduleURI, elt),
		DefaultCollation: defaultCollation(elt),
	}
	for _, child := range elt.Children() {
		switch n := child.(type) {
		case goxml.CharData:
			if strings.TrimSpace(n.Contents) != "" {
				return fmt.Errorf("XTSE0010: xsl:attribute-set '%s' must not contain text (line %d)", name, elt.Line)
			}
		case *goxml.Element:
			if n.Namespaces[n.Prefix] != xslNS || n.Name != "attribute" {
				return fmt.Errorf("XTSE0010: xsl:attribute-set '%s' may only contain xsl:attribute, found %s (line %d)", name, n.Name, n.Line)
			}
			instr, err := compileXSLInstruction(n, expandText, cc.ss.Namespaces)
			if err != nil {
				return err
			}
			decl.Attributes = append(decl.Attributes, wrapStaticContext(n, instr))
		}
	}

	expanded := expandAttributeSetName(name, elt.Namespaces)
	if cc.ss.AttributeSets == nil {
		cc.ss.AttributeSets = make(map[string]*AttributeSet)
	}
	as, ok := cc.ss.AttributeSets[expanded]
	if !ok {
		as = &AttributeSet{Name: expanded}
		cc.ss.AttributeSets[expanded] = as
	}
	as.Decls = append(as.Decls, decl)
	return nil
}

// collectAttributeSetRefs records every use-attribute-sets reference in the
// subtree of a top-level XSLT element: the attribute on xsl:attribute-set,
// xsl:element and xsl:copy, and xsl:use-attribute-sets on literal result
// elements.
func (cc *compileContext) collectAttributeSetRefs(elt *goxml.Element) {
	var value string
	if elt.Namespaces[elt.Prefix] == xslNS {
		switch elt.Name {
		case "attribute-set", "element", "copy":
			value = attrValue(elt, "use-attribute-sets")
		}
	} else {
		for _, attr := range elt.Attributes() {
			if attr.Namespace == xslNS && attr.Name == "use-attribute-sets" {
				value = attr.Value
			}
		}
	}
	for _, name := range parseAttributeSetNames(value, elt.Namespaces) {
		cc.attrSetRefs = append(cc.attrSetRefs, attrSetRef{name: name, line: elt.Line})
	}
	for _, child := range elt.Children() {
		if c, ok := child.(*goxml.Element); ok {
			cc.collectAttributeSetRefs(c)
		}
	}
}

// finishAttributeSets runs the static checks on attribute sets once all
// modules are compiled and puts each set's declarations into evaluation
// order.
func (cc *compileContext) finishAttributeSets() error {
	sets := cc.ss.AttributeSets
	// XTSE0710: every referenced attribute set must exist.
	for _, ref := range cc.attrSetRefs {
		if _, ok := sets[ref.name]; !ok {
			return fmt.Errorf("XTSE0710: no attribute set named '%s' (line %d)", ref.name, ref.line)
		}
	}
	// Lowest import precedence first; within one precedence, declaration
	// order (the stable sort keeps the compile order).
	for _, as := range sets {
		slices.SortStableFunc(as.Decls, func(a, b *AttributeSetDecl) int {
			return a.precedence - b.precedence
		})
	}
	// XTSE0720: an attribute set must not use itself, directly or indirectly.
	const (
		unvisited = iota
		inProgress
		done
	)
	state := make(map[string]int, len(sets))
	var visit func(name string) error
	visit = func(name string) error {
		switch state[name] {
		case inProgress:
			return fmt.Errorf("XTSE0720: attribute set '%s' references itself", name)
		case done:
			return nil
		}
		state[name] = inProgress
		for _, decl := range sets[name].Decls {
			for _, used := range decl.UseAttributeSets {
				if err := visit(used); err != nil {
					return err
				}
			}
		}
		state[name] = done
		return nil
	}
	names := make([]string, 0, len(sets))
	for name := range sets {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}

// applyAttributeSets evaluates the named attribute sets, adding their
// attributes to the current output element. The focus is that of the
// invoking instruction; of the variables only the global ones are visible,
// so local variables of the same name do not shadow them.
func (tc *TransformContext) applyAttributeSets(names []string) error {
	if len(names) == 0 {
		return nil
	}
	defer tc.enterGlobalScope()()
	return tc.expandAttributeSets(names)
}

// enterGlobalScope starts a variable scope for a declaration that is evaluated
// in the middle of a template: global variables are not shadowed by local ones
// of the same name. The returned function restores the previous scope.
func (tc *TransformContext) enterGlobalScope() func() {
	origCtx := tc.XPath.Ctx
	tc.XPath.Ctx = goxpath.CopyContext(origCtx)
	for name, val := range tc.globalVars {
		tc.XPath.SetVariable(name, val)
	}
	return func() { tc.XPath.Ctx = origCtx }
}

func (tc *TransformContext) expandAttributeSets(names []string) error {
	for _, name := range names {
		as, ok := tc.Stylesheet.AttributeSets[name]
		if !ok {
			return fmt.Errorf("XTSE0710: no attribute set named '%s'", name)
		}
		for _, decl := range as.Decls {
			if err := tc.expandAttributeSets(decl.UseAttributeSets); err != nil {
				return err
			}
			err := tc.withStaticContext(decl.BaseURI, decl.DefaultCollation, func() error {
				for _, instr := range decl.Attributes {
					if err := instr.Execute(tc); err != nil {
						return fmt.Errorf("xsl:attribute-set '%s': %w", name, err)
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}
