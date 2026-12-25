package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

func TestAttributeSetOnLiteralElement(t *testing.T) {
	result := runXSLT(t, `<doc/>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:attribute-set name="base">
    <xsl:attribute name="a">base</xsl:attribute>
    <xsl:attribute name="b">base</xsl:attribute>
  </xsl:attribute-set>
  <xsl:attribute-set name="derived" use-attribute-sets="base">
    <xsl:attribute name="b">derived</xsl:attribute>
    <xsl:attribute name="c" select="name(/*)"/>
  </xsl:attribute-set>
  <xsl:template match="/">
    <out xsl:use-attribute-sets="derived" c="lre"/>
  </xsl:template>
</xsl:stylesheet>`)
	for _, want := range []string{`a="base"`, `b="derived"`, `c="lre"`} {
		if !strings.Contains(result, want) {
			t.Errorf("missing %s in %s", want, result)
		}
	}
	if strings.Contains(result, "use-attribute-sets") {
		t.Errorf("xsl:use-attribute-sets copied to the result: %s", result)
	}
}

func TestAttributeSetOnElementAndCopy(t *testing.T) {
	result := runXSLT(t, `<doc><item/></doc>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:attribute-set name="s">
    <xsl:attribute name="x">1</xsl:attribute>
  </xsl:attribute-set>
  <xsl:template match="/">
    <xsl:copy use-attribute-sets="s">
      <out>
        <xsl:element name="e" use-attribute-sets="s">
          <xsl:attribute name="x">2</xsl:attribute>
        </xsl:element>
        <xsl:apply-templates select="doc/item"/>
      </out>
    </xsl:copy>
  </xsl:template>
  <xsl:template match="item">
    <xsl:copy use-attribute-sets="s"/>
  </xsl:template>
</xsl:stylesheet>`)
	for _, want := range []string{`<out>`, `<e x="2"`, `<item x="1"`} {
		if !strings.Contains(result, want) {
			t.Errorf("missing %s in %s", want, result)
		}
	}
}

// Several declarations with the same name are merged, and only global
// variables are visible inside an attribute set.
func TestAttributeSetMergeAndScope(t *testing.T) {
	result := runXSLT(t, `<doc/>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"
    xmlns:p="urn:p">
  <xsl:variable name="v" select="'global'"/>
  <xsl:attribute-set name="p:s">
    <xsl:attribute name="one" select="$v"/>
  </xsl:attribute-set>
  <xsl:attribute-set name="Q{urn:p}s">
    <xsl:attribute name="two" select="'a', 'b'" separator="-"/>
  </xsl:attribute-set>
  <xsl:template match="/">
    <xsl:variable name="v" select="'local'"/>
    <out xmlns:q="urn:p" xsl:use-attribute-sets="q:s"/>
  </xsl:template>
</xsl:stylesheet>`)
	for _, want := range []string{`one="global"`, `two="a-b"`} {
		if !strings.Contains(result, want) {
			t.Errorf("missing %s in %s", want, result)
		}
	}
}

func TestAttributeSetStaticErrors(t *testing.T) {
	tests := []struct {
		name, body, code string
	}{
		{"unknown set", `<xsl:template match="/"><out xsl:use-attribute-sets="nope"/></xsl:template>`, "XTSE0710"},
		{"unknown used set", `<xsl:attribute-set name="a" use-attribute-sets="nope"/>`, "XTSE0710"},
		{"cycle", `<xsl:attribute-set name="a" use-attribute-sets="b"/>
		           <xsl:attribute-set name="b" use-attribute-sets="a"/>`, "XTSE0720"},
		{"bad child", `<xsl:attribute-set name="a"><xsl:value-of select="1"/></xsl:attribute-set>`, "XTSE0010"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			xslt := `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">` +
				tt.body + `</xsl:stylesheet>`
			doc, err := goxml.Parse(strings.NewReader(xslt))
			if err != nil {
				t.Fatal(err)
			}
			_, err = Compile(doc)
			if err == nil || !strings.Contains(err.Error(), tt.code) {
				t.Errorf("want error %s, got %v", tt.code, err)
			}
		})
	}
}
