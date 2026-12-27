package goxslt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

const xslHead = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:p="urn:p">`

// transformFiles writes files to a directory and applies main.xsl to input.
// $DIR in the contents stands for the directory.
func transformFiles(t *testing.T, files map[string]string, input string) string {
	t.Helper()
	got, err := transformFilesError(t, files, input)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// transformFilesError is like transformFiles for tests that expect an error.
func transformFilesError(t *testing.T, files map[string]string, input string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.ReplaceAll(content, "$DIR", filepath.ToSlash(dir))), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ss, err := CompileFile(filepath.Join(dir, "main.xsl"))
	if err != nil {
		return "", err
	}
	doc, err := goxml.Parse(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Transform(ss, doc)
	if err != nil {
		return "", err
	}
	return SerializeResult(res.Document), nil
}

// TestNestedImportPrecedence checks that a stylesheet has a higher precedence
// than the one it imports if that has imports of its own.
func TestNestedImportPrecedence(t *testing.T) {
	template := func(result, priority string) string {
		return `<xsl:template match="x" priority="` + priority + `">` + result + `</xsl:template></xsl:stylesheet>`
	}
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:import href="b.xsl"/>` + template("main", "1"),
		"b.xsl":    xslHead + `<xsl:import href="c.xsl"/>` + template("b", "5"),
		"c.xsl":    xslHead + template("c", "9"),
	}, `<x/>`)
	if got != "main" {
		t.Errorf("got %q, want the template of the importing stylesheet", got)
	}
}

// xsl:apply-imports considers only the modules that the module of the current
// rule imports; xsl:next-match considers all rules of lower rank.
func TestApplyImports(t *testing.T) {
	const end = `</xsl:stylesheet>`
	files := map[string]string{
		"main.xsl": xslHead + `<xsl:import href="b.xsl"/><xsl:import href="a.xsl"/><xsl:include href="inc.xsl"/>
			<xsl:template match="/doc"><out><xsl:apply-templates/></out></xsl:template>
			<xsl:template match="x" priority="2">main(<xsl:apply-imports/>)</xsl:template>
			<xsl:template match="*">wrong</xsl:template>` + end,
		"inc.xsl": xslHead + `<xsl:template match="z" priority="3">inc(<xsl:apply-imports/>)</xsl:template>
			<xsl:template match="w">1<xsl:next-match/></xsl:template>
			<xsl:template match="w">2<xsl:next-match/></xsl:template>` + end,
		"a.xsl": xslHead + `<xsl:import href="a1.xsl"/>
			<xsl:template match="x" priority="5">a(<xsl:apply-imports/>)</xsl:template>` + end,
		"a1.xsl": xslHead + `<xsl:template match="x[@none]">wrong</xsl:template>` + end,
		"b.xsl":  xslHead + `<xsl:template match="x|z">b(<xsl:apply-imports/>)</xsl:template>` + end,
	}
	// b.xsl has a lower precedence than a.xsl, but a.xsl does not import it.
	got := transformFiles(t, files, `<doc><x>X</x><z>Z</z><w>W</w></doc>`)
	if want := "<out xmlns:p=\"urn:p\">main(a(X))inc(b(Z))21wrong</out>"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestOverriddenGlobalParam(t *testing.T) {
	got := transformFiles(t, map[string]string{
		"main.xsl": xslHead + `<xsl:import href="a.xsl"/><xsl:param name="p" select="'main'"/>
			<xsl:template match="/"><out><xsl:value-of select="$p"/></out></xsl:template></xsl:stylesheet>`,
		"a.xsl": xslHead + `<xsl:param name="p" required="yes"/></xsl:stylesheet>`,
	}, `<x/>`)
	if want := "<out xmlns:p=\"urn:p\">main</out>"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
