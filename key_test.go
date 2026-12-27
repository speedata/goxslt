package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// The key index is built on the first call of key(), here in the middle of
// evaluating a path. This must not change current() for the nodes that
// follow.
func TestKeyIndexKeepsCurrent(t *testing.T) {
	result := runXSLT(t, `<doc><g><i d="1">a</i></g><g><i d="1">b</i></g><g><i d="2">c</i></g></doc>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:key name="k" match="i" use="."/>
  <xsl:template match="/">
    <xsl:for-each select="doc/g[1]/i/@d">
      <out><xsl:value-of select="/doc/g/i[@d = current()][key('k', .)]" separator=","/></out>
    </xsl:for-each>
  </xsl:template>
</xsl:stylesheet>`)
	if want := `<out>a,b</out>`; !strings.Contains(result, want) {
		t.Errorf("missing %s in %s", want, result)
	}
}

func runKeyTest(t *testing.T, source, decls, body, want string) {
	t.Helper()
	result := runXSLT(t, source, `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`+decls+
		`<xsl:template match="/"><out>`+body+`</out></xsl:template></xsl:stylesheet>`)
	if want == "" {
		want = "<out />"
	} else {
		want = "<out>" + want + "</out>"
	}
	if !strings.Contains(result, want) {
		t.Errorf("missing %s in %s", want, result)
	}
}

func TestCompositeKey(t *testing.T) {
	source := `<doc><i id="1" a="x" b="y"/><i id="2" a="xy" b=""/><i id="3" a="x"/><i id="4" a="x" b="y"/></doc>`
	key := `<xsl:key name="k" match="i" use="@a, @b" composite="yes"/>`
	for _, tc := range []struct{ value, want string }{
		{"('x', 'y')", "1 4"},
		{"('y', 'x')", ""},
		{"('xy', '')", "2"},
		{"'x'", "3"},
		{"'xy'", ""},
		{"()", ""},
	} {
		runKeyTest(t, source, key, `<xsl:value-of select="key('k', `+tc.value+`)/@id"/>`, tc.want)
		runKeyTest(t, source, key, `<xsl:value-of select="key('k', `+tc.value+`, /doc)/@id"/>`, tc.want)
		runKeyTest(t, source, key+`<xsl:variable name="v" select="`+tc.value+`"/><xsl:template match="i"/><xsl:template match="key('k', $v)" priority="2"><xsl:value-of select="@id, ''"/></xsl:template>`,
			`<xsl:variable name="r"><xsl:apply-templates select="doc/i"/></xsl:variable><xsl:value-of select="normalize-space($r)"/>`, tc.want)
	}
}

func TestKeyContent(t *testing.T) {
	source := `<doc><i id="1">b a</i><i id="2">b</i></doc>`
	runKeyTest(t, source,
		`<xsl:key name="k" match="i"><xsl:variable name="v" select="tokenize(.)"/><xsl:sequence select="$v"/></xsl:key>`,
		`<xsl:variable name="v" select="'keep'"/><xsl:value-of select="key('k', 'b')/@id, key('k', 'a')/@id, $v"/>`,
		"1 2 1 keep")
}

// Several declarations and several values must not disturb document order.
func TestKeyDocumentOrder(t *testing.T) {
	runKeyTest(t, `<doc><a id="1">x</a><b id="2">x</b><a id="3">y</a><b id="4">x</b></doc>`,
		`<xsl:key name="k" match="b" use="."/><xsl:key name="k" match="a" use="."/>`,
		`<xsl:value-of select="key('k', ('y', 'x'))/@id"/>`, "1 2 3 4")
}

// The key value is evaluated with the matched node as focus and sees global
// variables only, wherever the index is built.
func TestKeyIndexScope(t *testing.T) {
	runKeyTest(t, `<doc><i id="1">x</i></doc>`,
		`<xsl:variable name="p" select="'g-'"/><xsl:key name="k" match="i" use="concat($p, ., position())"/>`,
		`<xsl:variable name="d" select="."/><xsl:variable name="p" select="'l-'"/><xsl:for-each select="'a', 'g-x1'"><xsl:value-of select="key('k', ., $d)/@id"/></xsl:for-each>`,
		"1")
}

func TestKeyUseOrContent(t *testing.T) {
	for _, key := range []string{
		`<xsl:key name="k" match="i"/>`,
		`<xsl:key name="k" match="i" use="17">twelve</xsl:key>`,
		`<xsl:key name="k" match="i" use="17"><xsl:sequence select="1"/></xsl:key>`,
	} {
		doc, err := goxml.Parse(strings.NewReader(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">` + key + `</xsl:stylesheet>`))
		if err != nil {
			t.Fatal(err)
		}
		_, err = Compile(doc)
		if err == nil || !strings.Contains(err.Error(), "XTSE1205") {
			t.Errorf("%s: got %v, want XTSE1205", key, err)
		}
	}
}

func TestExpandTextBoolean(t *testing.T) {
	for value, want := range map[string]string{"yes": "2", "true": "2", "1": "2", "no": "{1+1}", "false": "{1+1}", "0": "{1+1}"} {
		result := runXSLT(t, `<doc/>`, `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:template match="/" expand-text="`+value+`"><out>{1+1}</out></xsl:template>
</xsl:stylesheet>`)
		if want = "<out>" + want + "</out>"; !strings.Contains(result, want) {
			t.Errorf("expand-text=%s: missing %s in %s", value, want, result)
		}
	}
}

// Key values are compared by type, except in XSLT 1.0 stylesheets.
func TestKeyTypes(t *testing.T) {
	const source = `<doc><i id="1">4</i><i id="2">4.0</i><i id="3">NaN</i></doc>`
	const str, num = `<xsl:key name="k" match="i" use="."/>`, `<xsl:key name="k" match="i" use="number(.)"/>`
	for _, tc := range []struct{ decl, value, want string }{
		{str, "'4'", "1"},
		{str, "4", ""},
		{str, "/doc/i[1]", "1"},
		{num, "4", "1 2"},
		{num, "4.0", "1 2"},
		{num, "'4'", ""},
		{num, "number('NaN')", ""},
		{`<xsl:key name="k" match="i"><xsl:sequence select="number(.)"/></xsl:key>`, "4", "1 2"},
		{`<xsl:key name="k" match="i" version="1.0" use="."/>`, "4", "1"},
		{`<xsl:key name="k" match="i" use="[string(.), 'x']"/>`, "'x'", "1 2 3"},
	} {
		runKeyTest(t, source, tc.decl, `<xsl:value-of select="key('k', `+tc.value+`)/@id"/>`, tc.want)
	}
}

// key() with two arguments searches the tree of the context node, also if its
// root is an element without a parent.
func TestKeyParentlessTree(t *testing.T) {
	runKeyTest(t, `<doc><i id="source">x</i></doc>`, `<xsl:key name="k" match="i" use="."/>`,
		`<xsl:variable name="v" as="element()"><r><i id="tree">x</i></r></xsl:variable><xsl:value-of select="$v/i/key('k', 'x')/@id, $v/key('k', 'x')/@id"/>`,
		"tree tree")
}

const (
	collBase = "http://www.w3.org/2005/xpath-functions/collation/"
	collCI   = collBase + "html-ascii-case-insensitive"
	collUCA1 = "http://www.w3.org/2013/collation/UCA?lang=de;strength=primary"
)

func TestKeyCollation(t *testing.T) {
	source := `<doc><i id="1" a="x">Thou</i><i id="2" a="X">thou</i><i id="3" a="y">thöu</i><i id="4" a="x">4</i></doc>`
	key := func(attrs string) string { return `<xsl:key name="k" match="i" ` + attrs + `/>` }
	for _, tc := range []struct{ name, decls, value, want string }{
		{"default", key(`use="."`), "'thou'", "2"},
		{"codepoint", key(`use="." collation="` + collBase + `codepoint"`), "'thou'", "2"},
		{"case-insensitive", key(`use="." collation="` + collCI + `"`), "'THOU'", "1 2"},
		{"whitespace", key(`use="." collation=" ` + collCI + ` "`), "'THOU'", "1 2"},
		{"UCA", key(`use="." collation="` + collUCA1 + `"`), "'thou'", "1 2 3"},
		{"relative", key(`use="." xml:base="` + collBase + `" collation="html-ascii-case-insensitive"`), "'THOU'", "1 2"},
		{"composite", key(`use="., @a" composite="yes" collation="` + collCI + `"`), "('THOU', 'x')", "1 2"},
		{"version 1.0", key(`use="." version="1.0" collation="` + collCI + `"`), "('THOU', 4)", "1 2 4"},
		{"numbers", key(`use="number(@id)" collation="` + collCI + `"`), "2", "2"},
		{"default-collation", key(`use="." default-collation="` + collCI + `"`), "'THOU'", "1 2"},
		{"default-collation list", key(`use="." default-collation="urn:x ` + collCI + ` ` + collBase + `codepoint"`), "'THOU'", "1 2"},
		{"collation wins", key(`use="." default-collation="` + collCI + `" collation="` + collBase + `codepoint"`), "'thou'", "2"},
		{"same effective collation", key(`use="." collation="`+collCI+`"`) + key(`use="@a" default-collation="`+collCI+`"`), "('THOU', 'x')", "1 2 4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runKeyTest(t, source, tc.decls, `<xsl:value-of select="key('k', `+tc.value+`)/@id"/>`, tc.want)
			runKeyTest(t, source, tc.decls, `<xsl:value-of select="key('k', `+tc.value+`, /doc)/@id"/>`, tc.want)
		})
	}
}

// The default-collation of the stylesheet applies to all its keys.
func TestKeyDefaultCollationOfStylesheet(t *testing.T) {
	got, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" default-collation="`+collCI+`">
<xsl:key name="k" match="i" use="."/><xsl:template match="/"><out><xsl:value-of select="count(key('k', 'A'))"/></out></xsl:template></xsl:stylesheet>`, `<r><i>a</i><i>A</i></r>`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "<out>2</out>"; !strings.Contains(got, want) {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestKeyCollationErrors(t *testing.T) {
	for _, tc := range []struct{ decls, want string }{
		{`<xsl:key name="k" match="i" use="." collation="urn:x"/>`, "XTSE1210"},
		{`<xsl:key name="k" match="i" use="." default-collation="urn:x urn:y"/>`, "XTSE0125"},
		{`<xsl:key name="k" match="i" use="." collation="` + collCI + `"/><xsl:key name="k" match="j" use="."/>`, "XTSE1220"},
	} {
		_, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`+tc.decls+`</xsl:stylesheet>`, `<r/>`)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got error %v, want %s", tc.decls, err, tc.want)
		}
	}
	// The same collation, once explicitly and once by default.
	runKeyTest(t, `<r><i>a</i><j>a</j></r>`,
		`<xsl:key name="k" match="i" use="." collation="`+collBase+`codepoint"/><xsl:key name="k" match="j" use="."/>`,
		`<xsl:value-of select="count(key('k', 'a'))"/>`, "2")
}
