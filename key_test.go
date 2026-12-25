package goxslt

import (
	"strings"
	"testing"
)

// The key index is built on the first call of key(), here in the middle of
// evaluating a path. This must not change current() for the nodes that
// follow.
func TestKeyIndexKeepsCurrent(t *testing.T) {
	result := runXSLT(t, `<doc><g><i d="1">a</i></g><g><i d="1">b</i></g><g><i d="2">c</i></g></doc>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:key name="k" match="i" use="."/>
  <xsl:template match="/">
    <xsl:for-each select="doc/g[1]/i/@d">
      <out><xsl:value-of select="/doc/g/i[@d = current()][key('k', .)]" separator=","/></out>
    </xsl:for-each>
  </xsl:template>
</xsl:stylesheet>`)
	if want := `<out>a,b</out>`; !strings.Contains(result, want) {
		t.Errorf("missing %s in %s", want, result)
	}
}
