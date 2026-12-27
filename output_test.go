package goxslt

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

func TestResultDocumentOutput(t *testing.T) {
	const doc = `<e>a&lt;b</e>`
	const xml = `<e>a&lt;b</e>`
	const names = `<xsl:output omit-xml-declaration="yes"/><xsl:output name="t" method="text"/><xsl:output name="f:t" method="text"/>`
	for _, tc := range []struct{ name, decls, attrs, primary, secondary string }{
		{"unnamed output", names, ``, xml, xml},
		{"text for all", `<xsl:output method="text"/>`, ``, "a<b", "a<b"},
		{"xml next to text", `<xsl:output method="text"/>`, `method="xml" omit-xml-declaration="yes"`, "a<b", xml},
		{"text next to xml", names, `method="{'text'}"`, xml, "a<b"},
		{"format", names, `format="t"`, xml, "a<b"},
		{"format with prefix", names, `format="f:t"`, xml, "a<b"},
		{"format as EQName", names, `format="Q{{urn:f}}t"`, xml, "a<b"},
		{"attribute wins over format", names, `format="t" method="xml"`, xml, `<?xml version="1.0" encoding="UTF-8"?>` + xml},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := transformDocs(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:f="urn:f" exclude-result-prefixes="#all">`+tc.decls+
				`<xsl:template match="/">`+doc+`<xsl:result-document href="s" `+tc.attrs+`>`+doc+`</xsl:result-document></xsl:template></xsl:stylesheet>`, `<x/>`)
			if err != nil {
				t.Fatal(err)
			}
			if got := SerializeWithOutput(res.Document, res.Output); got != tc.primary {
				t.Errorf("primary: got %s, want %s", got, tc.primary)
			}
			if got := SerializeWithOutput(res.SecondaryDocuments["s"], res.SecondaryOutputs["s"]); got != tc.secondary {
				t.Errorf("secondary: got %s, want %s", got, tc.secondary)
			}
		})
	}
}

// Without href, the instruction sets the properties of the primary output.
func TestResultDocumentPrimary(t *testing.T) {
	res, err := transformDocs(`<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
		<xsl:template match="/"><xsl:result-document method="text"><e>a&lt;b</e></xsl:result-document></xsl:template></xsl:stylesheet>`, `<x/>`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := SerializeWithOutput(res.Document, res.Output), "a<b"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func outputStylesheet(decls, content string) string {
	return `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:f" exclude-result-prefixes="#all">` +
		decls + `<xsl:template match="/">` + content + `</xsl:template></xsl:stylesheet>`
}

// transformInDir compiles s.xsl in dir, which may refer to other files there,
// and serializes the primary result.
func transformInDir(dir string) (string, error) {
	ss, err := CompileFile(filepath.Join(dir, "s.xsl"))
	if err != nil {
		return "", err
	}
	doc, err := goxml.Parse(strings.NewReader("<x/>"))
	if err != nil {
		return "", err
	}
	res, err := Transform(ss, doc)
	if err != nil {
		return "", err
	}
	out, err := res.Serialize()
	return string(out), err
}

// saxonInDir returns the bytes that Saxon writes for the stylesheet s.xsl.
func saxonInDir(t *testing.T, jar, dir string) (string, error) {
	t.Helper()
	writeFile(t, dir, "s.xml", "<x/>")
	out := filepath.Join(dir, "out")
	os.Remove(out)
	if msg, err := exec.Command("java", "-cp", jar, "net.sf.saxon.Transform", "-s:"+filepath.Join(dir, "s.xml"), "-xsl:"+filepath.Join(dir, "s.xsl"), "-o:"+out).CombinedOutput(); err != nil {
		return string(msg), err
	}
	data, err := os.ReadFile(out)
	return string(data), err
}

// outputFiles are modules and documents for the tests.
var outputFiles = map[string]string{
	"params.xml":    `<serialization-parameters xmlns="http://www.w3.org/2010/xslt-xquery-serialization"><omit-xml-declaration value="yes"/><doctype-system value="p.dtd"/></serialization-parameters>`,
	"map.xml":       `<o:serialization-parameters xmlns:o="http://www.w3.org/2010/xslt-xquery-serialization"><o:use-character-maps><o:character-map character="$" map-string="€"/></o:use-character-maps></o:serialization-parameters>`,
	"importdoc.xsl": `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform"><xsl:output parameter-document="params.xml"/></xsl:stylesheet>`,
	"import.xsl": `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
		<xsl:output method="text" cdata-section-elements="a"/><xsl:character-map name="m"><xsl:output-character character="$" string="imported"/></xsl:character-map></xsl:stylesheet>`,
}

// The results of all parameters. With SAXON_JAR set, Saxon must write the same
// bytes, except for the values in saxon.
func TestOutput(t *testing.T) {
	const noDecl = `<xsl:output omit-xml-declaration="yes"/>`
	const decl = `<?xml version="1.0" encoding="UTF-8"?>`
	const saxonDoctype = "\n<!DOCTYPE a\n  SYSTEM \"p.dtd\">\n<a/>"
	for _, tc := range []struct{ name, decls, content, want, saxon string }{
		{"default", ``, `<a><b/></a>`, decl + `<a><b/></a>`, ""},
		{"standalone", `<xsl:output standalone="yes"/>`, `<a/>`, `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><a/>`, ""},
		{"encoding", `<xsl:output encoding="iso-8859-1" omit-xml-declaration="yes"/>`, `<a b="ä">ö€</a>`, "<a b=\"\xE4\">\xF6&#x20AC;</a>", "<a b=\"\xE4\">\xF6&#x20ac;</a>"},
		{"utf-16", `<xsl:output encoding="UTF-16" omit-xml-declaration="yes"/>`, `<a/>`, "\xFE\xFF\x00<\x00a\x00/\x00>", ""},
		{"byte order mark", `<xsl:output byte-order-mark="yes" omit-xml-declaration="yes"/>`, `<a/>`, "\uFEFF<a/>", ""},
		{"doctype", `<xsl:output doctype-public="p" doctype-system="s"/>`, `<a/>`, decl + "\n<!DOCTYPE a PUBLIC \"p\" \"s\">\n<a/>", decl + "\n<!DOCTYPE a\n  PUBLIC \"p\" \"s\">\n<a/>"},
		{"indent", `<xsl:output indent="yes"/>`, `<a><b/><c>m<d/></c></a>`, decl + "\n<a>\n  <b/>\n  <c>m<d/></c>\n</a>\n", decl + "\n<a>\n   <b/>\n   <c>m<d/>\n   </c>\n</a>\n"},
		{"long attributes", `<xsl:output indent="yes" omit-xml-declaration="yes"/>`,
			`<a first="0123456789012345678901234567890123456789" second="0123456789012345678901234567890123456789"/>`,
			`<a first="0123456789012345678901234567890123456789" second="0123456789012345678901234567890123456789"/>` + "\n",
			`<a first="0123456789012345678901234567890123456789"` + "\n" + `   second="0123456789012345678901234567890123456789"/>` + "\n"},
		{"suppress indentation", `<xsl:output indent="yes" suppress-indentation="b" omit-xml-declaration="yes"/>`, `<a><b><c/></b></a>`,
			"<a>\n  <b><c/></b>\n</a>\n", "<a>\n   <b><c/></b>\n</a>\n"},
		{"cdata", `<xsl:output cdata-section-elements="a f:b" omit-xml-declaration="yes"/><xsl:output cdata-section-elements="c"/>`,
			`<o><a>&lt;</a><f:b>&lt;</f:b><b>&lt;</b><c>&lt;</c></o>`,
			`<o><a><![CDATA[<]]></a><f:b xmlns:f="urn:f"><![CDATA[<]]></f:b><b>&lt;</b><c><![CDATA[<]]></c></o>`, ""},
		{"normalization form", `<xsl:output normalization-form="NFC" omit-xml-declaration="yes"/>`, `<a>a&#x308;</a>`, `<a>ä</a>`, ""},

		{"character map", `<xsl:output use-character-maps="m f:n" omit-xml-declaration="yes"/>
			<xsl:character-map name="m"><xsl:output-character character="$" string="&lt;m>"/><xsl:output-character character="%" string="m"/></xsl:character-map>
			<xsl:character-map name="f:n" use-character-maps="o"><xsl:output-character character="%" string="n"/></xsl:character-map>
			<xsl:character-map name="o"><xsl:output-character character="%" string="o"/><xsl:output-character character="§" string=""/></xsl:character-map>`,
			`<a b="$">$%§</a>`, `<a b="<m>"><m>n</a>`, ""},
		{"imported character map", `<xsl:import href="import.xsl"/><xsl:output method="xml" use-character-maps="m" omit-xml-declaration="yes"/>`,
			`<a>$&lt;</a>`, `<a><![CDATA[$<]]></a>`, ""},
		{"overridden character map", `<xsl:import href="import.xsl"/><xsl:output use-character-maps="m"/><xsl:character-map name="m"><xsl:output-character character="$" string="own"/></xsl:character-map>`,
			`<a>$</a>`, `own`, ""},

		{"parameter document", `<xsl:output parameter-document="params.xml"/>`, `<a/>`, "<!DOCTYPE a SYSTEM \"p.dtd\">\n<a/>", saxonDoctype},
		{"parameter document and attribute", `<xsl:output parameter-document="params.xml" doctype-system="own"/>`, `<a/>`, "<!DOCTYPE a SYSTEM \"p.dtd\">\n<a/>", saxonDoctype},
		{"missing parameter document", `<xsl:output parameter-document="none.xml" omit-xml-declaration="yes"/>`, `<a/>`, "<a/>", "-"},
		{"parameter document of a lower precedence", `<xsl:import href="importdoc.xsl"/><xsl:output doctype-system="own"/>`, `<a>$</a>`, "<!DOCTYPE a SYSTEM \"own\">\n<a>$</a>", "\n<!DOCTYPE a\n  SYSTEM \"p.dtd\">\n<a>$</a>"},
		{"result-document overrides the parameter document", `<xsl:output parameter-document="params.xml"/>`, `<xsl:result-document doctype-system="own"><a/></xsl:result-document>`,
			"<!DOCTYPE a SYSTEM \"own\">\n<a/>", "-"},
		{"character map in a parameter document", `<xsl:output omit-xml-declaration="yes"/>`, `<xsl:result-document parameter-document="map.xml"><a>$</a></xsl:result-document>`, "<a>€</a>", ""},

		{"html by default", ``, `<html><body><br/><p>1</p></body></html>`, "<!DOCTYPE html>\n<html>\n  <body><br><p>1</p></body>\n</html>", "-"},
		{"html with indent", `<xsl:output method="html" indent="yes"/>`, `<p>1</p>`, "<p>1</p>\n", "<p>1</p>"},
		{"html", `<xsl:output method="html" indent="no"/>`, `<html><head/><body><br/><i/></body></html>`,
			`<!DOCTYPE html><html><head><meta http-equiv="Content-Type" content="text/html; charset=UTF-8"></head><body><br><i></i></body></html>`,
			`<!DOCTYPE HTML><html><head><meta http-equiv="Content-Type" content="text/html; charset=UTF-8"></head><body><br><i></i></body></html>`},
		{"text before html", ``, `text<html/>`, decl + `text<html/>`, ""},
		{"html not first", ``, `<a><html/></a>`, decl + `<a><html/></a>`, ""},
		{"xhtml by default", `<xsl:output indent="no" omit-xml-declaration="yes"/>`, `<html xmlns="http://www.w3.org/1999/xhtml"><br/><p/></html>`,
			"<!DOCTYPE html>\n" + `<html xmlns="http://www.w3.org/1999/xhtml"><br /><p></p></html>`, "-"},

		{"json", `<xsl:output method="json"/>`, `<xsl:map><xsl:map-entry key="'a'" select="[1, true(), ()]"/></xsl:map>`, `{"a":[1,true,null]}`, ""},
		{"json indent", `<xsl:output method="json" indent="yes"/>`, `<xsl:sequence select="[1]"/>`, "[\n  1\n]", "-"},
		{"json null", `<xsl:output method="json"/>`, ``, `null`, ""},
		{"adaptive", `<xsl:output method="adaptive"/>`, `<xsl:sequence select="1, 'a', true()"/><b/>`, "1\n\"a\"\ntrue()\n" + decl + "<b/>", ""},
		{"item separator", `<xsl:output item-separator="|" omit-xml-declaration="yes"/>`, `<a/><xsl:sequence select="1, 2"/><b/>`, `<a/>|1|2|<b/>`, ""},
		{"no item separator", `<xsl:output item-separator="#absent" omit-xml-declaration="yes"/>`, `<a/><xsl:sequence select="1, 2"/>`, `<a/>1 2`, ""},
		{"build-tree", `<xsl:output method="text" build-tree="no" item-separator=","/>`, `<xsl:sequence select="1 to 3"/>`, `1,2,3`, ""},

		// Without href, xsl:result-document creates the primary result.
		{"primary with attributes", noDecl, `<xsl:result-document method="text"><a>&lt;</a></xsl:result-document>`, `<`, ""},
		{"primary with json", noDecl, `<xsl:result-document method="json"><xsl:sequence select="map{'a': 1}"/></xsl:result-document>`, `{"a":1}`, ""},
		{"primary with character map", noDecl + `<xsl:character-map name="m"><xsl:output-character character="a" string="b"/></xsl:character-map>`,
			`<xsl:result-document use-character-maps="m"><a>a</a></xsl:result-document>`, `<a>b</a>`, ""},
		{"primary with output-version", noDecl, `<xsl:result-document output-version="1.1" omit-xml-declaration="no"><a/></xsl:result-document>`, `<?xml version="1.1" encoding="UTF-8"?><a/>`, ""},
		{"primary with parameter document", ``, `<xsl:result-document parameter-document="params.xml"><a/></xsl:result-document>`, "<!DOCTYPE a SYSTEM \"p.dtd\">\n<a/>", saxonDoctype},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range outputFiles {
				writeFile(t, dir, name, content)
			}
			writeFile(t, dir, "s.xsl", outputStylesheet(tc.decls, tc.content))
			got, err := transformInDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			jar := os.Getenv("SAXON_JAR")
			if jar == "" || tc.saxon == "-" {
				return
			}
			want := tc.want
			if tc.saxon != "" {
				want = tc.saxon
			}
			if got, err := saxonInDir(t, jar, dir); err != nil || got != want {
				t.Errorf("Saxon: got %q (%v), want %q", got, err, want)
			}
		})
	}
}

func TestOutputErrors(t *testing.T) {
	const charMap = `<xsl:character-map name="m"><xsl:output-character character="a" string="b"/></xsl:character-map>`
	for _, tc := range []struct{ name, decls, content, code, saxon string }{
		{"conflict", `<xsl:output indent="yes"/><xsl:output indent="no"/>`, `<a/>`, "XTSE1560", ""},
		{"method", `<xsl:output method="pdf"/>`, `<a/>`, "XTSE1570", ""},
		{"boolean", `<xsl:output indent="maybe"/>`, `<a/>`, "XTSE0020", ""},
		{"prefix", `<xsl:output cdata-section-elements="x:a"/>`, `<a/>`, "XTSE0280", "XTSE0020"},
		{"two character maps", charMap + charMap, `<a/>`, "XTSE1580", ""},
		{"no character map", `<xsl:output use-character-maps="m"/>`, `<a/>`, "XTSE1590", ""},
		{"no character map in a map", `<xsl:character-map name="n" use-character-maps="m"/>`, `<a/>`, "XTSE1590", ""},
		{"circular character maps", `<xsl:character-map name="n" use-character-maps="m"/><xsl:character-map name="m" use-character-maps="n"/>`, `<a/>`, "XTSE1600", ""},
		{"no single character", `<xsl:character-map name="m"><xsl:output-character character="ab" string=""/></xsl:character-map>`, `<a/>`, "XTSE0020", ""},

		{"template in the XSLT namespace", `<xsl:template name="xsl:t"/>`, `<a/>`, "XTSE0080", ""},

		{"format", ``, `<xsl:result-document format="x"><a/></xsl:result-document>`, "XTDE1460", ""},
		{"variable", ``, `<xsl:variable name="v"><xsl:result-document href="r"/></xsl:variable><xsl:copy-of select="$v"/>`, "XTDE1480", ""},
		{"function", `<xsl:function name="f:f"><xsl:result-document href="r"/></xsl:function>`, `<a><xsl:sequence select="f:f()"/></a>`, "XTDE1480", ""},
		{"same URI", ``, `<xsl:result-document href="r"/><xsl:result-document href="r"/>`, "XTDE1490", ""},
		{"nested same URI", ``, `<xsl:result-document href="r"><xsl:result-document href="r"/></xsl:result-document>`, "XTDE1490", ""},
		{"primary with content", ``, `<a/><xsl:result-document><a/></xsl:result-document>`, "XTDE1490", ""},

		{"parameter document", `<xsl:output parameter-document="s.xsl"/>`, `<a/>`, "SEPM0017", "-"},
		{"standalone text", `<xsl:output standalone="yes"/>`, `text`, "SEPM0004", ""},
		{"declaration required", `<xsl:output standalone="yes" omit-xml-declaration="yes"/>`, `<a/>`, "SEPM0009", ""},
		{"version", `<xsl:output version="7"/>`, `<a/>`, "SESU0013", "-"},
		{"encoding", `<xsl:output encoding="x-unknown"/>`, `<a/>`, "SESU0007", "-"},
		{"character in a name", `<xsl:output encoding="us-ascii"/>`, `<ä/>`, "SERE0008", ""},
		{"json sequence", `<xsl:output method="json"/>`, `<xsl:sequence select="1, 2"/>`, "SERE0023", ""},
		{"map in xml", `<xsl:output method="xml" build-tree="no"/>`, `<xsl:sequence select="map{}"/>`, "SENR0001", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, dir, "s.xsl", outputStylesheet(tc.decls, tc.content))
			got, err := transformInDir(dir)
			if err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Errorf("got %q (%v), want %s", got, err, tc.code)
			}
			jar := os.Getenv("SAXON_JAR")
			if jar == "" || tc.saxon == "-" {
				return
			}
			want := tc.code
			if tc.saxon != "" {
				want = tc.saxon
			}
			if got, err := saxonInDir(t, jar, dir); err == nil || !strings.Contains(got, want) {
				t.Errorf("Saxon: got %q (%v), want %s", got, err, want)
			}
		})
	}
}

// A failed xsl:result-document in xsl:try leaves no document behind.
func TestResultDocumentTry(t *testing.T) {
	res, err := transformDocs(outputStylesheet(``, `<a><xsl:try><xsl:result-document href="r"><xsl:sequence select="error()"/></xsl:result-document><xsl:catch/></xsl:try>
		<xsl:result-document href="r"><b/></xsl:result-document></a>`), `<x/>`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := res.SerializeSecondary("r")
	if want := `<?xml version="1.0" encoding="UTF-8"?><b/>`; err != nil || string(got) != want {
		t.Errorf("got %q (%v), want %q", got, err, want)
	}
	if _, err := res.SerializeSecondary("unknown"); err == nil {
		t.Error("unknown document: no error")
	}
}

// The items of a result that is not a tree keep their types. Document has the
// tree as far as there is one.
func TestResultItems(t *testing.T) {
	res, err := transformDocs(outputStylesheet(`<xsl:output build-tree="no"/>`,
		`<xsl:sequence select="1, 2"/><xsl:result-document href="r" method="json"><xsl:sequence select="map{'a': 1}"/></xsl:result-document>`+
			`<xsl:result-document href="tree" build-tree="yes"><a/></xsl:result-document>`), `<x/>`)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 2 || res.Document.Stringvalue() != "1 2" {
		t.Errorf("primary: got items %v and %q", res.Items, res.Document.Stringvalue())
	}
	if got, err := res.SerializeSecondary("r"); err != nil || string(got) != `{"a":1}` {
		t.Errorf("json: got %q (%v)", got, err)
	}
	if doc := res.SecondaryDocuments["r"]; doc == nil || len(doc.Children()) != 0 {
		t.Errorf("json: got document %v", doc)
	}
	if items, ok := res.SecondaryItems["tree"]; ok || res.SecondaryDocuments["tree"] == nil {
		t.Errorf("tree: got items %v", items)
	}
}

func TestInitialTemplateOtherPrefix(t *testing.T) {
	doc, err := goxml.Parse(strings.NewReader(`<t:stylesheet version="3.0" xmlns:t="http://www.w3.org/1999/XSL/Transform">
		<t:template name="t:initial-template"><a/></t:template></t:stylesheet>`))
	if err != nil {
		t.Fatal(err)
	}
	ss, err := Compile(doc)
	if err != nil {
		t.Fatal(err)
	}
	res, err := TransformWithOptions(ss, &goxml.XMLDocument{}, TransformOptions{InitialTemplate: "xsl:initial-template"})
	if err != nil {
		t.Fatal(err)
	}
	if got := SerializeResult(res.Document); got != "<a />" {
		t.Errorf("got %s", got)
	}
}

// Programs can change Stylesheet.Output before the transformation.
func TestStylesheetOutput(t *testing.T) {
	doc, err := goxml.Parse(strings.NewReader(outputStylesheet(``, `<html><br/></html>`)))
	if err != nil {
		t.Fatal(err)
	}
	ss, err := Compile(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		output OutputProperties
		want   string
	}{
		{ss.Output, "<!DOCTYPE html>\n<html><br></html>"},
		{OutputProperties{Method: "xml", Indent: true}, "<!DOCTYPE html>\n<html><br></html>\n"}, // xml is not a change
		{OutputProperties{Method: "xhtml", OmitXMLDeclaration: true}, "<html><br/></html>"},
		{OutputProperties{Method: "text"}, ""},
	} {
		ss.Output = tc.output
		res, err := Transform(ss, &goxml.XMLDocument{})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := res.Serialize(); err != nil || string(got) != tc.want {
			t.Errorf("%+v: got %q (%v), want %q", tc.output, got, err, tc.want)
		}
	}
}
