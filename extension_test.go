package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// An unknown extension element is replaced by its xsl:fallback; without
// fallback, evaluating it is XTDE1450. Elements of other namespaces stay
// literal result elements.
func TestExtensionElementFallback(t *testing.T) {
	result := runXSLT(t, `<doc/>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"
    xmlns:ext="urn:ext" xmlns:lit="urn:lit" extension-element-prefixes="ext">
  <xsl:template match="/">
    <out><ext:do><xsl:fallback>fb</xsl:fallback></ext:do><wrap xsl:extension-element-prefixes="lit"><lit:x><xsl:fallback>fb2</xsl:fallback></lit:x></wrap><lit:e/></out>
  </xsl:template>
</xsl:stylesheet>`)
	if want := `>fb<wrap>fb2</wrap><lit:e`; !strings.Contains(result, want) {
		t.Errorf("want %s in %s", want, result)
	}

	ss := compileString(t, `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"
    xmlns:ext="urn:ext" extension-element-prefixes="ext">
  <xsl:template match="/"><out><ext:do/></out></xsl:template>
</xsl:stylesheet>`)
	doc, _ := goxml.Parse(strings.NewReader(`<doc/>`))
	if _, err := Transform(ss, doc); err == nil || !strings.Contains(err.Error(), "XTDE1450") {
		t.Errorf("want XTDE1450, got %v", err)
	}
}

func compileString(t *testing.T, xslt string) *Stylesheet {
	t.Helper()
	doc, err := goxml.Parse(strings.NewReader(xslt))
	if err != nil {
		t.Fatal(err)
	}
	ss, err := Compile(doc)
	if err != nil {
		t.Fatal(err)
	}
	return ss
}
