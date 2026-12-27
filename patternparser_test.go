package goxslt

import (
	"html"
	"strings"
	"testing"
)

// patternTest matches the nodes of $d, the parentless element $e with its
// descendants and the parentless attribute $a against a pattern. want has the
// IDs of the elements and the names of the other nodes that match, or an error
// code.
type patternTest struct {
	pattern, want string
	saxon         string // see namespaceTest
}

func runPatternTests(t *testing.T, tests []patternTest) {
	const decls = `<xsl:variable name="d"><r id="0"><b id="1"><c id="2"/><b id="3"/>t</b><c id="4"><b id="5" x="y"/><b id="6"/><xsl:comment>k</xsl:comment><xsl:processing-instruction name="p"/></c><b id="7"/></r></xsl:variable>
		<xsl:variable name="e" as="element()"><b id="8"><a id="9"><b id="10"/></a></b></xsl:variable>
		<xsl:variable name="a" as="attribute()"><xsl:attribute name="x">free</xsl:attribute></xsl:variable>
		<xsl:variable name="v" select="$d//b"/>
		<xsl:key name="k" match="*" use="@id"/>
		<xsl:mode on-no-match="deep-skip"/>
		<xsl:function name="f:name" xmlns:f="f"><xsl:param name="n"/><xsl:sequence select="if ($n instance of element()) then $n/@id else if ($n instance of attribute()) then $n/../@id || '@' || name($n) else if ($n instance of comment()) then 'comment' else if ($n instance of text()) then 'text' else name($n)"/></xsl:function>`
	const body = `<xsl:variable name="r"><xsl:apply-templates select="$d//(node() | @*), $e/descendant-or-self::node(), $a"/></xsl:variable><o><xsl:value-of select="normalize-space($r)"/></o>`
	element := func(names string) string {
		switch {
		case names == "":
			return "<o/>"
		case names == "-" || strings.HasPrefix(names, "X"):
			return names
		}
		return "<o>" + names + "</o>"
	}
	var all []namespaceTest
	for _, tc := range tests {
		saxon := tc.saxon
		if saxon != "" {
			saxon = element(saxon)
		}
		template := `<xsl:template match="` + html.EscapeString(tc.pattern) + `"><xsl:value-of select="f:name(.), ''" xmlns:f="f"/></xsl:template>`
		all = append(all, namespaceTest{tc.pattern, `xmlns:n="urn:n" xmlns:fn="http://www.w3.org/2005/xpath-functions" exclude-result-prefixes="#all"`, decls + template, body, element(tc.want), saxon})
	}
	runNamespaceTests(t, all)
}

func TestPatternPaths(t *testing.T) {
	const simpleSteps = "XTSE0340" // Saxon does not support all steps in parentheses
	runPatternTests(t, []patternTest{
		{"b", "1 3 5 6 7 8 10", ""},
		{"//b", "1 3 5 6 7", ""}, // only in documents
		{"//*", "0 1 2 3 4 5 6 7", ""},
		{"//r//b", "1 3 5 6 7", ""},
		{"//b/b", "3", ""},
		{"//@x", "5@x", ""},
		{"/r", "0", ""},
		{"/b", "", ""},
		{"/r//b[1]", "1 3 5", ""},
		{"/descendant::b[2]", "3", ""},
		{"r/b", "1 7", ""},
		{"b//b", "3 10", ""},
		{"*/*", "1 2 3 4 5 6 7 9 10", ""},
		{"@x", "5@x @x", ""},
		{"b/@x", "5@x", ""},
		{"document-node()/r", "0", ""},
		{"r/document-node()", "", ""},
		{"text()|comment()|processing-instruction(p)", "text comment p", ""},
		{"$v", "1 3 5 6 7", ""},
		{"$v/b", "3", ""},
		{"$e//b", "10", ""},
		{"root()/self::b", "8", ""},
		{"key('k', '5')", "5", ""}, // not only in the source document
		{"key('k', '1')//b", "3", ""},
		{"fn:key('k', '3')", "3", ""},
		{"key('k', '10')", "", ""}, // only in documents (XTDE1270)
		{"Q{http://www.w3.org/2005/xpath-functions}key('k', '1')/c", "2", ""},

		{"(b)", "1 3 5 6 7 8 10", ""},
		{"r/(b|c)", "1 4 7", ""},
		{"r/(c/b|b)", "1 5 6 7", ""},
		{"r/(child::b|descendant::c)", "1 2 4 7", ""},
		{"r/(b|c)/b", "3 5 6", ""},
		{"(r|c)/b[1]", "1 5", ""},
		{"c/(b except b[@x])", "6", simpleSteps},
		{"b/(@* except @id)", "5@x", simpleSteps},
		{"r/(descendant::b except b)", "3 5 6", ""},
		{"r/(descendant::b intersect */b)[2]", "5", ""},
		{"c/(//b[@x])", "5", simpleSteps},
	})
}

// The formal meaning is root(.)//(P), so the operands have the same context
// node. x except y is not everything that matches x, but not y.
func TestPatternExceptIntersect(t *testing.T) {
	runPatternTests(t, []patternTest{
		{"b except c", "1 3 5 6 7 8 10", ""},
		{"b except b[@x]", "1 3 6 7 8 10", ""},
		{"* except (b|c)", "0 9", ""},
		{"(b|c) except c", "1 3 5 6 7 8 10", ""},
		{"b except //c/b", "1 3 7 8 10", ""},
		{"@* except @id", "5@x @x", ""},
		{"@* except @id except @x", "", ""},
		{"b intersect *", "1 3 5 6 7 8 10", ""},
		{"b intersect c", "", ""},
		{"b intersect $v", "1 3 5 6 7", ""},
		{"b intersect //c/b", "5 6", ""},
		{"$v except //r/b", "3 5 6", ""},
		{"$v intersect r/b", "1 7", ""},
		{"b|c except c", "1 3 5 6 7 8 10", ""},
		{"b except b[1] intersect b", "6 7", ""},
		{"descendant::b except child::b", "1 3 5 6 7 10", ""},
		{"b intersect r/b", "", ""}, // no context node has both
		// From the parent of an r, r/b selects other nodes than b. Saxon does not
		// apply this to the parentless element and to a pattern that begins with
		// //.
		{"b except r/b", "1 3 5 6 7 8 10", "1 3 5 6 7 10"},
		{"//b except r/b", "1 3 5 6 7", "3 5 6"},
		{"//b except //r/b", "3 5 6", ""},
	})
}

func TestPatternPredicates(t *testing.T) {
	runPatternTests(t, []patternTest{
		{"b[1]", "1 3 5 8 10", ""},
		{"b[last()]", "3 6 7 8 10", ""},
		{"b[2]", "6 7", ""},
		{"b[2][@id > 6]", "7", ""},
		{"b[@id > 5][1]", "6 7 8 10", "6 7 10"}, // see b[1]
		{"b[position() = (2, 3)]", "6 7", ""},
		{"r/descendant::b[2]", "3", ""},
		{"r//b[2]", "6 7", ""},
		{"r/descendant::b[last()]", "7", ""},
		{"r/descendant::b[b][1]", "1", ""},
		{"(r//b)[2]", "3", ""},
		{"(//b)[last()]", "7", ""},
		{"(b|c)[2]", "3 4 6", ""},
		{"r/(b|c)[2]", "4", ""},
		{"r//self::b[1]", "1 3 5 6 7", ""},
		{"r//self::b[2]", "", ""},
		{"b/@*[2]", "5@x", ""},
		{"$v[2]", "3", "XTSE0340"},
		{"$v[@x]", "5", ""},
		{"b[current()/b]", "1", ""},
		{"r[current()/self::b]/b", "1 7", ""},
		{"b[c]/*[2]", "3", ""},
		{"c/node()[3]", "comment", ""},
	})
}

func TestPatternAxesAndTests(t *testing.T) {
	runPatternTests(t, []patternTest{
		{"self::b/c", "2", ""},
		{"b/self::node()/c", "2", ""},
		{"descendant::b", "1 3 5 6 7 10", "1 3 5 6 7 8 10"}, // no child-or-top
		{"c/descendant-or-self::*", "2 4 5 6", ""},
		{"c/child::node()", "5 6 comment p", ""},
		{"child::attribute()", "", ""},
		{"@node()", "0@id 1@id 2@id 3@id 4@id 5@id 5@x 6@id 7@id @x", ""},
		{"@attribute(x)", "5@x @x", ""},
		{"@text()", "", ""},
		// Only attributes without a parent are among root(.)/descendant-or-self::node().
		{"self::attribute(x)", "@x", "5@x @x"},
		{"@x/self::attribute()", "5@x @x", ""},
		{"namespace::*", "", ""},
		{"*:b", "1 3 5 6 7 8 10", ""},
		{"n:*", "", ""},
		{"Q{}b", "1 3 5 6 7 8 10", ""},
	})
	runNamespaceTests(t, []namespaceTest{
		{"namespace nodes", `xmlns:n="urn:n"`, `<xsl:template match="namespace::n"><n/></xsl:template><xsl:template match="namespace-node()" priority="-1"><other/></xsl:template><xsl:template match="o/namespace::node()" priority="2"><o/></xsl:template>`,
			`<xsl:variable name="ns" as="node()"><xsl:namespace name="n">urn:n</xsl:namespace></xsl:variable><xsl:variable name="o"><o/></xsl:variable><r><xsl:apply-templates select="$ns, $o/o/namespace::n"/></r>`, `<r xmlns:n="urn:n"><n/><o/></r>`, ""},
	})
}

// There are no schemas, so all elements are xs:untyped and all attributes
// xs:untypedAtomic.
func TestPatternTypes(t *testing.T) {
	const xs = `xmlns:xs="http://www.w3.org/2001/XMLSchema" exclude-result-prefixes="xs"`
	runNamespaceTests(t, []namespaceTest{
		{"element", xs, `<xsl:template match="element(x, xs:untyped)"><t/></xsl:template><xsl:template match="element(x, xs:string)" priority="9"><no/></xsl:template>`, `<r><xsl:apply-templates select="x"/></r>`, `<r><t/></r>`, ""},
		{"attribute", xs, `<xsl:template match="attribute(a, xs:untypedAtomic)"><t/></xsl:template><xsl:template match="attribute(a, xs:integer)" priority="9"><no/></xsl:template>`, `<xsl:variable name="v"><x a="1"/></xsl:variable><r><xsl:apply-templates select="$v/x/@a"/></r>`, `<r><t/></r>`, ""},
		{"document", xs, `<xsl:template match="document-node(element(a))" priority="9"><a/></xsl:template><xsl:template match="document-node(element(b))" priority="9"><b/></xsl:template>`, `<xsl:variable name="v"><b/></xsl:variable><r><xsl:apply-templates select="$v"/></r>`, `<r><b/></r>`, ""},
	})
}

func TestPatternSyntax(t *testing.T) {
	runPatternTests(t, []patternTest{
		{" (: a (: b :) :) b (: c :) [ (: ] :) 1 ] (: d :)", "1 3 5 8 10", ""},
		{"child (::) :: (::) b", "1 3 5 6 7 8 10", ""},
		{"(::) . (: x :) [ @x ]", "5", ""},
		{"b[ 'a]' = 'a]' ][@x]", "5", ""},
		{"b[1]except b[@x]", "1 3 8 10", ""},
		{"b except(c)", "1 3 5 6 7 8 10", ""},
		{"c union b intersect b[@x]", "2 4 5", ""},
		{"union union union", "", ""}, // element names
		{"except except intersect", "", ""},
		{"and/or", "", ""},
		{"/ union /*", "", ""}, // the path /union/*
		{"(/) union (/*)", "0", ""},
		{"$ v", "1 3 5 6 7", ""},
	})
	for _, pattern := range []string{
		"", "b b", "b/", "b//", "//", "///b", "|b", "b|", "b/|c", "(b", "b)", "()", "b,c", "b + c", "*b", "1", "'b'", "@", "@@x", "$", "*:*", "child::",
		"b[", "b[1", "b]", "b[]", "b[1 +]", "b['a]", "b (: x",
		"a/..", "b/.", ". | b", "(.)", ".[@x] | .[@id]", "ancestor::b", "b/preceding-sibling::c", "foo::b",
		"r/$v", "/key('k', '1')", "r/id('x')", "root(.)", "id(())", "key('k')", "key('k', 40 + 2)", "document('x')", "f()", "current()",
		"text(1)", "node(b)", "item()", "document-node(b)", "processing-instruction(a b)", "processing-instruction(n:p)",
	} {
		t.Run(pattern, func(t *testing.T) {
			_, err := parseMatchPattern(pattern, map[string]string{"n": "urn:n"})
			if err == nil || !strings.HasPrefix(err.Error(), "XTSE0340: ") {
				t.Errorf("got %v, want XTSE0340", err)
			}
		})
	}
}

func TestPatternUnicodeName(t *testing.T) {
	got, err := transformWith(xslHead+`<xsl:template match="größe/élan">[ok]</xsl:template></xsl:stylesheet>`, `<größe><élan/></größe>`)
	if err != nil || !strings.Contains(got, "[ok]") {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestPatternDefaultPriority(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		want    float64
	}{
		{"/", -0.5}, {"(/)", -0.5}, {"*", -0.5}, {"@*", -0.5}, {"node()", -0.5}, {"text()", -0.5}, {"descendant::node()", -0.5}, {"namespace-node()", -0.5},
		{"document-node()", -0.5}, {"element()", -0.5}, {"element(*)", -0.5}, {"attribute()", -0.5}, {"processing-instruction()", -0.5},
		{"n:*", -0.25}, {"*:b", -0.25}, {"self::n:*", -0.25}, {"@*:b", -0.25},
		{"b", 0}, {"(b)", 0}, {"((b))", 0}, {"child::b", 0}, {"self::b", 0}, {"descendant::b", 0}, {"@b", 0}, {"attribute(b)", 0}, {"element(b)", 0}, {"processing-instruction(p)", 0},
		{"element(*, xs:untyped)", 0}, {"attribute(*, xs:integer)", 0}, {"document-node(element(b))", 0},
		{"element(b, xs:untyped)", 0.25}, {"attribute(b, xs:integer)", 0.25}, {"schema-element(b)", 0.25}, {"document-node(element(b, xs:untyped))", 0.25},
		{"//b", 0.5}, {"/b", 0.5}, {"a/b", 0.5}, {"b[1]", 0.5}, {"(b)[1]", 0.5}, {"(a|b)[1]", 0.5}, {"$v", 0.5}, {"id('x')", 0.5}, {"key('k', 'x')", 0.5}, {"a/(b|c)", 0.5},
		{".", -1}, {".[1]", 1}, {".[1][2]", 1},
		// The first operand counts.
		{"b except a/c", 0}, {"* except b", -0.5}, {"a/b intersect b", 0.5}, {"* except b intersect c", -0.5}, {"descendant::b except child::b", 0},
	} {
		p, err := parseMatchPattern(tc.pattern, map[string]string{"n": "urn:n", "xs": xsNS})
		if err != nil {
			t.Errorf("%s: %v", tc.pattern, err)
		} else if got := p.DefaultPriority(); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.pattern, got, tc.want)
		}
	}
}

// Without a priority attribute, the alternatives of a union are template rules
// of their own, also for xsl:next-match (§6.5).
func TestPatternUnionAlternatives(t *testing.T) {
	test := func(match string) string {
		return `<xsl:template match="y" priority="-9"><low/></xsl:template><xsl:template match="` + match + `"><y><xsl:next-match/></y></xsl:template>`
	}
	const apply = `<xsl:apply-templates select="x/y"/>`
	runNamespaceTests(t, []namespaceTest{
		{"same priority", ``, test(`y[1]|y[not(@a)]`), apply, `<y><y><low/></y></y>`, ""},
		{"other priorities", ``, test(`y|*`), apply, `<y><y><low/></y></y>`, ""},
		{"one matches", ``, test(`y|z`), apply, `<y><low/></y>`, ""},
		{"nested", ``, test(`(y[2]|(y[1]|y[not(@a)]))`), apply, `<y><y><low/></y></y>`, "-"}, // Saxon does not split the inner union
		{"with priority", ``, test(`y[1]|y[not(@a)]" priority="2`), apply, `<y><low/></y>`, ""},
	})
}

// The context for a pattern does not disturb the evaluation of variables and
// keys that it causes.
func TestPatternCurrentInNestedMatching(t *testing.T) {
	runNamespaceTests(t, []namespaceTest{
		{"variable", ``, `<xsl:variable name="g"><xsl:apply-templates select="$t/a" mode="g"/></xsl:variable><xsl:variable name="t"><a n="1"><b/></a></xsl:variable>
			<xsl:template match="a[current()/b]" mode="g">ok</xsl:template><xsl:template match="*" mode="g">wrong</xsl:template>
			<xsl:template match="y[$g = 'ok'][current()/self::y]"><r/></xsl:template>`, `<xsl:apply-templates select="x/y"/>`, `<r/>`, ""},
		{"key", ``, `<xsl:key name="k" match="*[current()/y]" use="'1'"/><xsl:template match="key('k', '1')/y[current()/self::y]"><r/></xsl:template>`, `<xsl:apply-templates select="x/y"/>`, `<r/>`, ""},
	})
}

// The content of global variables and parameters can have text value templates.
func TestExpandTextOfGlobalVariables(t *testing.T) {
	runNamespaceTests(t, []namespaceTest{
		{"stylesheet", `expand-text="yes"`, `<xsl:variable name="v"><v>{1 + 1}</v></xsl:variable><xsl:param name="p"><p>{1 + 1}</p></xsl:param>`, `<o><xsl:copy-of select="$v, $p"/></o>`, `<o><v>2</v><p>2</p></o>`, ""},
		{"declaration", ``, `<xsl:variable name="v" expand-text="yes"><v>{1 + 1}</v></xsl:variable><xsl:param name="p" expand-text="yes"><p>{1 + 1}</p></xsl:param>`, `<o><xsl:copy-of select="$v, $p"/></o>`, `<o><v>2</v><p>2</p></o>`, ""},
		{"switched off", `expand-text="yes"`, `<xsl:variable name="v" expand-text="no"><v>{1 + 1}</v></xsl:variable>`, `<o><xsl:copy-of select="$v"/></o>`, `<o><v>{1 + 1}</v></o>`, ""},
	})
}
