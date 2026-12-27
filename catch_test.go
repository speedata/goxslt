package goxslt

import "testing"

func TestCatchVariables(t *testing.T) {
	const (
		attrs = `xmlns:err="http://www.w3.org/2005/xqt-errors" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:my="urn:my" exclude-result-prefixes="#all"`
		code  = `<xsl:catch><e c="{$err:code}"/></xsl:catch>`
		all   = `<xsl:catch><e c="{$err:code}" d="{$err:description}" v="{$err:value}" l="{$err:line-number}" m="{tokenize($err:module, '/')[last()]}"/></xsl:catch>`
		lines = `<xsl:catch><e l="{$err:line-number}" c="{$err:column-number}"/></xsl:catch>`
	)
	runNamespaceTests(t, []namespaceTest{
		{"code", attrs, ``, `<xsl:try select="1 idiv 0">` + code + `</xsl:try>`, `<e c="err:FOAR0001"/>`, ""},
		{"code of a type error", attrs, ``, `<xsl:try><xsl:variable name="v" as="xs:integer" select="x"/><xsl:value-of select="$v"/>` + code + `</xsl:try>`, `<e c="err:XTTE0570"/>`, ""},
		{"code of an instruction", attrs, ``, `<xsl:try><xsl:element name="{1 + count(x)}"/>` + code + `</xsl:try>`, `<e c="err:XTDE0820"/>`, ""},
		{"code of a missing document", attrs, ``, `<xsl:try select="doc('missing.xml')">` + code + `</xsl:try>`, `<e c="err:FODC0002"/>`, ""},
		{"type of the code", attrs, ``, `<xsl:try select="1 idiv 0"><xsl:catch><e a="{$err:code instance of xs:QName}" b="{namespace-uri-from-QName($err:code)}"/></xsl:catch></xsl:try>`, `<e a="true" b="http://www.w3.org/2005/xqt-errors"/>`, ""},
		{"fn:error", attrs, ``, `<xsl:try select="error(QName('urn:my', 'my:bad'), 'text', (1, 2))">` + all + `</xsl:try>`, `<e c="my:bad" d="text" v="1 2" l="1" m="s.xsl"/>`, ""},
		{"fn:error without arguments", attrs, ``, `<xsl:try select="error()"><xsl:catch><e c="{$err:code}" v="{count($err:value)}"/></xsl:catch></xsl:try>`, `<e c="err:FOER0000" v="0"/>`, ""},
		{"no description", attrs, ``, `<xsl:try select="error(xs:QName('my:bad'))"><xsl:catch><e a="{count($err:value)}" b="{$err:description instance of xs:string?}"/></xsl:catch></xsl:try>`, `<e a="0" b="true"/>`, ""},
		{"xsl:message", attrs, ``, `<xsl:try><xsl:message terminate="yes"><m>text</m></xsl:message><xsl:catch><e c="{local-name-from-QName($err:code)}"><xsl:copy-of select="$err:value/m"/></e></xsl:catch></xsl:try>`, `<e c="XTMM9000"><m>text</m></e>`, ""},
		{"xsl:message with select", attrs, ``, `<xsl:try><xsl:message terminate="yes" select="'text', 1"/><xsl:catch><e><xsl:value-of select="$err:value instance of document-node(), $err:value"/></e></xsl:catch></xsl:try>`, `<e>true text 1</e>`, ""},
		{"xsl:message with error-code", attrs, ``, `<xsl:try><xsl:message terminate="yes" error-code="my:{'bad'}"/><xsl:catch errors="my:bad"><e c="{$err:code}"/></xsl:catch></xsl:try>`, `<e c="my:bad"/>`, ""},
		{"xsl:message with an invalid error-code", attrs, ``, `<xsl:try><xsl:message terminate="yes" error-code="1"/>` + code + `</xsl:try>`, `<e c="err:XTMM9000"/>`, "XTMM9000"},
		{"xsl:message, value of terminate", attrs, ``, `<xsl:try><xsl:message terminate="{'no'}"/><xsl:message terminate="{'yes'}"/>` + code + `</xsl:try>`, `<e c="err:XTMM9000"/>`, "XTMM9000"},
		{"select of xsl:catch", attrs, ``, `<e><xsl:try select="1 idiv 0"><xsl:catch select="local-name-from-QName($err:code)"/></xsl:try></e>`, `<e>FOAR0001</e>`, ""},
		{"thrown again", attrs, ``, `<xsl:try><xsl:try select="error(xs:QName('my:bad'), 'text', 7)"><xsl:catch select="error($err:code, $err:description, $err:value)"/></xsl:try><xsl:catch><e c="{$err:code}" d="{$err:description}" v="{$err:value}"/></xsl:catch></xsl:try>`, `<e c="my:bad" d="text" v="7"/>`, ""},
		{"nested", attrs, ``, `<xsl:try select="1 idiv 0"><xsl:catch><xsl:try select="error()"><xsl:catch><a c="{$err:code}"/></xsl:catch></xsl:try><xsl:text>|</xsl:text><b c="{$err:code}"/></xsl:catch></xsl:try>`, `<a c="err:FOER0000"/>|<b c="err:FOAR0001"/>`, ""},
		{"not visible in called templates", attrs, `<xsl:template name="n"><n c="{$err:code}"/></xsl:template>`, `<xsl:try select="1 idiv 0"><xsl:catch><xsl:call-template name="n"/></xsl:catch></xsl:try>`, "XPST0008", ""},
		{"error in a function", attrs, `<xsl:function name="my:f"><xsl:sequence select="1 idiv 0"/></xsl:function>`, `<xsl:try select="my:f()">` + code + `</xsl:try>`, `<e c="err:FOAR0001"/>`, ""},

		{"line of the instruction", attrs, ``, "<xsl:try>\n<a>\n<xsl:value-of select='1 idiv 0'/></a>" + lines + `</xsl:try>`, `<e l="3" c="34"/>`, ""},
		{"line in a loop", attrs, ``, "<xsl:try><xsl:for-each select='1'>\n<xsl:sequence\nselect='1 idiv 0'/></xsl:for-each>" + lines + `</xsl:try>`, `<e l="3" c="20"/>`, ""},
		{"line of xsl:try", attrs, ``, "<xsl:try\n select='1 idiv 0'>" + lines + `</xsl:try>`, `<e l="2" c="20"/>`, ""},
		{"line of xsl:when", attrs, ``, "<xsl:try><xsl:choose>\n<xsl:when test='false()'/>\n<xsl:when test='1 idiv 0'/></xsl:choose>" + lines + `</xsl:try>`, `<e l="3" c="28"/>`, ""},
		{"line of a template", attrs, "<xsl:template name='n'>\n<xsl:sequence select='1 idiv 0'/></xsl:template>", "<xsl:try>\n<xsl:call-template name='n'/><xsl:catch select='$err:line-number'/></xsl:try><a/>", `2<a/>`, ""},
	})
}

func TestCatchErrors(t *testing.T) {
	const attrs = `xmlns:err="http://www.w3.org/2005/xqt-errors" xmlns:e2="http://www.w3.org/2005/xqt-errors" xmlns:my="urn:my" xmlns:xs="http://www.w3.org/2001/XMLSchema" exclude-result-prefixes="#all"`
	var tests []namespaceTest
	for _, tc := range []struct {
		errors string
		caught bool
	}{
		{"*", true},
		{"err:FOAR0001", true},
		{"e2:FOAR0001", true},
		{"err:FOAR0002 err:FOAR0001", true},
		{"err:FOAR0002", false},
		{"FOAR0001", false},
		{"my:FOAR0001", false},
		{"*:FOAR0001", true},
		{"err:*", true},
		{"my:*", false},
		{"Q{http://www.w3.org/2005/xqt-errors}FOAR0001", true},
		{"Q{http://www.w3.org/2005/xqt-errors}*", true},
		{"Q{}FOAR0001", false},
	} {
		want := `<other/>`
		if tc.caught {
			want = `<caught/>`
		}
		tests = append(tests, namespaceTest{tc.errors, attrs, ``, `<xsl:try select="1 idiv 0"><xsl:catch errors="` + tc.errors + `"><caught/></xsl:catch><xsl:catch><other/></xsl:catch></xsl:try>`, want, ""})
	}
	tests = append(tests,
		// The code in the text of the error does not matter.
		namespaceTest{"description", attrs, ``, `<xsl:try select="error(xs:QName('my:bad'), 'FOAR0001')"><xsl:catch errors="*:FOAR0001"><caught/></xsl:catch><xsl:catch errors="my:bad"><other/></xsl:catch></xsl:try>`, `<other/>`, ""},
		namespaceTest{"undeclared prefix", attrs, ``, `<xsl:try select="1"><xsl:catch errors="q:x"/></xsl:try>`, "XTSE0280", ""},
	)
	runNamespaceTests(t, tests)
}
