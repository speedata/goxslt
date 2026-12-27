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

// Attributes with a prefix in a result tree used to have the prefix in their
// local name.
func TestAttributePrefixInTree(t *testing.T) {
	for _, tc := range []struct{ name, tree, expr, want string }{
		{"xml:base", `<a xml:base="u"/>`, `$d/a/@xml:base`, "u"},
		{"literal", `<a f:x="1"/>`, `$d/a/@f:x, name($d/a/@*), local-name($d/a/@*), namespace-uri($d/a/@*)`, "1 f:x x urn:f"},
		{"xsl:attribute", `<a><xsl:attribute name="f:x" select="1"/></a>`, `$d/a/@f:x, name($d/a/@*)`, "1 f:x"},
		{"xsl:attribute xml:lang", `<a><xsl:attribute name="xml:lang" select="'de'"/></a>`, `$d/a/@xml:lang, exists($d/a[lang('de')])`, "de true"},
		{"xsl:attribute EQName", `<a><xsl:attribute name="Q{{urn:f}}x" select="1"/></a>`, `$d/a/@f:x`, "1"},
		{"copy", `<xsl:variable name="v"><a f:x="1"/></xsl:variable><xsl:copy-of select="$v"/>`, `$d/a/@f:x`, "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := transformDocs(outputStylesheet(``, `<xsl:variable name="d">`+tc.tree+`</xsl:variable><xsl:value-of select="`+tc.expr+`"/>`), `<x/>`)
			if err != nil {
				t.Fatal(err)
			}
			if got := res.Document.Stringvalue(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	_, err := transformDocs(outputStylesheet(``, `<a><xsl:attribute name="unknown:x"/></a>`), `<x/>`)
	if err == nil || !strings.Contains(err.Error(), "XTDE0860") {
		t.Errorf("undeclared prefix: got error %v", err)
	}
}
