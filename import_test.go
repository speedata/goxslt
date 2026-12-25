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
		t.Fatal(err)
	}
	doc, err := goxml.Parse(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Transform(ss, doc)
	if err != nil {
		t.Fatal(err)
	}
	return SerializeResult(res.Document)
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
