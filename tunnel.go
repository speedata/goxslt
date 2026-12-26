package goxslt

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// Tunnel parameters (XSLT 3.0 §10.1.2). A tunnel parameter is passed on by
// every template, until a template that declares it uses it.
// TransformContext.tunnelParams holds the tunnel parameters that were passed
// to the current template. The map is shared between templates and must not be
// changed: an instruction that adds parameters makes a new one.

// tunnelName returns the expanded name of the parameter that elt (xsl:param or
// xsl:with-param) declares or passes, or "" if it is no tunnel parameter.
func tunnelName(elt *goxml.Element) (string, error) {
	tunnel, err := booleanAttr(elt, "xsl:"+elt.Name, "tunnel", false)
	if err != nil || !tunnel {
		return "", err
	}
	name := strings.TrimSpace(attrValue(elt, "name"))
	if strings.HasPrefix(name, "Q{") {
		return strings.TrimPrefix(name[1:], "{}"), nil
	}
	return expandQName(name, elt.Namespaces), nil
}

// rejectTunnelParams reports a tunnel parameter where only templates may
// declare one.
func rejectTunnelParams(params []TemplateParam, where string) error {
	for _, p := range params {
		if p.Tunnel != "" {
			return fmt.Errorf("XTSE0020: parameter $%s of %s must not be a tunnel parameter", p.Name, where)
		}
	}
	return nil
}

// enterTemplate makes the given tunnel parameters the current ones. The
// returned function restores the previous ones.
func (ctx *TransformContext) enterTemplate(tunnel map[string]goxpath.Sequence) func() {
	saved := ctx.tunnelParams
	ctx.tunnelParams = tunnel
	return func() { ctx.tunnelParams = saved }
}

// evalWithParams evaluates xsl:with-param elements in the caller's context. It
// returns the values of the ordinary parameters by name, and the tunnel
// parameters for the called template: the current ones, overridden by those in
// withParams.
func (ctx *TransformContext) evalWithParams(withParams []XSLWithParam) (values, tunnel map[string]goxpath.Sequence, err error) {
	tunnel = ctx.tunnelParams
	copied := false
	for _, wp := range withParams {
		val, err := ctx.evalBindingIn(wp.DefaultCollation, wp.Select, wp.Children, wp.As, "XTTE0570")
		if err != nil {
			return nil, nil, fmt.Errorf("xsl:with-param name='%s': %w", wp.Name, err)
		}
		if wp.Tunnel == "" {
			if values == nil {
				values = make(map[string]goxpath.Sequence, len(withParams))
			}
			values[wp.Name] = val
			continue
		}
		if !copied {
			copied = true
			if tunnel = maps.Clone(tunnel); tunnel == nil {
				tunnel = make(map[string]goxpath.Sequence)
			}
		}
		tunnel[wp.Tunnel] = val
	}
	return values, tunnel, nil
}

// processBuiltIn runs the built-in rule of the current mode for the item. The
// rule passes the parameters on to the templates it applies (§6.7).
func (ctx *TransformContext) processBuiltIn(mode *Mode, item goxpath.Item, values map[string]goxpath.Sequence) error {
	if mode.BuiltInRules == nil {
		return nil
	}
	if node, ok := item.(goxml.XMLNode); ok {
		saved := ctx.builtInParams
		ctx.builtInParams = values
		defer func() { ctx.builtInParams = saved }()
		return mode.BuiltInRules.Process(node, ctx)
	}
	if _, ok := mode.BuiltInRules.(*ShallowCopyRuleSet); ok {
		return ctx.appendItem(item)
	}
	switch t := item.(type) {
	case *goxpath.XPathArray:
		var members goxpath.Sequence
		for _, member := range t.Members {
			members = append(members, member...)
		}
		return ctx.applyTemplates(mode, members, values)
	case *goxpath.XPathMap, *goxpath.XPathFunction:
		return nil
	}
	ctx.appendText(goxpath.ItemStringvalue(item))
	return nil
}

// checkCallParams checks the ordinary parameters of the xsl:call-template
// instructions in the stylesheet modules. A call must pass all required
// parameters (XTSE0690) and, unless in backwards compatible mode, only
// parameters that the template declares (XTSE0680).
func (cc *compileContext) checkCallParams() error {
	for _, root := range cc.modules {
		if err := cc.checkCallParamsIn(root, false); err != nil {
			return err
		}
	}
	return nil
}

func (cc *compileContext) checkCallParamsIn(elt *goxml.Element, compat bool) error {
	isXSL := elt.Namespaces[elt.Prefix] == xslNS
	if isXSL && elt.Name == "fallback" {
		return nil
	}
	for _, attr := range elt.Attributes() {
		if attr.Name == "version" && (isXSL && attr.Namespace == "" || !isXSL && attr.Namespace == xslNS) {
			if v, err := strconv.ParseFloat(strings.TrimSpace(attr.Value), 64); err == nil {
				compat = v < 2
			}
		}
	}
	if isXSL && elt.Name == "call-template" {
		if tmpl, ok := cc.ss.NamedTemplates[attrValue(elt, "name")]; ok {
			if err := checkCall(elt, tmpl, compat); err != nil {
				return err
			}
		}
	}
	for _, child := range elt.Children() {
		if c, ok := child.(*goxml.Element); ok {
			if err := cc.checkCallParamsIn(c, compat); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkCall(call *goxml.Element, tmpl *TemplateBody, compat bool) error {
	declared := make(map[string]bool)
	for _, p := range tmpl.Params {
		if p.Tunnel == "" {
			declared[p.Name] = true
		}
	}
	passed := make(map[string]bool)
	for _, child := range call.Children() {
		wp, ok := child.(*goxml.Element)
		if !ok || wp.Namespaces[wp.Prefix] != xslNS || wp.Name != "with-param" {
			continue
		}
		tunnel, err := tunnelName(wp)
		if err != nil {
			return err
		}
		if tunnel != "" {
			continue
		}
		name := attrValue(wp, "name")
		passed[name] = true
		if !declared[name] && !compat {
			return fmt.Errorf("XTSE0680: template '%s' has no parameter $%s (line %d)", attrValue(call, "name"), name, wp.Line)
		}
	}
	for _, p := range tmpl.Params {
		if p.Required && p.Tunnel == "" && !passed[p.Name] {
			return fmt.Errorf("XTSE0690: call of template '%s' lacks the required parameter $%s (line %d)", attrValue(call, "name"), p.Name, call.Line)
		}
	}
	return nil
}
