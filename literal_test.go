package goxslt

import "testing"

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
