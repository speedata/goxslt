package goxslt

import "testing"

// TestTemplateScope checks that a template and its pattern see the global
// variable and not the local one of the caller.
func TestTemplateScope(t *testing.T) {
	const (
		global = `<xsl:variable name="g" select="'global'"/>`
		local  = `<xsl:variable name="g" select="'local'"/>`
		show   = `<xsl:value-of select="$g"/>`
	)
	main := func(body string) string {
		return `<xsl:template match="/"><out>` + local + body + `,` + show + `</out></xsl:template>`
	}
	for _, tc := range []struct{ name, decls, want string }{
		{"call-template", main(`<xsl:call-template name="t"/>`) + `<xsl:template name="t">` + show + `</xsl:template>`, "global,local"},
		{"apply-templates", main(`<xsl:apply-templates/>`) + `<xsl:template match="x">` + show + `</xsl:template>`, "global,local"},
		{"built-in template", main(`<xsl:apply-templates/>`) + `<xsl:template match="i">` + show + `</xsl:template>`, "global,local"},
		{"atomic value", main(`<xsl:apply-templates select="1"/>`) + `<xsl:template match=".[. = 1]">` + show + `</xsl:template>`, "global,local"},
		{"next-match", `<xsl:template match="/" priority="2"><out>` + local + `<xsl:next-match/>,` + show + `</out></xsl:template><xsl:template match="/">` + show + `</xsl:template>`, "global,local"},
		{"pattern", main(`<xsl:apply-templates select="x/i"/>`) + `<xsl:template match="i[$g = 'global']">yes</xsl:template>`, "yes,local"},
		{"pattern for atomic values", main(`<xsl:apply-templates select="1"/>`) + `<xsl:template match=".[. instance of xs:integer][$g = 'global']">yes</xsl:template>`, "yes,local"},
		{"pattern of next-match", `<xsl:template match="/" priority="2"><out>` + local + `<xsl:next-match/>,` + show + `</out></xsl:template><xsl:template match="document-node()[$g = 'global']">yes</xsl:template>`, "yes,local"},
		{"default of a parameter", main(`<xsl:call-template name="t"/>`) + `<xsl:template name="t"><xsl:param name="p" select="$g"/><xsl:value-of select="$p"/></xsl:template>`, "global,local"},
		{"with-param", main(`<xsl:call-template name="t"><xsl:with-param name="p" select="$g"/></xsl:call-template>`) + `<xsl:template name="t"><xsl:param name="p"/><xsl:value-of select="$p, $g"/></xsl:template>`, "local global,local"},
		{"sort key", main(`<xsl:apply-templates select="1, 2"><xsl:sort select="if ($g = 'local') then -. else ."/></xsl:apply-templates>`) + `<xsl:template match=".">` + `<xsl:value-of select="."/></xsl:template>`, "21,local"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runCollationTest(t, "", global+tc.decls, `<x><i/></x>`, tc.want)
		})
	}
}
