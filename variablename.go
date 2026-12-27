package goxslt

import (
	"fmt"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// Names of variables and parameters. The compiled stylesheet has the name
// Q{uri}local for a variable in a namespace, which does not depend on the
// prefix. goxpath finds it for each reference with a prefix that is bound to the
// namespace. A name without a prefix is in no namespace and stays as it is.

// variableName returns the name attribute of elt, a variable-binding element or
// xsl:with-param.
func variableName(elt *goxml.Element) (string, error) {
	name := strings.TrimSpace(attrValue(elt, "name"))
	if name == "" {
		return "", fmt.Errorf("XTSE0010: xsl:%s missing name attribute (line %d)", elt.Name, elt.Line)
	}
	canonical, ok := canonicalVariableName(name, elt.Namespaces)
	if !ok {
		return "", fmt.Errorf("XTSE0280: xsl:%s name='%s': undeclared namespace prefix (line %d)", elt.Name, name, elt.Line)
	}
	return canonical, nil
}

// canonicalVariableName returns the name in the form Q{uri}local or, if it is in
// no namespace, local. ok is false if the prefix is not bound.
func canonicalVariableName(name string, namespaces map[string]string) (canonical string, ok bool) {
	if rest, found := strings.CutPrefix(name, "Q{"); found {
		uri, local, _ := strings.Cut(rest, "}")
		if uri = strings.Join(strings.Fields(uri), " "); uri == "" {
			return local, true
		}
		return "Q{" + uri + "}" + local, true
	}
	prefix, local, found := strings.Cut(name, ":")
	if !found {
		return name, true
	}
	uri, ok := namespaces[prefix]
	if !ok {
		uri, ok = predefinedNamespaces[prefix]
	}
	return "Q{" + uri + "}" + local, ok
}

// suppliedParam returns the value that the caller of the transformation supplies
// for the parameter with the canonical name: either under this name or under the
// name as it is written in the stylesheet.
func suppliedParam(params map[string]goxpath.Sequence, name, written string) (goxpath.Sequence, bool) {
	value, ok := params[name]
	if !ok {
		value, ok = params[written]
	}
	return value, ok
}
