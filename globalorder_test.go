package goxslt

import (
	"strings"
	"testing"
)

// TestGlobalOrderContent checks that a global variable is evaluated after those
// which its content refers to.
func TestGlobalOrderContent(t *testing.T) {
	testdata := []struct{ name, decls, want string }{
		{"attribute value template", `<xsl:variable name="v"><a b="{$c}"/></xsl:variable>`, `<a b="1!" />`},
		{"select", `<xsl:variable name="v"><xsl:value-of select="$c"/></xsl:variable>`, `1!`},
		{"text value template", `<xsl:variable name="v"><a xsl:expand-text="yes">{$c}</a></xsl:variable>`, `<a>1!</a>`},
		{"param", `<xsl:param name="v"><xsl:value-of select="$c"/></xsl:param>`, `1!`},
		{"local variable with the name of a global one",
			`<xsl:variable name="v"><xsl:variable name="d" select="2"/><xsl:value-of select="$d"/></xsl:variable>
			<xsl:variable name="d" select="$v"/>`, `2`},
	}
	for _, td := range testdata {
		t.Run(td.name, func(t *testing.T) {
			got := runXSLT(t, `<x/>`, attributeHead+td.decls+`<xsl:variable name="c" select="concat($p, '!')"/>
				<xsl:variable name="p" select="1"/>
				<xsl:template match="/"><r><xsl:copy-of select="$v"/></r></xsl:template></xsl:stylesheet>`)
			if want := "<r>" + td.want + "</r>"; !strings.Contains(got, want) {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	}
}
