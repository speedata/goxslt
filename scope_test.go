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

// TestVariableScope checks that a variable is not visible after the end of the
// sequence constructor that declares it, for all instructions with content.
func TestVariableScope(t *testing.T) {
	const (
		v    = `<xsl:variable name="v" select="'inner'"/>`
		show = `<xsl:value-of select="$v"/>`
		fail = `<xsl:sequence select="error()"/>`
	)
	for _, tc := range []struct{ name, body, want string }{
		{"if", `<xsl:if test="true()">` + v + show + `</xsl:if>`, "inner"},
		{"when", `<xsl:choose><xsl:when test="true()">` + v + `</xsl:when></xsl:choose>`, ""},
		{"otherwise", `<xsl:choose><xsl:when test="false()"/><xsl:otherwise>` + v + `</xsl:otherwise></xsl:choose>`, ""},
		{"for-each", `<xsl:for-each select="1, 2">` + show + v + `</xsl:for-each>`, "outerouter"},
		{"for-each, conditional", `<xsl:for-each select="1 to 3"><xsl:if test=". = 1">` + v + `</xsl:if>` + show + `</xsl:for-each>`, "outerouterouter"},
		{"for-each-group", `<xsl:for-each-group select="1, 2" group-by=".">` + show + v + `</xsl:for-each-group>`, "outerouter"},
		{"iterate", `<xsl:iterate select="1, 2">` + show + v + `</xsl:iterate>`, "outerouter"},
		{"on-completion", `<xsl:iterate select="1, 2"><xsl:on-completion>` + show + v + `</xsl:on-completion>` + v + `</xsl:iterate>`, "outer"},
		{"break", `<xsl:iterate select="1, 2"><xsl:break>` + v + `</xsl:break></xsl:iterate>`, ""},
		{"iterate, shadowed parameter", `<xsl:iterate select="1 to 3"><xsl:param name="p" select="0"/><xsl:value-of select="$p"/><xsl:variable name="p" select="$p + 10"/><xsl:next-iteration><xsl:with-param name="p" select="$p"/></xsl:next-iteration></xsl:iterate>`, "01020"},
		{"iterate, unchanged parameter", `<xsl:iterate select="1 to 3"><xsl:param name="p" select="0"/><xsl:value-of select="$p"/><xsl:variable name="p" select="$p + 10"/><xsl:next-iteration/></xsl:iterate>`, "000"},
		{"sequence", `<xsl:sequence>` + v + `</xsl:sequence>`, ""},
		{"literal element", `<e>` + v + `</e>`, "<e />"},
		{"element", `<xsl:element name="e">` + v + `</xsl:element>`, "<e />"},
		{"attribute", `<e><xsl:attribute name="a">` + v + show + `</xsl:attribute>` + show + `</e>`, `<e a="inner">outer</e>`},
		{"namespace", `<e><xsl:namespace name="p">` + v + `u</xsl:namespace>` + show + `</e>`, `<e xmlns:p="u">outer</e>`},
		{"copy of a document", `<xsl:copy>` + v + `</xsl:copy>`, ""},
		{"copy of an element", `<xsl:for-each select="*"><xsl:copy>` + v + `</xsl:copy>` + show + `</xsl:for-each>`, "<x />outer"},
		{"document", `<xsl:document>` + v + `</xsl:document>`, ""},
		{"value-of", `<xsl:value-of>` + v + `</xsl:value-of>`, ""},
		{"comment", `<xsl:comment>` + v + `</xsl:comment>`, "<!---->"},
		{"processing-instruction", `<xsl:processing-instruction name="p">` + v + `</xsl:processing-instruction>`, "<?p?>"},
		{"message", `<xsl:message>` + v + `</xsl:message>`, ""},
		{"map", `<xsl:variable name="m" as="item()"><xsl:map>` + v + `<xsl:map-entry key="1">` + v + `</xsl:map-entry></xsl:map></xsl:variable>`, ""},
		{"perform-sort", `<xsl:perform-sort><xsl:sort select="."/>` + v + `<xsl:sequence select="2, 1"/></xsl:perform-sort>`, "1 2"},
		{"sort", `<xsl:for-each select="2, 1"><xsl:sort>` + v + `<xsl:sequence select="."/></xsl:sort>` + show + `</xsl:for-each>`, "outerouter"},
		{"analyze-string", `<xsl:analyze-string select="'ab'" regex="a"><xsl:matching-substring>` + show + v + `</xsl:matching-substring><xsl:non-matching-substring>` + show + v + `</xsl:non-matching-substring></xsl:analyze-string>`, "outerouter"},
		{"variable", `<xsl:variable name="q">` + v + `</xsl:variable>`, ""},
		{"variable with as", `<xsl:variable name="q" as="item()*">` + v + `</xsl:variable>`, ""},
		{"with-param", `<xsl:call-template name="t"><xsl:with-param name="p">` + v + show + `</xsl:with-param></xsl:call-template>`, "inner"},
		{"where-populated", `<xsl:where-populated>` + v + `</xsl:where-populated>`, ""},
		{"on-empty", `<xsl:variable name="q"><e><xsl:on-empty>` + v + `</xsl:on-empty></e>` + show + `</xsl:variable><xsl:copy-of select="$q"/>`, "<e />outer"},
		{"on-non-empty", `<e><xsl:on-non-empty>` + v + `</xsl:on-non-empty>x<xsl:on-non-empty>` + show + `</xsl:on-non-empty></e>`, "<e>xouter</e>"},
		{"try", `<xsl:try>` + v + `<xsl:catch/></xsl:try>`, ""},
		{"catch", `<xsl:try>` + fail + `<xsl:catch>` + v + `</xsl:catch></xsl:try>`, ""},
		{"catch after the declaration", `<xsl:try>` + v + fail + `<xsl:catch>` + show + `</xsl:catch></xsl:try>`, "outer"},
		{"following declarations", `<xsl:variable name="v" select="$v || '2'"/><xsl:if test="true()"><xsl:variable name="v" select="$v || '3'"/>` + show + `</xsl:if>`, "outer23"},
		{"closure", `<xsl:variable name="f" as="item()"><xsl:variable name="v" select="'closure'"/><xsl:sequence select="function() { $v }"/></xsl:variable><xsl:value-of select="$f()"/>`, "closure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := "outer"
			if tc.name == "following declarations" {
				after = "outer2"
			}
			runCollationTest(t, "", `<xsl:template match="/"><out><xsl:variable name="v" select="'outer'"/>`+tc.body+`|`+show+`</out></xsl:template>
<xsl:template name="t"><xsl:param name="p"/><xsl:value-of select="$p"/></xsl:template>`, `<x><i/></x>`, tc.want+"|"+after)
		})
	}
}

// TestTryRestoresContext checks that a caught error leaves no output and no
// changes of the context behind, and that xsl:try keeps its result as it is.
func TestTryRestoresContext(t *testing.T) {
	const fail = `<xsl:sequence select="error()"/>`
	for _, tc := range []struct{ name, body, want string }{
		{"output", `<xsl:try><e><f>` + fail + `</f></e><xsl:catch><c/></xsl:catch></xsl:try><d/>`, "<c /><d />"},
		{"text before the error", `<xsl:try>abc` + fail + `<xsl:catch>c</xsl:catch></xsl:try>`, "c"},
		{"context item", `<xsl:try><xsl:for-each select="1, 2">` + fail + `</xsl:for-each><xsl:catch><xsl:value-of select="name(*)"/></xsl:catch></xsl:try>`, "x"},
		{"position", `<xsl:for-each select="7, 8"><xsl:try><e><xsl:for-each select="1 to 4"><xsl:if test=". = 2">` + fail + `</xsl:if></xsl:for-each></e><xsl:catch><xsl:value-of select="position(), last(), ."/>;</xsl:catch></xsl:try></xsl:for-each>`, "1 2 7;2 2 8;"},
		{"template", `<xsl:try><xsl:apply-templates select="*"/><xsl:catch><xsl:value-of select="name(*)"/></xsl:catch></xsl:try>`, "x"},
		{"message", `<e><xsl:message><f>` + fail + `</f></xsl:message>x</e>`, "<e>x</e>"},

		{"attribute", `<e a="1"><xsl:try><xsl:attribute name="a">2</xsl:attribute><xsl:catch/></xsl:try></e>`, `<e a="2" />`},
		{"namespace", `<e><xsl:try><xsl:namespace name="q">urn:q</xsl:namespace><xsl:catch/></xsl:try></e>`, `<e xmlns:q="urn:q" />`},
		{"node identity", `<xsl:variable name="q" as="node()*"><xsl:try select="x/i, x/text()"><xsl:catch/></xsl:try></xsl:variable><xsl:value-of select="$q[1] is x/i, $q[2] is x/text()"/>`, "true true"},
		{"atomic values", `<xsl:sequence select="1"/><xsl:try select="2, 3"><xsl:catch/></xsl:try><xsl:sequence select="4"/>`, "1 2 3 4"},
		{"break", `<xsl:iterate select="1 to 5"><xsl:value-of select="."/><xsl:try>t<xsl:if test=". = 2"><xsl:break>b</xsl:break></xsl:if><xsl:catch>c</xsl:catch></xsl:try></xsl:iterate>`, "1t2tb"},
		{"break in catch", `<xsl:iterate select="1 to 5"><xsl:value-of select="."/><xsl:try><xsl:if test=". = 2">` + fail + `</xsl:if><xsl:catch><xsl:break>b</xsl:break></xsl:catch></xsl:try></xsl:iterate>`, "12b"},
		{"next-iteration", `<xsl:iterate select="1 to 3"><xsl:param name="p" select="0"/><xsl:value-of select="$p"/><xsl:try>t<xsl:next-iteration><xsl:with-param name="p" select="$p + ."/></xsl:next-iteration><xsl:catch>c</xsl:catch></xsl:try></xsl:iterate>`, "0t1t3t"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runCollationTest(t, "", `<xsl:template match="/"><out>`+tc.body+`</out></xsl:template><xsl:template match="x"><y>`+fail+`</y></xsl:template>`, `<x>t<i/></x>`, tc.want)
		})
	}
}
