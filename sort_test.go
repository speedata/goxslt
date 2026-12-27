package goxslt

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speedata/goxml"
)

const (
	sortHead   = `<xsl:stylesheet version="3.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:f="urn:f" exclude-result-prefixes="#all">`
	sortSource = `<doc><i name="c" n="10"/><i name="a" n="9"/><i name="b" n="10"/></doc>`
)

func sortStylesheet(decls, body string) string {
	return sortHead + decls + `<xsl:template match="/"><out>` + body + `</out></xsl:template></xsl:stylesheet>`
}

// The content of xsl:sort is the sort key value (XSLT 3.0 §13.1). The results
// are the same with Saxon 12.9.
func TestSortContent(t *testing.T) {
	// names sorts the elements with xsl:for-each and writes their names.
	names := func(sorts string) string {
		return `<xsl:for-each select="doc/i">` + sorts + `<xsl:value-of select="@name"/></xsl:for-each>`
	}
	const byName = `<xsl:sort><xsl:value-of select="@name"/></xsl:sort>`
	for _, tc := range []struct{ name, decls, body, want string }{
		{"for-each", "", names(byName), "abc"},
		{"descending", "", names(`<xsl:sort order="descending"><xsl:value-of select="@name"/></xsl:sort>`), "cba"},
		{"apply-templates", `<xsl:template match="i"><xsl:value-of select="@name, position(), last(), ''"/></xsl:template>`,
			`<xsl:apply-templates select="doc/i">` + byName + `</xsl:apply-templates>`, "a 1 3 b 2 3 c 3 3 "},
		{"perform-sort select", "", `<xsl:perform-sort select="1 to 4"><xsl:sort><xsl:sequence select=". mod 2, ()"/></xsl:sort></xsl:perform-sort>`, "2 4 1 3"},
		{"perform-sort content", "", `<xsl:perform-sort><xsl:sort><xsl:sequence select="-."/></xsl:sort><xsl:sequence select="9, 10, 1"/></xsl:perform-sort>`, "10 9 1"},
		{"for-each-group", "", `<xsl:for-each-group select="1, 1, 1, 2, 2, 3" group-by="."><xsl:sort><xsl:sequence select="count(current-group())"/></xsl:sort><xsl:value-of select="current-grouping-key()"/></xsl:for-each-group>`, "321"},
		{"for-each-group grouping key", "", `<xsl:for-each-group select="1" group-by="1 to 3"><xsl:sort><xsl:sequence select="-current-grouping-key()"/></xsl:sort><xsl:value-of select="current-grouping-key()"/></xsl:for-each-group>`, "321"},
		{"for-each-group position", "", `<xsl:for-each-group select="1 to 6" group-by=". mod 3"><xsl:sort><xsl:sequence select="last() - position()"/></xsl:sort><xsl:value-of select="current-grouping-key()"/></xsl:for-each-group>`, "021"},

		{"position and last", "", names(`<xsl:sort><xsl:sequence select="last() - position()"/></xsl:sort>`), "bac"},
		{"position after a nested loop", "", names(`<xsl:sort><xsl:variable name="v" as="item()*"><xsl:for-each select="1 to 5"><xsl:sequence select="position()"/></xsl:for-each></xsl:variable><xsl:sequence select="last() - position() + 0 * count($v)"/></xsl:sort>`), "bac"},
		{"position in the second key", "", names(`<xsl:sort select="@n"/><xsl:sort><xsl:sequence select="-position()"/></xsl:sort>`), "bca"},
		{"current", "", names(`<xsl:sort><xsl:sequence select="count(/doc/i[@name lt current()/@name])"/></xsl:sort>`), "abc"},

		{"text", "", names(`<xsl:sort><xsl:value-of select="@n"/></xsl:sort>`), "cba"},
		{"number", "", names(`<xsl:sort><xsl:sequence select="number(@n)"/></xsl:sort>`), "acb"},
		{"data-type", "", names(`<xsl:sort data-type="number"><xsl:value-of select="@n"/></xsl:sort>`), "acb"},
		{"element", "", names(`<xsl:sort><x><xsl:value-of select="@name"/></x></xsl:sort>`), "abc"},
		{"no value first", "", names(`<xsl:sort><xsl:if test="@name = 'c'">x</xsl:if></xsl:sort>`), "abc"},
		{"text value template", "", names(`<xsl:sort expand-text="yes">{@name}</xsl:sort>`), "abc"},
		{"inherited text value template", "", `<xsl:for-each select="doc/i" expand-text="yes"><xsl:sort>{@name}</xsl:sort>{@name}</xsl:for-each>`, "abc"},
		{"comment only", "", `<xsl:for-each select="3, 1, 2"><xsl:sort> <!-- . --> </xsl:sort><xsl:value-of select="."/></xsl:for-each>`, "123"},
		{"select and comment", "", names(`<xsl:sort select="@name"> <!-- . --> </xsl:sort>`), "abc"},

		{"variables", "", `<xsl:variable name="v" select="'keep'"/>` + names(`<xsl:sort><xsl:variable name="v" select="@name"/><xsl:value-of select="$v"/></xsl:sort>`) + `<xsl:value-of select="$v"/>`, "abckeep"},
		{"templates", `<xsl:template match="i" mode="k"><xsl:sequence select="string(@name)"/></xsl:template>`,
			names(`<xsl:sort><xsl:apply-templates select="." mode="k"/></xsl:sort>`), "abc"},
		{"nested sort", "", names(`<xsl:sort><xsl:for-each select="../i[@n = current()/@n]"><xsl:sort><xsl:value-of select="@name"/></xsl:sort><xsl:if test="position() = 1"><xsl:value-of select="@name"/></xsl:if></xsl:for-each></xsl:sort>`), "acb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			style := sortStylesheet(tc.decls, tc.body)
			want := "<out>" + tc.want + "</out>"
			if jar := os.Getenv("SAXON_JAR"); jar != "" {
				checkSaxon(t, jar, style, sortSource, want)
			}
			if result := runXSLT(t, sortSource, style); !strings.Contains(result, want) {
				t.Errorf("missing %s in %s", want, result)
			}
		})
	}
}

// checkSaxon checks that the output of Saxon contains want.
func checkSaxon(t *testing.T, jar, style, source, want string) {
	t.Helper()
	if out := runSaxon(t, jar, style, source); !strings.Contains(out, want) {
		t.Errorf("Saxon: want %s, got %s", want, out)
	}
}

// runSaxon returns the output of Saxon.
func runSaxon(t *testing.T, jar, style, source string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "s.xsl", style)
	writeFile(t, dir, "s.xml", source)
	out, err := exec.Command("java", "-cp", jar, "net.sf.saxon.Transform", "-s:"+filepath.Join(dir, "s.xml"), "-xsl:"+filepath.Join(dir, "s.xsl")).CombinedOutput()
	if err != nil {
		t.Errorf("Saxon: %s (%v)", out, err)
	}
	return string(out)
}

func TestSortSelectAndContent(t *testing.T) {
	for _, sort := range []string{
		`<xsl:sort select=".">twelve</xsl:sort>`,
		`<xsl:sort select="."><xsl:sequence select="1"/></xsl:sort>`,
	} {
		for _, body := range []string{
			`<xsl:for-each select="1 to 2">` + sort + `</xsl:for-each>`,
			`<xsl:apply-templates select="1 to 2">` + sort + `</xsl:apply-templates>`,
			`<xsl:for-each-group select="1 to 2" group-by=".">` + sort + `</xsl:for-each-group>`,
			`<xsl:perform-sort select="1 to 2">` + sort + `</xsl:perform-sort>`,
		} {
			doc, err := goxml.Parse(strings.NewReader(sortStylesheet("", body)))
			if err != nil {
				t.Fatal(err)
			}
			if _, err = Compile(doc); err == nil || !strings.Contains(err.Error(), "XTSE1015") {
				t.Errorf("%s: got %v, want XTSE1015", body, err)
			}
		}
	}
}
