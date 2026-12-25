package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// TestPatternNamespaces checks that the names in patterns are compared with
// their namespace: a name without a prefix is in no namespace or in the
// xpath-default-namespace, never in the default namespace of the stylesheet.
func TestPatternNamespaces(t *testing.T) {
	const source = `<r xmlns:p="urn:p" p:x="1" x="2"><e/><p:e/><e xmlns="urn:d"/></r>`
	// show applies templates to the attributes and children of r, a node
	// that no template under test matches gives no output.
	const show = `<xsl:template match="@*|*" priority="-9"/>
		<xsl:template match="/"><xsl:apply-templates select="r/@*, r/*"/></xsl:template>`
	const head = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"`
	testdata := []struct {
		name, stylesheet, want string
	}{
		{"no prefix", head + `>` + show + `
			<xsl:template match="e">[e]</xsl:template>
			<xsl:template match="@x">[@x]</xsl:template></xsl:stylesheet>`,
			"[@x][e]"},
		{"prefix on template", head + `>` + show + `
			<xsl:template match="q:e" xmlns:q="urn:p">[q:e]</xsl:template>
			<xsl:template match="@q:x" xmlns:q="urn:p">[@q:x]</xsl:template></xsl:stylesheet>`,
			"[@q:x][q:e]"},
		{"default namespace of the stylesheet", head + ` xmlns="urn:d">` + show + `
			<xsl:template match="e">[e]</xsl:template></xsl:stylesheet>`,
			"[e]"},
		{"xpath-default-namespace", head + ` xpath-default-namespace="urn:d">` + show + `
			<xsl:template match="e">[d:e]</xsl:template>
			<xsl:template match="@x">[@x]</xsl:template></xsl:stylesheet>`,
			"[@x][d:e]"},
		{"xpath-default-namespace on template", head + `>` + show + `
			<xsl:template match="e" xpath-default-namespace="urn:p">[p:e]</xsl:template></xsl:stylesheet>`,
			"[p:e]"},
		{"wildcards", head + ` xmlns:p="urn:p">` + show + `
			<xsl:template match="*:e">[*:e]</xsl:template>
			<xsl:template match="p:*" priority="1">[p:*]</xsl:template>
			<xsl:template match="@*:x">[@*:x]</xsl:template></xsl:stylesheet>`,
			"[@*:x][@*:x][*:e][p:*][*:e]"},
		{"Q{uri}local", head + `>` + show + `
			<xsl:template match="Q{urn:d}e">[d:e]</xsl:template>
			<xsl:template match="Q{}e">[e]</xsl:template></xsl:stylesheet>`,
			"[e][d:e]"},
		{"element() and attribute()", head + ` xmlns:p="urn:p">` + show + `
			<xsl:template match="element(e)">[e]</xsl:template>
			<xsl:template match="attribute(p:x)">[@p:x]</xsl:template></xsl:stylesheet>`,
			"[@p:x][e]"},
		{"path", head + ` xmlns:p="urn:p">` + show + `
			<xsl:template match="r/e">[r/e]</xsl:template>
			<xsl:template match="p:r/*">[p:r/*]</xsl:template></xsl:stylesheet>`,
			"[r/e]"},
	}
	for _, td := range testdata {
		t.Run(td.name, func(t *testing.T) {
			if got := runXSLT(t, source, td.stylesheet); got != td.want {
				t.Errorf("got %s, want %s", got, td.want)
			}
		})
	}
}

// TestPatternUndeclaredPrefix checks XTSE0280 for a prefix without a namespace
// declaration.
func TestPatternUndeclaredPrefix(t *testing.T) {
	doc, err := goxml.Parse(strings.NewReader(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
		<xsl:template match="q:e"/></xsl:stylesheet>`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Compile(doc); err == nil || !strings.Contains(err.Error(), "XTSE0280") {
		t.Errorf("got error %v, want XTSE0280", err)
	}
}

// TestNumberCountNamespace checks that xsl:number without count counts only
// the elements with the same local name and namespace.
func TestNumberCountNamespace(t *testing.T) {
	got := runXSLT(t, `<r xmlns:p="urn:p"><e/><p:e/><e/></r>`,
		`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
		<xsl:template match="/"><xsl:for-each select="r/*"><xsl:number/></xsl:for-each></xsl:template>
		</xsl:stylesheet>`)
	if want := "112"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
