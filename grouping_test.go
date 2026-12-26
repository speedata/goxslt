package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

const groupingHead = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:f" exclude-result-prefixes="#all">`

const groupingSource = `<doc><i k="a" n="1"/><i k="b" n="1.0"/><i k="A" n="2"/><i k="a" n="3"/></doc>`

// XSLT 3.0 §14. The results are the same with Saxon 12.9, except that Saxon does
// not cast an untyped key to xs:string.
func TestGrouping(t *testing.T) {
	// group makes <g> elements with the key and the items.
	group := func(attrs, sort string) string {
		return `<xsl:for-each-group ` + attrs + `>` + sort + `<g k="{current-grouping-key()}"><xsl:value-of select="current-group()"/></g></xsl:for-each-group>`
	}
	const collation = ` collation="http://www.w3.org/2005/xpath-functions/collation/html-ascii-case-insensitive"`
	for _, tc := range []struct{ name, decls, body, want string }{
		{"types differ", "", group(`select="1, '1', 1.0, xs:untypedAtomic('1')" group-by="."`, ""),
			`<g k="1">1 1</g><g k="1">1 1</g>`},
		{"key keeps its type", "", `<xsl:for-each-group select="1 to 4" group-by=". mod 2 = 0"><xsl:value-of select="current-grouping-key() instance of xs:boolean, sum(current-group()), . instance of xs:integer, ''"/></xsl:for-each-group>`,
			"true 4 true true 6 true "},
		{"untyped key is a string", "", `<xsl:for-each-group select="//i[1]" group-by="@k"><xsl:value-of select="current-grouping-key() instance of xs:string"/></xsl:for-each-group>`, "true"},
		{"numbers", "", `<xsl:for-each-group select="//i" group-by="xs:decimal(@n)"><g><xsl:value-of select="current-group()/@k"/></g></xsl:for-each-group>`,
			`<g>a b</g><g>A</g><g>a</g>`},
		{"times", "", `<xsl:for-each-group select="'2024-01-15T12:00:00Z', '2024-01-15T13:00:00+01:00'" group-by="xs:dateTime(.)"><xsl:value-of select="count(current-group())"/></xsl:for-each-group>`, "2"},
		{"NaN", "", group(`select="1 to 2" group-by="number('x')"`, ""), `<g k="NaN">1 2</g>`},
		{"several keys", "", group(`select="1 to 3" group-by="., . + 1, ."`, ""),
			`<g k="1">1</g><g k="2">1 2</g><g k="3">2 3</g><g k="4">3</g>`},
		{"no key", "", group(`select="1 to 3" group-by=".[. gt 2]"`, ""), `<g k="3">3</g>`},
		{"composite", "", group(`select="1 to 4" group-by=". mod 2, 'x'" composite="yes"`, ""),
			`<g k="1 x">1 3</g><g k="0 x">2 4</g>`},
		{"composite empty key", "", group(`select="1 to 3" group-by=".[. gt 2]" composite="yes"`, ""), `<g k="">1 2</g><g k="3">3</g>`},
		{"adjacent", "", group(`select="1, 1.0, '1', 1" group-adjacent="."`, ""), `<g k="1">1 1</g><g k="1">1</g><g k="1">1</g>`},
		{"adjacent composite", "", group(`select="1 to 3" group-adjacent=".[. gt 2]" composite="yes"`, ""), `<g k="">1 2</g><g k="3">3</g>`},
		{"collation", "", `<xsl:for-each-group select="//i" group-by="@k"` + collation + `><g k="{current-grouping-key()}"><xsl:value-of select="current-group()/@n"/></g></xsl:for-each-group>`,
			`<g k="a">1 2 3</g><g k="b">1.0</g>`},
		{"position of the item in keys", "", group(`select="'a', 'b', 'c'" group-by="position() = last()"`, ""), `<g k="false">a b</g><g k="true">c</g>`},
		{"position of the group", "", `<xsl:for-each-group select="1 to 6" group-by=". mod 3"><xsl:if test="(1 to 9)[last()]"><xsl:value-of select="position(), last(), ''"/></xsl:if></xsl:for-each-group>`,
			"1 3 2 3 3 3 "},
		{"starting with atomic values", "", `<xsl:for-each-group select="1 to 7" group-starting-with=".[. mod 3 = 0]"><g><xsl:value-of select="current-group()"/></g></xsl:for-each-group>`,
			`<g>1 2</g><g>3 4 5</g><g>6 7</g>`},
		{"starting with type", "", `<xsl:for-each-group select="1, 'a', 2, 'b'" group-starting-with=".[. instance of xs:string]"><g><xsl:value-of select="current-group()"/></g></xsl:for-each-group>`,
			`<g>1</g><g>a 2</g><g>b</g>`},
		{"ending with", "", `<xsl:for-each-group select="1 to 5" group-ending-with=".[. = (2, 5)]"><g><xsl:value-of select="current-group()"/></g></xsl:for-each-group>`,
			`<g>1 2</g><g>3 4 5</g>`},
		{"node() does not match atomic values", "", `<xsl:for-each-group select="1 to 3" group-starting-with="node()"><xsl:value-of select="current-group()"/></xsl:for-each-group>`, `1 2 3`},

		{"sort by key", "", group(`select="10, 9, 1, 10" group-by="."`, `<xsl:sort select="current-grouping-key()"/>`),
			`<g k="1">1</g><g k="9">9</g><g k="10">10 10</g>`},
		{"sort by size", "", group(`select="1, 2, 2, 3, 3, 3" group-by="."`, `<xsl:sort select="count(current-group())" order="descending"/>`),
			`<g k="3">3 3 3</g><g k="2">2 2</g><g k="1">1</g>`},
		{"sort groups with the same first item", "", group(`select="1" group-by="1 to 3"`, `<xsl:sort select="current-grouping-key()" order="descending"/>`),
			`<g k="3">1</g><g k="2">1</g><g k="1">1</g>`},

		{"nested", "", `<xsl:for-each-group select="1 to 4" group-by=". mod 2"><xsl:for-each-group select="current-group()" group-by=". gt 2"><xsl:value-of select="current-grouping-key(), ''"/></xsl:for-each-group><xsl:value-of select="current-grouping-key()"/>;</xsl:for-each-group>`,
			"false true 1;false true 0;"},
		{"called template", `<xsl:template name="t"><xsl:value-of select="current-group()"/></xsl:template>`,
			`<xsl:for-each-group select="1 to 2" group-by="0"><xsl:call-template name="t"/></xsl:for-each-group>`, "1 2"},
		{"templates for nodes", `<xsl:template match="i"><xsl:value-of select="@k, position(), count(current-group()), ''"/></xsl:template>`,
			`<xsl:variable name="d" select="/"/><xsl:for-each-group select="1 to 2" group-by="0"><xsl:apply-templates select="$d//i[position() lt 3]"/></xsl:for-each-group>`, "a 1 2 b 2 2 "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := runXSLT(t, groupingSource, groupingHead+tc.decls+`<xsl:template match="/"><out>`+tc.body+`</out></xsl:template></xsl:stylesheet>`)
			if want := "<out>" + tc.want + "</out>"; !strings.Contains(result, want) {
				t.Errorf("missing %s in %s", want, result)
			}
		})
	}
}

func TestGroupingErrors(t *testing.T) {
	const function = `<xsl:function name="f:g"><xsl:sequence select="current-group()"/></xsl:function>`
	for _, tc := range []struct{ name, decls, body, code string }{
		{"no attribute", "", `<xsl:for-each-group select="1"/>`, "XTSE1080"},
		{"two attributes", "", `<xsl:for-each-group select="1" group-by="." group-adjacent="."/>`, "XTSE1080"},
		{"collation with pattern", "", `<xsl:for-each-group select="1" group-starting-with="." collation="x"/>`, "XTSE1090"},
		{"composite with pattern", "", `<xsl:for-each-group select="1" group-ending-with="." composite="no"/>`, "XTSE1090"},
		{"adjacent without key", "", `<xsl:for-each-group select="1" group-adjacent="()"/>`, "XTTE1100"},
		{"adjacent with two keys", "", `<xsl:for-each-group select="1" group-adjacent="1, 1"/>`, "XTTE1100"},
		{"unknown collation", "", `<xsl:for-each-group select="1" group-by="." collation="urn:x"/>`, "XTDE1110"},
		{"map as key", "", `<xsl:for-each-group select="1" group-by="map{}"/>`, "FOTY0013"},
		{"no group", "", `<xsl:value-of select="current-group()"/>`, "XTDE1061"},
		{"no key", "", `<xsl:value-of select="current-grouping-key()"/>`, "XTDE1071"},
		{"no key with pattern", "", `<xsl:for-each-group select="1" group-starting-with="."><xsl:value-of select="current-grouping-key()"/></xsl:for-each-group>`, "XTDE1071"},
		{"after the instruction", "", `<xsl:for-each-group select="1" group-by="."/><xsl:value-of select="current-group()"/>`, "XTDE1061"},
		{"function", function, `<xsl:for-each-group select="1" group-by="."><xsl:value-of select="f:g()"/></xsl:for-each-group>`, "XTDE1061"},
		{"sort order", "", `<xsl:for-each-group select="1" group-by="."><xsl:sort select="." order="{current-grouping-key()}"/></xsl:for-each-group>`, "XTDE1071"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := goxml.Parse(strings.NewReader(groupingHead + tc.decls + `<xsl:template match="/"><out>` + tc.body + `</out></xsl:template></xsl:stylesheet>`))
			if err != nil {
				t.Fatal(err)
			}
			ss, err := Compile(doc)
			if err == nil {
				_, err = Transform(ss, parseDoc(t, groupingSource))
			}
			if err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Errorf("got error %v, want %s", err, tc.code)
			}
		})
	}
}
