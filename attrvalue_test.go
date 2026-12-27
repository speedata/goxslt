package goxslt

import (
	"os"
	"strings"
	"testing"
)

// Tabs and line breaks in the attributes of the stylesheet, the source and
// parse-xml() are spaces, but character references keep them (XML 1.0,
// 3.3.3). With SAXON_JAR set, Saxon must give the same.
func TestAttributeWhitespace(t *testing.T) {
	const source = "<r lit='a\tb\nc\r\nd' ref='a&#9;b&#10;c&#13;d'/>"
	testdata := []struct {
		name, body, want string
	}{
		{"literal element", "<x a='x&#9;y&#10;z&#13;w'/>", `<x a="x&#x9;y&#xA;z&#xD;w"/>`},
		{"literal element, white space", "<x a='x\ty\nz\r\nw'/>", `<x a="x y z w"/>`},
		{"value template", "<x a='{\"p&#10;q\", \"r\ns\"}&#9;{r/@ref}|{r/@lit}'/>", `<x a="p&#xA;q r s&#x9;a&#x9;b&#xA;c&#xD;d|a b c d"/>`},
		{"expression on several lines", "<x a='{1,\n\t2}'/>", `<x a="1 2"/>`},
		{"xsl:attribute", "<x><xsl:attribute name='a' select='1, 2' separator='&#10;'/></x>", `<x a="1&#xA;2"/>`},
		{"xsl:attribute, white space", "<x><xsl:attribute name='a' select='1, 2' separator='\n'/></x>", `<x a="1 2"/>`},
		{"xsl:attribute with content", "<x><xsl:attribute name='a' separator='&#9;'><xsl:sequence select='1, 2'/></xsl:attribute></x>", `<x a="1&#x9;2"/>`},
		{"xsl:value-of", "<x><xsl:value-of select='1, 2' separator='&#10;'/></x>", "<x>1\n2</x>"},
		{"xsl:value-of, white space", "<x><xsl:value-of select='1, 2' separator='\n'/></x>", "<x>1 2</x>"},
		{"string literal", "<x><xsl:value-of select='string-to-codepoints(\"&#9;&#10;&#13;\t\n\")'/></x>", "<x>9 10 13 32 32</x>"},
		{"copy of the source", "<xsl:copy-of select='r'/>", `<r lit="a b c d" ref="a&#x9;b&#xA;c&#xD;d"/>`},
		{"parse-xml", "<x><xsl:value-of select='string-to-codepoints(parse-xml(\"&lt;a b=&apos;1&#10;2&amp;#10;3&apos;/>\")/a/@b)'/></x>", "<x>49 32 50 10 51</x>"},
	}
	for _, td := range testdata {
		t.Run(td.name, func(t *testing.T) {
			style := `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
				<xsl:output omit-xml-declaration="yes"/>
				<xsl:template match="/">` + td.body + `</xsl:template></xsl:stylesheet>`
			result, err := transformDocs(style, source)
			if err != nil {
				t.Fatal(err)
			}
			got, err := result.Serialize()
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != td.want {
				t.Errorf("got %q, want %q", got, td.want)
			}
			if jar := os.Getenv("SAXON_JAR"); jar != "" {
				if out := runSaxon(t, jar, style, source); strings.TrimSpace(out) != td.want {
					t.Errorf("Saxon: got %q, want %q", out, td.want)
				}
			}
		})
	}
}
