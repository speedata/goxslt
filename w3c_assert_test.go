package goxslt

import (
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// w3cOutcome is what a test case produced: an error, or a result.
type w3cOutcome struct {
	name    string
	baseDir string
	err     error // of the compilation or the transformation

	doc        *goxml.XMLDocument
	tree       string // the result as XML, for the assertions about the tree
	serialized string
	serErr     error
	secondary  map[string]*w3cOutcome // by href

	namespaces map[string]string // declared by the assertions being evaluated, by prefix
}

// setResult stores the result of a transformation.
func (o *w3cOutcome) setResult(res *TransformResult) {
	o.setDocument(res.Document, res.Items, res.Output)
	o.secondary = make(map[string]*w3cOutcome)
	for href, doc := range res.SecondaryDocuments {
		so := &w3cOutcome{name: o.name, baseDir: o.baseDir}
		so.setDocument(doc, res.SecondaryItems[href], res.SecondaryOutputs[href])
		o.secondary[href] = so
	}
}

func (o *w3cOutcome) setDocument(doc *goxml.XMLDocument, items goxpath.Sequence, output OutputProperties) {
	o.doc = doc
	o.tree = SerializeResult(doc)
	o.serialized, _, o.serErr = serializeText(doc, items, output)
	if o.serErr == nil {
		// Some tests look at the byte order mark.
		if data, err := serialize(doc, items, output); err == nil && strings.HasPrefix(string(data), "\uFEFF") {
			o.serialized = string(data)
		}
	}
}

// errorCode returns the code if a is only satisfied by an error with this code,
// otherwise "".
func (a w3cAssertion) errorCode() string {
	if len(a.Children) == 1 {
		return a.Children[0].errorCode()
	}
	if a.XMLName.Local == "error" {
		return a.Code
	}
	return ""
}

// check evaluates an assertion of the catalog. Error codes are not compared.
func (o *w3cOutcome) check(a w3cAssertion) (bool, string) {
	defer func(outer map[string]string) { o.namespaces = outer }(o.namespaces)
	for _, attr := range a.Attrs {
		if attr.Name.Space == "xmlns" {
			o.namespaces = maps.Clone(o.namespaces)
			if o.namespaces == nil {
				o.namespaces = make(map[string]string)
			}
			o.namespaces[attr.Name.Local] = attr.Value
		}
	}
	kind := a.XMLName.Local
	switch kind {
	case "result", "all-of":
		for _, child := range a.Children {
			if ok, reason := o.check(child); !ok {
				return false, reason
			}
		}
		return len(a.Children) > 0, "no assertion"
	case "any-of":
		reasons := []string{"any-of: no match"}
		for _, child := range a.Children {
			ok, reason := o.check(child)
			if ok {
				return true, ""
			}
			reasons = append(reasons, reason)
		}
		return false, strings.Join(reasons, "; ")
	case "not":
		ok, reason := o.check(a.Children[0])
		return !ok && !strings.Contains(reason, "unsupported assertion"), "not: assertion is true"
	case "error":
		return o.err != nil, "expected error but succeeded: " + a.Code
	case "assert-serialization-error":
		return o.err != nil || o.serErr != nil, "expected error but succeeded: " + a.Code
	case "assert-message", "assert-posture-and-sweep", "assert-warning":
		return o.err == nil, w3cErrText(o.err)
	}

	if o.err != nil {
		return false, w3cErrText(o.err)
	}
	switch kind {
	case "assert-result-document":
		so := o.secondary[a.URI]
		if so == nil {
			return false, "no result document " + a.URI
		}
		so.namespaces = o.namespaces
		for _, child := range a.Children {
			if ok, reason := so.check(child); !ok {
				return false, a.URI + ": " + reason
			}
		}
		return true, ""
	case "assert-xml":
		expected, err := w3cResolveAssertXML(a, o.baseDir)
		if err != nil {
			return false, "resolve expected: " + err.Error()
		}
		return w3cXMLEqual(o.tree, expected, a, w3cWhitespaceInsensitive[o.name]), "xml mismatch"
	case "assert":
		return w3cCheckAssert(a.Text, o.doc, o.namespaces)
	case "assert-string-value":
		got, expected := strings.TrimSpace(o.doc.Stringvalue()), strings.TrimSpace(a.Text)
		if a.Normalize == "yes" {
			got, expected = strings.Join(strings.Fields(got), " "), strings.Join(strings.Fields(expected), " ")
		}
		return got == expected, "string value mismatch"
	}
	if o.serErr != nil {
		return false, "serialize: " + o.serErr.Error()
	}
	got := o.serialized
	switch kind {
	case "assert-serialization":
		expected := a.Text
		if a.File != "" {
			data, err := os.ReadFile(filepath.Join(o.baseDir, a.File))
			if err != nil {
				return false, err.Error()
			}
			expected = strings.ReplaceAll(string(data), "\r", "")
		}
		return got == expected, "serialization differs: got " + got + " WANT " + expected
	case "serialization-matches":
		re, err := goxpath.CompileRegex(a.Text, a.Flags)
		if err != nil {
			return false, "invalid regex: " + err.Error()
		}
		return re.MatchString(got), "serialization mismatch: got " + got + " WANT " + a.Text
	}
	return false, "unsupported assertion type: " + kind
}

func w3cErrText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func w3cCheckAssert(xpath string, doc *goxml.XMLDocument, namespaces map[string]string) (bool, string) {
	np := &goxpath.Parser{Ctx: goxpath.NewContext(doc)}
	np.Ctx.SetContextSequence(goxpath.Sequence{doc})
	np.Ctx.Namespaces["j"] = "http://www.w3.org/2005/xpath-functions"
	maps.Copy(np.Ctx.Namespaces, namespaces)
	np.SetVariable("result", goxpath.Sequence{doc})
	seq, err := np.Evaluate(xpath)
	if err != nil {
		return false, "assert eval: " + err.Error()
	}
	ok, err := goxpath.BooleanValue(seq)
	if err != nil {
		return false, "assert bool: " + err.Error()
	}
	return ok, "assert false: " + xpath
}
