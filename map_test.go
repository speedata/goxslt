package goxslt

import (
	"strings"
	"testing"
)

func TestMapKeys(t *testing.T) {
	const m = `<xsl:variable name="m" as="map(*)"><xsl:map><xsl:for-each select="/x/i"><xsl:map-entry key="@n" select="string(.)"/></xsl:for-each><xsl:map-entry key="1" select="'number'"/></xsl:map></xsl:variable>`
	runCollationTest(t, ` xmlns:map="http://www.w3.org/2005/xpath-functions/map"`, m+
		outTemplate(`$m('a'), $m('1'), $m(1), $m(/x/i[1]/@n), map:keys($m)[string(.) = 'a'] instance of xs:untypedAtomic`),
		`<x><i n="a">A</i><i n="1">string</i></x>`, "A string number A true")

	for _, key := range []string{"()", "(1, 2)"} {
		_, err := transformWith(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`+
			`<xsl:template match="/"><xsl:variable name="m"><xsl:map><xsl:map-entry key="`+key+`" select="1"/></xsl:map></xsl:variable></xsl:template></xsl:stylesheet>`, "<x/>")
		if err == nil || !strings.Contains(err.Error(), "XPTY0004") {
			t.Errorf("key %s: got %v, want XPTY0004", key, err)
		}
	}
}
