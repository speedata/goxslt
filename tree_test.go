package goxslt

import (
	"strings"
	"testing"
)

// treeTest runs body as the content of <out> in the template for "/", with
// decls as additional declarations, and returns the content of <out>.
func treeTest(t *testing.T, source, decls, body string) string {
	t.Helper()
	result := runXSLT(t, source, `<xsl:stylesheet version="3.0"
  xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:f="urn:f" exclude-result-prefixes="#all">
  <xsl:mode name="copy" on-no-match="shallow-copy"/>`+decls+`
  <xsl:template match="/"><out>`+body+`</out></xsl:template>
</xsl:stylesheet>`)
	_, result, _ = strings.Cut(result, "<out>")
	result, _, _ = strings.Cut(result, "</out>")
	return result
}

func TestDocumentNodes(t *testing.T) {
	const doc = `<xsl:document><d><e/></d></xsl:document>`
	for _, tc := range []struct{ name, decls, body, want string }{
		{"function", `<xsl:function name="f:f" as="document-node()">` + doc + `</xsl:function>`,
			`<xsl:value-of select="count(f:f()/d/e)"/>`, "1"},
		{"function without as", `<xsl:function name="f:f">` + doc + `</xsl:function>`,
			`<xsl:value-of select="count(f:f()/d/e)"/>`, "1"},
		{"variable", ``,
			`<xsl:variable name="v" as="document-node()">` + doc + `</xsl:variable><xsl:value-of select="count($v/d)"/>`, "1"},
		{"sequence", `<xsl:function name="f:f"><xsl:param name="d"/><xsl:sequence select="$d"/></xsl:function>`,
			`<xsl:value-of select="f:f(/) is /, count(f:f(/)/doc)"/>`, "true 1"},
		{"copy-of", `<xsl:function name="f:f"><xsl:param name="d"/><xsl:copy-of select="$d"/></xsl:function>`,
			`<xsl:value-of select="f:f(/) is /, count(f:f(/)/doc)"/>`, "false 1"},
		{"shallow-copy", `<xsl:function name="f:f"><xsl:param name="d"/><xsl:apply-templates select="$d" mode="copy"/></xsl:function>`,
			`<xsl:value-of select="count(f:f(/)/doc/a)"/>`, "1"},
		{"replaced by its children in an element", ``, doc, "<d><e /></d>"},
		{"empty document is vacuous", ``, `<xsl:document/><xsl:on-empty>empty</xsl:on-empty>`, "empty"},
	} {
		if got := treeTest(t, `<doc><a/></doc>`, tc.decls, tc.body); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Nodes of temporary trees have an identity and a position in document order.
func TestTemporaryTreeOrder(t *testing.T) {
	const tree = `<xsl:variable name="v"><a/><b/>x<c><d/></c></xsl:variable>`
	const copied = `<xsl:variable name="v"><xsl:apply-templates select="doc/node()" mode="copy"/></xsl:variable>`
	for _, variable := range []string{tree, copied} {
		for _, tc := range []struct{ expr, want string }{
			{"count($v/b/preceding-sibling::*), count($v/b/following-sibling::*)", "1 1"},
			{"$v/a &lt;&lt; $v/b, $v/b &lt;&lt; $v/a, $v/a is $v/b, $v/a is $v/a", "true false false true"},
			{"($v/c | $v/a | $v/b) ! name()", "a b c"},
			{"count($v//d/ancestor::*/..)", "1"},
		} {
			got := treeTest(t, `<doc><a/><b/>x<c><d/></c></doc>`, "", variable+`<xsl:value-of select="`+tc.expr+`"/>`)
			if got != tc.want {
				t.Errorf("%s: got %q, want %q", tc.expr, got, tc.want)
			}
		}
	}
}

// Copying a node must not move the original into the new tree.
func TestCopyKeepsOriginal(t *testing.T) {
	for _, instr := range []string{"copy-of", "sequence"} {
		got := treeTest(t, `<doc><a><b/></a><c/></doc>`, "",
			`<x><xsl:`+instr+` select="doc/a"/></x><xsl:value-of select="name(doc/a/..), name(doc/c/preceding-sibling::*)"/>`)
		if want := "<x><a><b /></a></x>doc a"; got != want {
			t.Errorf("xsl:%s: got %q, want %q", instr, got, want)
		}
	}
	// xsl:sequence in a function returns the node itself.
	got := treeTest(t, `<doc><a/></doc>`,
		`<xsl:function name="f:f"><xsl:param name="n"/><xsl:sequence select="$n"/></xsl:function>`,
		`<xsl:value-of select="f:f(doc/a) is doc/a, name(f:f(doc/a)/..)"/>`)
	if want := "true doc"; got != want {
		t.Errorf("function result: got %q, want %q", got, want)
	}
}
