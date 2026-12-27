package goxslt

import (
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

// TestSerializeCompactMatchesToXML ensures that the compact mode of
// SerializeResult produces the same bytes as goxml's ToXML.
func TestSerializeCompactMatchesToXML(t *testing.T) {
	testdata := []string{
		`<data><name>AO "Banana" &amp; Co &lt;3</name></data>`,
		`<root xmlns:ns="http://example.com/ns"><ns:item id="1" ns:type="a">x</ns:item><item /></root>`,
		`<a><!--a comment--><?target some data?><b>text</b> tail </a>`,
		`<a xmlns="http://example.com/default"><b attr="&quot;quoted&quot;" /></a>`,
		`<a>
	<b>keep whitespace</b>
</a>`,
	}
	for _, td := range testdata {
		doc, err := goxml.Parse(strings.NewReader(td))
		if err != nil {
			t.Fatal(err)
		}
		want := doc.ToXML()
		if got := SerializeResult(doc); got != want {
			t.Errorf("SerializeResult(%s):\n  got  %s\n  want %s", td, got, want)
		}
	}
}

// TestSerializeEscapingConsistent ensures that the compact and the indented
// output use the same escaping policy: quotes stay literal in text nodes and
// are escaped in attribute values (issue goxml#3).
func TestSerializeEscapingConsistent(t *testing.T) {
	input := `<data attr="AO &quot;Banana&quot;"><name>AO "Banana" &amp; 1 &lt; 2</name></data>`
	doc, err := goxml.Parse(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	compact := SerializeResult(doc)
	indented := SerializeIndent(doc, "  ")
	for mode, got := range map[string]string{"compact": compact, "indent": indented} {
		if !strings.Contains(got, `<name>AO "Banana" &amp; 1 &lt; 2</name>`) {
			t.Errorf("%s: unexpected text escaping in %s", mode, got)
		}
		if !strings.Contains(got, `attr="AO &quot;Banana&quot;"`) {
			t.Errorf("%s: unexpected attribute escaping in %s", mode, got)
		}
	}
}

func TestSerializeText(t *testing.T) {
	doc, err := goxml.Parse(strings.NewReader(`<x>a&lt;b &amp; "c"<!-- no --><?no no?><y z="no"> &gt;</y></x>`))
	if err != nil {
		t.Fatal(err)
	}
	const want = `a<b & "c" >`
	for _, output := range []OutputProperties{{Method: "text"}, {Method: "text", Indent: true}} {
		if got := SerializeWithOutput(doc, output); got != want {
			t.Errorf("%+v: got %q, want %q", output, got, want)
		}
	}
}

func TestSerializeWithOutput(t *testing.T) {
	doc, err := goxml.Parse(strings.NewReader(`<a><b x="1"/><c>ä</c></a>`))
	if err != nil {
		t.Fatal(err)
	}
	const decl = `<?xml version="1.0" encoding="UTF-8"?>`
	for _, tc := range []struct {
		output OutputProperties
		want   string
	}{
		{OutputProperties{}, decl + `<a><b x="1"/><c>ä</c></a>`},
		{OutputProperties{OmitXMLDeclaration: true}, `<a><b x="1"/><c>ä</c></a>`},
		{OutputProperties{Method: "xml", Indent: true}, decl + "\n<a>\n  <b x=\"1\"/>\n  <c>ä</c>\n</a>\n"},
		{OutputProperties{Method: "html"}, `<a><b x="1"></b><c>ä</c></a>`},
		// Errors: the result is XML.
		{OutputProperties{Method: "pdf"}, decl + `<a><b x="1"/><c>ä</c></a>`},
		{OutputProperties{Version: "7", OmitXMLDeclaration: true}, `<a><b x="1"/><c>ä</c></a>`},
	} {
		if got := SerializeWithOutput(doc, tc.output); got != tc.want {
			t.Errorf("%+v: got %q, want %q", tc.output, got, tc.want)
		}
	}
	if _, err := Serialize(doc, OutputProperties{Method: "pdf"}); err == nil {
		t.Error("Serialize with an unknown method: no error")
	}

	// The string is always UTF-8, Serialize uses the encoding.
	res, err := transformDocs(outputStylesheet(`<xsl:output encoding="iso-8859-1" omit-xml-declaration="yes"/>`, `<a>ä€</a>`), `<x/>`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := SerializeWithOutput(res.Document, res.Output), "<a>ä€</a>"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	got, err := Serialize(res.Document, res.Output)
	if want := "<a>\xE4&#x20AC;</a>"; err != nil || string(got) != want {
		t.Errorf("got %q (%v), want %q", got, err, want)
	}
}
