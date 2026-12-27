package goxslt

import (
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/speedata/goxml"
)

const (
	scopeSource = `<r xmlns:a="urn:a" xmlns:b="urn:b"><a:x i="1">a</a:x><b:x i="2">b</b:x></r>`
	// f() and the decimal formats exist in two namespaces, whose prefixes are
	// not known outside of these declarations.
	scopeDecls = `<xsl:function name="n:f" xmlns:n="urn:a"><xsl:sequence select="'fa'"/></xsl:function><xsl:function name="n:f" xmlns:n="urn:b"><xsl:sequence select="'fb'"/></xsl:function>` +
		`<xsl:decimal-format name="n:d" xmlns:n="urn:a" decimal-separator="," grouping-separator="."/>` +
		`<xsl:decimal-format name="n:d" xmlns:n="urn:b" decimal-separator="!"/>`
	nsA = ` xmlns:p="urn:a"`
	nsB = ` xmlns:p="urn:b"`
)

// runScopeTest compares the text output of a stylesheet with the attributes
// attrs on the root element. With SAXON_JAR set, Saxon must give the same.
func runScopeTest(t *testing.T, attrs, decls, want string) {
	t.Helper()
	style := `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" exclude-result-prefixes="#all"` + attrs + `>` +
		scopeDecls + decls + `</xsl:stylesheet>`
	// goxslt does not copy the namespace declarations of literal elements.
	withoutDeclarations := strings.NewReplacer(nsA, "", nsB, "").Replace
	if jar := os.Getenv("SAXON_JAR"); jar != "" {
		got := withoutDeclarations(runSaxon(t, jar, style, scopeSource))
		if !strings.Contains(got, "<out>"+strings.ReplaceAll(want, " />", "/>")+"</out>") {
			t.Errorf("Saxon: got %s, want %s", got, want)
		}
	}
	got, err := transformWith(style, scopeSource)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(withoutDeclarations(got), "<out>"+want+"</out>") {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestLocalNamespaces(t *testing.T) {
	const (
		name = `<xsl:value-of select="/r/p:x"/>`
		test = `<xsl:value-of select="p:f()"/>`
	)
	body := func(s string) string { return `<xsl:template match="/"><out>` + s + `</out></xsl:template>` }
	in := func(ns, s string) string { return `<xsl:if test="true()"` + ns + `>` + s + `</xsl:if>` }
	for _, tc := range []struct{ name, attrs, decls, want string }{
		{"function name", "", body(`<xsl:value-of select="p:f()"` + nsA + `/><xsl:value-of select="p:f()"` + nsB + `/>`), "fafb"},
		{"name test", "", body(`<xsl:value-of select="/r/p:x"` + nsA + `/><xsl:value-of select="/r/p:x"` + nsB + `/>`), "ab"},
		{"wildcard and attribute", "", body(`<xsl:value-of select="/r/p:*/@i, count(/r/*/@p:i)"` + nsB + `/>`), "2 0"},
		{"format-number", "", body(`<xsl:value-of select="format-number(1234.5, '#.##0,0', 'p:d')"` + nsA + `/>/<xsl:value-of select="format-number(1.5, '0!0', 'p:d')"` + nsB + `/>`), "1.234,5/1!5"},
		{"type name", "", body(`<xsl:value-of select="1 instance of p:integer, p:date('2026-01-02')" xmlns:p="http://www.w3.org/2001/XMLSchema"/>`), "true 2026-01-02"},
		{"name in a string", "", `<xsl:key name="n:k" match="n:x" use="@i" xmlns:n="urn:a"/>` + body(`<xsl:value-of select="key('p:k', '1'), function-available('p:f'), namespace-uri-from-QName(xs:QName('p:x'))"`+nsA+` xmlns:xs="http://www.w3.org/2001/XMLSchema"/>`), "a true urn:a"},

		{"enclosing element", "", body(in(nsA, `<xsl:for-each select="/r">`+test+name+`</xsl:for-each>`)), "faa"},
		{"inner wins", "", body(in(nsA, test+name+in(nsB, test+name)+test+name)), "faafbbfaa"},
		{"inner wins over the stylesheet", nsA, body(test + in(nsB, test+name) + test + name), "fafbbfaa"},
		{"template", nsA, `<xsl:template match="/"` + nsB + `><out><xsl:call-template name="t"/>` + test + `</out></xsl:template><xsl:template name="t">` + test + `</xsl:template>`, "fafb"},
		{"applied templates", nsA, `<xsl:template match="/"><out><xsl:apply-templates select="r/*"/>` + test + `</out></xsl:template>` +
			`<xsl:template match="p:x">[` + test + `]</xsl:template><xsl:template match="p:x[p:f() = 'fb']"` + nsB + `>{` + test + `}</xsl:template>`, "[fa]{fb}fa"},
		{"literal element", "", body(`<e a="{p:f()}"` + nsB + `>` + name + `</e>`), `<e a="fb">b</e>`},
		{"text value template", "", body(`<xsl:text expand-text="yes"` + nsB + `>{p:f()}</xsl:text>`), "fb"},
		{"after an error", nsA, body(`<xsl:try><xsl:value-of select="error()"` + nsB + `/><xsl:catch>` + test + `</xsl:catch></xsl:try>` + test), "fafa"},

		{"variable", "", body(`<xsl:variable name="v" select="p:f()"` + nsB + `/><xsl:value-of select="$v"/>`), "fb"},
		{"when", nsA, body(`<xsl:choose><xsl:when test="p:f() = 'fb'">1</xsl:when><xsl:when test="p:f() = 'fb'"` + nsB + `>` + test + `</xsl:when></xsl:choose>` + test), "fbfa"},
		{"otherwise", nsA, body(`<xsl:choose><xsl:when test="false()"/><xsl:otherwise` + nsB + `>` + test + `</xsl:otherwise></xsl:choose>` + test), "fbfa"},
		{"catch", nsA, body(`<xsl:try select="error()"><xsl:catch select="p:f()"` + nsB + `/></xsl:try>` + test), "fbfa"},
		{"sort", nsA, body(`<xsl:for-each select="1, 2"><xsl:sort select="if (p:f() = 'fb') then -. else ."` + nsB + `/><xsl:sort select="p:f()"/>` + test + `<xsl:value-of select="."/></xsl:for-each>`), "fa2fa1"},
		{"sort order", nsA, body(`<xsl:perform-sort select="1, 2"><xsl:sort order="{if (p:f() = 'fb') then 'descending' else 'ascending'}"` + nsB + `/></xsl:perform-sort>`), "2 1"},
		{"with-param", nsA, body(`<xsl:call-template name="t"><xsl:with-param name="p" select="p:f()"`+nsB+`/></xsl:call-template>`) + `<xsl:template name="t"><xsl:param name="p"/><xsl:param name="q" select="p:f()"` + nsB + `/><xsl:param name="r" select="p:f()"/><xsl:value-of select="$p, $q, $r"/></xsl:template>`, "fb fb fa"},
		{"analyze-string", nsA, body(`<xsl:analyze-string select="'xy'" regex="x"><xsl:matching-substring` + nsB + `>` + test + `</xsl:matching-substring><xsl:non-matching-substring>` + test + `</xsl:non-matching-substring></xsl:analyze-string>`), "fbfa"},
		{"on-empty", nsA, body(`<e><xsl:on-empty select="p:f()"` + nsB + `/></e>`), "<e>fb</e>"},
		{"on-non-empty", nsA, body(`<e><xsl:on-non-empty` + nsB + `>` + test + `</xsl:on-non-empty>x</e>`), "<e>fbx</e>"},
		{"on-completion", nsA, body(`<xsl:iterate select="1"><xsl:param name="i" select="p:f()"` + nsB + `/><xsl:on-completion select="p:f(), $i"` + nsB + `/></xsl:iterate>`), "fb fb"},
		{"fallback", nsA, body(`<x:x xmlns:x="urn:x" xsl:extension-element-prefixes="x"><xsl:fallback` + nsB + `>` + test + `</xsl:fallback></x:x>`), "fb"},
		{"fallback of an unknown instruction", nsA, body(`<xsl:unknown version="4.0"><xsl:fallback` + nsB + `>` + test + `</xsl:fallback></xsl:unknown>`), "fb"},
		{"map", nsA, body(`<xsl:variable name="m" as="map(*)"><xsl:map` + nsB + `><xsl:map-entry key="1" select="p:f()"/></xsl:map></xsl:variable><xsl:value-of select="$m(1), $m instance of map(*)"/>`), "fb true"},
		{"group patterns", nsA, body(`<xsl:for-each-group select="/r/*" group-starting-with="p:x"` + nsB + `>(<xsl:value-of select="current-group()/@i"/>)</xsl:for-each-group>`), "(1)(2)"},
		{"number", nsA, body(`<xsl:for-each select="/r/*[2]"><xsl:number count="p:x[p:f() = 'fb']" level="any"` + nsB + `/></xsl:for-each>`), "1"},

		{"function", nsA, `<xsl:function name="l:g" xmlns:l="urn:l"` + nsB + `><xsl:sequence select="p:f()"/></xsl:function>` + body(`<xsl:value-of select="l:g(), p:f(), for-each(1 to 2, function($i) { l:g() || p:f() })" xmlns:l="urn:l"/>`), "fb fa fbfa fbfa"},
		{"function item", nsA, body(`<xsl:variable name="f" select="function($n) { $n/p:x || p:f() }, p:f#0"` + nsB + `/><xsl:value-of select="$f[1](/r), $f[2](), p:f()"/>`), "bfb fb fa"},
		{"global variable", nsA, `<xsl:variable name="v" select="p:f()"` + nsB + `/><xsl:param name="w"` + nsB + `>` + test + `</xsl:param>` + body(test+`<xsl:value-of select="$v, $w"/>`), "fafb fb"},
		{"key", nsA, `<xsl:key name="k" match="p:x[p:f() = 'fb']" use="p:f()"` + nsB + `/><xsl:template match="/"><out><xsl:value-of select="key('k', 'fb')"/><xsl:apply-templates select="r/*"/></out></xsl:template>` +
			`<xsl:template match="key('k', 'fb')"` + nsB + `>k</xsl:template><xsl:template match="*">-</xsl:template>`, "b-k"},
		{"attribute set", nsA, `<xsl:attribute-set name="s"><xsl:attribute name="i" select="p:f()"` + nsB + `/><xsl:attribute name="j" select="p:f()"/></xsl:attribute-set>` + body(`<e xsl:use-attribute-sets="s"/>`), `<e i="fb" j="fa" />`},
		{"simplified content", "", body(`<e xmlns="urn:default"` + nsA + `>` + test + `</e>`), `<e xmlns="urn:default">fa</e>`},
	} {
		t.Run(tc.name, func(t *testing.T) { runScopeTest(t, tc.attrs, tc.decls, tc.want) })
	}
}

// Modules can use a prefix for different namespaces.
func TestNamespacesOfModules(t *testing.T) {
	module := func(attrs, rest string) string {
		return `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" exclude-result-prefixes="#all"` + attrs + `>` + rest + `</xsl:stylesheet>`
	}
	function := func(picture string) string {
		return `<xsl:function name="p:g"><xsl:param name="r"/><xsl:sequence select="$r/p:x || p:f() || format-number(1.5, '` + picture + `', 'p:d')"/></xsl:function>`
	}
	files := map[string]string{
		"main.xsl": module(nsA, `<xsl:import href="b.xsl"/><xsl:include href="c.xsl"/>`+scopeDecls+
			function("0,0")+
			`<xsl:template match="/"><out><xsl:value-of select="p:g(/r)"/>;<xsl:call-template name="b"/>;<xsl:call-template name="c"/>;<xsl:apply-templates select="r/*"/></out></xsl:template>`+
			`<xsl:template match="p:x">main</xsl:template>`),
		"b.xsl": module(nsB, function("0!0")+
			`<xsl:template name="b"><xsl:value-of select="p:g(/r)"/></xsl:template>`+
			`<xsl:template match="p:x"><xsl:value-of select="p:f()"/></xsl:template>`),
		"c.xsl": module(` xmlns:q="urn:b"`, `<xsl:template name="c"><xsl:value-of select="q:g(/r)"/></xsl:template>`),
	}
	got := transformFiles(t, files, scopeSource)
	if want := "<out>afa1,5;bfb1!5;bfb1!5;mainfb</out>"; !strings.Contains(got, want) {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A prefix is not known outside of the element that declares it.
func TestUndeclaredPrefix(t *testing.T) {
	_, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`+scopeDecls+
		`<xsl:template match="/"><xsl:value-of select="p:f()"`+nsA+`/><xsl:value-of select="p:f()"/></xsl:template></xsl:stylesheet>`, scopeSource)
	if err == nil || !strings.Contains(err.Error(), "XPST0081") {
		t.Errorf("got %v, want XPST0081", err)
	}
}

// A variable without "as" can have a map as its value, which Saxon rejects. The
// xsl:map can declare namespaces as well.
func TestMapVariableWithNamespaces(t *testing.T) {
	got, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`+scopeDecls+
		`<xsl:template match="/"><xsl:variable name="m"><xsl:map`+nsB+`><xsl:map-entry key="1" select="p:f()"/></xsl:map></xsl:variable>`+
		`<out><xsl:value-of select="$m(1)"/></out></xsl:template></xsl:stylesheet>`, scopeSource)
	if err != nil || !strings.Contains(got, "<out>fb</out>") {
		t.Errorf("got %s (%v)", got, err)
	}
}

// Parallel transformations share the namespaces of the stylesheet.
func TestLocalNamespacesParallel(t *testing.T) {
	var wg sync.WaitGroup
	ss := compileString(t, `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"`+nsA+`>`+scopeDecls+
		`<xsl:template match="/"><out><xsl:for-each select="1 to 50"><xsl:value-of select="p:f(), (1 to 2) ! p:f()"`+nsB+`/>;</xsl:for-each></out></xsl:template></xsl:stylesheet>`)
	for range 8 {
		wg.Go(func() {
			doc, err := goxml.Parse(strings.NewReader(scopeSource))
			if err != nil {
				t.Error(err)
				return
			}
			res, err := Transform(ss, doc)
			if err != nil {
				t.Error(err)
				return
			}
			if got := SerializeResult(res.Document); !strings.Contains(got, strings.Repeat("fb fb fb;", 50)) {
				t.Errorf("got %s", got)
			}
		})
	}
	wg.Wait()
}
