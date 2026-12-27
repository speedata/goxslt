package goxslt

import (
	"strings"
	"testing"
)

// evalWithDecls runs a stylesheet with the declarations decls whose output is
// the value of the XPath expression expr.
func evalWithDecls(decls, expr string) (string, error) {
	res, err := transformDocs(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:p="urn:p" xmlns:q="urn:p">`+decls+
		`<xsl:template match="/"><xsl:value-of select="`+expr+`" separator="|"/></xsl:template></xsl:stylesheet>`, `<x/>`)
	if err != nil {
		return "", err
	}
	return SerializeWithOutput(res.Document, OutputProperties{Method: "text"}), nil
}

func TestDecimalFormat(t *testing.T) {
	const german = ` decimal-separator="," grouping-separator="."/>`
	for _, tc := range []struct{ name, decls, expr, want string }{
		{"unnamed", `<xsl:decimal-format` + german, `format-number(1234567.891, '#.##0,00')`, "1.234.567,89"},
		{"named", `<xsl:decimal-format name="de"` + german, `format-number(-1234.5, '#.##0,00', 'de'), format-number(1234.5, '#,##0.00')`, "-1.234,50|1,234.50"},
		{"name with white space and umlaut", `<xsl:decimal-format name=" währung "` + german, `format-number(1.5, '0,00', 'währung')`, "1,50"},
		{"QName", `<xsl:decimal-format name="p:de"` + german, `for $n in ('p:de', 'q:de', 'Q{urn:p}de') return format-number(1.5, '0,0', $n)`, "1,5|1,5|1,5"},
		{"EQName", `<xsl:decimal-format name="Q{urn:p}de"` + german, `format-number(1.5, '0,0', 'p:de')`, "1,5"},
		{"EQName without namespace", `<xsl:decimal-format name="Q{}de"` + german, `format-number(1.5, '0,0', 'de')`, "1,5"},
		{"prefix of the declaration", `<xsl:decimal-format xmlns:own="urn:p" name="own:de"` + german, `format-number(1.5, '0,0', 'p:de')`, "1,5"},
		{"same local names", `<xsl:decimal-format name="p:f" minus-sign="~"/><xsl:decimal-format name="f" minus-sign="_"/>`,
			`format-number(-1, '0', 'p:f'), format-number(-1, '0', 'f'), format-number(-1, '0')`, "~1|_1|-1"},

		{"infinity and NaN", `<xsl:decimal-format infinity="huge" NaN=""/>`, `format-number(-1 div 0e0, '0'), format-number(number('x'), '0')`, "-huge|"},
		{"minus-sign", `<xsl:decimal-format minus-sign="−"/>`, `format-number(-1, '0')`, "−1"},
		{"percent and per-mille", `<xsl:decimal-format percent="c" per-mille="m"/>`, `format-number(0.5, '0c'), format-number(0.5, '0m'), format-number(0.5, '0.0%')`, "50c|500m|0.5%"},
		{"zero-digit", `<xsl:decimal-format zero-digit="&#x660;"/>`, `format-number(120, '#&#x660;')`, "١٢٠"},
		{"digit and pattern-separator", `<xsl:decimal-format digit="!" pattern-separator="/"/>`, `format-number(-1234, '!,!!0/(!,!!0)')`, "(1,234)"},
		{"exponent-separator", `<xsl:decimal-format exponent-separator="E"/>`, `format-number(1234.5, '0.00E0')`, "1.23E3"},
		{"space as separator", `<xsl:decimal-format grouping-separator=" "/>`, `format-number(1234567, '# ##0')`, "1 234 567"},

		{"merged declarations", `<xsl:decimal-format name="p:d" decimal-separator=","/><xsl:decimal-format name="q:d" grouping-separator="." decimal-separator=","/>`,
			`format-number(1234.5, '#.##0,0', 'p:d')`, "1.234,5"},
		{"exchanged characters", `<xsl:decimal-format digit="0" zero-digit="&#x660;"/>`, `format-number(5, '00&#x660;')`, "٥"},
		{"minus-sign equal to another character", `<xsl:decimal-format minus-sign="#"/>`, `format-number(-5, '0')`, "#5"},
		{"use-when", `<xsl:decimal-format use-when="false()" decimal-separator="bad"/>`, `format-number(1.5, '0.0')`, "1.5"},
		{"shadow attribute", `<xsl:decimal-format _decimal-separator="{','}" grouping-separator="."/>`, `format-number(1.5, '0,0')`, "1,5"},

		{"in a function", `<xsl:decimal-format` + german + `<xsl:function name="p:f"><xsl:param name="n"/><xsl:sequence select="format-number($n, '0,0')"/></xsl:function>`,
			`p:f(1.5), (1.5, 2.5) ! p:f(.), for-each((1, 2), format-number(?, '0,0'))`, "1,5|1,5|2,5|1,0|2,0"},
		{"in a global variable", `<xsl:decimal-format` + german + `<xsl:variable name="v" select="format-number(1.5, '0,0')"/>`, `$v`, "1,5"},
		{"in a key and a predicate", `<xsl:decimal-format` + german + `<xsl:key name="k" match="x" use="format-number(1.5, '0,0')"/>`,
			`count(key('k', '1,5')), count(/x[format-number(2.5, '0,0') = '2,5'])`, "1|1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := evalWithDecls(tc.decls, tc.expr); err != nil {
				t.Error(err)
			} else if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDecimalFormatErrors(t *testing.T) {
	for _, tc := range []struct{ name, decls, code string }{
		{"two characters", `<xsl:decimal-format decimal-separator="::"/>`, "XTSE0020"},
		{"no character", `<xsl:decimal-format digit=""/>`, "XTSE0020"},
		{"invalid name", `<xsl:decimal-format name="{'a'}"/>`, "XTSE0020"},
		{"empty name", `<xsl:decimal-format name=""/>`, "XTSE0020"},
		{"incomplete EQName", `<xsl:decimal-format name="Q{urn:p"/>`, "XTSE0020"},
		{"two colons", `<xsl:decimal-format name="p:a:b"/>`, "XTSE0020"},
		{"undeclared prefix", `<xsl:decimal-format name="x:a"/>`, "XTSE0280"},
		{"conflict", `<xsl:decimal-format name="p:a" percent="%"/><xsl:decimal-format name="q:a" percent="!"/>`, "XTSE1290"},
		{"conflict of the unnamed format", `<xsl:decimal-format NaN="a"/><xsl:decimal-format NaN="b"/><xsl:decimal-format NaN="a"/>`, "XTSE1290"},
		{"digit that is not zero", `<xsl:decimal-format zero-digit="1"/>`, "XTSE1295"},
		{"Arabic digit that is not zero", `<xsl:decimal-format zero-digit="&#x661;"/>`, "XTSE1295"},
		{"no digit", `<xsl:decimal-format zero-digit="a"/>`, "XTSE1295"},
		{"same character twice", `<xsl:decimal-format decimal-separator="!" percent="!"/>`, "XTSE1300"},
		{"same character as a default", `<xsl:decimal-format decimal-separator=","/>`, "XTSE1300"},
		{"same character in two declarations", `<xsl:decimal-format name="a" digit="!"/><xsl:decimal-format name="a" percent="!"/>`, "XTSE1300"},
		{"exponent-separator", `<xsl:decimal-format digit="e"/>`, "XTSE1300"},
		{"digit as separator", `<xsl:decimal-format grouping-separator="5"/>`, "XTSE1300"},
		{"unknown format", `<xsl:decimal-format name="p:a"/>`, "FODF1280"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := evalWithDecls(tc.decls, `format-number(1, '0', 'a')`)
			if err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Errorf("got %q and error %v, want %s", got, err, tc.code)
			}
		})
	}
}

// Each attribute has the value of the declaration with the highest import
// precedence. Conflicts of lower precedence do not matter.
func TestDecimalFormatImport(t *testing.T) {
	const end = `</xsl:stylesheet>`
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:import href="a.xsl"/><xsl:import href="b.xsl"/><xsl:include href="inc.xsl"/>
			<xsl:decimal-format name="p:f" decimal-separator=","/>
			<xsl:template match="/"><xsl:value-of select="format-number(-1234.5, '#.##0,0', 'p:f'), format-number(number('x'), '0', 'p:f')"/></xsl:template>` + end,
		"a.xsl":   xslHead + `<xsl:decimal-format name="p:f" decimal-separator=":" minus-sign="a" NaN="A"/>` + end,
		"b.xsl":   xslHead + `<xsl:decimal-format name="p:f" decimal-separator="/" minus-sign="b"/><xsl:decimal-format name="p:f" decimal-separator="*"/>` + end,
		"inc.xsl": xslHead + `<xsl:decimal-format name="p:f" grouping-separator="." decimal-separator=","/>` + end,
	}, `<x/>`)
	if want := "b1.234,5 A"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
