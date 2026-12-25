package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// Atomic values keep their type when they pass through a sequence
// constructor.
func TestTypedItems(t *testing.T) {
	const head = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:map="http://www.w3.org/2005/xpath-functions/map" xmlns:f="urn:f" exclude-result-prefixes="#all">`
	for _, tc := range []struct{ name, decls, body, want string }{
		{"function", `<xsl:function name="f:x"><xsl:sequence select="1, true(), 'a', xs:date('2025-01-02')"/></xsl:function>`,
			`<xsl:value-of select="f:x()[1] instance of xs:integer, f:x()[2] instance of xs:boolean, f:x()[3] instance of xs:string, f:x()[4] instance of xs:date"/>`,
			"true true true true"},
		{"function comparison", `<xsl:function name="f:x"><xsl:sequence select="10"/></xsl:function>`,
			`<xsl:value-of select="f:x() gt 9"/>`, "true"},
		{"function returning false", `<xsl:function name="f:x"><xsl:sequence select="false()"/></xsl:function>`,
			`<xsl:value-of select="if (f:x()) then 'y' else 'n'"/>`, "n"},
		{"function returning map", `<xsl:function name="f:x"><xsl:map><xsl:map-entry key="'a'" select="1"/></xsl:map></xsl:function>`,
			`<xsl:value-of select="f:x()('a') + 1"/>`, "2"},
		{"variable", "", `<xsl:variable name="v" as="item()*"><xsl:sequence select="1 to 3"/></xsl:variable><xsl:value-of select="sum($v), $v instance of xs:integer*"/>`, "6 true"},
		{"content of element", "", `<a><xsl:sequence select="1, [2, 'b'], true()"/></a>`, "<a>1 2 b true</a>"},
		{"copy-of", "", `<xsl:copy-of select="1, 2.5, 'x'"/>`, "1 2.5 x"},
		{"sort", "", `<xsl:variable name="v" as="item()*"><xsl:perform-sort select="10, 9, 1"><xsl:sort select="."/></xsl:perform-sort></xsl:variable><xsl:value-of select="$v, $v instance of xs:integer*"/>`, "1 9 10 true"},
		{"sort leaves variable alone", "", `<xsl:variable name="v" select="3, 1, 2"/><xsl:for-each select="$v"><xsl:sort select="."/><xsl:value-of select=". + 1"/></xsl:for-each>-<xsl:value-of select="$v"/>`, "234-3 1 2"},
		{"sort times", "", `<xsl:for-each select="xs:time('12:00:00Z'), xs:time('12:30:00+01:00')"><xsl:sort select="."/><xsl:value-of select="position(), string(.), ''"/></xsl:for-each>`, "1 12:30:00+01:00 2 12:00:00Z "},
		{"copy atomic", "", `<xsl:variable name="v" as="item()*"><xsl:for-each select="1 to 2"><xsl:copy/></xsl:for-each></xsl:variable><xsl:value-of select="$v instance of xs:integer+"/>`, "true"},
		{"map from loop", "", `<xsl:variable name="m"><xsl:map><xsl:for-each select="1 to 3"><xsl:map-entry key="." select=". * 2"/></xsl:for-each></xsl:map></xsl:variable><xsl:value-of select="$m(3)"/>`, "6"},
		{"try", "", `<xsl:variable name="v" as="item()*"><xsl:try select="1, 2"><xsl:catch/></xsl:try></xsl:variable><xsl:value-of select="sum($v)"/>`, "3"},
		{"attribute after element", "", `<xsl:variable name="v" as="node()*"><a/><xsl:attribute name="b" select="1"/></xsl:variable><xsl:value-of select="count($v)"/>`, "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runXSLT(t, `<doc/>`, head+tc.decls+`<xsl:template match="/"><out>`+tc.body+`</out></xsl:template></xsl:stylesheet>`)
			if want := "<out>" + tc.want + "</out>"; !strings.Contains(result, want) {
				t.Errorf("missing %s in %s", want, result)
			}
		})
	}
}

func TestItemErrors(t *testing.T) {
	for _, tc := range []struct{ body, code string }{
		{`<out><xsl:map><xsl:map-entry key="1" select="1"/></xsl:map></out>`, "XTDE0450"},
		{`<xsl:variable name="m"><xsl:map><xsl:map-entry key="1" select="1"/><xsl:map-entry key="1.0" select="2"/></xsl:map></xsl:variable>`, "XTDE3365"},
		{`<xsl:variable name="m"><xsl:map><xsl:sequence select="1"/></xsl:map></xsl:variable>`, "XTTE3375"},
	} {
		doc, err := goxml.Parse(strings.NewReader(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"><xsl:template match="/">` + tc.body + `</xsl:template></xsl:stylesheet>`))
		if err != nil {
			t.Fatal(err)
		}
		ss, err := Compile(doc)
		if err != nil {
			t.Fatal(err)
		}
		src, err := goxml.Parse(strings.NewReader(`<doc/>`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = Transform(ss, src); err == nil || !strings.Contains(err.Error(), tc.code) {
			t.Errorf("%s: got error %v, want %s", tc.body, err, tc.code)
		}
	}
}
