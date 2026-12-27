package goxslt

import "testing"

func TestResultDocumentOutput(t *testing.T) {
	const doc = `<e>a&lt;b</e>`
	const xml = `<e>a&lt;b</e>`
	const names = `<xsl:output omit-xml-declaration="yes"/><xsl:output name="t" method="text"/><xsl:output name="f:t" method="text"/>`
	for _, tc := range []struct{ name, decls, attrs, primary, secondary string }{
		{"unnamed output", names, ``, xml, xml},
		{"text for all", `<xsl:output method="text"/>`, ``, "a<b", "a<b"},
		{"xml next to text", `<xsl:output method="text"/>`, `method="xml" omit-xml-declaration="yes"`, "a<b", xml},
		{"text next to xml", names, `method="{'text'}"`, xml, "a<b"},
		{"format", names, `format="t"`, xml, "a<b"},
		{"format with prefix", names, `format="f:t"`, xml, "a<b"},
		{"format as EQName", names, `format="Q{{urn:f}}t"`, xml, "a<b"},
		{"attribute wins over format", names, `format="t" method="xml"`, xml, `<?xml version="1.0" encoding="UTF-8"?>` + xml},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := transformDocs(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:f="urn:f" exclude-result-prefixes="#all">`+tc.decls+
				`<xsl:template match="/">`+doc+`<xsl:result-document href="s" `+tc.attrs+`>`+doc+`</xsl:result-document></xsl:template></xsl:stylesheet>`, `<x/>`)
			if err != nil {
				t.Fatal(err)
			}
			if got := SerializeWithOutput(res.Document, res.Output); got != tc.primary {
				t.Errorf("primary: got %s, want %s", got, tc.primary)
			}
			if got := SerializeWithOutput(res.SecondaryDocuments["s"], res.SecondaryOutputs["s"]); got != tc.secondary {
				t.Errorf("secondary: got %s, want %s", got, tc.secondary)
			}
		})
	}
}

// Without href, the instruction sets the properties of the primary output.
func TestResultDocumentPrimary(t *testing.T) {
	res, err := transformDocs(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
		<xsl:template match="/"><xsl:result-document method="text"><e>a&lt;b</e></xsl:result-document></xsl:template></xsl:stylesheet>`, `<x/>`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := SerializeWithOutput(res.Document, res.Output), "a<b"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
