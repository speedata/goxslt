package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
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

// The as attribute checks and converts atomic values with the function
// conversion rules (XPath 3.1 §3.1.5.2).
func TestSequenceTypeOfAtomics(t *testing.T) {
	// variable binds sel to a variable of type as and returns its value and
	// whether it has the type test.
	variable := func(as, sel, test string) string {
		return `<xsl:template match="/"><xsl:variable name="v" as="` + as + `" select="` + sel + `"/><xsl:value-of select="$v, $v instance of ` + test + `"/></xsl:template>`
	}
	param := func(as string) string {
		return `<xsl:param name="p" as="` + as + `"/><xsl:template match="/"><xsl:value-of select="$p instance of ` + as + `"/></xsl:template>`
	}
	for _, tc := range []struct {
		name, body string
		param      any
		want       string // result, or error code
	}{
		{"attribute to date", variable("xs:date", "/doc/@d", "xs:date"), nil, "2024-02-29 true"},
		{"other prefix", variable("xsd:date", "/doc/@d", "xs:date"), nil, "2024-02-29 true"},
		{"EQName", variable("Q{http://www.w3.org/2001/XMLSchema}date", "/doc/@d", "xs:date"), nil, "2024-02-29 true"},
		{"other prefix integer", variable("xsd:integer", "/doc/@n", "xs:integer"), nil, "7 true"},
		{"content to date", `<xsl:template match="/"><xsl:variable name="v" as="xs:date"><xsl:value-of select="/doc/@d"/></xsl:variable><xsl:value-of select="year-from-date($v)"/></xsl:template>`, nil, "2024"},
		{"string to date", variable("xs:date", "'2024-02-29'", "xs:date"), nil, "XTTE0570"},
		{"invalid date", variable("xs:date", "/doc/@n", "xs:date"), nil, "XTTE0570"},
		{"empty", variable("xs:date", "()", "xs:date"), nil, "XTTE0570"},
		{"optional empty", variable("xs:date?", "()", "xs:date?"), nil, "true"},
		{"negative decimal", variable("xs:decimal", "-1.5", "xs:decimal"), nil, "-1.5 true"},
		{"array", variable("xs:date+", "[/doc/@d, /doc/@d]", "xs:date+"), nil, "2024-02-29 2024-02-29 true"},
		{"array count", variable("xs:date", "[/doc/@d, /doc/@d]", "xs:date"), nil, "XTTE0570"},
		{"anyAtomicType", variable("xs:anyAtomicType", "/doc/@n", "xs:untypedAtomic"), nil, "7 true"},
		{"unknown type", variable("xs:dat", "1", "xs:date"), nil, "XPST0051"},
		{"user type", variable("q:type", "1", "xs:date"), nil, "XPST0051"},
		{"type without namespace", variable("date", "1", "xs:date"), nil, "XPST0051"},
		{"undeclared prefix", variable("x:date", "1", "xs:date"), nil, "XTSE0280"},
		{"function type", `<xsl:template match="/"><xsl:variable name="v" as="function(xs:string) as xs:integer" select="string-length#1"/><xsl:value-of select="$v('abc')"/></xsl:template>`, nil, "3"},
		{"function param", `<xsl:function name="q:f"><xsl:param name="p" as="xs:date"/><xsl:sequence select="$p + xs:dayTimeDuration('P1D')"/></xsl:function><xsl:template match="/"><xsl:value-of select="q:f(/doc/@d)"/></xsl:template>`, nil, "2024-03-01"},
		{"function result", `<xsl:function name="q:f" as="xs:gYear"><xsl:sequence select="1"/></xsl:function><xsl:template match="/"><xsl:value-of select="q:f()"/></xsl:template>`, nil, "XTTE0780"},

		{"string to integer", variable("xs:integer", "'5'", "xs:integer"), nil, "XTTE0570"},
		{"integer to string", variable("xs:string", "5", "xs:string"), nil, "XTTE0570"},
		{"integer to boolean", variable("xs:boolean", "1", "xs:boolean"), nil, "XTTE0570"},
		{"decimal to integer", variable("xs:integer", "round(2.5)", "xs:integer"), nil, "XTTE0570"},
		{"fraction to integer", variable("xs:integer", "/doc/@f", "xs:integer"), nil, "XTTE0570"},
		{"negative integer", variable("xs:integer", "-5", "xs:integer"), nil, "-5 true"},
		{"integer to double", variable("xs:double", "5", "xs:double"), nil, "5 true"},
		{"empty to string", variable("xs:string", "()", "xs:string"), nil, "XTTE0570"},
		{"empty text to string", `<xsl:template match="/"><xsl:variable name="v" as="xs:string"><xsl:value-of select="()"/></xsl:variable><xsl:value-of select="$v = ''"/></xsl:template>`, nil, "true"},
		{"no value", `<xsl:template name="t"><xsl:param name="p" as="xs:string"/></xsl:template><xsl:template match="/"><xsl:call-template name="t"/></xsl:template>`, nil, "XTDE0700"},

		// Strings from the caller count as untyped.
		{"stylesheet param integer", param("xs:integer"), "7", "true"},
		{"stylesheet param boolean", param("xs:boolean"), "true", "true"},
		{"stylesheet param", param("xs:date"), "2024-02-29", "true"},
		{"stylesheet param token", param("xs:token"), "a", "true"},
		{"stylesheet param invalid", param("xs:date"), "x", "XTTE0590"},
		{"stylesheet param type", param("xs:date"), true, "XTTE0590"},
		{"stylesheet param any", param("xs:anyAtomicType"), "a", "true"},
	} {
		style, err := goxml.Parse(strings.NewReader(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:q="urn:p" exclude-result-prefixes="#all">` + tc.body + `</xsl:stylesheet>`))
		if err != nil {
			t.Fatal(err)
		}
		src, err := goxml.Parse(strings.NewReader(`<doc n="7" d="2024-02-29" f="1.5"/>`))
		if err != nil {
			t.Fatal(err)
		}
		var opts TransformOptions
		if tc.param != nil {
			opts.Parameters = map[string]goxpath.Sequence{"p": {tc.param}}
		}
		var got string
		ss, err := Compile(style)
		if err == nil {
			var res *TransformResult
			if res, err = TransformWithOptions(ss, src, opts); err == nil {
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

func TestStaticParamConversion(t *testing.T) {
	style, err := goxml.Parse(strings.NewReader(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:xs="http://www.w3.org/2001/XMLSchema">
<xsl:param name="p" static="yes" as="xs:date"/>
<xsl:template match="/" use-when="year-from-date($p) = 2024">ok</xsl:template></xsl:stylesheet>`))
	if err != nil {
		t.Fatal(err)
	}
	ss, err := CompileWithOptions(style, CompileOptions{StaticParameters: map[string]goxpath.Sequence{"p": {"2024-02-29"}}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Transform(ss, &goxml.XMLDocument{})
	if err != nil {
		t.Fatal(err)
	}
	if got := SerializeResult(res.Document); got != "ok" {
		t.Errorf("got %q, want ok", got)
	}
}
