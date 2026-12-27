package goxslt

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

const (
	nsSerialization = "http://www.w3.org/2010/xslt-xquery-serialization"
	nsXHTML         = "http://www.w3.org/1999/xhtml"
)

// OutputProperties holds the serialization parameters of a result document.
// Besides the exported fields, the properties of a stylesheet or a result have
// the values of all other parameters, which only the serializer uses.
type OutputProperties struct {
	Method             string // "xml", "html", "xhtml", "text", "json", "adaptive"
	Indent             bool
	Version            string
	OmitXMLDeclaration bool // omit-xml-declaration="yes" → true

	// The other parameters. The fields above override them.
	params *goxpath.SerializationParams

	// indentIsDefault is set if Indent is the default of html and xhtml.
	indentIsDefault bool
}

// serializationParams returns the parameters for the serializer.
func (o OutputProperties) serializationParams() (*goxpath.SerializationParams, error) {
	p := goxpath.NewSerializationParams()
	if o.params != nil {
		p = o.params.Clone()
	}
	yesNo := map[bool]string{true: "yes", false: "no"}
	method := o.Method
	if method == "" {
		method = "xml"
	}
	err := errors.Join(
		p.Set("method", method, nil),
		p.Set("indent", yesNo[o.Indent], nil),
		p.Set("omit-xml-declaration", yesNo[o.OmitXMLDeclaration], nil))
	if o.Version != "" {
		err = errors.Join(err, p.Set("version", o.Version, nil))
	}
	return p, err
}

// outputAttributes are the attributes of xsl:output and xsl:result-document
// that set a serialization parameter.
var outputAttributes = []string{
	"allow-duplicate-names", "build-tree", "byte-order-mark", "cdata-section-elements",
	"doctype-public", "doctype-system", "encoding", "escape-uri-attributes", "html-version",
	"include-content-type", "indent", "item-separator", "json-node-output-method", "media-type",
	"method", "normalization-form", "omit-xml-declaration", "standalone", "suppress-indentation",
	"undeclare-prefixes", "use-character-maps", "version",
}

// outputSetting is the value of an attribute, or of a parameter in a parameter
// document, and the namespaces for the names in it.
type outputSetting struct {
	value        string
	namespaces   map[string]string
	precedence   int
	fromDocument bool
	chars        []outputCharacter // the character map of a parameter document
	conflict     error             // XTSE1560, unless a higher precedence overrides the value
}

// outputDefinition collects the xsl:output declarations with one name.
type outputDefinition struct {
	settings map[string]outputSetting
	names    map[string][]outputSetting // values of the attributes that are merged
}

func newOutputDefinition() *outputDefinition {
	return &outputDefinition{settings: map[string]outputSetting{}, names: map[string][]outputSetting{}}
}

func (d *outputDefinition) clone() *outputDefinition {
	return &outputDefinition{settings: maps.Clone(d.settings), names: maps.Clone(d.names)}
}

// isNameList reports whether the attribute is a list of names. The lists of all
// declarations are merged, for the other attributes the last value counts.
func isNameList(attribute string) bool {
	switch attribute {
	case "cdata-section-elements", "suppress-indentation", "use-character-maps":
		return true
	}
	return false
}

func (d *outputDefinition) set(name string, s outputSetting) {
	if isNameList(name) {
		d.names[name] = append(slices.Clip(d.names[name]), s)
	} else {
		d.settings[name] = s
	}
}

// compileOutput adds an xsl:output declaration to the output definition with
// its name, or to the unnamed one. The attributes are merged one by one
// (XSLT 3.0 §26).
func (cc *compileContext) compileOutput(elt *goxml.Element) error {
	name := expandAttributeSetName(strings.TrimSpace(attrValue(elt, "name")), elt.Namespaces)
	def := cc.ss.outputs[name]
	if def == nil {
		def = newOutputDefinition()
		cc.ss.outputs[name] = def
	}
	var document *goxml.XMLDocument
	for _, attr := range elt.Attributes() {
		if attr.Namespace != "" {
			continue
		}
		if attr.Name == "parameter-document" {
			path, _, err := cc.resolveHref(elt, strings.TrimSpace(attr.Value))
			if err != nil {
				return err
			}
			if document, err = parseXMLFile(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("xsl:output parameter-document: %w", err)
			}
			continue
		}
		if !slices.Contains(outputAttributes, attr.Name) {
			continue
		}
		s := outputSetting{value: attr.Value, namespaces: elt.Namespaces, precedence: cc.precedence}
		if attr.Name != "use-character-maps" { // the maps may be declared later
			if err := s.check(attr.Name); err != nil {
				return fmt.Errorf("xsl:output: %w (line %d)", err, elt.Line)
			}
		}
		if old, ok := def.settings[attr.Name]; ok && !old.fromDocument && old.precedence == cc.precedence && strings.TrimSpace(old.value) != strings.TrimSpace(s.value) {
			s.conflict = fmt.Errorf("XTSE1560: xsl:output has the conflicting values '%s' and '%s' for %s (line %d)", old.value, s.value, attr.Name, elt.Line)
		}
		def.set(attr.Name, s)
	}
	if document != nil {
		if err := def.setDocument(document, cc.precedence); err != nil {
			return fmt.Errorf("xsl:output parameter-document: %w", err)
		}
	}
	return nil
}

// setDocument sets the parameters in a parameter document. They take precedence
// over the attributes of the element that refers to the document (XSLT 3.0
// §25.1, §26), so this has to be called after setting those. A document that
// does not exist is ignored.
func (d *outputDefinition) setDocument(doc *goxml.XMLDocument, precedence int) error {
	root, err := doc.Root()
	if err != nil {
		return err
	}
	// Check the document. The parameters are not used.
	if err := goxpath.NewSerializationParams().ReadElement(root); err != nil {
		return err
	}
	for _, elt := range elementsIn(root, nsSerialization) {
		s := outputSetting{value: attrValue(elt, "value"), namespaces: elt.Namespaces, precedence: precedence, fromDocument: true}
		if elt.Name == "use-character-maps" {
			// The map replaces those of the attributes.
			delete(d.names, elt.Name)
			for _, m := range elementsIn(elt, nsSerialization) {
				char, _ := utf8.DecodeRuneInString(attrValue(m, "character"))
				s.chars = append(s.chars, outputCharacter{char, attrValue(m, "map-string")})
			}
		}
		d.set(elt.Name, s)
	}
	return nil
}

// elementsIn returns the children of elt that are elements in a namespace.
func elementsIn(elt *goxml.Element, namespace string) []*goxml.Element {
	var elements []*goxml.Element
	for _, child := range elt.Children() {
		if c, ok := child.(*goxml.Element); ok && c.Namespaces[c.Prefix] == namespace {
			elements = append(elements, c)
		}
	}
	return elements
}

// check returns an error if the value is not valid for the attribute name.
func (s outputSetting) check(name string) error {
	if isNameList(name) {
		_, err := s.eqNames()
		return err
	}
	if err := s.apply(goxpath.NewSerializationParams(), name); err != nil {
		code := "XTSE0020"
		if name == "method" {
			code = "XTSE1570"
		}
		return fmt.Errorf("%s: %s='%s' is not valid", code, name, s.value)
	}
	return nil
}

// eqNames returns the names in the value as EQNames. Names without a prefix are
// in the default namespace.
func (s outputSetting) eqNames() ([]string, error) {
	names := strings.Fields(s.value)
	for i, name := range names {
		if strings.HasPrefix(name, "Q{") {
			continue
		}
		prefix, local, found := strings.Cut(name, ":")
		if !found {
			prefix, local = "", name
		}
		uri, ok := s.namespaces[prefix]
		if found && !ok {
			return nil, fmt.Errorf("XTSE0280: the prefix of the element name '%s' is not declared", name)
		}
		names[i] = "Q{" + uri + "}" + local
	}
	return names, nil
}

// apply sets the parameter name in p. It is not for the attributes whose
// values are merged.
func (s outputSetting) apply(p *goxpath.SerializationParams, name string) error {
	switch name {
	case "build-tree":
		// This is not a parameter of the serializer. Only check the value, like
		// that of any boolean parameter.
		name, p = "indent", goxpath.NewSerializationParams()
	case "doctype-public", "doctype-system":
		if s.value == "" {
			return nil // overrides another value with "no doctype"
		}
	case "item-separator":
		if s.value == "#absent" {
			return nil
		}
	}
	return p.Set(name, s.value, nil)
}

// value returns the value of a setting.
func (d *outputDefinition) value(name string) (value string, ok bool) {
	s, ok := d.settings[name]
	return s.value, ok
}

// boolValue is value for boolean settings.
func (d *outputDefinition) boolValue(name string) (value, ok bool) {
	text, ok := d.value(name)
	switch strings.TrimSpace(text) {
	case "yes", "true", "1":
		return true, ok
	}
	return false, ok
}

// outputInstance has the values of an output definition. They are complete
// except for the defaults that depend on the result.
type outputInstance struct {
	OutputProperties
	hasMethod, hasIndent bool
	raw                  bool // the result is a sequence of items, not a tree
	xslt1                bool // the main module has version="1.0"
}

// instance returns the values of the definition.
func (d *outputDefinition) instance(ss *Stylesheet) (*outputInstance, error) {
	p := goxpath.NewSerializationParams()
	for _, name := range slices.Sorted(maps.Keys(d.settings)) {
		if err := d.settings[name].apply(p, name); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"cdata-section-elements", "suppress-indentation"} {
		var all []string
		for _, s := range d.names[name] {
			names, err := s.eqNames()
			if err != nil {
				return nil, err
			}
			all = append(all, names...)
		}
		if len(all) > 0 {
			if err := p.Set(name, strings.Join(all, " "), nil); err != nil {
				return nil, err
			}
		}
	}
	for _, s := range d.names["use-character-maps"] {
		for _, c := range s.chars {
			p.MapCharacter(c.char, c.replacement)
		}
		for _, name := range strings.Fields(s.value) {
			cm := ss.characterMaps[expandAttributeSetName(name, s.namespaces)]
			if cm == nil {
				return nil, fmt.Errorf("XTSE1590: there is no xsl:character-map with the name '%s'", name)
			}
			cm.apply(ss, p)
		}
	}

	o := &outputInstance{xslt1: ss.version1}
	o.params = p
	o.Method, o.hasMethod = d.value("method")
	o.Method = strings.TrimSpace(o.Method)
	if !o.hasMethod {
		o.Method = "xml"
	}
	if o.Indent, o.hasIndent = d.boolValue("indent"); !o.hasIndent {
		o.setDefaultIndent()
	}
	o.OmitXMLDeclaration, _ = d.boolValue("omit-xml-declaration")
	o.Version, _ = d.value("version")
	o.Version = strings.TrimSpace(o.Version)

	buildTree, hasBuildTree := d.boolValue("build-tree")
	if !hasBuildTree {
		buildTree = o.Method != "json" && o.Method != "adaptive"
	}
	separator, hasSeparator := d.value("item-separator")
	o.raw = !buildTree || hasSeparator && separator != "#absent"
	return o, nil
}

// override applies the changes that a program has made to the exported fields of
// Stylesheet.Output after the compilation. Without a method in the stylesheet,
// the field Method is xml, so that setting it to xml is not a change.
func (o *outputInstance) override(output OutputProperties) {
	if output.Method != o.Method {
		o.Method, o.hasMethod = output.Method, true
	}
	if output.Indent != o.Indent {
		o.Indent, o.hasIndent, o.indentIsDefault = output.Indent, true, false
	}
	o.Version = output.Version
	o.OmitXMLDeclaration = output.OmitXMLDeclaration
}

func (o *outputInstance) setDefaultIndent() {
	o.Indent = o.Method == "html" || o.Method == "xhtml"
	o.indentIsDefault = true
}

// resolve sets the defaults that depend on the result document (XSLT 3.0
// §26.1).
func (o *outputInstance) resolve(doc *goxml.XMLDocument) OutputProperties {
	if !o.hasMethod {
		o.Method = defaultMethod(doc, o.xslt1)
		if !o.hasIndent {
			o.setDefaultIndent()
		}
	}
	return o.OutputProperties
}

// defaultMethod returns the output method for a document whose output definition
// has none. It is html or xhtml for a document element html, unless there is
// text before it. A stylesheet with version="1.0" does not know xhtml.
func defaultMethod(doc *goxml.XMLDocument, xslt1 bool) string {
	for _, child := range doc.Children() {
		switch n := child.(type) {
		case goxml.CharData:
			if !isWhitespaceText(n) {
				return "xml"
			}
		case *goxml.Element:
			uri := n.Namespaces[n.Prefix]
			switch {
			case uri == "" && strings.EqualFold(n.Name, "html"):
				return "html"
			case uri == nsXHTML && n.Name == "html" && !xslt1:
				return "xhtml"
			}
			return "xml"
		}
	}
	return "xml"
}

// finishOutput checks the output definitions and character maps once all
// modules are compiled.
func (cc *compileContext) finishOutput() error {
	if err := cc.checkCharacterMaps(); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(cc.ss.outputs)) {
		def := cc.ss.outputs[name]
		for _, attr := range slices.Sorted(maps.Keys(def.settings)) {
			if err := def.settings[attr].conflict; err != nil {
				return err
			}
		}
		o, err := def.instance(cc.ss)
		if err != nil {
			return fmt.Errorf("xsl:output: %w", err)
		}
		if name == "" {
			cc.ss.Output = o.OutputProperties
		}
	}
	return nil
}
