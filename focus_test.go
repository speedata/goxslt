package goxslt

import (
	"strings"
	"testing"
)

// xsl:apply-templates sets the context item, position() and last() (XSLT 3.0
// §5.3.3.1); other instructions leave them alone.
func TestFocusInTemplates(t *testing.T) {
	const decls = `
<xsl:template match="i"><x><xsl:value-of select="., position(), last()"/></x></xsl:template>
<xsl:template match="i" mode="next"><xsl:next-match/><xsl:value-of select="position()"/></xsl:template>
<xsl:template match="i" mode="call"><xsl:call-template name="focus"/></xsl:template>
<xsl:template name="focus"><xsl:value-of select="position(), last(), ''"/></xsl:template>
<xsl:template match="i" mode="twice"><xsl:if test="count(//i[position() = last()])"><xsl:value-of select="position(), last(), ''"/></xsl:if></xsl:template>`
	for _, tc := range []struct{ name, body, want string }{
		{"nodes", `<xsl:apply-templates select="//i"/>`, "<x>a 1 2</x><x>b 2 2</x>"},
		{"built-in rule", `<xsl:apply-templates select="r"/>`, "<x>a 1 2</x><x>b 2 2</x>"},
		{"inside atomic values", `<xsl:variable name="i" select="//i"/><xsl:for-each select="7 to 8"><xsl:apply-templates select="$i"/><xsl:value-of select="."/></xsl:for-each>`,
			"<x>a 1 2</x><x>b 2 2</x>7<x>a 1 2</x><x>b 2 2</x>8"},
		{"call-template", `<xsl:apply-templates select="//i" mode="call"/>`, "1 2 2 2 "},
		{"next-match", `<xsl:apply-templates select="//i" mode="next"/>`, "a1b2"},
		{"after other expressions", `<xsl:apply-templates select="//i" mode="twice"/>`, "1 2 2 2 "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runXSLT(t, `<r><i>a</i><i>b</i></r>`, `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`+decls+`<xsl:template match="/"><out>`+tc.body+`</out></xsl:template></xsl:stylesheet>`)
			if want := "<out>" + tc.want + "</out>"; !strings.Contains(result, want) {
				t.Errorf("missing %s in %s", want, result)
			}
		})
	}
}
