package goxslt

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

const evaluateSource = `<doc a="1" xmlns:q="urn:q">t<a i="1"/><q:a/></doc>`

// checkResult runs a stylesheet with evaluateSource. want is a part of the
// result or the code of the expected error. If saxon is true and SAXON_JAR is
// set, Saxon must give the same.
func checkResult(t *testing.T, style, want string, saxon bool) {
	t.Helper()
	check := func(processor, got string, err error) {
		t.Helper()
		isError := !strings.HasPrefix(want, "<") && !strings.HasPrefix(want, "xmlns")
		if err != nil {
			got += err.Error()
		}
		if !strings.Contains(strings.ReplaceAll(got, " />", "/>"), want) || (err != nil) != isError {
			t.Errorf("%s: want %s, got %s", processor, want, got)
		}
	}
	got, err := transformWith(style, evaluateSource)
	check("goxslt", got, err)
	if jar := os.Getenv("SAXON_JAR"); saxon && jar != "" {
		dir := t.TempDir()
		writeFile(t, dir, "s.xsl", style)
		writeFile(t, dir, "s.xml", evaluateSource)
		out, err := exec.Command("java", "-cp", jar, "net.sf.saxon.Transform", "-s:"+filepath.Join(dir, "s.xml"), "-xsl:"+filepath.Join(dir, "s.xsl")).CombinedOutput()
		check("Saxon", string(out), err)
	}
}

func TestSequenceContent(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"text and element", `<xsl:sequence>a<b/></xsl:sequence>`, `<out>a<b/></out>`},
		{"types", `<xsl:variable name="v" as="item()*"><xsl:sequence><xsl:sequence select="1, 2"/>t<a/></xsl:sequence></xsl:variable><xsl:value-of select="count($v), $v[1] instance of xs:integer"/>`, `<out>4 true</out>`},
		{"existing nodes", `<xsl:variable name="v" as="node()"><xsl:sequence><xsl:sequence select="/doc/a"/></xsl:sequence></xsl:variable><xsl:value-of select="$v is /doc/a"/>`, `<out>true</out>`},
		{"empty", `<xsl:sequence/>`, `<out/>`},
		{"variable", `<xsl:sequence><xsl:variable name="i" select="3"/><xsl:sequence select="$i"/></xsl:sequence>`, `<out>3</out>`},
		{"on-empty", `<xsl:sequence><xsl:sequence select="()"/><xsl:on-empty>e</xsl:on-empty></xsl:sequence>`, `<out>e</out>`},
		{"text value template", `<xsl:sequence expand-text="yes">{1 + 1}</xsl:sequence>`, `<out>2</out>`},
		{"fallback with content", `<xsl:sequence>a<xsl:fallback>b</xsl:fallback></xsl:sequence>`, `<out>a</out>`},
		{"fallback with select", `<xsl:sequence select="1"> <!-- c --> <xsl:fallback>b</xsl:fallback></xsl:sequence>`, `<out>1</out>`},
		{"select and text", `<xsl:sequence select="1">a</xsl:sequence>`, "XTSE3185"},
		{"select and element", `<xsl:sequence select="1"><a/></xsl:sequence>`, "XTSE3185"},
		{"empty select", `<xsl:sequence select=""/>`, "XPST0003"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkResult(t, sortStylesheet("", tc.body), tc.want, true)
		})
	}
}

func TestEvaluate(t *testing.T) {
	const (
		nsNode   = `<xsl:variable name="n" as="element()"><y:n xmlns:y="urn:x" xmlns="urn:q"/></xsl:variable>`
		public   = `<xsl:function name="f:a" visibility="public"><xsl:param name="x"/><xsl:sequence select="$x * 2"/></xsl:function>`
		private  = `<xsl:function name="f:b"><xsl:sequence select="7"/></xsl:function>`
		usesXSLT = `<xsl:key name="k" match="a" use="@i"/><xsl:variable name="g" select="5"/>
			<xsl:function name="f:c" visibility="final"><xsl:sequence select="f:b(), $g, key('k', '1', $doc)/name(), system-property('xsl:version')"/></xsl:function>
			<xsl:variable name="doc" select="/"/>`
	)
	eval := func(target, attrs, content string) string {
		return fmt.Sprintf(`<xsl:evaluate xpath="'%s'" %s>%s</xsl:evaluate>`, strings.ReplaceAll(target, `"`, "&quot;"), attrs, content)
	}
	param := func(name, sel, attrs string) string {
		return fmt.Sprintf(`<xsl:with-param name="%s" select="%s" %s/>`, name, sel, attrs)
	}
	for _, tc := range []struct{ name, decls, body, want string }{
		{"constant", "", eval("1 + 1", "", ""), `<out>2</out>`},
		{"computed", "", `<xsl:evaluate xpath="'name(/doc/' || name(/doc/a) || ')'" context-item="/"/>`, `<out>a</out>`},
		{"from an attribute", "", `<xsl:evaluate xpath="/doc/@a"/>`, `<out>1</out>`},
		{"fallback", "", eval("1", "", `<xsl:fallback>f</xsl:fallback>`), `<out>1</out>`},
		{"nodes keep their identity", "", `<xsl:variable name="v" as="node()">` + eval("doc/a", `context-item="/"`, "") + `</xsl:variable><xsl:value-of select="$v is /doc/a"/>`, `<out>true</out>`},
		{"sort key", "", `<xsl:for-each select="1 to 3"><xsl:sort><xsl:evaluate xpath="'-.'" context-item="."/></xsl:sort><xsl:value-of select="."/></xsl:for-each>`, `<out>321</out>`},

		// The result.
		{"as", "", eval("/doc/@a", `context-item="/" as="xs:integer"`, "") + `<xsl:text>,</xsl:text>` + eval("1, 2", `as="xs:integer+"`, ""), `<out>1,1 2</out>`},
		{"wrong as", "", eval("1", `as="xs:string"`, ""), "XPTY0004"},
		{"as with the wrong number", "", eval("1, 2", `as="xs:integer"`, ""), "XPTY0004"},

		// The target expression.
		{"no string", "", `<xsl:evaluate xpath="12"/>`, "XPTY0004"},
		{"no target expression", "", `<xsl:evaluate xpath="()"/>`, "XPTY0004"},
		{"two target expressions", "", `<xsl:evaluate xpath="'1', '2'"/>`, "XPTY0004"},
		{"syntax error", "", eval("1 +", "", ""), "XTDE3160"},
		{"undeclared variable that is not evaluated", "", eval("if (true()) then 1 else $u", "", ""), "XTDE3160"},
		{"empty expression", "", eval("", "", ""), "XTDE3160"},
		{"dynamic error", "", eval("1 idiv 0", "", ""), "FOAR0001"},
		{"catch static error", "", `<xsl:try>` + eval("1 +", "", "") + `<xsl:catch errors="*:XTDE3160">c</xsl:catch></xsl:try>`, `<out>c</out>`},
		{"catch dynamic error", "", `<xsl:try>` + eval("1 idiv 0", "", "") + `<xsl:catch errors="*:XTDE3160">s</xsl:catch><xsl:catch errors="*:FOAR0001">d</xsl:catch></xsl:try>`, `<out>d</out>`},

		// Variables.
		{"with-param", "", eval("$p + $q", "", param("p", "1", "")+param("q", "2", "")), `<out>3</out>`},
		{"with-param content", "", eval("$p instance of document-node()", "", `<xsl:with-param name="p"><a/></xsl:with-param>`), `<out>true</out>`},
		{"with-param as", "", eval("$p + 1", "", param("p", "/doc/@a", `as="xs:integer"`)), `<out>2</out>`},
		{"with-param wrong as", "", eval("$p", "", param("p", "1", `as="xs:string"`)), "XTTE0590"},
		{"duplicate with-param", "", eval("$p", "", param("p", "1", "")+param("Q{}p", "2", "")), "XTSE0670"},
		{"tunnel parameter", "", eval("$p", "", param("p", "1", `tunnel="yes"`)), "XTDE3160"},
		{"with-params", "", eval("$p", `with-params="map{xs:QName('p'): 5}"`, ""), `<out>5</out>`},
		{"with-params wins", "", eval("$p, $q", `with-params="map{xs:QName('p'): 5}"`, param("p", "1", "")+param("q", "2", "")), `<out>5 2</out>`},
		{"with-params with a namespace", "", eval("$f:p", `with-params="map{QName('urn:f', 'z:p'): 5}"`, ""), `<out>5</out>`},
		{"with-param with a namespace", "", nsNode + eval("$y:p", `namespace-context="$n"`, `<xsl:with-param name="z:p" xmlns:z="urn:x" select="5"/>`), `<out>5</out>`},
		{"empty with-params", "", eval("1", `with-params="map{}"`, ""), `<out>1</out>`},
		{"with-params with strings", "", eval("1", `with-params="map{'p': 5}"`, ""), "XTTE3165"},
		{"local variable", "", `<xsl:variable name="v" select="1"/>` + eval("$v", "", ""), "XTDE3160"},
		{"global variable", `<xsl:variable name="g" select="1"/>`, eval("$g", "", ""), "XTDE3160"},
		{"variables of the expression", "", eval("let $x := 3 return $x * $x", "", ""), `<out>9</out>`},
		{"variables stay", "", `<xsl:variable name="p" select="1"/>` + eval("$p", "", param("p", "2", "")) + `<xsl:value-of select="$p"/>`, `<out>21</out>`},

		// The focus.
		{"context item", "", `<xsl:for-each select="1 to 3">` + eval("., position(), last()", `context-item=". * 2"`, "") + `</xsl:for-each>`, `<out>2 1 1 4 1 1 6 1 1</out>`},
		{"no context item", "", eval("doc", "", ""), "XPDY0002"},
		{"no context item for a path", "", eval("/doc", "", ""), "XPDY0002"},
		{"no context position", "", eval("position()", "", ""), "XPDY0002"},
		{"empty context item", "", eval("string()", `context-item="()"`, ""), "XPDY0002"},
		{"two context items", "", eval("1", `context-item="1, 2"`, ""), "XTTE3210"},
		{"focus stays", "", `<xsl:for-each select="1 to 2">` + eval("(5, 6)[last()]", `context-item="9"`, "") + `<xsl:value-of select="., position(), last()"/>,</xsl:for-each>`, `<out>61 1 2,62 2 2,</out>`},

		// Namespaces.
		{"prefix of the instruction", "", `<xsl:evaluate xpath="'count(doc/z:a)'" context-item="/" xmlns:z="urn:q"/>`, `<out>1</out>`},
		{"unknown prefix", "", eval("count(doc/q:a)", `context-item="/"`, ""), "XTDE3160"},
		{"namespace-context", "", eval("count(doc/q:a)", `context-item="/" namespace-context="/doc"`, ""), `<out>1</out>`},
		{"namespace-context text", "", eval("count(doc/q:a)", `context-item="/" namespace-context="/doc/text()"`, ""), `<out>1</out>`},
		{"namespace-context hides the instruction", "", `<xsl:evaluate xpath="'count(doc/z:a)'" context-item="/" namespace-context="/doc" xmlns:z="urn:q"/>`, "XTDE3160"},
		{"namespace-context default", "", nsNode + eval("count(*:doc/a)", `context-item="/" namespace-context="$n" xpath-default-namespace="urn:z"`, ""), `<out>1</out>`},
		{"no namespace-context", "", eval("1", `namespace-context="()"`, ""), "XTTE3170"},
		{"namespace-context without node", "", eval("1", `namespace-context="1"`, ""), "XTTE3170"},
		{"xpath-default-namespace", "", eval("count(*:doc/a)", `context-item="/" xpath-default-namespace="urn:q"`, ""), `<out>1</out>`},
		{"default namespace", "", `<xsl:evaluate xpath="'count(doc/a)'" context-item="/" xmlns="urn:q"/>`, `<out>1</out>`},

		// The rest of the static context.
		{"base-uri", "", eval("static-base-uri()", `base-uri="http://example.com/{1 + 1}"`, ""), `<out>http://example.com/2</out>`},
		{"xml:base", "", eval("static-base-uri()", `xml:base="http://example.com/x"`, ""), `<out>http://example.com/x</out>`},
		{"default-collation", "", eval(`"a" eq "A"`, `default-collation="http://www.w3.org/2005/xpath-functions/collation/html-ascii-case-insensitive"`, ""), `<out>true</out>`},
		{"decimal format", `<xsl:decimal-format name="d" decimal-separator="," grouping-separator="."/>`, eval(`format-number(1.5, "0,0", "d")`, "", ""), `<out>1,5</out>`},
		{"schema-aware", "", eval("1", `schema-aware="{'yes'}"`, "") + eval("1", `schema-aware=" no "`, ""), `<out>1 1</out>`},
		{"wrong schema-aware", "", eval("1", `schema-aware="maybe"`, ""), "XTSE0020"},
		{"wrong computed schema-aware", "", eval("1", `schema-aware="{'maybe'}"`, ""), "XTDE0030"},

		// Functions.
		{"public function", public, eval("f:a(2)", "", ""), `<out>4</out>`},
		{"private function", private, eval("f:b()", "", ""), "XTDE3160"},
		{"reference to a private function", private, eval("f:b#0", "", ""), "XTDE3160"},
		{"body of a public function", private + usesXSLT, eval("f:c()", "", ""), `<out>7 5 a 3.0</out>`},
		{"unknown function", "", eval("f:z()", "", ""), "XTDE3160"},
		{"error in a function", `<xsl:function name="f:a" visibility="public">` + eval("1 +", "", "") + `</xsl:function>`, eval("f:a()", "", ""), "XTDE3160"},
		{"current", "", eval("current()", `context-item="."`, ""), "XTDE3160"},
		{"key", `<xsl:key name="k" match="a" use="@i"/>`, eval(`key("k", "1")`, `context-item="."`, ""), "XTDE3160"},
		{"document", "", eval(`document("s.xml")`, "", ""), "XTDE3160"},
		{"system-property", "", eval(`system-property("xsl:version")`, "", ""), "XTDE3160"},

		// Function items keep the context of the expression that creates them.
		{"function item with a parameter", `<xsl:variable name="y" select="1000"/>`,
			`<xsl:variable name="f" as="function(*)">` + eval("function($x) { $x + $y }", "", param("y", "42", "")) + `</xsl:variable><xsl:value-of select="$f(18)"/>`, `<out>60</out>`},
		{"function item as a parameter", private + `<xsl:variable name="g" select="5"/>`,
			eval("$f(1)", "", param("f", "function($x) { $x, $g, f:b(), system-property('xsl:version') }", "")), `<out>1 5 7 3.0</out>`},
		{"no current group", "", `<xsl:for-each-group select="1 to 3" group-by="1">` + eval("$g()", "", param("g", "function() { count(current-group()) }", "")) + `</xsl:for-each-group>`, "XTDE1061"},

		// Static errors of the instruction.
		{"no xpath", "", `<xsl:evaluate/>`, "XTSE0010"},
		{"text", "", eval("1", "", "a"), "XTSE0010"},
		{"element", "", eval("1", "", "<a/>"), "XTSE0010"},
		{"wrong visibility", `<xsl:function name="f:a" visibility="all"><a/></xsl:function>`, "", "XTSE0020"},

		{"available", "", `<xsl:value-of select="element-available('xsl:evaluate'), system-property('xsl:supports-dynamic-evaluation')"/>`, `<out>true yes</out>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkResult(t, sortStylesheet(tc.decls, tc.body), tc.want, true)
		})
	}

	// Saxon 12.9 differs here: it knows copy-of(), function-lookup() finds the
	// functions of XSLT, which the specification allows, and a wrong value of
	// with-params is XTTE3170 instead of XTTE3165.
	for _, tc := range []struct{ name, body, want string }{
		{"copy-of", eval("copy-of(.)", `context-item="."`, ""), "XTDE3160"},
		{"with-params with two maps", eval("1", `with-params="map{}, map{}"`, ""), "XTTE3165"},
		{"with-params without map", eval("1", `with-params="1"`, ""), "XTTE3165"},
		{"function-lookup", eval(`count((function-lookup(QName("http://www.w3.org/2005/xpath-functions", "key"), 2), function-lookup(QName("http://www.w3.org/2005/xpath-functions", "abs"), 1)))`, "", ""), `<out>1</out>`},
		{"no with-params", eval("1", `with-params="()"`, ""), "XTTE3165"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkResult(t, sortStylesheet("", tc.body), tc.want, false)
		})
	}
}

// The number of parsed target expressions that are kept is limited.
func TestEvaluateCache(t *testing.T) {
	ctx := &TransformContext{}
	for i := range 3 * maxEvaluated {
		if _, err := ctx.parseTarget(fmt.Sprintf("%d + 1", i)); err != nil {
			t.Fatal(err)
		}
		if len(ctx.evaluated) > maxEvaluated {
			t.Fatalf("%d expressions", len(ctx.evaluated))
		}
	}
	first, _ := ctx.parseTarget("1 + 1")
	if again, _ := ctx.parseTarget("1 + 1"); first != again {
		t.Error("the expression was parsed twice")
	}
}

// The namespaces of nodes in a tree that a stylesheet has made are spread over
// the ancestors.
func TestInScopeNamespaces(t *testing.T) {
	doc, err := goxml.Parse(strings.NewReader(`<a xmlns="urn:a" xmlns:p="urn:p"><b xmlns="" xmlns:p="urn:q">t</b></a>`))
	if err != nil {
		t.Fatal(err)
	}
	root, _ := doc.Root()
	b := root.Children()[0].(*goxml.Element)
	b.Namespaces = map[string]string{"": "", "p": "urn:q"}
	root.Namespaces["r"] = "urn:r"
	if got, want := fmt.Sprint(inScopeNamespaces(b.Children()[0])), "map[p:urn:q r:urn:r]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := inScopeNamespaces(doc); len(got) != 0 {
		t.Errorf("document node: got %v", got)
	}
}
