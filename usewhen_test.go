package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

const useWhenHead = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`

func parseDoc(t *testing.T, s string) *goxml.XMLDocument {
	t.Helper()
	doc, err := goxml.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestUseWhen(t *testing.T) {
	main := func(content string) string { return `<xsl:template match="/"><o>` + content + `</o></xsl:template>` }
	for _, tc := range []struct{ name, body, want string }{
		{"instruction", main(`<xsl:text use-when="false()">a</xsl:text><xsl:text use-when="1 = 1">b</xsl:text>`), `<o>b</o>`},
		{"literal element", main(`<a xsl:use-when="false()"/><b xsl:use-when="true()"/>`), `<o><b /></o>`},
		{"use-when without prefix is an ordinary attribute", main(`<a use-when="false()"/>`), `<o><a use-when="false()" /></o>`},
		{"declaration", `<xsl:variable name="v" select="1"/><xsl:variable name="v" select="2" use-when="false()"/>` + main(`<xsl:value-of select="$v"/>`), `<o>1</o>`},
		{"nothing in an excluded element is evaluated", main(`<a xsl:use-when="false()"><b xsl:use-when="///"/><xsl:unknown/></a>`), `<o />`},
		{"whitespace is stripped first", main(`x<a xsl:use-when="false()"/>
			<b/>`), `<o>x<b /></o>`},
		{"static param", `<xsl:param name="p" static="yes" select="'q'"/>` + main(`<xsl:text use-when="$p = 'q'">yes</xsl:text><xsl:value-of select="$p"/>`), `<o>yesq</o>`},
		{"availability", main(`<xsl:text use-when="element-available('xsl:iterate')">a</xsl:text><xsl:text use-when="element-available('xsl:merge')">b</xsl:text><xsl:text use-when="function-available('snapshot')">c</xsl:text>`), `<o>a</o>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := parseDoc(t, useWhenHead+tc.body+`</xsl:stylesheet>`)
			before := doc.ToXML()
			ss, err := Compile(doc)
			if err != nil {
				t.Fatal(err)
			}
			if doc.ToXML() != before {
				t.Error("Compile changed the stylesheet document")
			}
			res, err := Transform(ss, parseDoc(t, `<x/>`))
			if err != nil {
				t.Fatal(err)
			}
			if got := SerializeResult(res.Document); got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestUseWhenErrors(t *testing.T) {
	for _, tc := range []struct{ name, body, code string }{
		{"context item", `<xsl:variable name="v" select="1" use-when=". = 1"/>`, "XPDY0002"},
		{"absolute path", `<xsl:variable name="v" select="1" use-when="/x"/>`, "XPDY0002"},
		{"variable that is not static", `<xsl:variable name="v" select="1"/><xsl:variable name="w" select="1" use-when="$v"/>`, "XPST0008"},
		{"later static variable", `<xsl:variable name="w" select="1" use-when="$v"/><xsl:variable name="v" static="yes" select="1"/>`, "XPST0008"},
		{"syntax", `<xsl:variable name="v" select="1" use-when="1 +"/>`, "XPST0003"},
		{"XSLT namespace", `<xsl:variable name="v" select="1" xsl:use-when="true()"/>`, "XTSE0090"},
		{"local static variable", `<xsl:template name="t"><xsl:variable name="v" static="yes" select="1"/></xsl:template>`, "XTSE0090"},
		{"static variable with content", `<xsl:variable name="v" static="yes">1</xsl:variable>`, "XTSE0010"},
		{"path without context", `<xsl:variable name="v" select="1" use-when="x"/>`, "XPDY0002"},
		{"required static param", `<xsl:param name="v" static="yes" required="yes"/>`, "XTDE0050"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Compile(parseDoc(t, useWhenHead+tc.body+`</xsl:stylesheet>`))
			if err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Errorf("got error %v, want %s", err, tc.code)
			}
		})
	}
}

// Static variables are visible in the modules imported and included after
// their declaration, and the ones of a module after its import.
func TestUseWhenModules(t *testing.T) {
	got := transformFiles(t, map[string]string{
		"main.xsl": useWhenHead + `<xsl:variable name="on" static="yes" select="true()"/>
			<xsl:include href="missing.xsl" use-when="not($on)"/>
			<xsl:import href="imp.xsl" use-when="$on"/>
			<xsl:template match="/"><o><xsl:text use-when="$inner = 5">inner</xsl:text><xsl:call-template name="t"/></o></xsl:template></xsl:stylesheet>`,
		"imp.xsl": useWhenHead + `<xsl:variable name="on" static="yes" select="false()"/>
			<xsl:variable name="inner" static="yes" select="5"/>
			<xsl:template name="t"><a xsl:use-when="$on"/><b xsl:use-when="not($on)"/></xsl:template></xsl:stylesheet>`,
	}, `<x/>`)
	if want := `<o>inner<a /></o>`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestStaticParameters(t *testing.T) {
	doc := parseDoc(t, useWhenHead+`<xsl:param name="p" static="yes" select="'a'"/>
		<xsl:template match="/"><o><xsl:text use-when="$p = 'b'">static </xsl:text><xsl:value-of select="$p"/></o></xsl:template></xsl:stylesheet>`)
	params := map[string]goxpath.Sequence{"p": {"b"}}
	ss, err := CompileWithOptions(doc, CompileOptions{StaticParameters: params})
	if err != nil {
		t.Fatal(err)
	}
	for _, opts := range []TransformOptions{{}, {Parameters: params}} {
		res, err := TransformWithOptions(ss, parseDoc(t, `<x/>`), opts)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := SerializeResult(res.Document), `<o>static b</o>`; got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	// A different value would contradict the use-when attributes.
	other := TransformOptions{Parameters: map[string]goxpath.Sequence{"p": {"c"}}}
	if _, err := TransformWithOptions(ss, parseDoc(t, `<x/>`), other); err == nil {
		t.Error("no error for a static parameter with a different value")
	}
}
