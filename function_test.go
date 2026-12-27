package goxslt

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// outTemplate returns a template that writes the values of the expression into
// the out element.
func outTemplate(expr string) string {
	return `<xsl:template match="/"><out><xsl:value-of select="` + expr + `"/></out></xsl:template>`
}

const overloads = `<xsl:function name="f:a"><xsl:sequence select="'zero'"/></xsl:function>
	<xsl:function name="f:a"><xsl:param name="x"/><xsl:param name="y"/><xsl:sequence select="f:a(concat($x, $y))"/></xsl:function>
	<xsl:function name="f:a"><xsl:param name="x"/><xsl:sequence select="concat('one ', $x)"/></xsl:function>`

func TestFunctionOverloads(t *testing.T) {
	for _, tc := range []struct{ name, expr, want string }{
		{"no parameter", `f:a()`, "zero"},
		{"one parameter", `f:a(1)`, "one 1"},
		{"calls the other one", `f:a(1, 2)`, "one 12"},
		{"reference", `f:a#2(3, 4), f:a#0()`, "one 34 zero"},
		{"partial application", `f:a(1, ?)(2)`, "one 12"},
		{"function-lookup", `function-lookup(xs:QName('f:a'), 1)(5), count(function-lookup(xs:QName('f:a'), 3))`, "one 5 0"},
		{"function-available", `(0 to 3) ! function-available('f:a', .), function-available('f:a')`, "true true true false true"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runCollationTest(t, "", overloads+outTemplate(tc.expr), "<x/>", tc.want)
		})
	}
	_, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:f="urn:f">`+overloads+outTemplate(`f:a(1, 2, 3)`)+`</xsl:stylesheet>`, "<x/>")
	if err == nil || !strings.Contains(err.Error(), "XPST0017") {
		t.Errorf("got %v, want XPST0017", err)
	}
}

// TestFunctionOverrideByArity checks that a function overrides the imported one
// with the same number of parameters only.
func TestFunctionOverrideByArity(t *testing.T) {
	dir := t.TempDir()
	const head = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:f="urn:f" exclude-result-prefixes="f">`
	writeFile(t, dir, "imported.xsl", head+`<xsl:function name="f:a">imported 0</xsl:function>
		<xsl:function name="f:a"><xsl:param name="x"/>imported 1</xsl:function></xsl:stylesheet>`)
	writeFile(t, dir, "main.xsl", head+`<xsl:import href="imported.xsl"/><xsl:function name="f:a">main 0</xsl:function>`+
		outTemplate(`string(f:a()), string(f:a(1))`)+`</xsl:stylesheet>`)
	ss, err := CompileFile(filepath.Join(dir, "main.xsl"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := goxml.Parse(strings.NewReader("<x/>"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Transform(ss, src)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := SerializeResult(res.Document), "<out>main 0 imported 1</out>"; !strings.Contains(got, want) {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestGlobalsAndFunctions(t *testing.T) {
	const double = `<xsl:function name="f:d"><xsl:param name="n"/><xsl:sequence select="2 * $n"/></xsl:function>`
	const useG = `<xsl:function name="f:g"><xsl:sequence select="$g"/></xsl:function>`
	for _, tc := range []struct{ name, decls, want string }{
		{"variable", `<xsl:variable name="v" select="f:d(4)"/>` + double, "8"},
		{"parameter", `<xsl:param name="v" select="f:d(4)"/>` + double, "8"},
		{"content", `<xsl:variable name="v"><xsl:value-of select="f:d(4)"/></xsl:variable>` + double, "8"},
		{"function reference", `<xsl:variable name="v" select="for-each(1 to 2, $h)"/><xsl:variable name="h" select="f:d#1"/>` + double, "2 4"},

		// The order of evaluation depends on what the called code uses.
		{"function uses a later variable", `<xsl:variable name="v" select="f:g()"/>` + useG + `<xsl:variable name="g" select="7"/>`, "7"},
		{"function calls a function", `<xsl:variable name="v" select="f:h()"/><xsl:function name="f:h"><xsl:sequence select="f:g() + 1"/></xsl:function>` + useG + `<xsl:variable name="g" select="f:d(3)"/>` + double, "7"},
		{"named template", `<xsl:variable name="v"><xsl:call-template name="t"/></xsl:variable><xsl:template name="t"><xsl:value-of select="$g"/></xsl:template><xsl:variable name="g" select="7"/>`, "7"},
		{"template rule", `<xsl:variable name="v"><xsl:apply-templates select="/x/i" mode="m"/></xsl:variable><xsl:template match="i[@n = $g]" mode="m">yes</xsl:template><xsl:variable name="g" select="2"/>`, "yes"},
		{"key", `<xsl:variable name="v" select="key('k', 5)/@n"/><xsl:key name="k" match="i" use="@n + $g"/><xsl:variable name="g" select="3"/>`, "2"},
		{"key in a pattern", `<xsl:variable name="v"><xsl:apply-templates select="/x/i" mode="m"/></xsl:variable><xsl:key name="k" match="i" use="@n"/><xsl:template match="key('k', '2')" mode="m">yes</xsl:template>`, "yes"},
		{"attribute set", `<xsl:variable name="v" as="xs:string"><xsl:variable name="e" as="element()"><e xsl:use-attribute-sets="s"/></xsl:variable><xsl:sequence select="string($e/@a)"/></xsl:variable><xsl:attribute-set name="s"><xsl:attribute name="a" select="$g"/></xsl:attribute-set><xsl:variable name="g" select="7"/>`, "7"},

		// The evaluation on first use does not see where it happens.
		{"local variable of the caller", `<xsl:variable name="v"><xsl:variable name="g" select="1"/><xsl:value-of select="f:g(), $g"/></xsl:variable>` + useG + `<xsl:variable name="g" select="7"/>`, "7 1"},
		{"variable of let", `<xsl:variable name="v" select="(let $g := 1 return (f:g(), $g)), $g"/>` + useG + `<xsl:variable name="g" select="7"/>`, "7 1 7"},
		{"context item", `<xsl:variable name="v"><xsl:for-each select="/x/i"><xsl:value-of select="$g, @n"/></xsl:for-each></xsl:variable><xsl:variable name="g" select="count(*), position()"/>`, "1 1 2"},
		{"current group", `<xsl:variable name="v"><xsl:for-each-group select="/x/i" group-by="@n"><xsl:value-of select="$g, current-grouping-key()"/></xsl:for-each-group></xsl:variable><xsl:variable name="g"><xsl:for-each-group select="1" group-by="'k'"><xsl:value-of select="current-grouping-key()"/></xsl:for-each-group></xsl:variable>`, "k 2"},

		// This only looks like a cycle.
		{"local variable in a function", `<xsl:variable name="v" select="f:h()"/><xsl:function name="f:h"><xsl:variable name="v" select="3"/><xsl:sequence select="$v"/></xsl:function>`, "3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runCollationTest(t, "", tc.decls+outTemplate("$v"), `<x><i n="2"/></x>`, tc.want)
		})
	}
}

// TestFunctionScope checks that a function sees the global variable and not the
// local one of its caller.
func TestFunctionScope(t *testing.T) {
	runCollationTest(t, "", `<xsl:variable name="g" select="'global'"/>
		<xsl:function name="f:g"><xsl:sequence select="$g"/></xsl:function>
		<xsl:template match="/"><out><xsl:variable name="g" select="'local'"/><xsl:value-of select="f:g(), $g"/></out></xsl:template>`,
		"<x/>", "global local")
}

func TestGlobalCircularity(t *testing.T) {
	for name, decls := range map[string]string{
		"variables": `<xsl:variable name="v" select="$w"/><xsl:variable name="w" select="$v"/>`,
		"function":  `<xsl:variable name="v" select="f:v()"/><xsl:function name="f:v"><xsl:sequence select="$v"/></xsl:function>`,
	} {
		_, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:f="urn:f">`+decls+outTemplate("$v")+`</xsl:stylesheet>`, "<x/>")
		if err == nil || !strings.Contains(err.Error(), "XTDE0640") {
			t.Errorf("%s: got %v, want XTDE0640", name, err)
		}
	}
}
