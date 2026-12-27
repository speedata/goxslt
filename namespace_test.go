package goxslt

import (
	"testing"
)

// An empty name in xsl:namespace stands for the default namespace.
func TestDefaultNamespaceNode(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`<p:a xmlns:p="urn:p"><xsl:namespace name="">urn:d</xsl:namespace></p:a>`, `xmlns="urn:d"`},
		{`<p:a xmlns:p="urn:p"><xsl:namespace name="{()}" select="'urn:d'"/></p:a>`, `xmlns="urn:d"`},
		{`<a xmlns="urn:a"><xsl:namespace name="">urn:a</xsl:namespace></a>`, `<a xmlns="urn:a"`},
		{`<a><xsl:namespace name="">urn:d</xsl:namespace></a>`, "XTDE0440"},
		{`<a xmlns="urn:a"><xsl:namespace name="">urn:d</xsl:namespace></a>`, "XTDE0430"},
		{`<a><xsl:namespace>urn:d</xsl:namespace></a>`, "XTSE0010"},
	} {
		checkResult(t, sortStylesheet("", tc.body), tc.want, true)
	}
}
