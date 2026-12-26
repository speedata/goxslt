package goxslt

import (
	"slices"
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// The separator of xsl:value-of and xsl:attribute goes between the items of
// select. Adjacent text nodes are merged first, and zero-length text nodes are
// dropped (XSLT 3.0 §5.7.2).
func TestSelectSeparator(t *testing.T) {
	for _, tc := range []struct{ name, sel, space, comma string }{
		{"adjacent text nodes", `//text()`, `abc`, `abc`},
		{"elements", `//i`, `a b c`, `a,b,c`},
		{"atomic values", `1, 2, 'x'`, `1 2 x`, `1,2,x`},
		{"empty strings", `'', 'x', ''`, ` x `, `,x,`},
		{"text next to atomic values", `1, //i[1]/text(), //i[2]/text(), 2`, `1 ab 2`, `1,ab,2`},
		{"text next to elements", `//i[1]/text(), //i[2], //i[3]/text()`, `a b c`, `a,b,c`},
		{"atomized text nodes", `//text()/string()`, `a b c`, `a,b,c`},
		{"attributes", `//@n`, `1 2`, `1,2`},
		{"array members", `[1, 2], 3`, `1 2 3`, `1,2,3`},
		{"text nodes in an array", `//i[1]/text(), [//i[2]/text(), //i[3]/text()]`, `a b c`, `a,b,c`},
		{"empty sequence", `//none`, ``, ``},
	} {
		for _, sep := range []struct{ attr, want string }{
			{``, tc.space},
			{` separator=","`, tc.comma},
			{` separator=""`, strings.ReplaceAll(tc.comma, ",", "")},
		} {
			t.Run(tc.name+sep.attr, func(t *testing.T) {
				got, err := transformWith(itemsDecls+
					`<xsl:attribute name="v" select="`+tc.sel+`"`+sep.attr+`/>[<xsl:value-of select="`+tc.sel+`"`+sep.attr+`/>]</out></xsl:template></xsl:stylesheet>`,
					`<r><i n="1">a</i><i n="2">b</i><i>c</i></r>`)
				if err != nil {
					t.Fatal(err)
				}
				if want := `<out v="` + sep.want + `">[` + sep.want + `]</out>`; !strings.Contains(got, want) {
					t.Errorf("got %s, want %s", got, want)
				}
			})
		}
	}
}

// Value templates in attributes and in text build their value in the same way,
// always with a space as separator (XSLT 3.0 §5.6.1, §5.6.2).
func TestValueTemplateSeparator(t *testing.T) {
	for sel, want := range map[string]string{
		`//text()`:                           `abc`,
		`//i`:                                `a b c`,
		`1, //i[1]/text(), //i[2]/text(), 2`: `1 ab 2`,
		`[1, 2], 3`:                          `1 2 3`,
		`//i[1]/text(), [//i[2]/text(), //i[3]/text()]`: `a b c`,
		`//none`: ``,
	} {
		t.Run(sel, func(t *testing.T) {
			got, err := transformWith(itemsDecls+
				`<e v="-{`+sel+`}-" xsl:expand-text="yes">[{`+sel+`}]<xsl:text>[{`+sel+`}]</xsl:text></e></out></xsl:template></xsl:stylesheet>`,
				`<r><i>a</i><i>b</i><i>c</i></r>`)
			if err != nil {
				t.Fatal(err)
			}
			if want := `v="-` + want + `-"`; !strings.Contains(got, want) {
				t.Errorf("attribute: got %s, want %s", got, want)
			}
			if want := `>[` + want + `][` + want + `]</e>`; !strings.Contains(got, want) {
				t.Errorf("text: got %s, want %s", got, want)
			}
		})
	}
}

// Shadow attributes are value templates, too.
func TestShadowAttributeArray(t *testing.T) {
	got, err := transformWith(itemsDecls+
		`<xsl:value-of _select="{'1', ['+', '2']}"/></out></xsl:template></xsl:stylesheet>`, `<r/>`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<out>3</out>`; !strings.Contains(got, want) {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestMessageSelect(t *testing.T) {
	sourceDoc, err := goxml.Parse(strings.NewReader(`<r><i>a</i><i>b</i></r>`))
	if err != nil {
		t.Fatal(err)
	}
	xsltDoc, err := goxml.Parse(strings.NewReader(itemsDecls +
		`<xsl:message select="//text()"/><xsl:message select="1, [2, 3]"/></out></xsl:template></xsl:stylesheet>`))
	if err != nil {
		t.Fatal(err)
	}
	ss, err := Compile(xsltDoc)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	_, err = TransformWithOptions(ss, sourceDoc, TransformOptions{
		MessageHandler: func(text string, _ bool) { got = append(got, text) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ab", "1 2 3"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
