package goxslt

import (
	"os"
	"strings"
	"testing"
)

const defaultNSSource = `<r xmlns:p="urn:p" i="1" p:i="2" p:j="3"><x>n</x><p:x>p</p:x><x xmlns="urn:d">d</x></r>`

// TestXPathDefaultNamespace checks that an element name without a prefix in an
// XPath expression is in the xpath-default-namespace, or in no namespace. With
// SAXON_JAR set, Saxon must give the same.
func TestXPathDefaultNamespace(t *testing.T) {
	const (
		show = `<xsl:value-of select="*/x"/>`
		nsD  = ` xpath-default-namespace="urn:d"`
		nsP  = ` xpath-default-namespace="urn:p"`
		none = ` xpath-default-namespace=""`
	)
	root := func(s string) string { return `<xsl:template match="/">` + s + `</xsl:template>` }
	for _, tc := range []struct{ name, attrs, decls, want string }{
		{"no namespace", "", root(show), "n"},
		{"descendants", "", root(`<xsl:value-of select="//x, count(//*:x)"/>`), "n 3"},
		{"default namespace of the stylesheet", ` xmlns="urn:d"`, root(show), "n"},
		{"attribute", "", root(`<xsl:value-of select="r/@i, count(r/@j), count(r/@*:j)"/>`), "1 0 1"},
		{"kind test", "", root(`<xsl:value-of select="*/element(x), */*[2] instance of element(x)"/>`), "n false"},

		{"on the stylesheet", nsD, root(show), "d"},
		{"on the template", "", `<xsl:template match="/"` + nsD + `>` + show + `</xsl:template>`, "d"},
		{"on the instruction", "", root(`<xsl:value-of select="*/x"` + nsP + `/>` + show), "pn"},
		{"on a literal element", "", root(`<xsl:variable name="v"><e xsl:xpath-default-namespace="urn:p">` + show + `</e></xsl:variable><xsl:value-of select="$v"/>` + show), "pn"},
		{"reset", nsD, root(`<xsl:if test="true()"` + none + `>` + show + `</xsl:if>` + show), "nd"},
		{"not for attributes", nsP, root(`<xsl:value-of select="*/@i, count(*/@j)"/>`), "1 0"},
		{"attribute value template", nsP, root(`<xsl:variable name="v"><e a="{*/x}"/></xsl:variable><xsl:value-of select="$v/*/@a"/>`), "p"},
		{"text value template", nsP + ` expand-text="yes"`, root(`{*/x}`), "p"},
		{"sort key", "", root(`<xsl:for-each select="*/*"><xsl:sort select="self::x"` + nsP + `/><xsl:value-of select="."/></xsl:for-each>`), "ndp"},
		{"predicate of a pattern", "", root(`<xsl:apply-templates select="*"/>`) + `<xsl:template match="*[x = 'p']"` + nsP + `>P</xsl:template>`, "P"},
		{"key", "", `<xsl:key name="k" match="r" use="p:x" xmlns:p="urn:p"/><xsl:key name="d" match="*" use="x"` + nsD + `/>` +
			root(`<xsl:value-of select="count(key('k', 'p')), count(key('d', 'd')), count(key('d', 'n'))"/>`), "1 1 0"},
		{"global variable", "", `<xsl:variable name="g" select="/*/x"` + nsP + `/>` + root(`<xsl:value-of select="$g"/>`), "p"},
		{"called template", nsD, root(`<xsl:call-template name="t"/>`+show) + `<xsl:template name="t"` + nsP + `>` + `<xsl:value-of select="/*/x"/></xsl:template>`, "pd"},
		{"function", nsD, root(`<xsl:value-of select="f:f(*)" xmlns:f="urn:f"/>`+show) +
			`<xsl:function name="f:f" xmlns:f="urn:f"` + nsP + `><xsl:param name="n"/><xsl:value-of select="$n/x"/></xsl:function>`, "pd"},
		{"function item", "", root(`<xsl:variable name="f" select="function($n) { string($n/x) }"` + nsP + `/><xsl:value-of select="$f(*)"/>` + show), "pn"},
		{"use-when", nsD, root(`<xsl:value-of select="'yes'" use-when="parse-xml('&lt;x xmlns=&quot;urn:d&quot;/>')/x"/>`), "yes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			style := `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"` + tc.attrs + `>` +
				`<xsl:output method="text"/>` + tc.decls + `</xsl:stylesheet>`
			if jar := os.Getenv("SAXON_JAR"); jar != "" {
				if got := strings.TrimSpace(runSaxon(t, jar, style, defaultNSSource)); got != tc.want {
					t.Errorf("Saxon: got %q, want %q", got, tc.want)
				}
			}
			got, err := transformWith(style, defaultNSSource)
			if err != nil {
				t.Fatal(err)
			}
			if got = strings.TrimSpace(got); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
