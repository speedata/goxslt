package goxslt

import (
	"strings"
	"testing"
)

const undeclaredSource = `<r xmlns:a="urn:a" i="1" a:i="2"><x>none</x><a:x>a</a:x></r>`

func undeclaredStylesheet(content string) string {
	return `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">` + content + `</xsl:stylesheet>`
}

// A name test with an undeclared prefix is an error. It used to select the
// nodes without a namespace.
func TestUndeclaredPrefixInNameTest(t *testing.T) {
	root := func(s string) string { return `<xsl:template match="/">` + s + `</xsl:template>` }
	for _, tc := range []struct{ name, content, code string }{
		{"element", root(`<xsl:value-of select="r/a:x"/>`), "XPST0081"},
		{"element wildcard", root(`<xsl:value-of select="r/a:*"/>`), "XPST0081"},
		{"attribute", root(`<xsl:value-of select="r/@a:i"/>`), "XPST0081"},
		{"attribute wildcard", root(`<xsl:value-of select="r/@a:*"/>`), "XPST0081"},
		{"kind test", root(`<xsl:value-of select="r/element(a:x)"/>`), "XPST0081"},
		{"type name", root(`<xsl:value-of select="r/x instance of element(x, a:T)"/>`), "XPST0081"},
		{"type name in as", root(`<xsl:variable name="v" as="element(x, a:T)?" select="()"/>`), "XTSE0280"},
		{"match type name", `<xsl:template match="element(x, a:T)"/>`, "XTSE0280"},
		{"match attribute type name", `<xsl:template match="attribute(*, a:T)"/>`, "XTSE0280"},
		{"match document type name", `<xsl:template match="document-node(element(x, a:T))"/>`, "XTSE0280"},
		{"match type name in a path", `<xsl:template match="r/element(x, a:T)"/>`, "XTSE0280"},
		{"no nodes", root(`<xsl:value-of select="nothing/a:x"/>`), "XPST0081"},
		{"attribute value template", root(`<e a="{r/a:x}"/>`), "XPST0081"},
		{"declared on another element", root(`<xsl:value-of select="r/a:x" xmlns:a="urn:a"/><xsl:value-of select="r/a:x"/>`), "XPST0081"},

		{"match element", `<xsl:template match="a:x"/>`, "XTSE0280"},
		{"match wildcard", `<xsl:template match="a:*"/>`, "XTSE0280"},
		{"match attribute", `<xsl:template match="@a:i"/>`, "XTSE0280"},
		{"match predicate", `<xsl:template match="r[a:x]"/>`, "XPST0081"},
		{"match predicate in a path", `<xsl:template match="r[@a:*]/x"/>`, "XPST0081"},
		{"match predicate in a union", `<xsl:template match="x | r[a:x]"/>`, "XPST0081"},
		{"match except", `<xsl:template match="* except a:x"/>`, "XTSE0280"},
		{"match descendant axis", `<xsl:template match="r/descendant::a:x"/>`, "XTSE0280"},
		{"match key", `<xsl:key name="k" match="x" use="."/><xsl:template match="key('k', 'x')/a:x"/>`, "XTSE0280"},
		{"key", `<xsl:key name="k" match="r[a:x]" use="@i"/>`, "XPST0081"},
		{"group pattern", root(`<xsl:for-each-group select="r/*" group-starting-with="x[a:x]"/>`), "XPST0081"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := transformWith(undeclaredStylesheet(tc.content), undeclaredSource)
			if err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Errorf("got %q (%v), want %s", got, err, tc.code)
			}
		})
	}
}

// These prefixes need no declaration, also in patterns.
func TestPredefinedPrefixInPattern(t *testing.T) {
	got, err := transformWith(undeclaredStylesheet(
		`<xsl:template match="/"><out><xsl:apply-templates select="r/x[1]"/></out></xsl:template>`+
			`<xsl:template match="x[not(@xml:lang)][not(fn:x)]">ok</xsl:template>`), undeclaredSource)
	if err != nil || !strings.Contains(got, "<out>ok</out>") {
		t.Errorf("got %s (%v)", got, err)
	}
}

// A prefix is known only in the module that declares it.
func TestUndeclaredPrefixInModule(t *testing.T) {
	const declaration = ` xmlns:a="urn:a"`
	template := func(attrs, body string) string {
		return strings.Replace(undeclaredStylesheet(body), ` version`, attrs+` version`, 1)
	}
	for _, decl := range []string{"include", "import"} {
		main := func(attrs, body string) string {
			return template(attrs, `<xsl:`+decl+` href="b.xsl"/><xsl:template match="/"><out>`+body+`</out></xsl:template>`)
		}
		t.Run(decl+", declared in the main module", func(t *testing.T) {
			_, err := transformFilesError(t, map[string]string{
				"main.xsl": main(declaration, `<xsl:call-template name="b"/>`),
				"b.xsl":    template("", `<xsl:template name="b"><xsl:value-of select="/r/a:x"/></xsl:template>`),
			}, undeclaredSource)
			if err == nil || !strings.Contains(err.Error(), "XPST0081") {
				t.Errorf("got %v, want XPST0081", err)
			}
		})
		t.Run(decl+", declared in the other module", func(t *testing.T) {
			_, err := transformFilesError(t, map[string]string{
				"main.xsl": main("", `<xsl:value-of select="/r/a:x"/>`),
				"b.xsl":    template(declaration, `<xsl:template name="b"/>`),
			}, undeclaredSource)
			if err == nil || !strings.Contains(err.Error(), "XPST0081") {
				t.Errorf("got %v, want XPST0081", err)
			}
		})
		t.Run(decl+", pattern in the other module", func(t *testing.T) {
			got := transformFiles(t, map[string]string{
				"main.xsl": main("", `<xsl:apply-templates select="/r"/>`),
				"b.xsl":    template(declaration, `<xsl:template match="r[a:x]">b</xsl:template>`),
			}, undeclaredSource)
			if !strings.Contains(got, ">b</out>") {
				t.Errorf("got %s", got)
			}
		})
	}
}
