package goxslt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

const xslDecl = `xmlns:xsl="http://www.w3.org/1999/XSL/Transform"`

func TestSimplifiedStylesheet(t *testing.T) {
	for _, tc := range []struct{ name, xslt, want string }{
		{"content", `<!-- c --><out xsl:version="3.0" a="{r/@n}" ` + xslDecl + `><xsl:value-of select="r/i"/></out>`, `<out a="1">x</out>`},
		{"default namespace", `<out xsl:version="3.0" xmlns="urn:o" ` + xslDecl + `><xsl:value-of select="r/i"/></out>`, `<out xmlns="urn:o">x</out>`},
		{"other prefix", `<out t:version="3.0" xmlns:t="http://www.w3.org/1999/XSL/Transform"><t:value-of select="r/i"/></out>`, `<out>x</out>`},
		{"exclude-result-prefixes", `<out xsl:version="3.0" xmlns:x="urn:x" xsl:exclude-result-prefixes="x" ` + xslDecl + `/>`, `<out />`},
		{"expand-text", `<out xsl:version="3.0" xsl:expand-text="yes" ` + xslDecl + `>{r/i}</out>`, `<out>x</out>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := transformWith(tc.xslt, `<r n="1"><i>x</i></r>`)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(strings.TrimSpace(got), tc.want) {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestSimplifiedStylesheetErrors(t *testing.T) {
	for _, tc := range []struct{ name, xslt, want string }{
		{"no version", `<out version="3.0" ` + xslDecl + `/>`, "XTSE0150"},
		{"wrong namespace", `<xsl:stylesheet version="3.0" xmlns:xsl="urn:wrong"/>`, "XTSE0150"},
		{"invalid version", `<out xsl:version="new" ` + xslDecl + `/>`, "XTSE0110"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := transformWith(tc.xslt, `<r/>`)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got error %v, want %s", err, tc.want)
			}
		})
	}
}

// A simplified stylesheet can be included, and xsl:use-when can exclude its
// element. The stylesheet document of the caller is not changed.
func TestSimplifiedStylesheetModule(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"main.xsl":  `<xsl:stylesheet version="3.0" ` + xslDecl + `><xsl:variable name="v" select="7"/><xsl:include href="part.xsl"/></xsl:stylesheet>`,
		"part.xsl":  `<out xsl:version="3.0" ` + xslDecl + `><xsl:value-of select="$v"/></out>`,
		"none.xsl":  `<out xsl:version="3.0" xsl:use-when="false()" ` + xslDecl + `/>`,
		"self.xsl":  `<out xsl:version="3.0" ` + xslDecl + `><xsl:value-of select="document('')/*/name()"/></out>`,
		"wrong.xsl": `<xsl:stylesheet version="3.0" ` + xslDecl + `><xsl:import href="data.xml"/></xsl:stylesheet>`,
		"data.xml":  `<data/>`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for file, want := range map[string]string{"main.xsl": "<out>7</out>", "none.xsl": "", "self.xsl": "<out>out</out>"} {
		ss, err := CompileFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		src, err := goxml.Parse(strings.NewReader(`<r/>`))
		if err != nil {
			t.Fatal(err)
		}
		result, err := Transform(ss, src)
		if err != nil {
			t.Fatal(err)
		}
		if got := result.Document.ToXML(); got != want {
			t.Errorf("%s: got %s, want %s", file, got, want)
		}
	}
	if _, err := CompileFile(filepath.Join(dir, "wrong.xsl")); err == nil || !strings.Contains(err.Error(), "XTSE0150") {
		t.Errorf("got error %v, want XTSE0150", err)
	}
}
