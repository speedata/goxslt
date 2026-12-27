package goxslt

import "testing"

// inScope shows the namespaces of an element, without the namespace xml.
const inScope = `<xsl:function name="f:ns" xmlns:f="urn:f"><xsl:param name="e"/><xsl:sequence select="string-join(sort(for $p in in-scope-prefixes($e)[. != 'xml'] return $p || '=' || namespace-uri-for-prefix($p, $e)), ' ')"/></xsl:function>`

func TestCopySelect(t *testing.T) {
	const tree = `<xsl:variable name="t"><e a="1">text</e><xsl:comment>c</xsl:comment></xsl:variable>`
	runNamespaceTests(t, []namespaceTest{
		{"element", ``, ``, tree + `<xsl:copy select="$t/e"><xsl:copy-of select="@a"/><xsl:value-of select="name(), position(), last(), current()"/></xsl:copy>`, `<e a="1">e 1 1 text</e>`, ""},
		{"attribute", ``, ``, tree + `<o><xsl:copy select="$t/e/@a"/></o>`, `<o a="1"/>`, ""},
		{"comment", ``, ``, tree + `<o><xsl:copy select="$t/comment()"><a/></xsl:copy></o>`, `<o><!--c--></o>`, ""},
		{"document node", ``, ``, tree + `<o><xsl:copy select="$t"><xsl:value-of select="count(node())"/></xsl:copy></o>`, `<o>2</o>`, ""},
		{"empty sequence", ``, ``, `<o><xsl:copy select="z"><a/></xsl:copy></o>`, `<o/>`, ""},
		{"atomic value", ``, ``, `<o><xsl:copy select="1 + 1"><a/></xsl:copy></o>`, `<o>2</o>`, ""},
		{"several items", ``, ``, `<o><xsl:copy select="1, 2"/></o>`, "XTTE3180", ""},
		{"focus afterwards", ``, ``, `<o><xsl:for-each select="x, x/y"><xsl:copy select="/x"/><xsl:value-of select="name(), position()"/></xsl:for-each></o>`, `<o><x/>x 1<x/>y 2</o>`, ""},
		{"no current template rule", ``, `<xsl:template match="x"><xsl:copy select="y"><xsl:next-match/></xsl:copy></xsl:template>`, `<xsl:apply-templates/>`, "XTDE0560", ""},
		{"attribute sets", ``, `<xsl:attribute-set name="s"><xsl:attribute name="n" select="name()"/></xsl:attribute-set>`, `<xsl:copy select="x" use-attribute-sets="s"/>`, `<x n="x"/>`, ""},
	})
}

func TestCopyNamespaces(t *testing.T) {
	const (
		attrs = `xmlns:f="urn:f" exclude-result-prefixes="#all"`
		tree  = `<xsl:variable name="t"><p:a xmlns:p="urn:p" xmlns:u="urn:u"><b xmlns:v="urn:v" xmlns:w="urn:w" w:x="1"/></p:a></xsl:variable>`
		show  = `<xsl:for-each select="$r//*"><n name="{name()}"><xsl:value-of select="f:ns(.)"/></n></xsl:for-each>`
	)
	runNamespaceTests(t, []namespaceTest{
		{"copy-of", attrs, ``, tree + `<xsl:copy-of select="$t"/>`, `<p:a xmlns:p="urn:p" xmlns:u="urn:u"><b xmlns:v="urn:v" xmlns:w="urn:w" w:x="1"/></p:a>`, ""},
		{"copy-of, no", attrs, ``, tree + `<xsl:copy-of select="$t" copy-namespaces="no"/>`, `<p:a xmlns:p="urn:p"><b xmlns:w="urn:w" w:x="1"/></p:a>`, ""},
		{"copy-of of a descendant", attrs, ``, tree + `<xsl:copy-of select="$t/*/b" copy-namespaces="no"/>`, `<b xmlns:w="urn:w" w:x="1"/>`, ""},
		{"copy-of of a descendant, yes", attrs, inScope, tree + `<xsl:variable name="r"><xsl:copy-of select="$t/*/b"/></xsl:variable>` + show, `<n name="b">p=urn:p u=urn:u v=urn:v w=urn:w</n>`, ""},
		{"copy", attrs, ``, tree + `<xsl:copy select="$t/*"/>`, `<p:a xmlns:p="urn:p" xmlns:u="urn:u"/>`, ""},
		{"copy, no", attrs, ``, tree + `<xsl:copy select="$t/*" copy-namespaces=" false "/>`, `<p:a xmlns:p="urn:p"/>`, ""},
		{"copy, no, with an attribute", attrs, ``, tree + `<xsl:copy select="$t/*/b" copy-namespaces="0"><xsl:copy-of select="@*"/></xsl:copy>`, `<b xmlns:w="urn:w" w:x="1"/>`, ""},
		{"identity transformation", attrs, `<xsl:template match="@*|node()" mode="i"><xsl:copy copy-namespaces="no"><xsl:apply-templates select="@*|node()" mode="i"/></xsl:copy></xsl:template>`, tree + `<xsl:apply-templates select="$t/*" mode="i"/>`, `<p:a xmlns:p="urn:p"><b xmlns:w="urn:w" w:x="1"/></p:a>`, ""},
		{"default namespace", attrs, ``, `<xsl:variable name="t"><a xmlns="urn:d"><b xmlns=""/></a></xsl:variable><o xmlns="urn:o"><xsl:copy-of select="$t//b" copy-namespaces="no"/><xsl:copy-of select="$t" copy-namespaces="no"/></o>`, `<o xmlns="urn:o"><b xmlns=""/><a xmlns="urn:d"><b xmlns=""/></a></o>`, ""},
		{"copies do not inherit from each other", attrs, inScope, tree + `<xsl:variable name="r"><q:o xmlns:q="urn:q"><xsl:copy-of select="$t" copy-namespaces="no"/></q:o></xsl:variable><o>` + show + `</o>`, `<o><n name="q:o">q=urn:q</n><n name="p:a">p=urn:p q=urn:q</n><n name="b">q=urn:q w=urn:w</n></o>`, ""},
		{"xsl:namespace takes the prefix", attrs, ``, tree + `<xsl:copy select="$t/*" copy-namespaces="no"><xsl:namespace name="p">urn:other</xsl:namespace></xsl:copy>`, `<p_0:a xmlns:p="urn:other" xmlns:p_0="urn:p"/>`, "-"}, // Saxon has XTDE0430
		{"invalid value", attrs, ``, `<xsl:copy-of select="." copy-namespaces="No"/>`, "XTSE0020", ""},
		{"namespace node", attrs, ``, tree + `<o><xsl:copy-of select="$t/*/namespace::u"/></o>`, `<o xmlns:u="urn:u"/>`, ""},
	})
}

func TestInheritNamespaces(t *testing.T) {
	const (
		attrs = `xmlns:f="urn:f" exclude-result-prefixes="#all"`
		inner = `<xsl:variable name="i"><c xmlns:c="urn:c"><d/></c></xsl:variable>`
		show  = `<o><xsl:for-each select="$r//*"><n name="{name()}"><xsl:value-of select="f:ns(.)"/></n></xsl:for-each></o>`
	)
	tests := []namespaceTest{
		{"default", attrs, inScope, inner + `<xsl:variable name="r"><p:a xmlns:p="urn:p"><xsl:copy-of select="$i"/></p:a></xsl:variable>` + show,
			`<o><n name="p:a">p=urn:p</n><n name="c">c=urn:c p=urn:p</n><n name="d">c=urn:c p=urn:p</n></o>`, ""},
		{"literal result element", attrs, inScope, inner + `<xsl:variable name="r"><p:a xmlns:p="urn:p" xsl:inherit-namespaces="no"><xsl:copy-of select="$i"/></p:a></xsl:variable>` + show,
			`<o><n name="p:a">p=urn:p</n><n name="c">c=urn:c</n><n name="d">c=urn:c</n></o>`, ""},
		{"xsl:element", attrs, inScope, inner + `<xsl:variable name="r"><xsl:element name="p:a" namespace="urn:p" inherit-namespaces="no"><xsl:copy-of select="$i"/></xsl:element></xsl:variable>` + show,
			`<o><n name="p:a">p=urn:p</n><n name="c">c=urn:c</n><n name="d">c=urn:c</n></o>`, ""},
		{"xsl:copy", attrs, inScope, inner + `<xsl:variable name="s"><a xmlns:p="urn:p"/></xsl:variable><xsl:variable name="r"><xsl:copy select="$s/*" inherit-namespaces="no"><xsl:copy-of select="$i"/></xsl:copy></xsl:variable>` + show,
			`<o><n name="a">p=urn:p</n><n name="c">c=urn:c</n><n name="d">c=urn:c</n></o>`, ""},
		{"default namespace", attrs, inScope, `<xsl:variable name="i"><c:c xmlns:c="urn:c"/></xsl:variable><xsl:variable name="r"><xsl:element name="a" namespace="urn:p" inherit-namespaces="no"><xsl:copy-of select="$i"/></xsl:element></xsl:variable><o><xsl:copy-of select="$r"/></o>`,
			`<o><a xmlns="urn:p"><c:c xmlns="" xmlns:c="urn:c"/></a></o>`, ""},
		{"undeclared prefixes are not written", attrs, ``, inner + `<p:a xmlns:p="urn:p" xsl:inherit-namespaces="no"><xsl:copy-of select="$i"/></p:a>`, `<p:a xmlns:p="urn:p"><c xmlns:c="urn:c"><d/></c></p:a>`, ""},
		{"copy of an undeclaration", attrs, inScope, inner + `<xsl:variable name="v"><p:a xmlns:p="urn:p" xsl:inherit-namespaces="no"><xsl:copy-of select="$i"/></p:a></xsl:variable><xsl:variable name="r"><p:b xmlns:p="urn:p2"><xsl:copy-of select="$v//d"/><xsl:copy-of select="$v"/></p:b></xsl:variable>` + show,
			`<o><n name="p:b">p=urn:p2</n><n name="d">c=urn:c p=urn:p2</n><n name="p:a">p=urn:p</n><n name="c">c=urn:c</n><n name="d">c=urn:c</n></o>`,
			// In Saxon, the namespace p of p:b skips p:a, contrary to §5.7.1.
			`<o><n name="p:b">p=urn:p2</n><n name="d">c=urn:c p=urn:p2</n><n name="p:a">p=urn:p</n><n name="c">c=urn:c p=urn:p2</n><n name="d">c=urn:c p=urn:p2</n></o>`},
		{"nested literal result elements", attrs, inScope, `<xsl:variable name="r"><a xmlns:p="urn:p"><b xmlns:q="urn:q"><xsl:element name="c"/></b></a></xsl:variable>` + show,
			`<o><n name="a">p=urn:p</n><n name="b">p=urn:p q=urn:q</n><n name="c">p=urn:p q=urn:q</n></o>`, ""},
		{"literal result element in another binding", attrs, inScope, `<xsl:variable name="s"><a xmlns:p="urn:p2"/></xsl:variable><xsl:variable name="r"><o xmlns:p="urn:p"><xsl:for-each select="$s/*"><xsl:copy><b/></xsl:copy></xsl:for-each></o></xsl:variable>` + show,
			`<o><n name="o">p=urn:p</n><n name="a">p=urn:p2</n><n name="b">p=urn:p</n></o>`, ""},
		{"invalid value", attrs, ``, `<a xsl:inherit-namespaces="maybe"/>`, "XTSE0020", ""},
	}
	runNamespaceTests(t, tests)
}

func TestContentOrder(t *testing.T) {
	runNamespaceTests(t, []namespaceTest{
		{"attribute after a child", ``, ``, `<a><b/><xsl:attribute name="c">1</xsl:attribute></a>`, "XTDE0410", ""},
		{"copied attribute after text", ``, ``, `<xsl:variable name="v"><e a="1"/></xsl:variable><a>text<xsl:copy-of select="$v/e/@a"/></a>`, "XTDE0410", ""},
		{"attribute after an empty text node", ``, ``, `<a><xsl:value-of select="''"/><xsl:attribute name="c">1</xsl:attribute></a>`, `<a c="1"/>`, ""},
		{"namespace node after a child", ``, ``, `<a><b/><xsl:namespace name="n">urn:n</xsl:namespace></a>`, "XTDE0410", ""},
		{"attribute in a document node", ``, ``, `<a><xsl:document><xsl:attribute name="c">1</xsl:attribute></xsl:document></a>`, "XTDE0420", ""},
		{"attribute in a variable", ``, ``, `<xsl:variable name="v"><xsl:attribute name="c">1</xsl:attribute></xsl:variable><a><xsl:copy-of select="$v"/></a>`, "XTDE0420", ""},
		{"attributes in a sequence", ``, ``, `<xsl:variable name="v" as="item()*"><xsl:attribute name="c">1</xsl:attribute></xsl:variable><a><xsl:copy-of select="$v"/></a>`, `<a c="1"/>`, ""},
	})
}

func TestTextContent(t *testing.T) {
	runNamespaceTests(t, []namespaceTest{
		{"no-break space", ``, ``, "<a><b>&#160;</b><xsl:if test='true()'>&#160;</xsl:if></a>", "<a><b>\u00a0</b>\u00a0</a>", ""},
		{"no-break space in a template", ``, `<xsl:template name="n">&#160;</xsl:template>`, `<a><xsl:call-template name="n"/></a>`, "<a>\u00a0</a>", ""},
		{"separator in a comment", ``, ``, `<a><xsl:comment><xsl:sequence select="1, 2"/></xsl:comment><xsl:processing-instruction name="p"><xsl:sequence select="1, 2"/></xsl:processing-instruction></a>`, `<a><!--1 2--><?p 1 2?></a>`, ""},
		{"text nodes in a comment", ``, ``, `<a><xsl:comment>a<xsl:value-of select="1"/>b</xsl:comment></a>`, `<a><!--a1b--></a>`, ""},
	})
}
