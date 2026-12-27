package goxslt

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/speedata/goxml"
)

// Names and declarations of modes (XSLT 3.0 §6.6 and §3.7.2). Like the names of
// variables, the names of modes in a namespace are always Q{uri}local in the
// compiled stylesheet. The name of the unnamed mode is "".

// Special values of XSLApplyTemplates.Mode and in mode attributes.
const (
	currentMode = "#current"
	allModes    = "#all"
)

// modeName returns the canonical form of name, an EQName in the attribute attr
// of elt.
func modeName(elt *goxml.Element, attr, name string) (string, error) {
	if !isEQName(name) {
		return "", fmt.Errorf("XTSE0020: %s='%s' of %s is not a valid name of a mode (line %d)", attr, name, elt.Name, elt.Line)
	}
	canonical, ok := canonicalVariableName(name, elt.Namespaces)
	if !ok {
		return "", fmt.Errorf("XTSE0280: %s='%s' of %s: undeclared namespace prefix (line %d)", attr, name, elt.Name, elt.Line)
	}
	return canonical, nil
}

// isEQName reports whether name has the form of an EQName.
func isEQName(name string) bool {
	if rest, ok := strings.CutPrefix(name, "Q{"); ok {
		_, local, ok := strings.Cut(rest, "}")
		return ok && isNCName(local)
	}
	if prefix, local, ok := strings.Cut(name, ":"); ok {
		return isNCName(prefix) && isNCName(local)
	}
	return isNCName(name)
}

// defaultMode returns the name of the default mode for elt: the value of the
// innermost [xsl:]default-mode attribute.
func defaultMode(elt *goxml.Element) (string, error) {
	for e := elt; e != nil; e, _ = e.Parent.(*goxml.Element) {
		isXSL := e.Namespaces[e.Prefix] == xslNS
		for _, attr := range e.Attributes() {
			if attr.Name != "default-mode" || isXSL != (attr.Namespace == "") || !isXSL && attr.Namespace != xslNS {
				continue
			}
			name := strings.TrimSpace(attr.Value)
			if name == "#unnamed" {
				return "", nil
			}
			return modeName(e, "default-mode", name)
		}
	}
	return "", nil
}

// applyMode returns the mode of an xsl:apply-templates element, which can be
// currentMode.
func applyMode(elt *goxml.Element) (string, error) {
	name := strings.TrimSpace(attrValue(elt, "mode"))
	switch {
	case !hasAttr(elt, "mode") || name == "#default":
		return defaultMode(elt)
	case name == "#unnamed":
		return "", nil
	case name == currentMode:
		return name, nil
	}
	return modeName(elt, "mode", name)
}

// templateModes returns the modes of a template rule, or only allModes.
func templateModes(elt *goxml.Element) ([]string, error) {
	if !hasAttr(elt, "mode") {
		name, err := defaultMode(elt)
		return []string{name}, err
	}
	tokens := strings.Fields(attrValue(elt, "mode"))
	invalid := func(problem string) error {
		return fmt.Errorf("XTSE0550: xsl:template mode='%s': %s (line %d)", attrValue(elt, "mode"), problem, elt.Line)
	}
	if len(tokens) == 0 {
		return nil, invalid("there is no mode")
	}
	var modes []string
	for i, token := range tokens {
		if slices.Contains(tokens[:i], token) {
			return nil, invalid(token + " occurs twice")
		}
		var name string
		var err error
		switch {
		case token == allModes:
			if len(tokens) > 1 {
				return nil, invalid("#all must be the only mode")
			}
			return tokens, nil
		case token == "#default":
			name, err = defaultMode(elt)
		case token == "#unnamed":
		case strings.HasPrefix(token, "#"):
			return nil, invalid(token + " is not allowed")
		case !isEQName(token):
			return nil, invalid(token + " is not a valid name")
		default:
			name, err = modeName(elt, "mode", token)
		}
		if err != nil {
			return nil, err
		}
		if !slices.Contains(modes, name) {
			modes = append(modes, name)
		}
	}
	return modes, nil
}

// modeSetting is the value of an attribute of xsl:mode with the highest import
// precedence so far.
type modeSetting struct {
	value      string
	precedence int
	conflict   error // XTSE0545, unless a higher precedence overrides the value
}

// modeValues are the allowed values of the attributes of xsl:mode that are
// neither names nor booleans.
var modeValues = map[string][]string{
	"on-no-match":       {"deep-copy", "shallow-copy", "deep-skip", "shallow-skip", "text-only-copy", "fail"},
	"on-multiple-match": {"use-last", "fail"},
	"visibility":        {"public", "private", "final"},
}

// compileMode adds the attributes of an xsl:mode declaration. finishModes
// applies them.
func (cc *compileContext) compileMode(elt *goxml.Element) error {
	if slices.ContainsFunc(elt.Children(), isSignificant) {
		return fmt.Errorf("XTSE0260: xsl:mode must be empty (line %d)", elt.Line)
	}
	name := ""
	if hasAttr(elt, "name") {
		var err error
		if name, err = modeName(elt, "name", strings.TrimSpace(attrValue(elt, "name"))); err != nil {
			return err
		}
	}
	settings := cc.modeSettings[name]
	if settings == nil {
		settings = make(map[string]modeSetting)
		if cc.modeSettings == nil {
			cc.modeSettings = make(map[string]map[string]modeSetting)
		}
		cc.modeSettings[name] = settings
	}
	for _, attr := range elt.Attributes() {
		if attr.Namespace != "" {
			continue
		}
		value, ok, err := modeAttribute(elt, attr)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if attr.Name == "visibility" && name == "" && value != "private" {
			return fmt.Errorf("XTSE0020: the visibility of the unnamed mode must be private, not %s (line %d)", value, elt.Line)
		}
		s := modeSetting{value: value, precedence: cc.precedence}
		if old, ok := settings[attr.Name]; ok && old.precedence == cc.precedence {
			s.conflict = old.conflict
			if old.value != value && s.conflict == nil {
				label := "the unnamed mode"
				if name != "" {
					label = "the mode " + attrValue(elt, "name")
				}
				s.conflict = fmt.Errorf("XTSE0545: the declarations of %s have different values for %s: '%s' and '%s' (line %d)", label, attr.Name, old.value, value, elt.Line)
			}
		}
		settings[attr.Name] = s
	}
	return nil
}

// modeAttribute returns the value of an attribute of xsl:mode, such that values
// with the same meaning are equal. ok is false for other attributes.
func modeAttribute(elt *goxml.Element, attr *goxml.Attribute) (value string, ok bool, err error) {
	value = strings.TrimSpace(attr.Value)
	switch attr.Name {
	case "use-accumulators":
		names := strings.Fields(value)
		for i, name := range names {
			if name == allModes {
				continue
			}
			if names[i], err = modeName(elt, attr.Name, name); err != nil {
				return "", false, err
			}
		}
		slices.Sort(names)
		return strings.Join(slices.Compact(names), " "), true, nil
	case "typed":
		if value == "strict" || value == "lax" || value == "unspecified" {
			return value, true, nil
		}
		fallthrough
	case "streamable", "warning-on-no-match", "warning-on-multiple-match":
		yes, err := booleanAttr(elt, "xsl:mode", attr.Name, false)
		if err != nil {
			return "", false, err
		}
		if yes {
			return "yes", true, nil
		}
		return "no", true, nil
	}
	allowed, ok := modeValues[attr.Name]
	if ok && !slices.Contains(allowed, value) {
		return "", false, fmt.Errorf("XTSE0020: xsl:mode %s='%s' is not one of %s (line %d)", attr.Name, attr.Value, strings.Join(allowed, ", "), elt.Line)
	}
	return value, ok, nil
}

// finishModes applies the xsl:mode declarations and determines the initial mode.
func (cc *compileContext) finishModes(root *goxml.Element) error {
	for _, name := range slices.Sorted(maps.Keys(cc.modeSettings)) {
		mode, settings := cc.mode(name), cc.modeSettings[name]
		for _, attr := range []string{"on-no-match", "on-multiple-match", "streamable", "typed", "use-accumulators", "visibility", "warning-on-multiple-match", "warning-on-no-match"} {
			if err := settings[attr].conflict; err != nil {
				return err
			}
		}
		if value := settings["on-no-match"].value; value != "" {
			mode.BuiltInRules = builtInRules(value)
		}
		if settings["on-multiple-match"].value == "fail" {
			mode.RecoveryPolicy = DoNotRecover
		}
		switch settings["typed"].value {
		case "yes", "strict", "lax":
			mode.typed = true
		}
		mode.private = settings["visibility"].value == "private"
	}
	if root == nil {
		return nil
	}
	if root.Name == "package" {
		declared, err := booleanAttr(root, "xsl:package", "declared-modes", true)
		if err != nil {
			return err
		}
		if declared {
			for _, module := range cc.modules {
				if err := cc.checkDeclaredModes(module); err != nil {
					return err
				}
			}
			for name, mode := range cc.ss.Modes {
				visibility := cc.modeSettings[name]["visibility"].value
				mode.private = visibility == "private" || visibility == ""
			}
		}
	}
	// The default mode of the main module is also the initial mode (§2.3).
	var err error
	cc.ss.initialMode, err = defaultMode(root)
	return err
}

// checkDeclaredModes raises XTSE3085 for each use of a mode without an xsl:mode
// declaration in elt.
func (cc *compileContext) checkDeclaredModes(elt *goxml.Element) error {
	var modes []string
	add := func(name string, err error) error {
		modes = append(modes, name)
		return err
	}
	var err error
	if elt.Namespaces[elt.Prefix] == xslNS {
		if hasAttr(elt, "default-mode") {
			err = add(defaultMode(elt))
		}
		switch {
		case err != nil:
		case elt.Name == "apply-templates":
			err = add(applyMode(elt))
		case elt.Name == "template" && hasAttr(elt, "match"):
			var names []string
			names, err = templateModes(elt)
			modes = append(modes, names...)
		}
	}
	if err != nil {
		return err
	}
	for _, name := range modes {
		if name == currentMode || name == allModes || cc.modeSettings[name] != nil {
			continue
		}
		label := "the unnamed mode"
		if name != "" {
			label = "the mode " + name
		}
		return fmt.Errorf("XTSE3085: %s of xsl:%s has no xsl:mode declaration, which xsl:package requires without declared-modes=\"no\" (line %d)", label, elt.Name, elt.Line)
	}
	for _, child := range elt.Children() {
		if c, ok := child.(*goxml.Element); ok {
			if err := cc.checkDeclaredModes(c); err != nil {
				return err
			}
		}
	}
	return nil
}

// mode returns the mode with the canonical name. A new mode has the templates
// with mode="#all" seen so far.
func (cc *compileContext) mode(name string) *Mode {
	mode, ok := cc.ss.Modes[name]
	if !ok {
		mode = NewMode(name, &TextOnlyCopyRuleSet{})
		cc.ss.Modes[name] = mode
		cc.addAllModeRules(mode)
	}
	return mode
}

// initial returns the mode for the start of the transformation. name is
// TransformOptions.InitialMode.
func (ss *Stylesheet) initial(name string) (*Mode, error) {
	canonical, ok := ss.initialMode, true
	switch name = strings.TrimSpace(name); name {
	case "", "#default":
	case "#unnamed":
		canonical = ""
	default:
		canonical, ok = canonicalVariableName(name, ss.Namespaces)
	}
	mode, found := ss.Modes[canonical]
	switch {
	case ok && !found && canonical == ss.initialMode:
		return ss.UndeclaredMode, nil
	case !ok || !found:
		return nil, fmt.Errorf("XTDE0045: initial mode '%s' is not declared in the stylesheet", name)
	case mode.private && canonical != "" && canonical != ss.initialMode:
		return nil, fmt.Errorf("XTDE0045: the mode '%s' is private, so it cannot be the initial mode", name)
	}
	return mode, nil
}
