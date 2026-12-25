package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

func TestOnEmptyAndOnNonEmpty(t *testing.T) {
	result := runXSLT(t, `<doc><item>a</item><item>b</item></doc>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:template match="/">
    <out>
      <a><xsl:on-empty select="'none'"/></a>
      <b><xsl:value-of select="''"/><xsl:sequence select="''"/><xsl:on-empty>none</xsl:on-empty></b>
      <c><xsl:comment/><xsl:on-empty select="'none'"/></c>
      <d><xsl:attribute name="x">1</xsl:attribute><xsl:on-empty select="'none'"/></d>
      <e>
        <xsl:on-non-empty><h/></xsl:on-non-empty>
        <xsl:for-each select="doc/item"><i/></xsl:for-each>
        <xsl:on-non-empty select="'end'"/>
        <xsl:on-empty select="'none'"/>
      </e>
      <f>
        <xsl:on-non-empty><h/></xsl:on-non-empty>
        <xsl:for-each select="doc/nothing"><i/></xsl:for-each>
        <xsl:on-empty select="'none'"/>
      </f>
      <g>
        <xsl:variable name="v" select="1"/>
        <xsl:on-non-empty select="$v"/>
        <xsl:variable name="v" select="2"/>
        <xsl:sequence select="$v"/>
      </g>
    </out>
  </xsl:template>
</xsl:stylesheet>`)
	for _, want := range []string{
		`<a>none</a>`, `<b>none</b>`, `<c><!----></c>`, `<d x="1" />`,
		`<e><h /><i /><i />end</e>`, `<f>none</f>`, `<g>1 2</g>`,
	} {
		if !strings.Contains(result, want) {
			t.Errorf("missing %s in %s", want, result)
		}
	}
}

// The ordinary instructions of a sequence constructor with xsl:on-empty run
// only once, also when their result is discarded.
func TestOnEmptyRunsInstructionsOnce(t *testing.T) {
	var messages []string
	ss := compileString(t, `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:template match="/">
    <out><xsl:message>m</xsl:message><xsl:on-empty select="'none'"/></out>
  </xsl:template>
</xsl:stylesheet>`)
	doc, _ := goxml.Parse(strings.NewReader(`<doc/>`))
	res, err := TransformWithOptions(ss, doc, TransformOptions{MessageHandler: func(text string, _ bool) {
		messages = append(messages, text)
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 {
		t.Errorf("want 1 message, got %d", len(messages))
	}
	if got := SerializeResult(res.Document); !strings.Contains(got, `<out>none</out>`) {
		t.Errorf("got %s", got)
	}
}

func TestOnEmptyMustBeLast(t *testing.T) {
	xslt := `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:template match="/"><out><xsl:on-empty select="1"/><a/></out></xsl:template>
</xsl:stylesheet>`
	doc, err := goxml.Parse(strings.NewReader(xslt))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(doc); err == nil || !strings.Contains(err.Error(), "XTSE0010") {
		t.Errorf("want XTSE0010, got %v", err)
	}
}

func TestWherePopulated(t *testing.T) {
	result := runXSLT(t, `<doc/>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:template match="/">
    <out>
      <xsl:where-populated>
        <keep>x</keep>
        <drop a="1"/>
        <xsl:comment/>
        <xsl:sequence select="'', 'y', 0"/>
      </xsl:where-populated>
    </out>
  </xsl:template>
</xsl:stylesheet>`)
	if want := `<out><keep>x</keep>y 0</out>`; !strings.Contains(result, want) {
		t.Errorf("want %s in %s", want, result)
	}
}

// xsl:fallback inside an instruction the processor knows is ignored.
func TestFallbackIgnoredInKnownInstruction(t *testing.T) {
	result := runXSLT(t, `<doc/>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:template match="/">
    <out><xsl:sequence select="1"><xsl:fallback>no</xsl:fallback></xsl:sequence><xsl:fallback>no</xsl:fallback></out>
  </xsl:template>
</xsl:stylesheet>`)
	if want := `<out>1</out>`; !strings.Contains(result, want) {
		t.Errorf("want %s in %s", want, result)
	}
}
