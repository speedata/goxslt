package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// The as attribute checks the kind, name and type of nodes (XPath 3.1 §2.5.5)
// and converts atomized nodes (XSLT 3.0 §9.3).
func TestSequenceTypeOfNodes(t *testing.T) {
	const source = `<doc n="0" xml:lang="de"><foo>5</foo><foo>6</foo><bar/><p:foo xmlns:p="urn:p"/>text<!--c--><?pi x?></doc>`
	// variable binds sel to a variable of type as and counts the items.
	variable := func(as, sel string) string {
		return `<xsl:template match="/"><xsl:variable name="v" as="` + as + `" select="` + sel + `"/><xsl:value-of select="count($v)"/></xsl:template>`
	}
	const doc = `<xsl:template match="/">%</xsl:template>`
	in := func(body string) string { return strings.Replace(doc, "%", body, 1) }

	for _, tc := range []struct {
		name, body string
		want       string // result, or error code
	}{
		{"element", variable("element()*", "//*"), "5"},
		{"element with attribute", variable("element()*", "//@n"), "XTTE0570"},
		{"element with document", variable("element()", "/"), "XTTE0570"},
		{"element name", variable("element(foo)*", "/doc/foo[. != '']"), "2"},
		{"element other name", variable("element(foo)*", "/doc/bar"), "XTTE0570"},
		{"element other namespace", variable("element(foo)", "/doc/q:foo"), "XTTE0570"},
		{"element prefix", variable("element(q:foo)", "/doc/q:foo"), "1"},
		{"element EQName", variable("element(Q{urn:p}foo)", "/doc/q:foo"), "1"},
		{"element undeclared prefix", variable("element(x:foo)", "/doc"), "XTSE0280"},
		{"element invalid name", variable("element(q:*)", "/doc"), "XPST0003"},
		{"element untyped", variable("element(bar, xs:untyped)", "/doc/bar"), "1"},
		{"element nilled type", variable("element(*, xs:anyType?)", "/doc/bar"), "1"},
		{"element typed", variable("element(bar, xs:integer)", "/doc/bar"), "XTTE0570"},
		{"element typed empty", variable("element(bar, xs:integer)?", "()"), "0"},
		{"count", variable("element(foo)", "/doc/foo[. != '']"), "XTTE0570"},
		{"space before occurrence", variable("element(foo) *", "/doc/bar"), "XTTE0570"},
		{"parentheses", variable("(element(bar))+", "/doc/bar"), "1"},
		{"attribute", variable("attribute()+", "//@*"), "2"},
		{"attribute name", variable("attribute(n)", "/doc/@n"), "1"},
		{"attribute other name", variable("attribute(m)", "/doc/@n"), "XTTE0570"},
		{"attribute xml prefix", variable("attribute(xml:lang)", "/doc/@xml:lang"), "1"},
		{"attribute type", variable("attribute(*, xs:untypedAtomic)", "/doc/@n"), "1"},
		{"text", variable("text()", "/doc/text()"), "1"},
		{"text with element", variable("text()", "/doc/bar"), "XTTE0570"},
		{"comment", variable("comment()", "/doc/comment()"), "1"},
		{"pi", variable("processing-instruction(pi)", "/doc/processing-instruction()"), "1"},
		{"pi other target", variable("processing-instruction('x')", "/doc/processing-instruction()"), "XTTE0570"},
		{"document", variable("document-node(element(doc))", "/"), "1"},
		{"document other element", variable("document-node(element(foo))", "/"), "XTTE0570"},
		{"node", variable("node()*", "/, //node(), //@*"), "13"},
		{"node with string", variable("node()", "'a'"), "XTTE0570"},
		{"empty-sequence", variable("empty-sequence()", "()"), "0"},
		{"empty-sequence with item", variable("empty-sequence()", "1"), "XTTE0570"},

		{"attribute to integer", in(`<xsl:variable name="v" as="xs:integer" select="/doc/@n"/><xsl:value-of select="$v + 1"/>`), "1"},
		{"elements to integer", in(`<xsl:variable name="v" as="xs:integer*" select="/doc/foo[. != '']"/><xsl:value-of select="sum($v)"/>`), "11"},
		{"attribute to double", in(`<xsl:variable name="v" as="xs:double" select="/doc/@n"/><xsl:value-of select="$v + 1.5"/>`), "1.5"},
		{"attribute to boolean", in(`<xsl:variable name="v" as="xs:boolean" select="/doc/@n"/><xsl:value-of select="$v"/>`), "false"},

		{"xpath-default-namespace", in(`<xsl:variable name="v" as="element(foo)" select="/doc/q:foo" xpath-default-namespace="urn:p"/><xsl:value-of select="count($v)"/>`), "1"},
		{"local namespace", in(`<xsl:variable name="v" as="element(l:foo)" select="/doc/q:foo" xmlns:l="urn:p"/><xsl:value-of select="count($v)"/>`), "1"},
		{"content", in(`<xsl:variable name="v" as="element(row)*"><row/><row/></xsl:variable><xsl:value-of select="count($v)"/>`), "2"},
		{"other content", in(`<xsl:variable name="v" as="element(row)*"><row/><cell/></xsl:variable>`), "XTTE0570"},

		{"with-param", `<xsl:template name="t"><xsl:param name="p"/></xsl:template>` + in(`<xsl:call-template name="t"><xsl:with-param name="p" as="element(foo)" select="/doc/bar"/></xsl:call-template>`), "XTTE0570"},
		{"supplied param", `<xsl:template match="bar"><xsl:param name="p" as="element(foo)"/></xsl:template>` +
			in(`<xsl:apply-templates select="/doc/bar"><xsl:with-param name="p" select="/doc/bar"/></xsl:apply-templates>`), "XTTE0590"},
		{"default param", `<xsl:template name="t"><xsl:param name="p" as="element(foo)" select="/doc/bar"/></xsl:template>` + in(`<xsl:call-template name="t"/>`), "XTTE0600"},
		{"function param", `<xsl:function name="q:f"><xsl:param name="p" as="element(foo)"/></xsl:function>` + in(`<xsl:sequence select="q:f(/doc/bar)"/>`), "XTTE0790"},
		{"function result", `<xsl:function name="q:f" as="element(foo)"><bar/></xsl:function>` + in(`<xsl:sequence select="q:f()"/>`), "XTTE0780"},

		{"named template", `<xsl:template name="t" as="element(foo)"><bar/></xsl:template>` + in(`<xsl:call-template name="t"/>`), "XTTE0505"},
		{"template rule", `<xsl:template match="bar" as="element(foo)"><bar/></xsl:template>` + in(`<xsl:apply-templates select="/doc/bar"/>`), "XTTE0505"},
		{"template rule result", `<xsl:template match="bar" as="element(foo)"><foo/></xsl:template>` + in(`<xsl:apply-templates select="/doc/bar"/>`), "<foo />"},
		{"template rule attribute", `<xsl:template match="@n" as="attribute(n)"><xsl:copy/></xsl:template>` + in(`<e><xsl:apply-templates select="/doc/@n"/>x</e>`), `<e n="0">x</e>`},
		{"next-match", `<xsl:template match="bar" as="element(foo)"><bar/></xsl:template><xsl:template match="bar" priority="2"><xsl:next-match/></xsl:template>` +
			in(`<xsl:apply-templates select="/doc/bar"/>`), "XTTE0505"},
	} {
		style, err := goxml.Parse(strings.NewReader(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:q="urn:p" exclude-result-prefixes="#all">` + tc.body + `</xsl:stylesheet>`))
		if err != nil {
			t.Fatal(err)
		}
		src, err := goxml.Parse(strings.NewReader(source))
		if err != nil {
			t.Fatal(err)
		}
		var got string
		ss, err := Compile(style)
		if err == nil {
			var res *TransformResult
			if res, err = Transform(ss, src); err == nil {
				got = SerializeResult(res.Document)
			}
		}
		if err != nil {
			if got = err.Error(); strings.Contains(got, tc.want+": ") {
				continue
			}
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
