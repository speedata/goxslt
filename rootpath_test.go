package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// A path that starts with / or // begins in the tree of the context node, which
// can be a temporary tree.
func TestAbsolutePathInTemporaryTree(t *testing.T) {
	const source = `<r><a>main</a></r>`
	const tree = `<xsl:variable name="v"><t><a>1</a><b>2</b></t></xsl:variable>`
	testdata := []struct {
		name, body, want string
	}{
		{"for-each",
			`<xsl:template match="/">` + tree + `<o><xsl:for-each select="$v/t/b"><xsl:value-of select="//a, /t/b, name(/*)"/></xsl:for-each>,<xsl:value-of select="//a"/></o></xsl:template>`,
			`<o>1 2 t,main</o>`},
		{"template",
			`<xsl:template match="/">` + tree + `<o><xsl:apply-templates select="$v//b"/></o></xsl:template>
			<xsl:template match="b[/t]"><xsl:value-of select="/t/a"/></xsl:template>`,
			`<o>1</o>`},
		{"path from a variable",
			`<xsl:template match="/">` + tree + `<o><xsl:value-of select="$v/t/b/(//a), //a"/></o></xsl:template>`,
			`<o>1 main</o>`},
		{"global variable",
			`<xsl:variable name="g" select="//a"/>
			<xsl:template match="/">` + tree + `<o><xsl:for-each select="$v/t"><xsl:value-of select="$g"/></xsl:for-each></o></xsl:template>`,
			`<o>main</o>`},
		{"for expression keeps the context",
			`<xsl:template match="/">` + tree + `<o><xsl:for-each select="$v/t"><xsl:value-of select="for $i in 1 to 2 return (/t/b, a)"/></xsl:for-each></o></xsl:template>`,
			`<o>2 1 2 1</o>`},
	}
	for _, td := range testdata {
		t.Run(td.name, func(t *testing.T) {
			got, err := transformRootPath(t, td.body, source)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, td.want) {
				t.Errorf("got %s, want %s", got, td.want)
			}
		})
	}
}

func TestAbsolutePathErrors(t *testing.T) {
	testdata := []struct {
		name, body, code string
	}{
		{"atomic value",
			`<xsl:template match="/"><xsl:for-each select="1 to 2"><xsl:value-of select="/r"/></xsl:for-each></xsl:template>`,
			"XPTY0020"},
		{"element without a document",
			`<xsl:template match="/"><xsl:variable name="v" as="element()"><t/></xsl:variable><xsl:for-each select="$v"><xsl:value-of select="/t"/></xsl:for-each></xsl:template>`,
			"XPDY0050"},
	}
	for _, td := range testdata {
		t.Run(td.name, func(t *testing.T) {
			_, err := transformRootPath(t, td.body, `<r/>`)
			if err == nil || !strings.Contains(err.Error(), td.code) {
				t.Errorf("got error %v, want %s", err, td.code)
			}
		})
	}
}

func transformRootPath(t *testing.T, body, source string) (string, error) {
	t.Helper()
	xslt, err := goxml.Parse(strings.NewReader(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">` + body + `</xsl:stylesheet>`))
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
		return "", err
	}
	return SerializeWithOutput(result.Document, result.Output), nil
}
