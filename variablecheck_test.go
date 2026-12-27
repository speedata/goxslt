package goxslt

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// TestUndeclaredVariables checks that an undeclared variable is a static error
// at all places with XPath, also if they are never evaluated.
func TestUndeclaredVariables(t *testing.T) {
	const never = `<xsl:if test="false()">`
	var tests []namespaceTest
	for _, tc := range []struct{ name, decls, body string }{
		{"select", ``, never + `<xsl:value-of select="$u"/></xsl:if>`},
		{"part of an expression", ``, `<xsl:value-of select="if (true()) then 1 else $u"/>`},
		{"test", ``, never + `<xsl:if test="$u"/></xsl:if>`},
		{"when", ``, `<xsl:choose><xsl:when test="true()"/><xsl:when test="$u"/></xsl:choose>`},
		{"attribute value template", ``, never + `<a b="x{$u}"/></xsl:if>`},
		{"name", ``, never + `<xsl:element name="{$u}"/></xsl:if>`},
		{"separator", ``, never + `<xsl:value-of select="1" separator="{$u}"/></xsl:if>`},
		{"text value template", ``, `<xsl:if test="false()" expand-text="yes">x{$u}</xsl:if>`},
		{"text value template in xsl:text", ``, `<xsl:if test="false()"><xsl:text expand-text="yes">{$u}</xsl:text></xsl:if>`},
		{"text value template, literal element", ``, never + `<a xsl:expand-text="yes">{$u}</a></xsl:if>`},
		{"match", `<xsl:template match="nothing[@a = $u]"/>`, ``},
		{"match, variable", `<xsl:template match="$u"/>`, ``},
		{"match, union", `<xsl:template match="a | b[$u]/c"/>`, ``},
		{"match, key", `<xsl:key name="k" match="*" use="."/><xsl:template match="key('k', $u)"/>`, ``},
		{"count", ``, never + `<xsl:number count="a[$u]"/></xsl:if>`},
		{"from", ``, never + `<xsl:number from="a[$u]"/></xsl:if>`},
		{"group-by", ``, `<xsl:for-each-group select="()" group-by="$u"/>`},
		{"group-starting-with", ``, `<xsl:for-each-group select="()" group-starting-with="*[$u]"/>`},
		{"sort", ``, `<xsl:for-each select="()"><xsl:sort select="$u"/></xsl:for-each>`},
		{"sort order", ``, `<xsl:for-each select="()"><xsl:sort select="." order="{$u}"/></xsl:for-each>`},
		{"sort content", ``, `<xsl:for-each select="()"><xsl:sort><xsl:sequence select="$u"/></xsl:sort></xsl:for-each>`},
		{"key", `<xsl:key name="k" match="*" use="$u"/>`, ``},
		{"key match", `<xsl:key name="k" match="*[$u]" use="1"/>`, ``},
		{"key content", `<xsl:key name="k" match="*"><xsl:sequence select="$u"/></xsl:key>`, ``},
		{"default of a parameter", `<xsl:template name="n"><xsl:param name="p" select="$u"/></xsl:template>`, ``},
		{"default of a global parameter", `<xsl:param name="p" select="$u"/>`, ``},
		{"global variable", `<xsl:variable name="p"><xsl:value-of select="$u"/></xsl:variable>`, ``},
		{"with-param", `<xsl:template name="n"><xsl:param name="p"/></xsl:template>`, never + `<xsl:call-template name="n"><xsl:with-param name="p" select="$u"/></xsl:call-template></xsl:if>`},
		{"function", `<xsl:function name="f:f" xmlns:f="urn:f"><xsl:sequence select="$u"/></xsl:function>`, ``},
		{"attribute-set", `<xsl:attribute-set name="s"><xsl:attribute name="a" select="$u"/></xsl:attribute-set>`, ``},
		{"evaluate", ``, never + `<xsl:evaluate xpath="$u"/></xsl:if>`},
		{"iterate", ``, `<xsl:iterate select="()"><xsl:on-completion select="$u"/></xsl:iterate>`},
		{"message", ``, never + `<xsl:message select="$u"/></xsl:if>`},
		{"result-document", ``, never + `<xsl:result-document href="{$u}"/></xsl:if>`},
		{"analyze-string", ``, `<xsl:analyze-string select="''" regex="a{{{$u}}}"/>`},
		{"for", ``, never + `<xsl:value-of select="for $x in 1 return $u"/></xsl:if>`},
		{"after for", ``, never + `<xsl:value-of select="(for $u in 1 return $u), $u"/></xsl:if>`},
		{"inline function", ``, `<xsl:value-of select="count(function($x) { $u })"/>`},
		{"declared prefix", ``, `<xsl:value-of select="$p:u" xmlns:p="urn:p"/>`},

		{"parameter of another template", `<xsl:template name="n"><xsl:param name="u"/></xsl:template>`, `<xsl:value-of select="$u"/>`},
		{"after the end of the scope", ``, `<xsl:if test="true()"><xsl:variable name="u" select="1"/></xsl:if><xsl:value-of select="$u"/>`},
		{"before the declaration", ``, `<xsl:value-of select="$u"/><xsl:variable name="u" select="1"/>`},
		{"own declaration", ``, `<xsl:variable name="u" select="$u"/>`},
		{"own declaration, content", ``, `<xsl:variable name="u"><xsl:value-of select="$u"/></xsl:variable>`},
		{"own global declaration", `<xsl:variable name="u" select="1 + $u"/>`, ``},
		{"own global declaration, content", `<xsl:param name="u"><xsl:value-of select="$u"/></xsl:param>`, ``},
		{"later parameter", `<xsl:template name="n"><xsl:param name="p" select="$u"/><xsl:param name="u"/></xsl:template>`, ``},
		{"variable of xsl:try in xsl:catch", ``, `<xsl:try><xsl:variable name="u" select="1"/><xsl:catch select="$u"/></xsl:try>`},
		{"error variable outside of xsl:catch", ``, `<xsl:try><xsl:sequence select="1"/><xsl:catch/></xsl:try><xsl:value-of select="$e:code" xmlns:e="http://www.w3.org/2005/xqt-errors"/>`},
		{"unknown error variable", ``, `<xsl:try select="1"><xsl:catch select="$e:u" xmlns:e="http://www.w3.org/2005/xqt-errors"/></xsl:try>`},
		{"error variable without namespace", ``, `<xsl:try select="1"><xsl:catch select="$code"/></xsl:try>`},
		{"use-when", ``, `<a xsl:use-when="false() and $u"/>`},
		{"static parameter", `<xsl:param name="p" static="yes" select="if (true()) then 1 else $u"/>`, ``},
	} {
		tests = append(tests, namespaceTest{tc.name, ``, tc.decls, tc.body, "XPST0008", ""})
	}
	for i := range tests {
		if strings.HasPrefix(tests[i].name, "own global declaration") {
			tests[i].saxon = "within its own declaration"
		}
	}
	tests = append(tests, namespaceTest{"undeclared prefix", ``, ``, `<xsl:value-of select="$p:u"/>`, "XPST0081", "XPST00"})
	runNamespaceTests(t, tests)
}

// TestDeclaredVariables checks that the static check accepts all variables that
// are in scope.
func TestDeclaredVariables(t *testing.T) {
	const f = `xmlns:f="urn:f" exclude-result-prefixes="#all"`
	runNamespaceTests(t, []namespaceTest{
		{"global, declared later", f, `<xsl:template name="n"><xsl:value-of select="$g"/></xsl:template><xsl:variable name="g" select="1"/>`, `<a><xsl:call-template name="n"/></a>`, `<a>1</a>`, ""},
		{"global, imported", f, `<xsl:import href="i.xsl"/><xsl:variable name="v" select="2"/>`, `<a b="{$v}"/>`, `<a b="2"/>`, ""},
		{"parameters", f, `<xsl:function name="f:f"><xsl:param name="a"/><xsl:param name="b"/><xsl:sequence select="$a - $b"/></xsl:function>`, `<a b="{f:f(3, 1)}"/>`, `<a b="2"/>`, ""},
		{"earlier parameter", f, `<xsl:template name="n"><xsl:param name="p" select="1"/><xsl:param name="q" select="$p + 1"/><a b="{$q}"/></xsl:template>`, `<xsl:call-template name="n"/>`, `<a b="2"/>`, ""},
		{"shadowed in the own declaration", f, `<xsl:variable name="g" select="1"/>`, `<xsl:variable name="g" select="$g + 1"/><a b="{$g}"/>`, `<a b="2"/>`, ""},
		{"local variable in a global one", f, `<xsl:variable name="g"><xsl:variable name="g" select="1"/><xsl:value-of select="$g"/></xsl:variable>`, `<a b="{$g}"/>`, `<a b="1"/>`, ""},
		{"range variables", f, ``, `<a b="{for $x in 1, $y in $x return let $z := $y return function($q) { $x + $y + $z + $q }(1)}"/>`, `<a b="4"/>`, ""},
		{"xsl:on-completion", f, ``, `<xsl:iterate select="1, 2"><xsl:param name="p" select="0"/><xsl:on-completion><a b="{$p}"/></xsl:on-completion><xsl:next-iteration><xsl:with-param name="p" select="$p + ."/></xsl:next-iteration></xsl:iterate>`, `<a b="3"/>`, ""},
		{"xsl:sort", f, ``, `<xsl:variable name="v" select="-1"/><a><xsl:for-each select="1, 2"><xsl:sort select="$v * ."/><xsl:value-of select="."/></xsl:for-each></a>`, `<a>21</a>`, ""},
		{"local variable in a pattern", f, ``, `<xsl:variable name="v" select="'y'"/><a><xsl:for-each select="x/y"><xsl:number count="*[name() = $v]"/></xsl:for-each></a>`, `<a>1</a>`, ""},
		{"static variable", f, `<xsl:variable name="s" static="yes" select="1"/>`, `<a b="{$s}"/>`, `<a b="1"/>`, ""},
		{"text in braces without expand-text", f, ``, `<a>{$u}</a>`, `<a>{$u}</a>`, ""},
		{"excluded by use-when", f, ``, `<a><b xsl:use-when="false()" c="{$u}"/></a>`, `<a/>`, ""},
		{"xsl:fallback", f, ``, `<a><xsl:sequence select="1"><xsl:fallback><xsl:value-of select="$u"/></xsl:fallback></xsl:sequence></a>`, `<a>1</a>`, "-"},
		{"unknown instruction", f, ``, `<a><xsl:new-instruction version="9.0" select="$u"><xsl:fallback>f</xsl:fallback></xsl:new-instruction></a>`, `<a>f</a>`, "-"},

		{"other prefix", f + ` xmlns:g="urn:f"`, `<xsl:variable name="f:v" select="1"/>`, `<a b="{$g:v}" c="{$Q{urn:f}v}"/>`, `<a b="1" c="1"/>`, ""},
		{"other prefix, local", f + ` xmlns:g="urn:f"`, ``, `<xsl:variable name="Q{urn:f}v" select="1"/><a b="{$g:v}" c="{function() { $f:v }()}"/>`, `<a b="1" c="1"/>`, ""},
		{"other prefix, shadowed", f + ` xmlns:g="urn:f"`, `<xsl:variable name="f:v" select="1"/>`, `<xsl:variable name="g:v" select="2"/><a b="{$f:v}"/>`, `<a b="2"/>`, ""},
		{"other prefix, parameter", f + ` xmlns:g="urn:f"`, `<xsl:template name="n"><xsl:param name="f:p"/><a b="{$g:p}"/></xsl:template>`, `<xsl:call-template name="n"><xsl:with-param name="g:p" select="3"/></xsl:call-template>`, `<a b="3"/>`, ""},
		{"no namespace", f, `<xsl:variable name="Q{}v" select="1"/>`, `<a b="{$v}" c="{$Q{}v}"/>`, `<a b="1" c="1"/>`, ""},

		{"two parameters", f, `<xsl:template name="n"><xsl:param name="p"/><xsl:param name="p"/></xsl:template>`, ``, "XTSE0580", ""},
		{"two parameters of a function", f + ` xmlns:g="urn:f"`, `<xsl:function name="f:n"><xsl:param name="f:p"/><xsl:param name="g:p"/></xsl:function>`, ``, "XTSE0580", ""},
		{"two values", f, `<xsl:template name="n"><xsl:param name="p"/></xsl:template>`, `<xsl:call-template name="n"><xsl:with-param name="p"/><xsl:with-param name="p"/></xsl:call-template>`, "XTSE0670", ""},
	})
}

// The error message names the module and the line.
func TestUndeclaredVariableMessage(t *testing.T) {
	const head = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">`
	_, err := serializeStylesheet(t, head+`<xsl:import href="i.xsl"/></xsl:stylesheet>`, `<x/>`, map[string]string{
		"i.xsl": head + "\n<xsl:template match='/'>\n<xsl:value-of select='$u'/></xsl:template></xsl:stylesheet>",
	})
	if want := `XPST0008: xsl:value-of select='$u': the variable $u is not declared or not in scope (line 3 of i.xsl)`; err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}

// expand-text does not apply to imported modules.
func TestExpandTextOfModule(t *testing.T) {
	const head = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"`
	got, err := serializeStylesheet(t, head+` expand-text="yes"><xsl:import href="i.xsl"/><xsl:output omit-xml-declaration="yes"/><xsl:template match="/"><a>{1 + 1}<xsl:call-template name="i"/></a></xsl:template></xsl:stylesheet>`, `<x/>`, map[string]string{
		"i.xsl": head + `><xsl:template name="i">{$u}</xsl:template></xsl:stylesheet>`,
	})
	if want := `<a>2{$u}</a>`; err != nil || got != want {
		t.Errorf("got %s, %v, want %s", got, err, want)
	}
}

// A parameter can be supplied under its name in the stylesheet or Q{uri}local.
func TestSuppliedParameterNames(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "s.xsl", `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:p="urn:p">
<xsl:param name="p:a"/><xsl:param name="p:s" static="yes" select="0"/><xsl:output method="text"/><xsl:template match="/"><xsl:value-of select="$p:a, $p:s"/></xsl:template></xsl:stylesheet>`)
	for _, prefix := range []string{"p:", "Q{urn:p}"} {
		params := map[string]goxpath.Sequence{prefix + "a": {"1"}, prefix + "s": {"2"}}
		ss, err := CompileFileWithOptions(filepath.Join(dir, "s.xsl"), CompileOptions{StaticParameters: params})
		if err != nil {
			t.Fatal(err)
		}
		doc, _ := goxml.Parse(strings.NewReader(`<x/>`))
		result, err := TransformWithOptions(ss, doc, TransformOptions{Parameters: params})
		if err != nil {
			t.Fatal(err)
		}
		if out, _ := result.Serialize(); string(out) != "1 2" {
			t.Errorf("%s: got %q", prefix, out)
		}
	}
}
