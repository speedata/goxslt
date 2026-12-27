package goxslt

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// outputInstance returns the properties for the result document: those of the
// output definition that format names, or of the unnamed one, overridden by the
// attributes of the instruction and then by its parameter document.
func (instr *XSLResultDocument) outputInstance(ctx *TransformContext) (*outputInstance, error) {
	name := ""
	if len(instr.Format.Parts) > 0 {
		var err error
		if name, err = ctx.evalAVT(instr.Format); err != nil {
			return nil, fmt.Errorf("xsl:result-document format: %w", err)
		}
	}
	def := ctx.Stylesheet.outputs[expandAttributeSetName(strings.TrimSpace(name), instr.namespaces)]
	if def == nil {
		if name != "" {
			return nil, fmt.Errorf("XTDE1460: xsl:result-document: there is no xsl:output with the name '%s'", name)
		}
		def = newOutputDefinition()
	}
	def = def.clone()
	// The attributes override those of the output definition.
	for _, attr := range slices.Sorted(maps.Keys(instr.output)) {
		value, err := ctx.evalAVT(instr.output[attr])
		if err != nil {
			return nil, fmt.Errorf("xsl:result-document %s: %w", attr, err)
		}
		s := outputSetting{value: value, namespaces: instr.namespaces}
		if err := s.check(attr); err != nil {
			return nil, fmt.Errorf("XTDE0030: xsl:result-document: %w", err)
		}
		def.set(attr, s)
	}
	if instr.characterMaps != "" {
		def.set("use-character-maps", outputSetting{value: instr.characterMaps, namespaces: instr.namespaces})
	}
	if len(instr.parameterDocument.Parts) > 0 {
		href, err := ctx.evalAVT(instr.parameterDocument)
		if err != nil {
			return nil, fmt.Errorf("xsl:result-document parameter-document: %w", err)
		}
		doc, err := ctx.loadDocument(strings.TrimSpace(href), ctx.baseURI())
		if err == nil {
			err = def.setDocument(doc, 0)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("xsl:result-document parameter-document: %w", err)
		}
	}
	return def.instance(ctx.Stylesheet)
}

// resultDocument is a result document under construction.
type resultDocument struct {
	doc    *goxml.XMLDocument
	list   *itemList // set if the result is not a tree
	output *outputInstance
}

func newResultDocument(o *outputInstance, baseURI string) *resultDocument {
	r := &resultDocument{doc: &goxml.XMLDocument{BaseURI: baseURI}, output: o}
	if o.raw {
		r.list = &itemList{}
	}
	return r
}

// appender returns the output for the content of the result document.
func (r *resultDocument) appender() goxml.Appender {
	if r.list != nil {
		return r.list
	}
	return r.doc
}

// empty reports whether nothing was written to the result document.
func (r *resultDocument) empty() bool {
	return len(r.doc.Children()) == 0 && (r.list == nil || len(r.list.items) == 0)
}

// finish completes the document and returns its items, nil if it is a tree.
func (r *resultDocument) finish(tc *TransformContext) (goxpath.Sequence, OutputProperties) {
	if r.list == nil {
		finishTree(r.doc)
		return nil, r.output.resolve(r.doc)
	}
	items := r.list.finished()
	if items == nil {
		items = goxpath.Sequence{}
	}
	// The tree for the callers that do not know Items. It does not exist if
	// there are maps or functions.
	tc.pushOutput(r.doc)
	if err := tc.appendSequence(items); err != nil {
		r.doc = &goxml.XMLDocument{BaseURI: r.doc.BaseURI}
	}
	tc.popOutput()
	finishTree(r.doc)
	return items, r.output.resolve(r.doc)
}

// serializeText serializes a result document. items is nil if doc is the
// complete result. The parameters are for the encoding of the text.
func serializeText(doc *goxml.XMLDocument, items goxpath.Sequence, output OutputProperties) (string, *goxpath.SerializationParams, error) {
	p, err := output.serializationParams()
	if err != nil {
		return "", nil, err
	}
	if items == nil {
		items = goxpath.Sequence{doc}
	}
	text, err := p.Serialize(items)
	if err != nil {
		return "", nil, err
	}
	// With indent="yes", markup ends with a newline. Only markup can end with
	// '>', because the character is escaped in text.
	switch output.Method {
	case "", "xml", "html", "xhtml":
		if output.Indent && !output.indentIsDefault && strings.HasSuffix(text, ">") {
			text += "\n"
		}
	}
	return text, p, nil
}

// serialize returns the bytes of a result document. items is like in
// serializeText.
func serialize(doc *goxml.XMLDocument, items goxpath.Sequence, output OutputProperties) ([]byte, error) {
	text, p, err := serializeText(doc, items, output)
	if err != nil {
		return nil, err
	}
	return p.Encode(text)
}

// Serialize returns the primary result in the encoding of its output
// properties.
func (r *TransformResult) Serialize() ([]byte, error) {
	return serialize(r.Document, r.Items, r.Output)
}

// SerializeSecondary returns the secondary result document with the given URI
// in the encoding of its output properties.
func (r *TransformResult) SerializeSecondary(href string) ([]byte, error) {
	doc, ok := r.SecondaryDocuments[href]
	if !ok {
		return nil, fmt.Errorf("there is no result document %q", href)
	}
	return serialize(doc, r.SecondaryItems[href], r.SecondaryOutputs[href])
}

// Serialize converts a document to bytes with the given output properties.
func Serialize(doc *goxml.XMLDocument, output OutputProperties) ([]byte, error) {
	return serialize(doc, nil, output)
}
