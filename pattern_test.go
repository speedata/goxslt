package goxslt

import "testing"

// TestPatternUnionPriority checks that a priority attribute applies to all
// alternatives of a union pattern, so that xsl:next-match does not select the
// same template again.
func TestPatternUnionPriority(t *testing.T) {
	got := runXSLT(t, `<doc><x/></doc>`, xslHead+`
		<xsl:template match="doc"><xsl:apply-templates select="x"/></xsl:template>
		<xsl:template match="*:x|element(x)" priority="1">[union]<xsl:next-match/></xsl:template>
		<xsl:template match="node()">[node]</xsl:template></xsl:stylesheet>`)
	if want := "[union][node]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// TestPatternAxes checks the child and attribute axes in patterns and the
// other axes, for which a node matches if it is in root(.)//(P).
func TestPatternAxes(t *testing.T) {
	const source = `<r a="1"><x><b/></x><b/></r>`
	testdata := []struct{ name, templates, want string }{
		{"child", `<xsl:template match="child::b">[b]</xsl:template>`, "[b][b]"},
		{"child document", `<xsl:template match="child::document-node()">[doc]</xsl:template>`, ""},
		{"attribute", `<xsl:template match="attribute::a">[@a]</xsl:template>`, "[@a]"},
		{"attribute node", `<xsl:template match="attribute::node()">[@]</xsl:template>`, "[@]"},
		{"descendant", `<xsl:template match="x/descendant::b">[x//b]</xsl:template>`, "[x//b]"},
		{"self", `<xsl:template match="self::b">[b]</xsl:template>`, "[b][b]"},
		{"axis in predicate", `<xsl:template match="b[parent::x]">[x/b]</xsl:template>`, "[x/b]"},
	}
	for _, td := range testdata {
		t.Run(td.name, func(t *testing.T) {
			got := runXSLT(t, source, xslHead+`
				<xsl:template match="/"><xsl:apply-templates select="//(@*|*)"/></xsl:template>
				<xsl:template match="node()|@*" priority="-9"/>`+td.templates+`</xsl:stylesheet>`)
			if got != td.want {
				t.Errorf("got %q, want %q", got, td.want)
			}
		})
	}
}

// TestPatternKeywordAfterSlash checks that union after a lone slash is a name.
func TestPatternKeywordAfterSlash(t *testing.T) {
	got := runXSLT(t, `<r/>`, xslHead+`
		<xsl:template match="/ union /*" priority="5">[wrong]</xsl:template>
		<xsl:template match="/">[ok]</xsl:template></xsl:stylesheet>`)
	if got != "[ok]" {
		t.Errorf("got %s, want [ok]", got)
	}
}
