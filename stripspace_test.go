package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// copyTemplate writes the source document as the stylesheet sees it.
const copyTemplate = `<xsl:template match="/"><xsl:copy-of select="."/></xsl:template>`

func TestStripSpace(t *testing.T) {
	testdata := []struct {
		name, decls, input, want string
	}{
		{"no declaration", ``,
			`<r> <a> </a></r>`, `<r> <a> </a></r>`},
		{"all", `<xsl:strip-space elements="*"/>`,
			"<r>\n\t<a> </a> x <b/>\r\n</r>", `<r><a /> x <b /></r>`},
		{"preserve one element", `<xsl:strip-space elements="*"/><xsl:preserve-space elements="a"/>`,
			`<r> <a> </a> <b> </b> </r>`, `<r><a> </a><b /></r>`},
		{"order does not matter", `<xsl:preserve-space elements="a"/><xsl:strip-space elements="*"/>`,
			`<r> <a> </a> <b> </b> </r>`, `<r><a> </a><b /></r>`},
		{"xml:space", `<xsl:strip-space elements="*"/>`,
			`<r> <a xml:space="preserve"> <b> </b> <c xml:space="default"> <d/> </c> </a> </r>`,
			`<r><a xml:space="preserve"> <b> </b> <c xml:space="default"><d /></c> </a></r>`},
		{"QName before prefix wildcard", `<xsl:preserve-space elements="p:a"/><xsl:strip-space elements="p:*"/>`,
			`<r xmlns:q="urn:p"> <q:a> </q:a><q:b> </q:b><a> </a></r>`,
			`<r xmlns:q="urn:p"> <q:a> </q:a><q:b /><a> </a></r>`},
		{"local wildcard before *", `<xsl:strip-space elements="*:a"/><xsl:preserve-space elements="*"/>`,
			`<r xmlns:q="urn:p"> <q:a> </q:a><a> </a></r>`, `<r xmlns:q="urn:p"> <q:a /><a /></r>`},
		{"last of equal priority: strip", `<xsl:preserve-space elements="p:*"/><xsl:strip-space elements="*:a"/>`,
			`<a xmlns="urn:p"> </a>`, `<a xmlns="urn:p" />`},
		{"last of equal priority: preserve", `<xsl:strip-space elements="*:a"/><xsl:preserve-space elements="p:*"/>`,
			`<a xmlns="urn:p"> </a>`, `<a xmlns="urn:p"> </a>`},
		{"EQNames", `<xsl:strip-space elements="Q{urn:p}* Q{}a"/><xsl:preserve-space elements="Q{urn:p}b"/>`,
			`<r xmlns:q="urn:p"><q:a> </q:a><q:b> </q:b><a> </a><b> </b></r>`,
			`<r xmlns:q="urn:p"><q:a /><q:b> </q:b><a /><b> </b></r>`},
		{"default namespace does not apply", `<xsl:strip-space elements="a" xmlns="urn:p"/>`,
			`<r><a> </a><a xmlns="urn:p"> </a></r>`, `<r><a /><a xmlns="urn:p"> </a></r>`},
		{"xpath-default-namespace", `<xsl:strip-space elements="a b"/><xsl:preserve-space elements="a" xpath-default-namespace="urn:p"/><xsl:strip-space elements="b" xpath-default-namespace="urn:p"/>`,
			`<r><a> </a><a xmlns="urn:p"> </a><b xmlns="urn:p"> </b></r>`,
			`<r><a /><a xmlns="urn:p"> </a><b xmlns="urn:p" /></r>`},
		{"no-break space is text", `<xsl:strip-space elements="*"/>`,
			"<r>\u00a0<a> </a></r>", "<r>\u00a0<a /></r>"},
		{"empty list", `<xsl:strip-space elements=" "/>`,
			`<r> </r>`, `<r> </r>`},
		{"identical declarations", `<xsl:strip-space elements="r"/><xsl:strip-space elements="Q{}r"/>`,
			`<r> </r>`, `<r />`},
	}
	for _, tc := range testdata {
		t.Run(tc.name, func(t *testing.T) {
			got, err := transformWith(xslHead+tc.decls+copyTemplate+`</xsl:stylesheet>`, tc.input)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestStripSpaceErrors(t *testing.T) {
	testdata := []struct{ decls, code string }{
		{`<xsl:strip-space/>`, "XTSE0010"},
		{`<xsl:strip-space elements="nope:*"/>`, "XTSE0280"},
		{`<xsl:preserve-space elements="nope:a"/>`, "XTSE0280"},
		{`<xsl:strip-space elements="*:*"/>`, "XTSE0020"},
		{`<xsl:strip-space elements="p:"/>`, "XTSE0020"},
		{`<xsl:strip-space elements=":a"/>`, "XTSE0020"},
		{`<xsl:strip-space elements="Q{urn:p"/>`, "XTSE0020"},
		{`<xsl:strip-space elements="a p:b"/><xsl:preserve-space elements="Q{urn:p}b"/>`, "XTSE0270"},
	}
	for _, tc := range testdata {
		doc, err := goxml.Parse(strings.NewReader(xslHead + tc.decls + `</xsl:stylesheet>`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = Compile(doc); err == nil || !strings.Contains(err.Error(), tc.code) {
			t.Errorf("%s: got error %v, want %s", tc.decls, err, tc.code)
		}
	}
}

func TestStripSpaceImport(t *testing.T) {
	// The import precedence counts more than the priority, and declarations
	// for the same name in different modules are no conflict, also with
	// nested imports.
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:import href="b.xsl"/><xsl:strip-space elements="p:* b"/>` + copyTemplate + `</xsl:stylesheet>`,
		"b.xsl":    xslHead + `<xsl:import href="c.xsl"/><xsl:preserve-space elements="p:a b c"/></xsl:stylesheet>`,
		"c.xsl":    xslHead + `<xsl:strip-space elements="b c d"/></xsl:stylesheet>`,
	}, `<r xmlns:p="urn:p"><p:a> </p:a><b> </b><c> </c><d> </d></r>`)
	want := `<r xmlns:p="urn:p"><p:a /><b /><c> </c><d /></r>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestStripSpaceDocument(t *testing.T) {
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:strip-space elements="r"/>
			<xsl:template match="/"><xsl:copy-of select="document('other.xml'), doc('other.xml')"/>
			<xsl:value-of select="doc('other.xml') is document('other.xml')"/></xsl:template></xsl:stylesheet>`,
		"other.xml": `<r> <a> </a> </r>`,
	}, `<x/>`)
	if want := `<r><a> </a></r><r><a> </a></r>true`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
