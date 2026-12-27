package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// TestSerializeFunction checks that stylesheets use fn:serialize of goxpath
// with all its parameters.
func TestSerializeFunction(t *testing.T) {
	parse := func(s string) *goxml.XMLDocument {
		doc, err := goxml.Parse(strings.NewReader(s))
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	ss, err := Compile(parse(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
		<xsl:output method="text"/>
		<xsl:template match="/">
			<xsl:variable name="tree"><a><xsl:copy-of select="r/*"/></a></xsl:variable>
			<xsl:value-of select="serialize($tree), serialize(r/@n/data(), map{'method': 'json'})" separator="|"/>
		</xsl:template>
	</xsl:stylesheet>`))
	if err != nil {
		t.Fatal(err)
	}
	result, err := Transform(ss, parse(`<r n="x"><b/></r>`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := result.Document.Stringvalue(), `<a><b/></a>|"x"`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
