package goxslt

import (
	"regexp"
	"testing"
)

// TestStaticBaseURI checks that every module has its own static base URI and
// that xml:base changes it.
func TestStaticBaseURI(t *testing.T) {
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:import href="sub/mod.xsl"/>
			<xsl:attribute-set name="a" xml:base="http://example.com/as/">
				<xsl:attribute name="as" select="static-base-uri()"/>
			</xsl:attribute-set>
			<xsl:template match="/">
				<main uri="{static-base-uri()}"/>
				<xsl:call-template name="mod"/>
				<lre xml:base="http://example.com/x/" uri="{static-base-uri()}">
					<inner xml:base="y/" uri="{static-base-uri()}"/>
				</lre>
				<attrset xsl:use-attribute-sets="a"/>
				<global uri="{$global}"/>
			</xsl:template></xsl:stylesheet>`,
		"sub/mod.xsl": xslHead + `<xsl:variable name="global" select="static-base-uri()"/>
			<xsl:template name="mod"><mod uri="{static-base-uri()}"/></xsl:template>
			<xsl:template name="unused" xml:base="other/"/></xsl:stylesheet>`,
	}, `<x/>`)
	for _, want := range []string{
		`<main [^>]*uri="file:///[^"]+/main\.xsl"`,
		`<mod [^>]*uri="file:///[^"]+/sub/mod\.xsl"`,
		`<lre [^>]*uri="http://example\.com/x/"`,
		`<inner xml:base="y/" uri="http://example\.com/x/y/"`,
		`<attrset [^>]*as="http://example\.com/as/"`,
		`<global [^>]*uri="file:///[^"]+/sub/mod\.xsl"`,
	} {
		if !regexp.MustCompile(want).MatchString(got) {
			t.Errorf("%s\ndoes not match %s", got, want)
		}
	}
}

// TestDocumentsRelativeToModule checks that doc(), document() and
// unparsed-text() resolve relative URIs against the static base URI of the
// module that calls them.
func TestDocumentsRelativeToModule(t *testing.T) {
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:include href="sub/mod.xsl"/>
			<xsl:template match="/"><xsl:call-template name="mod"/>|<xsl:value-of select="doc('d.xml')"/>
				<xsl:value-of xml:base="sub/" select="'|', doc('d.xml')"/></xsl:template></xsl:stylesheet>`,
		"sub/mod.xsl": xslHead + `<xsl:variable name="v" select="doc('d.xml')"/>
			<xsl:template name="mod"><xsl:value-of select="$v, document('d.xml'), unparsed-text('t.txt'), unparsed-text-lines('t.txt'), unparsed-text-available('t.txt')"/></xsl:template></xsl:stylesheet>`,
		"d.xml":     `<d>main</d>`,
		"sub/d.xml": `<d>sub</d>`,
		"sub/t.txt": `text`,
	}, `<x/>`)
	if want := "sub sub text text true|main| sub"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestImportHref checks that an import href can be an absolute path or a file
// URI and that xml:base applies to it.
func TestImportHref(t *testing.T) {
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:import href="$DIR/a/a.xsl"/><xsl:import href="file://$DIR/b.xsl"/>
			<xsl:include xml:base="c/" href="c.xsl"/>
			<xsl:template match="/"><xsl:call-template name="a"/><xsl:call-template name="b"/><xsl:call-template name="c"/></xsl:template></xsl:stylesheet>`,
		"a/a.xsl": xslHead + `<xsl:template name="a">a</xsl:template></xsl:stylesheet>`,
		"b.xsl":   xslHead + `<xsl:template name="b">b</xsl:template></xsl:stylesheet>`,
		"c/c.xsl": xslHead + `<xsl:template name="c">c</xsl:template></xsl:stylesheet>`,
	}, `<x/>`)
	if got != "abc" {
		t.Errorf("got %q, want abc", got)
	}
}

// TestBaseURIOfDocuments checks fn:base-uri and fn:document-uri for documents
// that are read and for documents that the stylesheet constructs.
func TestBaseURIOfDocuments(t *testing.T) {
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:template match="/">
				<xsl:variable name="tree"><a><b xml:base="b/"/></a></xsl:variable>
				<xsl:variable name="copy" as="document-node()"><xsl:copy-of select="doc('sub/d.xml')"/></xsl:variable>
				<xsl:value-of separator="|" select="
					base-uri(doc('sub/d.xml')/d), document-uri(doc('sub/d.xml')), document-uri(document('')),
					base-uri($tree), base-uri($tree//b), count(document-uri($tree)),
					base-uri($copy/d), count(document-uri($copy)),
					count(base-uri(/)), generate-id(()) = ''"/>
			</xsl:template></xsl:stylesheet>`,
		"sub/d.xml": `<d/>`,
	}, `<x/>`)
	want := `^file://(/[^|]+)/sub/d\.xml\|file:///[^|]+/sub/d\.xml\|file:///[^|]+/main\.xsl` +
		`\|file:///[^|]+/main\.xsl\|file:///[^|]+/b/\|0` +
		`\|file:///[^|]+/sub/d\.xml\|0\|0\|true$`
	if !regexp.MustCompile(want).MatchString(got) {
		t.Errorf("%s\ndoes not match %s", got, want)
	}
}

// TestGenerateIDOfSeveralNodes checks the grouping of XSLT 1.0 stylesheets.
func TestGenerateIDOfSeveralNodes(t *testing.T) {
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:key name="k" match="i" use="@g"/>
			<xsl:template match="/"><xsl:value-of select="//i[generate-id() = generate-id(key('k', @g))]/@g"/></xsl:template></xsl:stylesheet>`,
	}, `<r><i g="a"/><i g="b"/><i g="a"/></r>`)
	if want := "a b"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
