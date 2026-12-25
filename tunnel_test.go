package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

const tunnelHead = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"
  xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:f" xmlns:g="urn:f" exclude-result-prefixes="#all">`

func TestTunnelParams(t *testing.T) {
	const pass = `<xsl:with-param name="p" select="'T'" tunnel="yes"/>`
	const use = `<xsl:param name="p" select="'default'" tunnel="yes"/><xsl:value-of select="$p"/>`
	apply := func(params string) string {
		return `<xsl:template match="/"><out><xsl:apply-templates select="doc">` + params + `</xsl:apply-templates></out></xsl:template>`
	}
	for _, tc := range []struct{ name, body, want string }{
		{"through built-in rules", apply(pass) + `<xsl:template match="b">` + use + `</xsl:template>`, "T"},
		{"through a template", apply(pass) + `<xsl:template match="a"><xsl:apply-templates/></xsl:template>
			<xsl:template match="b">` + use + `</xsl:template>`, "T"},
		{"through call-template", apply(pass) + `<xsl:template match="doc"><xsl:call-template name="x"/></xsl:template>
			<xsl:template name="x"><xsl:call-template name="y"/></xsl:template><xsl:template name="y">` + use + `</xsl:template>`, "T"},
		{"next-match", apply(pass) + `<xsl:template match="b" priority="2"><xsl:next-match/></xsl:template>
			<xsl:template match="b">` + use + `</xsl:template>`, "T"},
		{"override and restore", apply(pass) + `<xsl:template match="doc"><xsl:call-template name="x">
			<xsl:with-param name="p" select="'U'" tunnel="yes"/></xsl:call-template><xsl:call-template name="x"/></xsl:template>
			<xsl:template name="x">` + use + `</xsl:template>`, "UT"},
		{"ordinary parameter of the same name", apply(pass) + `<xsl:template match="doc"><xsl:param name="p" select="'default'"/>
			<xsl:value-of select="$p"/><xsl:apply-templates><xsl:with-param name="p" select="'N'"/></xsl:apply-templates></xsl:template>
			<xsl:template match="b">` + use + `</xsl:template>`, "defaultT"},
		{"not in functions", apply(pass) + `<xsl:template match="doc"><xsl:value-of select="f:x()"/><xsl:call-template name="x"/></xsl:template>
			<xsl:function name="f:x"><xsl:call-template name="x"/></xsl:function><xsl:template name="x">` + use + `</xsl:template>`, "defaultT"},
		{"default uses tunnel parameters", apply(pass) + `<xsl:template match="doc"><xsl:param name="q"><xsl:call-template name="x"/></xsl:param>
			<xsl:value-of select="$q"/></xsl:template><xsl:template name="x">` + use + `</xsl:template>`, "T"},
		{"names compared by namespace", apply(`<xsl:with-param name="f:p" select="'T'" tunnel="yes"/>`) +
			`<xsl:template match="b"><xsl:param name="g:p" tunnel="yes"/><xsl:value-of select="$g:p"/></xsl:template>`, "T"},
		{"as", apply(`<xsl:with-param name="p" tunnel="yes">7</xsl:with-param>`) +
			`<xsl:template match="b"><xsl:param name="p" as="xs:integer" tunnel="yes"/><xsl:value-of select="$p + 1"/></xsl:template>`, "8"},
		{"built-in rules pass ordinary parameters", apply(`<xsl:with-param name="p" select="'N'"/>`) +
			`<xsl:template match="b"><xsl:param name="p"/><xsl:value-of select="$p"/></xsl:template>`, "N"},
	} {
		result := runXSLT(t, `<doc><a><b/></a></doc>`, tunnelHead+tc.body+`</xsl:stylesheet>`)
		_, got, _ := strings.Cut(result, "<out>")
		got, _, _ = strings.Cut(got, "</out>")
		if got = strings.Join(strings.Fields(got), ""); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTunnelParamErrors(t *testing.T) {
	call := func(attrs string) string {
		return `<xsl:template match="/"><xsl:call-template name="x"><xsl:with-param name="p" select="1"` + attrs + `/></xsl:call-template></xsl:template>`
	}
	for _, tc := range []struct{ name, body, want string }{
		{"invalid value", call(` tunnel=""`) + `<xsl:template name="x"/>`, "XTSE0020"},
		{"global parameter", `<xsl:param name="p" tunnel="yes"/>`, "XTSE0020"},
		{"function parameter", `<xsl:function name="f:x"><xsl:param name="p" tunnel="yes"/></xsl:function>`, "XTSE0020"},
		{"undeclared parameter", call(``) + `<xsl:template name="x"/>`, "XTSE0680"},
		{"declared as tunnel parameter", call(``) + `<xsl:template name="x"><xsl:param name="p" tunnel="yes"/></xsl:template>`, "XTSE0680"},
		{"undeclared tunnel parameter", call(` tunnel="yes"`) + `<xsl:template name="x"/>`, ""},
		{"backwards compatible", strings.Replace(call(``), "<xsl:template", `<xsl:template version="1.0"`, 1) + `<xsl:template name="x"/>`, ""},
	} {
		doc, err := goxml.Parse(strings.NewReader(tunnelHead + tc.body + `</xsl:stylesheet>`))
		if err != nil {
			t.Fatal(err)
		}
		_, err = Compile(doc)
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: got error %v, want %q", tc.name, err, tc.want)
		}
	}
}
