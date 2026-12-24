package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

const initialModeXSLT = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:variable name="temp"><vimble/></xsl:variable>
  <xsl:template match="/" mode="a b">
    <out><xsl:apply-templates select="$temp/*"/></out>
  </xsl:template>
  <xsl:template match="/">
    <default/>
  </xsl:template>
  <xsl:template match="item" mode="a">
    <a><xsl:value-of select="."/></a>
  </xsl:template>
  <xsl:template match="*">
    <xsl:copy/>
  </xsl:template>
  <xsl:template match="item" mode="#all" priority="-1">
    <all/>
  </xsl:template>
</xsl:stylesheet>`

// transformWithOpts runs xslt on xmlData. A non-empty sel is evaluated
// against the source document and becomes the initial match selection.
func transformWithOpts(t *testing.T, xmlData, xslt, sel string, opts TransformOptions) (string, error) {
	t.Helper()
	sourceDoc, err := goxml.Parse(strings.NewReader(xmlData))
	if err != nil {
		t.Fatal("parsing XML:", err)
	}
	xsltDoc, err := goxml.Parse(strings.NewReader(xslt))
	if err != nil {
		t.Fatal("parsing XSLT:", err)
	}
	ss, err := Compile(xsltDoc)
	if err != nil {
		t.Fatal("compiling:", err)
	}
	if sel != "" {
		np := &goxpath.Parser{Ctx: goxpath.NewContext(sourceDoc)}
		seq, err := np.Evaluate(sel)
		if err != nil {
			t.Fatal(err)
		}
		opts.InitialMatchSelection = seq
	}
	res, err := TransformWithOptions(ss, sourceDoc, opts)
	if err != nil {
		return "", err
	}
	return SerializeResult(res.Document), nil
}

func TestInitialMode(t *testing.T) {
	src := `<doc><item>1</item><item>2</item></doc>`
	tests := []struct {
		name string
		mode string
		sel  string
		want string
	}{
		{"none", "", "", "<default />"},
		{"default", "#default", "", "<default />"},
		{"unnamed", "#unnamed", "", "<default />"},
		// apply-templates without mode uses the default mode, not mode b.
		{"b", "b", "", "<out><vimble /></out>"},
		{"selection", "a", "//item", "<a>1</a><a>2</a>"},
		// Built-in rules continue in the initial mode.
		{"builtin", "b", "/doc", "<all /><all />"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := transformWithOpts(t, src, initialModeXSLT, tt.sel, TransformOptions{InitialMode: tt.mode})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestInitialModeErrors(t *testing.T) {
	src := `<doc/>`
	tests := []struct {
		name string
		opts TransformOptions
		want string
	}{
		{"undeclared", TransformOptions{InitialMode: "nope"}, "XTDE0045"},
		{"with template", TransformOptions{InitialMode: "a", InitialTemplate: "main"}, "cannot be combined"},
		{"atomic selection", TransformOptions{InitialMode: "a", InitialMatchSelection: goxpath.Sequence{42}}, "only nodes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := transformWithOpts(t, src, initialModeXSLT, "", tt.opts)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got error %v, want %s", err, tt.want)
			}
		})
	}
}
