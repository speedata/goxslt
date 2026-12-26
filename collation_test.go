package goxslt

import (
	"os"
	"strings"
	"testing"
)

// runCollationTest transforms source with a stylesheet that has the attributes
// attrs on the root element and compares the content of the out element. With
// SAXON_JAR set, Saxon must give the same.
func runCollationTest(t *testing.T, attrs, decls, source, want string) {
	t.Helper()
	style := `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:f" exclude-result-prefixes="#all" ` + attrs + `>` + decls + `</xsl:stylesheet>`
	if jar := os.Getenv("SAXON_JAR"); jar != "" {
		checkSaxon(t, jar, style, source, "<out>"+strings.ReplaceAll(want, " />", "/>")+"</out>")
	}
	got, err := transformWith(style, source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "<out>"+want+"</out>") {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestDefaultCollation(t *testing.T) {
	const (
		ci   = ` default-collation="` + collCI + `"`
		xci  = ` xsl:default-collation="` + collCI + `"`
		cp   = ` default-collation="` + collBase + `codepoint"`
		test = `<xsl:value-of select="'a' = 'A'"/>`
	)
	body := func(s string) string { return `<xsl:template match="/"><out>` + s + `</out></xsl:template>` }
	for _, tc := range []struct{ name, attrs, decls, want string }{
		{"none", "", body(test), "false"},
		{"stylesheet", ci, body(test), "true"},
		{"template", "", `<xsl:template match="/"` + ci + `><out>` + test + `</out></xsl:template>`, "true"},
		{"instruction", "", body(`<xsl:value-of select="'a' = 'A'"` + ci + `/>` + test), "truefalse"},
		{"inner wins", ci, body(`<xsl:value-of select="'a' = 'A'"` + cp + `/>` + test), "falsetrue"},
		{"literal element", "", body(`<e a="{'a' = 'A'}"` + xci + `>` + test + `</e>` + test), `<e a="true">true</e>false`},
		{"no namespace on literal element", "", body(`<e` + ci + `>` + test + `</e>`), `<e` + ci + `>false</e>`},
		{"list", ` default-collation=" urn:x ` + collCI + ` ` + collBase + `codepoint "`, body(test), "true"},
		{"relative", ` xml:base="` + collBase + `" default-collation="html-ascii-case-insensitive"`, body(test), "true"},
		{"shadow", ` _default-collation="{'` + collCI + `'}"`, body(test), "true"},
		{"use-when", "", body(`<e default-collation="x" xsl:default-collation="urn:x" xsl:use-when="false()"/>` + test), "false"},
		{"fn:default-collation", ci, body(`<xsl:value-of select="default-collation()"/>`), collCI},
		{"string functions", ci, body(`<xsl:value-of select="contains('Thou', 'OU'), index-of(('a', 'A'), 'a')"/>`), "true 1 2"},
		{"explicit argument", ci, body(`<xsl:value-of select="contains('Thou', 'OU', '` + collBase + `codepoint')"/>`), "false"},
		{"static expression", ci, body(`<e xsl:use-when="'a' = 'A'"/>1`), "1"},
		{"variable stays in scope", "", body(`<xsl:variable name="v" select="'a' = 'A'"` + ci + `/><xsl:value-of select="$v"/>`), "true"},

		{"when", "", body(`<xsl:choose><xsl:when test="'a' = 'A'">1</xsl:when><xsl:when test="'a' = 'A'"` + ci + `>` + test + `</xsl:when></xsl:choose>` + test), "truefalse"},
		{"otherwise", "", body(`<xsl:choose><xsl:when test="false()"/><xsl:otherwise` + ci + `>` + test + `</xsl:otherwise></xsl:choose>`), "true"},
		{"catch", "", body(`<xsl:try select="error()"><xsl:catch select="'a' = 'A'"` + ci + `/></xsl:try>`), "true"},
		{"analyze-string", "", body(`<xsl:analyze-string select="'xy'" regex="x"><xsl:matching-substring` + ci + `>` + test + `</xsl:matching-substring><xsl:non-matching-substring>` + test + `</xsl:non-matching-substring></xsl:analyze-string>`), "truefalse"},
		{"on-empty", "", body(`<e><xsl:on-empty select="'a' = 'A'"` + ci + `/></e>`), "<e>true</e>"},
		{"on-non-empty", "", body(`<e><xsl:on-non-empty` + ci + `>` + test + `</xsl:on-non-empty>x</e>`), "<e>truex</e>"},
		{"on-completion", "", body(`<xsl:iterate select="1"><xsl:on-completion select="'a' = 'A'"` + ci + `/></xsl:iterate>`), "true"},
		{"with-param", "", body(`<xsl:call-template name="t"><xsl:with-param name="p" select="'a' = 'A'"`+ci+`/></xsl:call-template>`) + `<xsl:template name="t"><xsl:param name="p"/><xsl:value-of select="$p"/></xsl:template>`, "true"},
		{"param", "", body(`<xsl:call-template name="t"/>`) + `<xsl:template name="t"><xsl:param name="p" select="'a' = 'A'"` + ci + `/><xsl:value-of select="$p"/>` + test + `</xsl:template>`, "truefalse"},

		// Declarations have the collation of their position, not that of the caller.
		{"called template", "", `<xsl:template match="/"` + ci + `><out><xsl:call-template name="t"/></out></xsl:template><xsl:template name="t"><xsl:param name="p" select="'a' = 'A'"/><xsl:value-of select="$p"/>` + test + `</xsl:template>`, "falsefalse"},
		{"function", "", body(`<xsl:value-of select="f:eq('a', 'A'), 'a' = 'A'"/>`) + `<xsl:function name="f:eq"` + ci + `><xsl:param name="a"/><xsl:param name="b"/><xsl:sequence select="$a = $b"/></xsl:function>`, "true false"},
		{"function item", "", `<xsl:variable name="f" select="function($x) { $x = 'A' }"` + ci + `/>` + body(`<xsl:value-of select="$f('a')"/>`), "true"},
		{"global variable", "", `<xsl:variable name="v" select="'a' = 'A'"` + ci + `/>` + body(`<xsl:value-of select="$v"/>`), "true"},
		{"global parameter", ci, `<xsl:param name="v" select="'a' = 'A'"/>` + body(`<xsl:value-of select="$v"/>`), "true"},
		{"attribute set", "", `<xsl:attribute-set name="s"` + ci + `><xsl:attribute name="a" select="'a' = 'A'"/><xsl:attribute name="b" select="'a' = 'A'"` + cp + `/></xsl:attribute-set>` + body(`<e xsl:use-attribute-sets="s"/>`), `<e a="true" b="false" />`},
		{"key", "", `<xsl:key name="k" match="i[. = 'A']" use="@n = 'X'"` + ci + `/>` + body(`<xsl:value-of select="key('k', true())/@id"/>`), "1 2"},
		{"match pattern", "", body(`<xsl:apply-templates select="//i"/>`) + `<xsl:template match="i[. = 'A']"` + ci + `>[<xsl:value-of select="@id"/>]</xsl:template><xsl:template match="i"/>`, "[1][2]"},
		{"match pattern, caller", "", `<xsl:template match="/"` + ci + `><out><xsl:apply-templates select="//i"/></out></xsl:template><xsl:template match="i[. = 'A']">[<xsl:value-of select="@id"/>]</xsl:template><xsl:template match="i"/>`, "[2]"},
		{"match pattern, atomic", "", body(`<xsl:apply-templates select="'a', 'A'"/>`) + `<xsl:template match=".[. = 'A']"` + ci + `>x</xsl:template>`, "xx"},

		{"group-by", ci, body(`<xsl:for-each-group select="//i" group-by=".">[<xsl:value-of select="current-group()/@id"/>]</xsl:for-each-group>`), "[1 2][3]"},
		{"group-adjacent", "", body(`<xsl:for-each-group select="//i" group-adjacent="string(.)"` + ci + `>[<xsl:value-of select="current-group()/@id"/>]</xsl:for-each-group>`), "[1 2][3]"},
		{"group-by, own collation", ci, body(`<xsl:for-each-group select="//i" group-by="." collation="` + collBase + `codepoint">[<xsl:value-of select="current-group()/@id"/>]</xsl:for-each-group>`), "[1][2][3]"},
		{"group-starting-with", ci, body(`<xsl:for-each-group select="//i" group-starting-with="i[. = 'B']">[<xsl:value-of select="current-group()/@id"/>]</xsl:for-each-group>`), "[1 2][3]"},

		// The sort key is an XPath expression.
		{"sort key", ci, body(`<xsl:for-each select="'b', 'a', 'B'"><xsl:sort select="number(. = 'B')"/><xsl:value-of select="."/></xsl:for-each>`), "abB"},
		{"sort, own default-collation", "", body(`<xsl:for-each select="'b', 'a', 'B'"><xsl:sort select="number(. = 'B')"` + ci + `/><xsl:value-of select="."/></xsl:for-each>`), "abB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runCollationTest(t, tc.attrs, tc.decls, `<r><i id="1" n="x">a</i><i id="2" n="X">A</i><i id="3">b</i></r>`, tc.want)
		})
	}
}

// The default collation does not affect how xsl:sort compares (XSLT 3.0 §3.7.1).
// Saxon 12 differs here.
func TestDefaultCollationSort(t *testing.T) {
	got, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" default-collation="`+collCI+`">
<xsl:template match="/"><out><xsl:for-each select="'b', 'a', 'B', 'A'"><xsl:sort select="."/><xsl:value-of select="."/></xsl:for-each></out></xsl:template></xsl:stylesheet>`, `<r/>`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "<out>ABab</out>"; !strings.Contains(got, want) {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestDefaultCollationUnknown(t *testing.T) {
	for _, body := range []string{
		`<xsl:if test="true()" default-collation="urn:x"/>`,
		`<e xsl:default-collation="urn:x urn:y"/>`,
		`<e xsl:default-collation=""/>`,
	} {
		_, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"><xsl:template match="/">`+body+`</xsl:template></xsl:stylesheet>`, `<r/>`)
		if err == nil || !strings.Contains(err.Error(), "XTSE0125") {
			t.Errorf("%s: got error %v, want XTSE0125", body, err)
		}
	}
}

// The defaults of parameters are evaluated with the base URI of their template.
func TestParamDefaultBaseURI(t *testing.T) {
	runCollationTest(t, "", `<xsl:template match="/" xml:base="http://a/"><out><xsl:call-template name="t"/></out></xsl:template>
<xsl:template name="t" xml:base="http://b/"><xsl:param name="p" select="static-base-uri()"/><xsl:value-of select="$p"/></xsl:template>`, `<r/>`, "http://b/")
}
