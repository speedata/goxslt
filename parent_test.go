package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// Text nodes, comments, processing instructions and attributes know their
// parent, in patterns as well as in expressions.
func TestParentOfAllNodeKinds(t *testing.T) {
	const source = `<r><a k="1" l="2">one<b>two</b>three<!--c--></a><z>four</z></r>`
	testdata := []struct {
		name, body, want string
	}{
		{"pattern with parent",
			`<xsl:template match="/"><o><xsl:apply-templates select="//text()"/></o></xsl:template>
			<xsl:template match="text()">-</xsl:template>
			<xsl:template match="b/text()">B</xsl:template>
			<xsl:template match="r//z/text()">Z</xsl:template>`,
			`<o>-B-Z</o>`},
		{"position in pattern",
			`<xsl:template match="/"><o><xsl:apply-templates select="//a/(text() | @*)"/></o></xsl:template>
			<xsl:template match="text() | @*">-</xsl:template>
			<xsl:template match="a/text()[2]">T</xsl:template>
			<xsl:template match="@*[2]">A</xsl:template>`,
			`<o>-A-T</o>`},
		{"xsl:number",
			`<xsl:template match="/"><o><xsl:for-each select="//a/text()"><xsl:number/>,<xsl:number level="any"/>;</xsl:for-each><xsl:for-each select="//a/@l"><xsl:number count="a"/>,<xsl:number level="any" count="r|a"/></xsl:for-each></o></xsl:template>`,
			`<o>1,1;2,3;1,2</o>`},
		{"key from a text node in a temporary tree",
			`<xsl:key name="k" match="u" use="@id"/>
			<xsl:template match="/"><xsl:variable name="v"><t>x<u id="1">y</u></t></xsl:variable><o><xsl:for-each select="$v/t/text()"><xsl:value-of select="key('k', '1')"/></xsl:for-each></o></xsl:template>`,
			`<o>y</o>`},
		{"copies have no parent",
			`<xsl:template match="/"><xsl:variable name="v" as="node()*"><xsl:copy-of select="//a/node()"/></xsl:variable><o><xsl:value-of select="count($v), count($v/..), count(//a/node()/..)"/></o></xsl:template>`,
			`<o>4 0 1</o>`},
		{"selected nodes keep their parent",
			`<xsl:template match="/"><xsl:variable name="v" as="node()*"><xsl:sequence select="//a/node()"/></xsl:variable><o><xsl:value-of select="$v/../name()"/></o></xsl:template>`,
			`<o>a</o>`},
	}
	for _, td := range testdata {
		t.Run(td.name, func(t *testing.T) {
			xslt, err := goxml.Parse(strings.NewReader(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">` + td.body + `</xsl:stylesheet>`))
			if err != nil {
				t.Fatal(err)
			}
			ss, err := Compile(xslt)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := goxml.Parse(strings.NewReader(source))
			if err != nil {
				t.Fatal(err)
			}
			result, err := Transform(ss, doc)
			if err != nil {
				t.Fatal(err)
			}
			if got := SerializeResult(result.Document); got != td.want {
				t.Errorf("got  %s\nwant %s", got, td.want)
			}
		})
	}
}
