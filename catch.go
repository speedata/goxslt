package goxslt

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// The errors attribute and the variables of xsl:catch (XSLT 3.0 §8.3).

// ErrorTest is a name test for error codes in the errors attribute of
// xsl:catch. "*" stands for any namespace or any local name.
type ErrorTest struct {
	Namespace string
	Local     string
}

func (t ErrorTest) matches(code goxpath.XSQName) bool {
	return (t.Namespace == "*" || t.Namespace == code.Namespace) && (t.Local == "*" || t.Local == code.Localname)
}

// compileErrorTests returns the name tests in the errors attribute of the
// xsl:catch element elt, nil for all errors. A name without a prefix is in no
// namespace.
func compileErrorTests(elt *goxml.Element) ([]ErrorTest, error) {
	var tests []ErrorTest
	for name := range strings.FieldsSeq(attrValue(elt, "errors")) {
		test := ErrorTest{Local: name}
		if name == "*" {
			test.Namespace = "*"
		} else if rest, ok := strings.CutPrefix(name, "Q{"); ok {
			test.Namespace, test.Local, _ = strings.Cut(rest, "}")
		} else if prefix, local, ok := strings.Cut(name, ":"); ok {
			test.Namespace, test.Local = "*", local
			if prefix != "*" {
				if test.Namespace, ok = elt.Namespaces[prefix]; !ok {
					return nil, fmt.Errorf("XTSE0280: xsl:catch errors='%s': undeclared namespace prefix (line %d)", name, elt.Line)
				}
			}
		}
		tests = append(tests, test)
	}
	return tests, nil
}

// catches reports whether the xsl:catch is for errors with the code.
func (catch *XSLCatch) catches(code goxpath.XSQName) bool {
	for _, test := range catch.Errors {
		if test.matches(code) {
			return true
		}
	}
	return len(catch.Errors) == 0
}

// errorInfo is what the variables of xsl:catch tell about an error.
type errorInfo struct {
	code        goxpath.XSQName
	description string
	value       goxpath.Sequence
	location    location
}

// errorVariables are the local names of the variables in xsl:catch.
var errorVariables = []string{"code", "description", "value", "module", "line-number", "column-number"}

// errorVariable returns the name of a variable in xsl:catch, see variableName.
func errorVariable(local string) string {
	return "Q{" + goxpath.ErrorNamespace + "}" + local
}

// Most errors of goxslt are text that starts with the code or has it after a
// description of the instruction.
var (
	leadingErrorCode = regexp.MustCompile(`(?s)^([A-Z]{4}[0-9]{4})(?:: *(.*))?$`)
	innerErrorCode   = regexp.MustCompile(`(?s)\b([A-Z]{4}[0-9]{4}): *(.*)$`)
)

// newErrorInfo examines an error. An instruction adds text to the errors that
// it passes on, and sometimes a code of its own. The outermost code counts.
func newErrorInfo(err error) errorInfo {
	info := errorInfo{description: err.Error()}
	var located *locatedError
	if errors.As(err, &located) {
		info.location = located.location
	}
	standard := func(code string) goxpath.XSQName {
		return (&goxpath.XPathError{Code: code}).QName()
	}
	for e := err; e != nil; e = errors.Unwrap(e) {
		if _, ok := e.(*locatedError); ok {
			continue // has the text of the error in it
		}
		if xerr, ok := e.(*goxpath.XPathError); ok {
			info.code, info.description, info.value = xerr.QName(), xerr.Description, xerr.Value
			return info
		}
		if m := leadingErrorCode.FindStringSubmatch(e.Error()); m != nil {
			info.code, info.description = standard(m[1]), m[2]
			return info
		}
	}
	if m := innerErrorCode.FindStringSubmatch(err.Error()); m != nil {
		info.code, info.description = standard(m[1]), m[2]
		return info
	}
	info.code = standard("FOER0000") // unidentified error
	return info
}

// variable returns the value of a variable in xsl:catch.
func (info *errorInfo) variable(local string) goxpath.Sequence {
	switch {
	case local == "code":
		return goxpath.Sequence{info.code}
	case local == "description" && info.description != "":
		return goxpath.Sequence{info.description}
	case local == "value" && info.value != nil:
		return info.value
	case local == "module" && info.location.module != "":
		return goxpath.Sequence{info.location.module}
	case local == "line-number" && info.location.line > 0:
		return goxpath.Sequence{info.location.line}
	case local == "column-number" && info.location.column > 0:
		return goxpath.Sequence{info.location.column}
	}
	return goxpath.Sequence{}
}

// execute evaluates the xsl:catch for the error.
func (catch *XSLCatch) execute(ctx *TransformContext, info *errorInfo) error {
	start := len(ctx.replacedVars)
	defer func() { ctx.leaveScope(start) }()
	for _, local := range errorVariables {
		ctx.declareVariable(errorVariable(local), info.variable(local))
	}
	if catch.Select != "" {
		result, err := ctx.evalXPath(catch.Select)
		if err != nil {
			return fmt.Errorf("xsl:catch select='%s': %w", catch.Select, err)
		}
		return ctx.appendSequence(result)
	}
	return ctx.executeAll(catch.Children)
}
