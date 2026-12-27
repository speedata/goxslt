package goxslt

import (
	"strings"
	"testing"
)

const numberSource = `<r><n i="1">a</n><n i="2">b</n><m/><n i="3" j="4">c<n/></n><s><n i="5"/><n i="6"/></s></r>`

func runNumberTests(t *testing.T, tests []namespaceTest) {
	for i := range tests {
		if strings.HasPrefix(tests[i].body, "<xsl:number") {
			tests[i].body = `<a>` + tests[i].body + `</a>`
		}
		if !strings.HasPrefix(tests[i].want, "XT") {
			tests[i].want = `<a>` + tests[i].want + `</a>`
		}
		// The source is the content of a variable.
		tests[i].decls += `<xsl:variable name="d">` + numberSource + `</xsl:variable>`
	}
	runNamespaceTests(t, tests)
}

func TestNumberFormatAttribute(t *testing.T) {
	var tests []namespaceTest
	for _, tc := range []struct{ value, format, want string }{
		{"4", "1", "4"},
		{"4, 8", "1", "4.8"},
		{"4, 8, 12", "1.a-i", "4.h-xii"},
		{"4, 8, 12, 16", "1.a-i", "4.h-xii-xvi"},
		{"4", "1.a-i", "4"},
		{"4", "(1.a-i)", "(4)"},
		{"4, 8, 12", "(1)", "(4.8.12)"},
		{"4, 8, 12", "-1, 01) ", "-4, 08, 12) "},
		{"4, 8", "...A...", "...D.H..."},
		{"4, 8", "*", "*4.8*"},
		{"4, 8", "", "4.8"},
		{"4", "①", "④"},
		{"13, 21", "Ww, w", "Thirteen, twenty one"},
		{"()", "[1]", "[]"},
		{"()", "*", "**"},
		{"3", "{'a'}", "c"},
		{"3", "{'{'}1{'}'}", "{3}"},

		{"3.5, 2.4, 0.2, 1e3", "1", "4.2.0.1000"},
		{"1e20", "1", "100000000000000000000"},
		{"'12', '3.7', $d/r/n[1]/@i, true()", "1", "12.4.1.1"},
	} {
		tests = append(tests, namespaceTest{tc.value + " " + tc.format, ``, ``, `<xsl:number value="` + tc.value + `" format="` + tc.format + `"/>`, tc.want, ""})
	}
	runNumberTests(t, tests)
}

func TestNumberAttributes(t *testing.T) {
	const undefined = `<xsl:function name="f:f" xmlns:f="urn:f"><xsl:param name="p"/><xsl:number select="$p"/></xsl:function>`
	runNumberTests(t, []namespaceTest{
		{"grouping", ``, ``, `<xsl:number value="1234567, 12" grouping-separator="," grouping-size="3"/>`, "1,234,567.12", ""},
		{"grouping, templates", ``, ``, `<xsl:number value="1234567" format="{'0001'}" grouping-separator="{'-', '-'}" grouping-size="{2}"/>`, "1- -23- -45- -67", ""},
		{"grouping, no separator", ``, ``, `<xsl:number value="1234567" grouping-size="3"/>`, "1234567", ""},
		{"grouping, no size", ``, ``, `<xsl:number value="1234567" grouping-separator=","/>`, "1234567", ""},
		{"grouping, size zero", ``, ``, `<xsl:number value="1234567" grouping-separator="," grouping-size="0"/>`, "1234567", ""},
		{"start-at", ``, ``, `<xsl:number value="1, 2, 3" start-at="5"/>`, "5.6.7", ""},
		{"start-at, several", ``, ``, `<xsl:number value="1, 1, 1, 1" start-at="3  -1 0"/>`, "3.-1.0.0", ""},
		{"start-at, too many", ``, ``, `<xsl:number value="1" start-at="3 2 1"/>`, "3", ""},
		{"start-at, counted", ``, ``, `<a><xsl:number select="$d//n[@i = 6]" start-at="0"/></a>`, "1", ""},
		{"ordinal", ``, ``, `<xsl:number value="1, 2, 1000" ordinal="yes" grouping-separator="," grouping-size="3"/>`, "1st.2nd.1,000th", ""},
		{"ordinal, words", ``, ``, `<xsl:number value="21" format="w" ordinal="{'yes'}"/>`, "twenty-first", ""},
		// Saxon takes all values as yes.
		{"ordinal, no", ``, ``, `<xsl:number value="21" ordinal="no"/>,<xsl:number value="21" ordinal=""/>`, "21,21", "-"},
		{"lang", ``, ``, `<xsl:number value="2" lang="en-GB" format="w"/>`, "two", ""},
		// Saxon-HE has only English ordinal numbers.
		{"lang, German ordinal", ``, ``, `<xsl:number value="2" lang="de" ordinal="yes"/>`, "2.", "-"},
		{"lang, unknown", ``, ``, `<xsl:number value="2" lang="xx" format="w"/>`, "two", ""},
		{"letter-value", ``, ``, `<xsl:number value="2" letter-value="alphabetic" format="α"/>`, "β", ""},
		{"1.0", ``, ``, `<xsl:number version="1.0" value="4, 5"/>,<xsl:number version="1.0" value="()" format="[1]"/>,<xsl:number version="1.0" value="'x'" format="[1]"/>`, "4,[NaN],[NaN]", "-"},

		{"value and count", ``, ``, `<xsl:number value="1" count="a"/>`, "XTSE0975", ""},
		{"value and level", ``, ``, `<xsl:number value="1" level="single"/>`, "XTSE0975", ""},
		{"value and select", ``, ``, `<xsl:number value="1" select="."/>`, "XTSE0975", ""},
		{"value and from", ``, ``, `<xsl:number value="1" from="a"/>`, "XTSE0975", ""},
		{"level", ``, ``, `<xsl:number level="all"/>`, "XTSE0020", ""},
		{"negative number", ``, ``, `<xsl:number value="1, -2"/>`, "XTDE0980", ""},
		{"no number", ``, ``, `<xsl:number value="'x'"/>`, "XTDE0980", ""},
		{"infinity", ``, ``, `<xsl:number value="1e0 div 0"/>`, "XTDE0980", ""},
		{"no node", ``, ``, `<a><xsl:for-each select="1"><xsl:number/></xsl:for-each></a>`, "XTTE0990", ""},
		{"nothing selected", ``, ``, `<xsl:number select="$d/x"/>`, "XTTE1000", ""},
		{"two nodes selected", ``, ``, `<xsl:number select="$d//n"/>`, "XTTE1000", ""},
		{"no node selected", ``, undefined, `<a><xsl:value-of select="f:f(1)" xmlns:f="urn:f"/></a>`, "XTTE1000", ""},
		{"static lang", ``, ``, `<xsl:number value="1" lang="#"/>`, "XTSE0020", "language"},
		{"lang", ``, ``, `<xsl:number value="1" lang="{'#'}"/>`, "XTDE0030", ""},
		{"letter-value", ``, ``, `<xsl:number value="1" letter-value="{'x'}"/>`, "XTDE0030", ""},
		{"start-at", ``, ``, `<xsl:number value="1" start-at="{'x'}"/>`, "XTDE0030", ""},
		{"grouping-size", ``, ``, `<xsl:number value="1" grouping-size="{'x'}" grouping-separator=","/>`, "XTDE0030", ""},
	})
}

func TestNumberCounting(t *testing.T) {
	// §12.3 counts from the root if no ancestor matches from, Saxon does not
	// count then.
	saxon := map[string]string{"single, count is above from": "-"}
	var tests []namespaceTest
	for _, tc := range []struct{ name, sel, attrs, want string }{
		// For each node: the number in brackets.
		{"default", `$d//n`, ``, "[1][2][3][1][1][2]"},
		{"default, attributes", `$d//@i`, ``, "[1][1][1][1][1]"},
		{"default, text", `$d//text()`, ``, "[1][1][1]"},
		{"default, document", `$d`, ``, "[1]"},
		{"any", `$d//n`, `level="any"`, "[1][2][3][4][5][6]"},
		{"any, from", `$d//n`, `level="any" from="m"`, "[1][2][1][2][3][4]"},
		{"any, from and count match", `$d//n`, `level="any" from="n[@i = 3]"`, "[1][2][1][2][3][4]"},
		{"any, attributes", `$d//@j`, `level="any" count="n"`, "[3]"},
		{"any, nothing to count", `$d/r`, `level="any" count="x"`, "[]"},
		{"multiple", `$d//n`, `level="multiple" count="n | s"`, "[1][2][3][3.1][4.1][4.2]"},
		{"multiple, from is counted", `$d//n`, `level="multiple" count="*" from="s"`, "[1.1][1.2][1.4][1.4.1][5.1][5.2]"},
		{"multiple, from stops below", `$d//n/@i`, `level="multiple" count="*" from="n"`, "[1][2][4][1][2]"},
		{"single, count matches an ancestor", `$d//n`, `count="s"`, "[][][][][1][1]"},
		{"single, count is above from", `$d//n`, `count="r" from="s"`, "[1][1][1][1][][]"},
		{"position in count", `$d/r/n`, `count="n[position() != 2]"`, "[1][][2]"},
		{"last in count", `$d/r/n`, `count="n[last()]"`, "[][][1]"},
		{"current in count", `$d//n`, `count="*[name() = name(current())]/*"`, "[][][][1][][]"},
		{"variable in count", `$d//n`, `count="*[name() = $v]"`, "[][][][][1][1]"},
	} {
		tests = append(tests, namespaceTest{tc.name, ``, ``, `<a><xsl:variable name="v" select="'s'"/><xsl:for-each select="` + tc.sel + `">` +
			`<xsl:number format="[1]" ` + tc.attrs + `/></xsl:for-each></a>`, tc.want, saxon[tc.name]})
	}
	runNumberTests(t, tests)
}

// TestPatternFocus checks position(), last() and current() in the predicates of
// patterns.
func TestPatternFocus(t *testing.T) {
	const source = `<r><n i="1"/><n i="2"/><m/><n i="3" j="4"/><n i="4"/></r>`
	saxon := map[string]string{`n[count(preceding-sibling::*)]`: "-"} // internal error
	var tests []namespaceTest
	for _, tc := range []struct{ match, want string }{
		{`n[position() mod 2 = 1]`, "1-3-"},
		{`n[last()]`, "---4"},
		{`n[position() = last()]`, "---4"},
		{`n[$two]`, "-2--"},
		{`n[2e0]`, "-2--"},
		{`n[1.5]`, "----"},
		{`n[count(preceding-sibling::*)]`, "--34"},
		{`n[position() lt 3][2]`, "-2--"},
		{`n[@i > 1][position() = 1]`, "-2--"},
		{`n[@i > 1][last()]`, "---4"},
		{`r//n[last() - 1]`, "--3-"},
		{`*[position() = 4]`, "--3-"},
		{`r[position() = 1]/n[@i = 2]`, "-2--"},
		{`r[n[position() = 2]/@i = 2]/n[last()]`, "---4"},
		{`r[last()]/n[f:first(.)]`, "1---"},
		{`r[current()/@j]/n`, "--3-"},
		{`n[../n[last()] is current()]`, "---4"},
		{`n[@i = '1']`, "1---"},
	} {
		tests = append(tests, namespaceTest{tc.match, `xmlns:f="urn:f" exclude-result-prefixes="f"`,
			`<xsl:variable name="two" select="2"/><xsl:variable name="d">` + source + `</xsl:variable>` +
				`<xsl:function name="f:first"><xsl:param name="n"/><xsl:variable name="v"><xsl:apply-templates select="$n" mode="first"/></xsl:variable><xsl:sequence select="$v = '1'"/></xsl:function>` +
				`<xsl:template match="n" mode="first"/><xsl:template match="n[position() = 1]" mode="first">1</xsl:template>` +
				`<xsl:template match="n" mode="m" priority="0">-</xsl:template><xsl:template match="` + tc.match + `" mode="m" priority="1"><xsl:value-of select="@i"/></xsl:template>`,
			`<a><xsl:apply-templates select="$d/r/n" mode="m"/></a>`, `<a>` + tc.want + `</a>`, saxon[tc.match]})
	}
	runNamespaceTests(t, tests)
}
