package goxslt

import (
	"strings"
	"testing"
)

// TestLiteralElementDefaultNamespace checks that literal result elements in a
// temporary tree know their namespace without their ancestors.
func TestLiteralElementDefaultNamespace(t *testing.T) {
	got := runXSLT(t, `<x/>`, `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
		<xsl:variable name="v"><r xmlns="urn:a"><c/><d xmlns=""/></r></xsl:variable>
		<xsl:template match="/">
			<xsl:value-of select="$v/*/* ! namespace-uri()" separator="|"/>
			<xsl:copy-of select="$v"/>
		</xsl:template></xsl:stylesheet>`)
	if want := `urn:a|<r xmlns="urn:a"><c /><d xmlns="" /></r>`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// XSLT 3.0, 5.6.1: the expression in a value template may be omitted.
func TestEmptyValueTemplate(t *testing.T) {
	xslt := `<xsl:stylesheet xmlns:xsl="http://www.w3.org/1999/XSL/Transform" version="3.0" expand-text="yes">
<xsl:output omit-xml-declaration="yes"/>
<xsl:template match="/"><a b="{}1{ (: c :) }2{(: (: c :) :)3}">x{}y{ (: '}' :) }z{(: c :) 'v'}</a></xsl:template>
</xsl:stylesheet>`
	got, err := transformWith(xslt, `<r/>`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<a b="123">xyzv</a>`; !strings.Contains(got, want) {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Tokens after the end of an expression are a syntax error.
func TestTrailingTokens(t *testing.T) {
	xslt := `<xsl:stylesheet xmlns:xsl="http://www.w3.org/1999/XSL/Transform" version="3.0">
<xsl:template match="/"><a><xsl:value-of select="count(r))"/></a></xsl:template>
</xsl:stylesheet>`
	_, err := transformWith(xslt, `<r/>`)
	if err == nil || !strings.Contains(err.Error(), "XPST0003") {
		t.Errorf("got error %v, want XPST0003", err)
	}
}
