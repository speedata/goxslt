package goxslt

import (
	"strings"
	"testing"
)

const itemsDecls = `<xsl:stylesheet version="3.0" ` + xslDecl + ` xmlns:xs="http://www.w3.org/2001/XMLSchema" exclude-result-prefixes="xs">
<xsl:mode name="copy" on-no-match="shallow-copy"/>
<xsl:template match=".[. instance of xs:integer]" mode="t"><i p="{position()}/{last()}"><xsl:value-of select=". + 1"/></i></xsl:template>
<xsl:template match=".[. instance of xs:string]" mode="t"><xsl:param name="x"/><s><xsl:value-of select="current(), $x"/></s></xsl:template>
<xsl:template match="." mode="any"><any><xsl:value-of select="."/></any></xsl:template>
<xsl:template match="i" mode="any"><node/></xsl:template>
<xsl:template match=".[. instance of xs:integer]" mode="next"><n><xsl:next-match/></n></xsl:template>
<xsl:template match=".[. = 5]" mode="next" priority="2"><five><xsl:next-match/></five></xsl:template>
<xsl:template match="." mode="next"><dot/></xsl:template>
<xsl:template match="/"><out>`

// xsl:apply-templates processes atomic values, maps and arrays as they are
// (XSLT 3.0 §6.3, §6.7).
func TestApplyTemplatesToItems(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"typed", `<xsl:apply-templates select="1, 'a', 2.5" mode="t"><xsl:with-param name="x" select="'p'"/></xsl:apply-templates>`,
			`<i p="1/3">2</i><s>a p</s>2.5`},
		{"mixed with nodes", `<xsl:apply-templates select="1, //i" mode="t"/>`, `<i p="1/3">2</i>ab`},
		{"sorted", `<xsl:apply-templates select="3, 1" mode="t"><xsl:sort select="."/></xsl:apply-templates>`, `<i p="1/2">2</i><i p="2/2">4</i>`},
		{"dot matches every item", `<xsl:apply-templates select="1, /, //i[1], //@n" mode="any"/>`, `<any>1</any><any>ab</any><node /><any>9</any>`},
		{"next-match", `<xsl:apply-templates select="5, 6, 'x'" mode="next"/>`, `<five><n><dot /></n></five><n><dot /></n><dot />`},
		{"built-in text", `<xsl:apply-templates select="1, 2, true(), map{'a': 1}"/>`, `12true`},
		{"built-in array", `<xsl:apply-templates select="[1, ('a', 2)]" mode="t"/>`, `<i p="1/3">2</i><s>a </s><i p="3/3">3</i>`},
		{"built-in shallow-copy", `<xsl:variable name="v" as="item()*"><xsl:apply-templates select="1, [2], map{'a': 1}" mode="copy"/></xsl:variable><xsl:value-of select="$v[1] instance of xs:integer, $v[2] instance of array(*), $v[3] instance of map(*)"/>`,
			`true true true`},
		{"context after", `<xsl:for-each select="//i"><xsl:apply-templates select="1" mode="any"/><xsl:value-of select="., position()"/></xsl:for-each>`,
			`<any>1</any>a 1<any>1</any>b 2`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := transformWith(itemsDecls+tc.body+`</out></xsl:template></xsl:stylesheet>`, `<r n="9"><i>a</i><i>b</i></r>`)
			if err != nil {
				t.Fatal(err)
			}
			if want := "<out>" + tc.want + "</out>"; !strings.Contains(got, want) {
				t.Errorf("got %s, want %s", got, want)
			}
		})
	}
}

func TestApplyTemplatesWithoutNode(t *testing.T) {
	_, err := transformWith(itemsDecls+`<xsl:for-each select="1"><xsl:apply-templates/></xsl:for-each></out></xsl:template></xsl:stylesheet>`, `<r/>`)
	if err == nil || !strings.Contains(err.Error(), "XTTE0510") {
		t.Errorf("got error %v, want XTTE0510", err)
	}
}

// The items of select are separated by a space, adjacent text nodes are not.
func TestCommentAndPISelect(t *testing.T) {
	for sel, want := range map[string]string{"1, 2": "1 2", "//i": "a b", "//text()": "ab", "[1, 2], 3": "1 2 3"} {
		got, err := transformWith(itemsDecls+`<xsl:comment select="`+sel+`"/><xsl:processing-instruction name="p" select="`+sel+`"/></out></xsl:template></xsl:stylesheet>`, `<r><i>a</i><i>b</i></r>`)
		if err != nil {
			t.Fatal(err)
		}
		if want := "<out><!--" + want + "--><?p " + want + "?></out>"; !strings.Contains(got, want) {
			t.Errorf("select=%q: got %s, want %s", sel, got, want)
		}
	}
}
