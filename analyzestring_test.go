package goxslt

import (
	"strings"
	"testing"
)

func analyzeString(sel, attrs string) string {
	return `<xsl:template match="/"><out><xsl:analyze-string select="` + sel + `" ` + attrs + `>
		<xsl:matching-substring>[<xsl:value-of select="., regex-group(1)" separator="|"/>]</xsl:matching-substring>
		<xsl:non-matching-substring><xsl:value-of select="."/></xsl:non-matching-substring>
	</xsl:analyze-string></out></xsl:template>`
}

func TestAnalyzeStringFlags(t *testing.T) {
	for _, tc := range []struct{ name, sel, attrs, want string }{
		{"no flags", "'a.b'", `regex="(.)b"`, "a[.b|.]"},
		{"x", "'abc'", `regex=" a &#10; ( b ) " flags="x"`, "[ab|b]c"},
		{"x keeps whitespace in classes", "'a b'", `regex=" a [ ] b " flags="x"`, "[a b|]"},
		{"x has no comments", "'a#b'", `regex="a # b" flags="x"`, "[a#b|]"},
		{"q", "'a.b(c)'", `regex="." flags="q"`, "a[.|]b(c)"},
		{"q with i", "'x(A)'", `regex="(a)" flags="qi"`, "x[(A)|]"},
		{"i", "'xA'", `regex="(a)" flags="i"`, "x[A|A]"},
		{"value template", "'xA'", `regex="(a)" flags="{'i'}"`, "x[A|A]"},
		{"empty flags", "'xA'", `regex="(A)" flags=""`, "x[A|A]"},
		{"XPath syntax", "'1a-'", `regex="\i\c*"`, "1[a-|]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runCollationTest(t, "", analyzeString(tc.sel, tc.attrs), "<x/>", tc.want)
		})
	}
	for attrs, code := range map[string]string{
		`regex="a" flags="k"`: "XTDE1145",
		`regex="("`:           "XTDE1140",
	} {
		_, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`+analyzeString("'a'", attrs)+`</xsl:stylesheet>`, "<x/>")
		if err == nil || !strings.Contains(err.Error(), code) {
			t.Errorf("%s: got %v, want %s", attrs, err, code)
		}
	}
}
