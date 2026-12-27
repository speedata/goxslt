package goxslt

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// serializeStylesheet transforms source and returns the serialized result
// without the XML declaration. files are other modules by name.
func serializeStylesheet(t *testing.T, style, source string, files map[string]string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "s.xsl", style)
	for name, content := range files {
		writeFile(t, dir, name, content)
	}
	ss, err := CompileFile(filepath.Join(dir, "s.xsl"))
	if err != nil {
		return "", err
	}
	doc, err := goxml.Parse(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	result, err := Transform(ss, doc)
	if err != nil {
		return "", err
	}
	out, err := result.Serialize()
	return strings.TrimSpace(string(out)), err
}

type namespaceTest struct {
	name       string
	attrs      string // of xsl:stylesheet
	decls      string
	body, want string // want is the result or an error code
	saxon      string // result of Saxon if it is another one, "-" to skip the comparison
}

const importedNamespaces = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:i="urn:i" xmlns:x="urn:x" xmlns:w="urn:w">
<xsl:namespace-alias stylesheet-prefix="x" result-prefix="w"/><xsl:template name="imported"><e/></xsl:template></xsl:stylesheet>`

func runNamespaceTests(t *testing.T, tests []namespaceTest) {
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			style := `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" ` + tc.attrs + `>` + tc.decls + `<xsl:output omit-xml-declaration="yes"/><xsl:template match="/">` + tc.body + `</xsl:template></xsl:stylesheet>`
			files := map[string]string{"i.xsl": importedNamespaces}
			got, err := serializeStylesheet(t, style, `<x><y/></x>`, files)
			if err != nil {
				got = err.Error()
			}
			if isError := !strings.HasPrefix(tc.want, "<"); isError && !strings.Contains(got, tc.want) || !isError && got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}

			jar := os.Getenv("SAXON_JAR")
			if jar == "" || tc.saxon == "-" {
				return
			}
			want := tc.want
			if tc.saxon != "" {
				want = tc.saxon
			}
			dir := t.TempDir()
			writeFile(t, dir, "s.xsl", style)
			writeFile(t, dir, "s.xml", `<x><y/></x>`)
			writeFile(t, dir, "i.xsl", importedNamespaces)
			// Saxon fails if an error is expected.
			out, _ := exec.Command("java", "-jar", jar, "-s:"+filepath.Join(dir, "s.xml"), "-xsl:"+filepath.Join(dir, "s.xsl")).CombinedOutput()
			if !strings.Contains(string(out), want) {
				t.Errorf("Saxon: got  %s\nwant %s", out, want)
			}
		})
	}
}

func TestNamespaceAlias(t *testing.T) {
	const (
		xt    = `xmlns:x="urn:x" xmlns:t="urn:t"`
		alias = `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="t"/>`
	)
	runNamespaceTests(t, []namespaceTest{
		{"element and attribute", xt, alias, `<x:a x:b="1" c="{1 + 1}"/>`, `<t:a xmlns:t="urn:t" t:b="1" c="2"/>`, ""},
		{"nested", xt, alias, `<o><x:a><b/></x:a></o>`, `<o xmlns:t="urn:t"><t:a><b/></t:a></o>`, ""},
		{"xslt", `xmlns:x="urn:x"`, `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="xsl"/>`,
			`<x:stylesheet version="3.0"><x:if test="{'.'}"/></x:stylesheet>`,
			`<xsl:stylesheet xmlns:xsl="http://www.w3.org/1999/XSL/Transform" version="3.0"><xsl:if test="."/></xsl:stylesheet>`, ""},
		{"declaration after the template", xt, ``, `<x:a/></xsl:template>` + alias + `<xsl:template name="n">`, `<t:a xmlns:t="urn:t"/>`, ""},
		{"white space", xt, `<xsl:namespace-alias stylesheet-prefix=" x " result-prefix=" t "/>`, `<x:a/>`, `<t:a xmlns:t="urn:t"/>`, ""},
		{"target is not excluded", xt + ` exclude-result-prefixes="#all"`, alias, `<o/>`, `<o xmlns:t="urn:t"/>`, ""},
		{"no chain", xt + ` xmlns:u="urn:u"`, alias + `<xsl:namespace-alias stylesheet-prefix="t" result-prefix="u"/>`, `<x:a t:b="1"/>`, `<t:a xmlns:t="urn:t" xmlns:u="urn:u" u:b="1"/>`, ""},
		{"swap", xt, alias + `<xsl:namespace-alias stylesheet-prefix="t" result-prefix="x"/>`, `<x:a x:b="1" t:b="2"/>`, `<t:a xmlns:t="urn:t" xmlns:x="urn:x" t:b="1" x:b="2"/>`, ""},
		{"prefix has another namespace", xt, `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="t" xmlns:t="urn:t2"/>`, `<x:a t:b="1" x:c="2"/>`, `<t:a xmlns:t="urn:t2" xmlns:t_1="urn:t" t_1:b="1" t:c="2"/>`, ""},
		{"xml", `xmlns:x="urn:x"`, `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="xml"/>`, `<a x:space="preserve"/>`, `<a xml:space="preserve"/>`, ""},
		{"xsl:element", xt, alias, `<xsl:element name="x:a"><xsl:attribute name="x:b">1</xsl:attribute></xsl:element>`, `<x:a xmlns:x="urn:x" x:b="1"/>`, ""},
		{"name of the element", xt, alias, `<xsl:variable name="v"><x:a/></xsl:variable><o><xsl:value-of select="name($v/*), $v/t:a instance of element()"/></o>`, `<o xmlns:t="urn:t">t:a true</o>`, ""},

		{"from no namespace", `xmlns:t="urn:t"`, `<xsl:namespace-alias stylesheet-prefix="#default" result-prefix="t"/>`, `<a b="1"><xsl:element name="c"/></a>`, `<t:a xmlns:t="urn:t" b="1"><c/></t:a>`, ""},
		{"to no namespace", `xmlns:x="urn:x"`, `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="#default"/>`, `<x:a x:b="1"/>`, `<a b="1"/>`, ""},
		{"to the default namespace", `xmlns:x="urn:x" xmlns="urn:d"`, `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="#default"/>`, `<x:a><b/></x:a>`, `<a xmlns="urn:d"><b/></a>`, ""},
		// Saxon loses the namespace of the attribute.
		{"attribute to the default namespace", `xmlns:x="urn:x" xmlns="urn:d" xmlns:d="urn:d"`, `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="#default"/>`, `<x:a x:b="1"/>`, `<a xmlns="urn:d" xmlns:d="urn:d" d:b="1"/>`, `<a xmlns="urn:d" xmlns:d="urn:d" b="1"/>`},

		{"same target, last prefix", xt + ` xmlns:u="urn:t"`, alias + `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="u"/>`, `<x:a/>`, `<u:a xmlns:t="urn:t" xmlns:u="urn:t"/>`, ""},
		{"import precedence", xt, `<xsl:import href="i.xsl"/>` + alias, `<x:a/>`, `<t:a xmlns:t="urn:t"/>`, ""},
		{"imported alias", `xmlns:x="urn:x"`, `<xsl:import href="i.xsl"/>`, `<x:a/>`, `<w:a xmlns:w="urn:w"/>`, ""},

		{"conflict", xt + ` xmlns:u="urn:u"`, alias + `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="u"/>`, ``, "XTSE0810", ""},
		{"undeclared stylesheet-prefix", xt, `<xsl:namespace-alias stylesheet-prefix="q" result-prefix="t"/>`, ``, "XTSE0812", ""},
		{"undeclared result-prefix", xt, `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="q"/>`, ``, "XTSE0812", ""},
		{"no stylesheet-prefix", xt, `<xsl:namespace-alias result-prefix="t"/>`, ``, "XTSE0010", ""},
		{"no result-prefix", xt, `<xsl:namespace-alias stylesheet-prefix="x"/>`, ``, "XTSE0010", ""},
		{"content", xt, `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="t"><a/></xsl:namespace-alias>`, ``, "XTSE0260", "-"},
	})
}

// A conflict does not matter if a declaration with a higher precedence
// overrides it.
func TestNamespaceAliasOverriddenConflict(t *testing.T) {
	const head = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:x="urn:x" xmlns:t="urn:t" xmlns:u="urn:u">`
	got, err := serializeStylesheet(t, head+`<xsl:import href="c.xsl"/><xsl:output omit-xml-declaration="yes"/><xsl:namespace-alias stylesheet-prefix="x" result-prefix="t"/><xsl:template match="/"><x:a/></xsl:template></xsl:stylesheet>`, `<x/>`, map[string]string{
		"c.xsl": head + `<xsl:namespace-alias stylesheet-prefix="x" result-prefix="t"/><xsl:namespace-alias stylesheet-prefix="x" result-prefix="u"/></xsl:stylesheet>`,
	})
	if want := `<t:a xmlns:t="urn:t" xmlns:u="urn:u"/>`; err != nil || got != want {
		t.Errorf("got %s, %v, want %s", got, err, want)
	}
}

func TestLiteralElementNamespaces(t *testing.T) {
	const m = `xmlns:m="urn:m"`
	runNamespaceTests(t, []namespaceTest{
		{"of the stylesheet", m, ``, `<a/>`, `<a xmlns:m="urn:m"/>`, ""},
		{"of the own module", m, `<xsl:import href="i.xsl"/>`, `<a/>`, `<a xmlns:m="urn:m"/>`, ""},
		{"of the imported module", m, `<xsl:import href="i.xsl"/>`, `<xsl:call-template name="imported"/>`, `<e xmlns:i="urn:i" xmlns:w="urn:w"/>`, ""},
		{"of the element", m, ``, `<a xmlns:l="urn:l"><b xmlns:k="urn:k"/></a>`, `<a xmlns:l="urn:l" xmlns:m="urn:m"><b xmlns:k="urn:k"/></a>`, ""},
		{"of an instruction", ``, ``, `<a><xsl:if test="true()" xmlns:l="urn:l"><b/></xsl:if></a>`, `<a><b xmlns:l="urn:l"/></a>`, ""},
		{"excluded by namespace", m + ` xmlns:m2="urn:m" exclude-result-prefixes="m"`, ``, `<a/>`, `<a/>`, ""},
		{"excluded on the element", m, ``, `<a xmlns:l="urn:l" xmlns:k="urn:k" xsl:exclude-result-prefixes="k"/>`, `<a xmlns:l="urn:l" xmlns:m="urn:m"/>`, ""},
		{"excluded, but used", m + ` exclude-result-prefixes="#all"`, ``, `<a><m:b/></a>`, `<a><m:b xmlns:m="urn:m"/></a>`, ""},

		// The default namespace does not change the names of the content.
		{"no namespace below a prefixed element", ``, ``, `<a xmlns="urn:d"><p:b xmlns:p="urn:p"><xsl:call-template name="c"/></p:b></a></xsl:template><xsl:template name="c"><c><d/></c>`, `<a xmlns="urn:d"><p:b xmlns:p="urn:p"><c xmlns=""><d/></c></p:b></a>`, ""},
		{"copies", ``, ``, `<a xmlns="urn:d"><xsl:for-each select="x"><xsl:copy/></xsl:for-each><xsl:copy-of select="x"/></a>`, `<a xmlns="urn:d"><x xmlns=""/><x xmlns=""><y/></x></a>`, ""},
	})
}

func TestElementNamespace(t *testing.T) {
	const p = `xmlns:p="urn:p"`
	runNamespaceTests(t, []namespaceTest{
		{"prefix", p, ``, `<xsl:element name="p:a"/>`, `<p:a xmlns:p="urn:p"/>`, ""},
		{"prefix in a path", p, ``, `<xsl:variable name="v"><xsl:element name="p:a"/></xsl:variable><o><xsl:value-of select="count($v/p:a)"/></o>`, `<o xmlns:p="urn:p">1</o>`, ""},
		{"default namespace", `xmlns="urn:d"`, ``, `<xsl:element name="a"><xsl:element name="b"/></xsl:element>`, `<a xmlns="urn:d"><b/></a>`, ""},
		{"no namespace", ``, ``, `<a xmlns="urn:d"><xsl:call-template name="b"/></a></xsl:template><xsl:template name="b"><xsl:element name="b"/>`, `<a xmlns="urn:d"><b xmlns=""/></a>`, ""},
		{"namespace without prefix", ``, ``, `<o><xsl:element name="a" namespace="urn:{'u'}"/></o>`, `<o><a xmlns="urn:u"/></o>`, ""},
		{"namespace with prefix", p, ``, `<xsl:element name="p:a" namespace="urn:u"/>`, `<p:a xmlns:p="urn:u"/>`, ""},
		{"empty namespace", p, ``, `<xsl:element name="p:a" namespace=""/>`, `<a/>`, ""},
		{"white space", ``, ``, `<xsl:element name=" a "/>`, `<a/>`, ""},

		{"undeclared prefix", ``, ``, `<xsl:element name="p:a"/>`, "XTDE0830", ""},
		{"empty name", ``, ``, `<xsl:element name=""/>`, "XTDE0820", ""},
		{"digit", ``, ``, `<xsl:element name="{1}a"/>`, "XTDE0820", ""},
		{"two colons", p, ``, `<xsl:element name="p:a:b"/>`, "XTDE0820", ""},
		{"xmlns namespace", ``, ``, `<xsl:element name="a" namespace="http://www.w3.org/2000/xmlns/"/>`, "XTDE0835", "-"},

		{"xsl:namespace takes the prefix", p, ``, `<xsl:element name="p:a"><xsl:namespace name="p" select="'urn:q'"/></xsl:element>`, `<p_0:a xmlns:p="urn:q" xmlns:p_0="urn:p"/>`, ""},
		{"xsl:namespace, literal element", p, ``, `<p:a><xsl:namespace name="p" select="'urn:q'"/></p:a>`, "XTDE0430", ""},
		{"xsl:namespace, excluded prefix", p + ` exclude-result-prefixes="p"`, ``, `<p:a><xsl:namespace name="p" select="'urn:q'"/></p:a>`, `<p_0:a xmlns:p="urn:q" xmlns:p_0="urn:p"/>`, ""},
		{"xsl:namespace, twice", ``, ``, `<a><xsl:namespace name="p" select="'urn:p'"/><xsl:namespace name="p" select="'urn:q'"/></a>`, "XTDE0430", ""},
		{"xsl:namespace, same twice", ``, ``, `<a><xsl:namespace name="p" select="'urn:p'"/><xsl:namespace name="p" select="'urn:p'"/></a>`, `<a xmlns:p="urn:p"/>`, ""},
	})
}

func TestAvailableSystemProperties(t *testing.T) {
	for _, tc := range []struct{ name, expr, want string }{
		{"names", `available-system-properties() = QName('http://www.w3.org/1999/XSL/Transform', 'version')`, "true"},
		{"type", `available-system-properties() instance of xs:QName+`, "true"},
		{"no duplicates", `count(available-system-properties()) = count(distinct-values(available-system-properties()))`, "true"},
		{"all have a value", `every $p in available-system-properties() satisfies system-property('Q{' || namespace-uri-from-QName($p) || '}' || local-name-from-QName($p)) != ''`, "true"},
		{"function item", `available-system-properties#0 instance of function(*)`, "true"},
		{"function-available", `function-available('available-system-properties', 0)`, "true"},
		{"unknown property", `'[' || system-property('Q{urn:x}version') || system-property('version') || ']'`, "[]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runCollationTest(t, "", `<xsl:template match="/"><out><xsl:value-of select="`+tc.expr+`"/></out></xsl:template>`, `<x/>`, tc.want)
		})
	}
}
