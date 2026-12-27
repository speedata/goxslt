package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

func TestDefaultMode(t *testing.T) {
	const (
		attrs = `xmlns:m="urn:m" xmlns:n="urn:m" exclude-result-prefixes="#all"`
		y     = `<xsl:template match="y"><none/></xsl:template><xsl:template match="y" mode="a"><a/></xsl:template><xsl:template match="y" mode="m:a"><ma/></xsl:template>`
	)
	runNamespaceTests(t, []namespaceTest{
		{"on the instruction", attrs, y, `<xsl:apply-templates select="x/y" default-mode="a"/>`, `<a/>`, ""},
		{"on an ancestor", attrs, y, `<xsl:for-each select="x" default-mode="a"><o><xsl:apply-templates/></o></xsl:for-each>`, `<o><a/></o>`, ""},
		{"on a literal result element", attrs, y, `<o xsl:default-mode="a"><xsl:apply-templates select="x/y"/></o>`, `<o><a/></o>`, ""},
		{"without the prefix it is an attribute", attrs, y, `<o default-mode="a"><xsl:apply-templates select="x/y"/></o>`, `<o default-mode="a"><none/></o>`, ""},
		{"innermost", attrs, y, `<o xsl:default-mode="a"><xsl:for-each select="x" default-mode=" m:a "><xsl:apply-templates/></xsl:for-each></o>`, `<o><ma/></o>`, ""},
		{"#unnamed", attrs, y, `<o xsl:default-mode="a"><xsl:for-each select="x" default-mode="#unnamed"><xsl:apply-templates/></xsl:for-each></o>`, `<o><none/></o>`, ""},
		{"mode=#default", attrs, y, `<o xsl:default-mode="a"><xsl:apply-templates select="x/y" mode="#default"/></o>`, `<o><a/></o>`, ""},
		{"mode=#unnamed", attrs, y, `<o xsl:default-mode="a"><xsl:apply-templates select="x/y" mode=" #unnamed "/></o>`, `<o><none/></o>`, ""},
		{"mode has priority", attrs, y, `<o xsl:default-mode="a"><xsl:apply-templates select="x/y" mode="m:a"/></o>`, `<o><ma/></o>`, ""},
		{"on the template rule", attrs, `<xsl:template match="y" default-mode="a"><a><xsl:apply-templates select=".."/></a></xsl:template><xsl:template match="x" mode="a"><x/></xsl:template>`, `<xsl:apply-templates select="x/y" mode="a"/>`, `<a><x/></a>`, ""},
		{"template rule with #default", attrs, `<xsl:template match="y" default-mode="a" mode="#default m:a"><r/></xsl:template>`, `<o><xsl:apply-templates select="x/y" mode="a"/><xsl:apply-templates select="x/y" mode="m:a"/><xsl:apply-templates select="x/y"/></o>`, `<o><r/><r/></o>`, ""},
		{"it does not change the current mode", attrs, y + `<xsl:template match="x" mode="m:a"><o xsl:default-mode="a"><xsl:apply-templates mode="#current"/></o></xsl:template>`, `<xsl:apply-templates select="x" mode="m:a"/>`, `<o><ma/></o>`, ""},
		{"of the stylesheet", attrs + ` default-mode="a"`, `<xsl:template match="y"><a/></xsl:template><xsl:template match="y" mode="#unnamed"><none/></xsl:template>`, `<o><xsl:apply-templates select="x/y"/><xsl:apply-templates select="x/y" mode="#unnamed"/></o>`, `<o><a/><none/></o>`, ""},
		{"undeclared prefix", attrs, y, `<o xsl:default-mode="q:a"><xsl:apply-templates/></o>`, "XTSE0280", ""},
		{"invalid name", attrs, y, `<o xsl:default-mode="#default"><xsl:apply-templates/></o>`, "XTSE0020", ""},

		{"names are expanded", attrs, y, `<o><xsl:apply-templates select="x/y" mode="n:a"/><xsl:apply-templates select="x/y" mode="Q{urn:m}a"/><xsl:apply-templates select="x/y" mode="Q{}a"/></o>`, `<o><ma/><ma/><a/></o>`, ""},
		{"undeclared prefix of a mode", attrs, y, `<xsl:apply-templates select="x/y" mode="q:a"/>`, "XTSE0280", ""},
		{"invalid mode", attrs, y, `<xsl:apply-templates select="x/y" mode="#all"/>`, "XTSE0020", ""},
		{"empty mode", attrs, y, `<xsl:apply-templates select="x/y" mode=""/>`, "XTSE0020", ""},
		{"empty list", attrs, `<xsl:template match="y" mode=""/>`, ``, "XTSE0550", ""},
		{"mode occurs twice", attrs, `<xsl:template match="y" mode="a b a"/>`, ``, "XTSE0550", ""},
		{"#all and another mode", attrs, `<xsl:template match="y" mode="a #all"/>`, ``, "XTSE0550", ""},
		{"#current", attrs, `<xsl:template match="y" mode="#current"/>`, ``, "XTSE0550", ""},

		{"current mode in a function", attrs, y + `<xsl:function name="m:f"><xsl:param name="n"/><xsl:apply-templates select="$n" mode="#current"/></xsl:function><xsl:template match="x" mode="a"><o><xsl:sequence select="m:f(y)"/><xsl:apply-templates mode="#current"/></o></xsl:template>`,
			`<xsl:apply-templates select="x" mode="a"/>`, `<o><none/><a/></o>`, ""},
		{"next-match in a function", attrs, `<xsl:function name="m:f"><xsl:param name="n"/><xsl:next-match/></xsl:function>`, `<xsl:sequence select="m:f(x)"/>`, "XTDE0560", "-"},
	})
}

// Instructions that change the focus clear the current template rule.
func TestCurrentTemplateRule(t *testing.T) {
	rule := func(body string) string {
		return `<xsl:template match="x"><o>` + body + `</o></xsl:template><xsl:template match="x" priority="-1"><low/></xsl:template>`
	}
	const apply = `<xsl:apply-templates select="x"/>`
	runNamespaceTests(t, []namespaceTest{
		{"template rule", ``, rule(`<xsl:next-match/>`), apply, `<o><low/></o>`, ""},
		{"xsl:for-each", ``, rule(`<xsl:for-each select="., ."><xsl:next-match/></xsl:for-each>`), apply, "XTDE0560", ""},
		{"xsl:for-each-group", ``, rule(`<xsl:for-each-group select="." group-by="1"><xsl:next-match/></xsl:for-each-group>`), apply, "XTDE0560", ""},
		{"xsl:iterate", ``, rule(`<xsl:iterate select="."><xsl:next-match/></xsl:iterate>`), apply, "XTDE0560", ""},
		{"xsl:analyze-string", ``, rule(`<xsl:analyze-string select="'a'" regex="a"><xsl:matching-substring><xsl:next-match/></xsl:matching-substring></xsl:analyze-string>`), apply, "XTDE0560", "-"}, // Saxon keeps the rule
		{"xsl:apply-imports", ``, rule(`<xsl:for-each select="., ."><xsl:apply-imports/></xsl:for-each>`), apply, "XTDE0560", ""},
		{"afterwards", ``, rule(`<xsl:for-each select="1 to 2"/><xsl:next-match/>`), apply, `<o><low/></o>`, ""},
		{"named template", ``, rule(`<xsl:call-template name="n"/>`) + `<xsl:template name="n"><xsl:next-match/></xsl:template>`, apply, `<o><low/></o>`, ""},
		{"global variable", ``, `<xsl:variable name="g"><xsl:next-match/></xsl:variable>`, `<o><xsl:copy-of select="$g"/></o>`, "XTDE0560", ""},
	})
}

func TestOnNoMatch(t *testing.T) {
	const (
		tree  = `<xsl:variable name="t"><r a="1" b="2">t1<e c="3">t2<k/></e><xsl:comment>c</xsl:comment><xsl:processing-instruction name="p">i</xsl:processing-instruction></r></xsl:variable>`
		apply = `<o><xsl:apply-templates select="$t" mode="m"/></o>`
		k     = `<xsl:template match="k|@c" mode="m"><hit><xsl:value-of select="name(), position(), last()"/></hit></xsl:template>`
		items = `<o><xsl:apply-templates select="1, 'a', [2, 'b'], map{}" mode="m"/></o>`
	)
	mode := func(value string) string { return `<xsl:mode name="m" on-no-match="` + value + `"/>` }
	runNamespaceTests(t, []namespaceTest{
		{"default", ``, k, tree + apply, `<o>t1t2<hit>k 2 2</hit></o>`, ""},
		{"text-only-copy", ``, mode("text-only-copy") + k, tree + apply, `<o>t1t2<hit>k 2 2</hit></o>`, ""},
		{"shallow-copy", ``, mode(" shallow-copy ") + k, tree + apply, `<o><r a="1" b="2">t1<e><hit>c 1 1</hit>t2<hit>k 2 2</hit></e><!--c--><?p i?></r></o>`, ""},
		{"deep-copy", ``, mode("deep-copy") + k, tree + apply, `<o><r a="1" b="2">t1<e c="3">t2<k/></e><!--c--><?p i?></r></o>`, ""},
		{"shallow-skip", ``, mode("shallow-skip") + k, tree + apply, `<o><hit>c 1 1</hit><hit>k 2 2</hit></o>`, ""},
		{"deep-skip", ``, mode("deep-skip") + k, tree + apply, `<o/>`, ""},
		{"deep-skip, element", ``, mode("deep-skip") + k, tree + `<o><xsl:apply-templates select="$t//e/node()" mode="m"/></o>`, `<o><hit>k 2 2</hit></o>`, ""},
		{"fail", ``, mode("fail") + k, tree + `<o><xsl:apply-templates select="$t//k" mode="m"/></o>`, `<o><hit>k 1 1</hit></o>`, ""},
		{"fail, no match", ``, mode("fail") + k, tree + apply, "XTDE0555", ""},
		{"fail, next-match", ``, mode("fail") + `<xsl:template match="x" mode="m"><xsl:next-match/></xsl:template>`, `<o><xsl:apply-templates select="x" mode="m"/></o>`, "XTDE0555", ""},
		{"fail, caught", ``, mode("fail"), `<xsl:try><xsl:apply-templates select="x" mode="m"/><xsl:catch errors="*:XTDE0555"><c/></xsl:catch></xsl:try>`, `<c/>`, ""},
		{"parameters", ``, mode("shallow-skip") + `<xsl:template match="y" mode="m"><xsl:param name="p"/><y p="{$p}"/></xsl:template>`, `<o><xsl:apply-templates mode="m"><xsl:with-param name="p" select="7"/></xsl:apply-templates></o>`, `<o><y p="7"/></o>`, ""},
		{"namespaces of a shallow copy", `xmlns:q="urn:q" exclude-result-prefixes="q"`, mode("shallow-copy"), `<xsl:variable name="t"><e xmlns:p="urn:p" q:a="1"><f/></e></xsl:variable><o><xsl:apply-templates select="$t" mode="m"/></o>`, `<o><e xmlns:p="urn:p" xmlns:q="urn:q" q:a="1"><f/></e></o>`, "-"}, // the order of the namespaces differs

		{"items, default", ``, ``, items, `<o>1a2b</o>`, ""},
		{"items, shallow-copy", ``, mode("shallow-copy"), `<o><xsl:apply-templates select="1, 'a', [2, 'b']" mode="m"/></o>`, `<o>1 a 2 b</o>`, ""},
		{"items, deep-copy", ``, mode("deep-copy"), `<o><xsl:apply-templates select="1, 'a', [2, 'b']" mode="m"/></o>`, `<o>1 a 2 b</o>`, ""},
		{"items, shallow-skip", ``, mode("shallow-skip") + `<xsl:template match=".[. instance of xs:integer]" mode="m" xmlns:xs="http://www.w3.org/2001/XMLSchema"><i xsl:exclude-result-prefixes="xs"/></xsl:template>`, items, `<o><i/><i/></o>`, ""},
		{"items, deep-skip", ``, mode("deep-skip"), items, `<o/>`, ""},
		{"items, fail", ``, mode("fail"), items, "XTDE0555", ""},
	})
}

func TestModeDeclaration(t *testing.T) {
	const two = `<xsl:template match="y" mode="m"><a/></xsl:template><xsl:template match="x/y" priority="0" mode="m"><b/></xsl:template><xsl:template match="y[1]" priority="0" mode="m"><c/></xsl:template>`
	const apply = `<o><xsl:apply-templates select="x/y" mode="m"/></o>`
	runNamespaceTests(t, []namespaceTest{
		{"attributes of several declarations", ``, `<xsl:mode name="m" on-no-match="shallow-skip"/><xsl:mode name="m" on-multiple-match="use-last"/><xsl:mode name="m" on-no-match=" shallow-skip"/>`, apply, `<o/>`, ""},
		{"conflict", ``, `<xsl:mode name="m" on-no-match="shallow-skip"/><xsl:mode name="m" on-no-match="deep-skip"/>`, apply, "XTSE0545", ""},
		{"same boolean value", ``, `<xsl:mode name="m" streamable="no"/><xsl:mode name="m" streamable="false"/>`, apply, `<o/>`, ""},
		{"namespace", `xmlns:p="urn:p" xmlns:q="urn:p" exclude-result-prefixes="#all"`, `<xsl:mode name="p:m" on-no-match="shallow-copy"/>`, `<o><xsl:apply-templates select="x/y" mode="q:m"/></o>`, `<o><y/></o>`, ""},
		{"mode without templates", ``, `<xsl:mode on-no-match="deep-copy"/>`, `<o><xsl:apply-templates select="x/y"/></o>`, `<o><y/></o>`, ""},
		{"use-last", ``, two, apply, `<o><c/></o>`, ""},
		{"on-multiple-match", ``, `<xsl:mode name="m" on-multiple-match="fail"/>` + two, apply, "XTDE0540", ""},
		{"on-multiple-match, atomic value", ``, `<xsl:mode name="m" on-multiple-match="fail"/><xsl:template match=".[. = 1]" mode="m"/><xsl:template match=".[. &lt; 2]" mode="m"/>`, `<o><xsl:apply-templates select="1" mode="m"/></o>`, "XTDE0540", ""},
		{"typed", ``, `<xsl:mode name="m" typed="yes"/>`, apply, "XTTE3100", ""},
		{"content", ``, `<xsl:mode name="m"><a/></xsl:mode>`, ``, "XTSE0260", ""},
		{"invalid on-no-match", ``, `<xsl:mode on-no-match="copy"/>`, ``, "XTSE0020", ""},
		{"invalid boolean", ``, `<xsl:mode warning-on-multiple-match="Yes"/>`, ``, "XTSE0020", ""},
		{"invalid name", ``, `<xsl:mode name="#default"/>`, ``, "XTSE0020", ""},
		{"public unnamed mode", ``, `<xsl:mode visibility="public"/>`, ``, "XTSE0020", ""},
	})
}

func TestInitialModeNames(t *testing.T) {
	const style = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:p="urn:p" default-mode="p:a" exclude-result-prefixes="p">
	<xsl:mode name="secret" visibility="private"/>
	<xsl:template match="/"><default/></xsl:template>
	<xsl:template match="/" mode="#unnamed"><unnamed/></xsl:template>
	<xsl:template match="/" mode="secret"/>
	<xsl:template match="/" mode="b"><b/></xsl:template>
	</xsl:stylesheet>`
	for _, tc := range []struct{ mode, want string }{
		{"", "<default />"},
		{"#default", "<default />"},
		{"p:a", "<default />"},
		{"Q{urn:p}a", "<default />"},
		{"#unnamed", "<unnamed />"},
		{"b", "<b />"},
		{"a", "XTDE0045"},
		{"q:a", "XTDE0045"},
		{"secret", "XTDE0045"},
	} {
		got, err := transformWithOpts(t, `<x/>`, style, "", TransformOptions{InitialMode: tc.mode})
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, tc.want) {
			t.Errorf("mode %q: got %s, want %s", tc.mode, got, tc.want)
		}
	}
	// A default mode that nothing else uses is not an error.
	got, err := transformWithOpts(t, `<x>text</x>`, `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" default-mode="other"/>`, "", TransformOptions{InitialMatchSelection: goxpath.Sequence{"value"}})
	if err != nil || !strings.Contains(got, "value") {
		t.Errorf("unused default mode: got %s, %v", got, err)
	}
}

func TestDeclaredModes(t *testing.T) {
	const (
		start = `<xsl:package version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" `
		rule  = `<xsl:template match="/" mode="m"><m/></xsl:template><xsl:template match="/"><r/></xsl:template></xsl:package>`
	)
	for _, tc := range []struct{ name, style, mode, want string }{
		{"declared", start + `><xsl:mode/><xsl:mode name="m"/>` + rule, "", "<r/>"},
		{"unnamed mode", start + `><xsl:mode name="m"/>` + rule, "", "XTSE3085"},
		{"named mode", start + `><xsl:mode/>` + rule, "", "XTSE3085"},
		{"default mode", start + `default-mode="n"><xsl:mode/><xsl:mode name="m"/></xsl:package>`, "", "XTSE3085"},
		{"declared-modes=no", start + `declared-modes="no">` + rule, "", "<r/>"},
		{"private by default", start + `><xsl:mode/><xsl:mode name="m"/>` + rule, "m", "XTDE0045"},
		{"public", start + `><xsl:mode/><xsl:mode name="m" visibility="public"/>` + rule, "m", "<m/>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			style, err := goxml.Parse(strings.NewReader(tc.style))
			if err != nil {
				t.Fatal(err)
			}
			source, err := goxml.Parse(strings.NewReader(`<x/>`))
			if err != nil {
				t.Fatal(err)
			}
			ss, err := Compile(style)
			var got string
			if err == nil {
				var res *TransformResult
				if res, err = TransformWithOptions(ss, source, TransformOptions{InitialMode: tc.mode}); err == nil {
					var data []byte
					data, err = res.Serialize()
					got = string(data)
				}
			}
			if err != nil {
				got = err.Error()
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}
