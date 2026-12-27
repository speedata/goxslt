package goxslt

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"testing"
	"unicode"

	"github.com/speedata/goxml"
)

// Dependencies of W3C test sets and test cases.
//
// The catalog declares, per test set and per test case, what a processor must
// (or, with satisfied="false", must not) support for the test to apply. Tests
// whose dependencies goxslt does not meet are reported as N/A by the survey,
// so that the pass rate is measured against what goxslt can pass at all.

type w3cDependencies struct {
	Items []w3cDependency `xml:",any"`
}

type w3cDependency struct {
	XMLName   xml.Name
	Value     string `xml:"value,attr"`
	Satisfied string `xml:"satisfied,attr"`
}

// w3cFeatures records which optional features of the catalog's <feature>
// dependency goxslt supports. A feature missing from the map is treated as
// unknown: tests depending on it are run. Where fn:system-property reports
// the same capability, both must agree; TestW3CCapabilitiesMatchSystemProperty
// checks that.
var w3cFeatures = map[string]bool{
	"backwards_compatibility":               false,
	"built_in_derived_types":                true,
	"disabling_output_escaping":             false,
	"dtd":                                   false,
	"dynamic_evaluation":                    false,
	"higher_order_functions":                true,
	"namespace_axis":                        false,
	"schema_aware":                          false,
	"serialization":                         true,
	"streaming":                             false,
	"streaming-fallback":                    true,
	"XML_1.1":                               false,
	"XPath_3.1":                             true,
	"XSD_1.1":                               true,
	"xsl-stylesheet-processing-instruction": false,
}

// w3cImplementationChoices records goxslt's choice for implementation-defined
// behaviour the catalog makes tests depend on, as dependency type → value →
// whether goxslt behaves that way. Types missing from the map are not
// evaluated: tests depending on them are run.
var w3cImplementationChoices = map[string]map[string]bool{
	// Mode.RecoveryPolicy defaults to RecoverSilently.
	"on-multiple-match": {"recover": true, "error": false},
	// Streamability analysis is not implemented.
	"sweep_and_posture": {"supports-sweep-and-posture-assessments": false},
	// Tests with satisfied="false" expect FODT0001 for such years.
	"year_component_values": {"support negative year": true, "support year above 9999": true, "support year zero": true},
}

// w3cSpecApplies reports whether a <spec> dependency includes XSLT 3.0.
// "XSLT20" without "+" marks tests meant only for XSLT 2.0 processors.
func w3cSpecApplies(value string) bool {
	for tok := range strings.FieldsSeq(value) {
		switch tok {
		case "XSLT10+", "XSLT20+", "XSLT30+", "XSLT30":
			return true
		}
	}
	return false
}

// w3cUnicodeAtLeast reports whether Go's Unicode tables (unicode.Version)
// are at least the version given as "major.minor". The catalog's
// unicode-version is read as a minimum: misc/regex-classes, declared for
// Unicode 6.0, passes with newer tables. Tests that pin a version's exact
// character data, as some in misc/unicode-90 do (U+0295 was Ll in 9.0 and is
// Lo now), stay applicable and fail.
func w3cUnicodeAtLeast(version string) bool {
	parse := func(v string) (major, minor int) {
		fmt.Sscanf(v, "%d.%d", &major, &minor)
		return major, minor
	}
	haveMajor, haveMinor := parse(unicode.Version)
	wantMajor, wantMinor := parse(version)
	return haveMajor > wantMajor || haveMajor == wantMajor && haveMinor >= wantMinor
}

// w3cNotApplicable returns a reason, such as "feature=streaming", when one of
// the dependencies rules the test out for goxslt, and "" otherwise.
func w3cNotApplicable(deps ...*w3cDependencies) string {
	for _, d := range deps {
		if d == nil {
			continue
		}
		for _, dep := range d.Items {
			want := dep.Satisfied != "false"
			kind := dep.XMLName.Local
			reason := kind + "=" + dep.Value
			if !want {
				reason += " (satisfied=false)"
			}

			var have, known bool
			switch kind {
			case "spec":
				have, known = w3cSpecApplies(dep.Value), true
			case "feature":
				have, known = w3cFeatures[dep.Value]
			case "unicode-version":
				have, known = w3cUnicodeAtLeast(dep.Value), true
			default:
				have, known = w3cImplementationChoices[kind][dep.Value]
			}
			if known && have != want {
				return reason
			}
		}
	}
	return ""
}

// w3cDecodeCatalog parses a catalog file. Unlike xml.Unmarshal it accepts
// the encodings the catalog uses besides UTF-8: misc/regex-syntax is
// declared as ASCII.
func w3cDecodeCatalog(data []byte, v any) error {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		switch strings.ToLower(charset) {
		case "ascii", "us-ascii", "utf-8":
			return input, nil
		}
		return nil, fmt.Errorf("unsupported catalog encoding %q", charset)
	}
	return dec.Decode(v)
}

func TestW3CNotApplicable(t *testing.T) {
	dep := func(kind, value, satisfied string) *w3cDependencies {
		return &w3cDependencies{Items: []w3cDependency{{
			XMLName: xml.Name{Local: kind}, Value: value, Satisfied: satisfied,
		}}}
	}
	tests := []struct {
		deps *w3cDependencies
		want string
	}{
		{dep("spec", "XSLT20+", ""), ""},
		{dep("spec", "XSLT10 XSLT20", ""), "spec=XSLT10 XSLT20"},
		{dep("spec", "XSLT20", ""), "spec=XSLT20"},
		{dep("feature", "streaming", ""), "feature=streaming"},
		{dep("feature", "streaming", "false"), ""},
		{dep("feature", "serialization", "false"), "feature=serialization (satisfied=false)"},
		{dep("feature", "no-such-feature", ""), ""},
		{dep("unicode-version", "6.0", ""), ""},
		{dep("unicode-version", "9.0", ""), ""},
		{dep("unicode-version", "999.0", ""), "unicode-version=999.0"},
		{dep("on-multiple-match", "error", ""), "on-multiple-match=error"},
		{dep("year_component_values", "support negative year", ""), ""},
		{dep("year_component_values", "support negative year", "false"), "year_component_values=support negative year (satisfied=false)"},
		{dep("no-such-type", "x", "false"), ""},
		{nil, ""},
	}
	for _, tt := range tests {
		if got := w3cNotApplicable(tt.deps); got != tt.want {
			t.Errorf("w3cNotApplicable(%+v) = %q, want %q", tt.deps, got, tt.want)
		}
	}
	// Set and test case dependencies combine.
	if got := w3cNotApplicable(dep("spec", "XSLT20+", ""), dep("feature", "dtd", "")); got != "feature=dtd" {
		t.Errorf("combined dependencies: got %q", got)
	}
}

// TestW3CCapabilitiesMatchSystemProperty keeps w3cFeatures in step with what
// the processor reports about itself.
func TestW3CCapabilitiesMatchSystemProperty(t *testing.T) {
	properties := map[string]string{
		"backwards_compatibility": "supports-backwards-compatibility",
		"dynamic_evaluation":      "supports-dynamic-evaluation",
		"namespace_axis":          "supports-namespace-axis",
		"schema_aware":            "is-schema-aware",
		"serialization":           "supports-serialization",
		"streaming":               "supports-streaming",
	}
	for feature, prop := range properties {
		xslt := `<xsl:stylesheet xmlns:xsl="http://www.w3.org/1999/XSL/Transform" version="3.0">
  <xsl:template match="/"><r><xsl:value-of select="system-property('xsl:` + prop + `')"/></r></xsl:template>
</xsl:stylesheet>`
		got := runXSLTString(t, xslt)
		want := "no"
		if w3cFeatures[feature] {
			want = "yes"
		}
		if !strings.Contains(got, "<r>"+want+"</r>") {
			t.Errorf("feature %s: w3cFeatures says %s, system-property('xsl:%s') gives %s", feature, want, prop, got)
		}
	}
	xslt := `<xsl:stylesheet xmlns:xsl="http://www.w3.org/1999/XSL/Transform" version="3.0">
  <xsl:template match="/"><r><xsl:value-of select="system-property('xsl:xsd-version')"/></r></xsl:template>
</xsl:stylesheet>`
	if got := runXSLTString(t, xslt); strings.Contains(got, "<r>1.1</r>") != w3cFeatures["XSD_1.1"] {
		t.Errorf("feature XSD_1.1 disagrees with system-property('xsl:xsd-version'): %s", got)
	}
}

func runXSLTString(t *testing.T, xslt string) string {
	t.Helper()
	xsltDoc, err := goxml.Parse(strings.NewReader(xslt))
	if err != nil {
		t.Fatal(err)
	}
	ss, err := Compile(xsltDoc)
	if err != nil {
		t.Fatal(err)
	}
	src, err := goxml.Parse(strings.NewReader("<doc/>"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := Transform(ss, src)
	if err != nil {
		t.Fatal(err)
	}
	return SerializeWithOutput(res.Document, res.Output)
}
