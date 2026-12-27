package goxslt

import (
	"fmt"

	"github.com/speedata/goxml"
)

// OutputProperties holds xsl:output settings.
type OutputProperties struct {
	Method             string // "xml", "html", "text"
	Indent             bool
	Version            string
	OmitXMLDeclaration bool // omit-xml-declaration="yes" → true
}

// outputAttributes are the attributes of xsl:output and xsl:result-document
// that OutputProperties supports.
var outputAttributes = []string{"method", "indent", "version", "omit-xml-declaration"}

func (o *OutputProperties) set(attr, value string) {
	switch attr {
	case "method":
		o.Method = value
	case "indent":
		o.Indent = isYes(value)
	case "version":
		o.Version = value
	case "omit-xml-declaration":
		o.OmitXMLDeclaration = isYes(value)
	}
}

// compileOutput adds an xsl:output declaration to the output definition with
// its name, or to the unnamed one. Declarations with the same name are merged,
// the last one wins.
func (cc *compileContext) compileOutput(elt *goxml.Element) {
	output := &cc.ss.Output
	if name := attrValue(elt, "name"); name != "" {
		name = expandAttributeSetName(name, elt.Namespaces)
		output = cc.ss.namedOutputs[name]
		if output == nil {
			output = &OutputProperties{Method: "xml"}
			if cc.ss.namedOutputs == nil {
				cc.ss.namedOutputs = make(map[string]*OutputProperties)
			}
			cc.ss.namedOutputs[name] = output
		}
	}
	for _, attr := range outputAttributes {
		if value := attrValue(elt, attr); value != "" {
			output.set(attr, value)
		}
	}
}

// outputProperties returns the properties for the result document: those of the
// output definition that format names, or of the unnamed one, and the
// attributes of the instruction.
func (instr *XSLResultDocument) outputProperties(ctx *TransformContext) (OutputProperties, error) {
	output := ctx.Stylesheet.Output
	if len(instr.Format.Parts) > 0 {
		name, err := ctx.evalAVT(instr.Format)
		if err != nil {
			return output, fmt.Errorf("xsl:result-document format: %w", err)
		}
		named, ok := ctx.Stylesheet.namedOutputs[expandAttributeSetName(name, instr.namespaces)]
		if !ok {
			return output, fmt.Errorf("XTDE1460: xsl:result-document: there is no xsl:output with the name '%s'", name)
		}
		output = *named
	}
	for _, attr := range outputAttributes {
		avt, ok := instr.output[attr]
		if !ok {
			continue
		}
		value, err := ctx.evalAVT(avt)
		if err != nil {
			return output, fmt.Errorf("xsl:result-document %s: %w", attr, err)
		}
		output.set(attr, value)
	}
	return output, nil
}
