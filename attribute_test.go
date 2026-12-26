package goxslt

import (
	"strings"
	"testing"
)

const attributeHead = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`

func TestAttributeNamespace(t *testing.T) {
	testdata := []struct{ name, body, want string }{
		{"prefix", `<out><xsl:attribute name="p:a" namespace="urn:u">1</xsl:attribute></out>`,
			`<out xmlns:p="urn:u" p:a="1" />`},
		{"AVT", `<out><xsl:attribute name="p:a" namespace="urn:{name(/*)}">1</xsl:attribute></out>`,
			`<out xmlns:p="urn:x" p:a="1" />`},
		{"no prefix", `<out><xsl:attribute name="a" namespace="urn:u">1</xsl:attribute></out>`,
			`<out xmlns:ns="urn:u" ns:a="1" />`},
		{"no prefix, namespace declared", `<q:out xmlns:q="urn:u"><xsl:attribute name="a" namespace="urn:u">1</xsl:attribute></q:out>`,
			`<q:out xmlns:q="urn:u" q:a="1" />`},
		{"prefix bound to another namespace", `<out><xsl:attribute name="p:a" namespace="urn:u">1</xsl:attribute><xsl:attribute name="p:a" namespace="urn:v">2</xsl:attribute></out>`,
			`<out xmlns:p="urn:u" xmlns:p_1="urn:v" p:a="1" p_1:a="2" />`},
		{"empty namespace", `<out><xsl:attribute name="p:a" namespace="">1</xsl:attribute></out>`,
			`<out a="1" />`},
		{"xml namespace", `<out><xsl:attribute name="a:lang" namespace="http://www.w3.org/XML/1998/namespace">de</xsl:attribute></out>`,
			`<out xml:lang="de" />`},
		{"same name twice", `<out><xsl:attribute name="p:a" namespace="urn:u">1</xsl:attribute><xsl:attribute name="q:a" namespace="urn:u">2</xsl:attribute></out>`,
			`<out xmlns:p="urn:u" xmlns:q="urn:u" p:a="2" />`},
		{"found by name", `<xsl:variable name="v"><out><xsl:attribute name="p:a" namespace="urn:u">1</xsl:attribute></out></xsl:variable>
			<out a="{$v/out/@Q{urn:u}a}" b="{local-name($v/out/@*)}" c="{namespace-uri($v/out/@*)}"/>`,
			`<out a="1" b="a" c="urn:u" />`},
	}
	for _, td := range testdata {
		t.Run(td.name, func(t *testing.T) {
			got := runXSLT(t, `<x/>`, attributeHead+`<xsl:template match="/">`+td.body+`</xsl:template></xsl:stylesheet>`)
			if !strings.Contains(got, td.want) {
				t.Errorf("got %s, want %s", got, td.want)
			}
		})
	}
}
