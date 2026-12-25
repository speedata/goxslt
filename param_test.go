package goxslt

import (
	"strings"
	"testing"
)

// Content of xsl:param and xsl:with-param is a document node without "as",
// and a sequence with "as" (XSLT 3.0 §9.3).
func TestParamContent(t *testing.T) {
	const ab = `<a>1</a><a>2</a>`
	const show = `<xsl:value-of select="count($p), count($p/a), count($p/self::a)"/>`
	named := func(param, body string) string {
		return `<xsl:template name="t">` + param + body + `</xsl:template>`
	}
	call := func(withParam string) string {
		return `<xsl:call-template name="t">` + withParam + `</xsl:call-template>`
	}
	for _, tc := range []struct{ name, decls, body, want string }{
		{"with-param", named(`<xsl:param name="p"/>`, show),
			call(`<xsl:with-param name="p">` + ab + `</xsl:with-param>`), "1 2 0"},
		{"with-param with as", named(`<xsl:param name="p"/>`, show),
			call(`<xsl:with-param name="p" as="element()*">` + ab + `</xsl:with-param>`), "2 0 2"},
		{"default", named(`<xsl:param name="p">`+ab+`</xsl:param>`, show), call(``), "1 2 0"},
		{"default with as", named(`<xsl:param name="p" as="element()*">`+ab+`</xsl:param>`, show), call(``), "2 0 2"},
		{"global", `<xsl:param name="p">` + ab + `</xsl:param>`, show, "1 2 0"},
		{"empty", named(`<xsl:param name="p"/>`, `<xsl:value-of select="$p instance of xs:string, count($p)"/>`), call(``), "true 1"},
		{"empty with as", named(`<xsl:param name="p" as="element()*"/>`, show), call(``), "0 0 0"},
		{"empty variable with as", ``, `<xsl:variable name="p" as="element()*"/>` + show, "0 0 0"},
		{"document to integer", named(`<xsl:param name="p" as="xs:integer"/>`, `<xsl:value-of select="$p + 1"/>`),
			call(`<xsl:with-param name="p"> 7 </xsl:with-param>`), "8"},
		{"document to boolean", named(`<xsl:param name="p" as="xs:boolean"/>`, `<xsl:value-of select="not($p)"/>`),
			call(`<xsl:with-param name="p">false</xsl:with-param>`), "true"},
		{"apply-templates", `<xsl:template match="doc"><xsl:param name="p" as="xs:integer" select="3"/><xsl:value-of select="$p instance of xs:integer, $p"/></xsl:template>`,
			`<xsl:apply-templates><xsl:with-param name="p">7</xsl:with-param></xsl:apply-templates>`, "true 7"},
		{"next-match", `<xsl:template match="doc" priority="2"><xsl:next-match><xsl:with-param name="p">` + ab + `</xsl:with-param></xsl:next-match></xsl:template>
			<xsl:template match="doc" priority="1"><xsl:param name="p"/>` + show + `</xsl:template>`,
			`<xsl:apply-templates/>`, "1 2 0"},
		{"iterate", ``, `<xsl:iterate select="1 to 2"><xsl:param name="p"><a/></xsl:param>` + show + `;<xsl:next-iteration>
			<xsl:with-param name="p">` + ab + `</xsl:with-param></xsl:next-iteration></xsl:iterate>`, "1 1 0;1 2 0;"},
	} {
		result := runXSLT(t, `<doc/>`, `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"
  xmlns:xs="http://www.w3.org/2001/XMLSchema" exclude-result-prefixes="#all">`+tc.decls+`
  <xsl:template match="/"><out>`+tc.body+`</out></xsl:template></xsl:stylesheet>`)
		_, got, _ := strings.Cut(result, "<out>")
		got, _, _ = strings.Cut(got, "</out>")
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
