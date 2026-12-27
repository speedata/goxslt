package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
	"github.com/speedata/goxslt"
	"github.com/speedata/optionparser"
)

// Version is set at build time via -ldflags "-X main.Version=...".
var Version = "dev"

func main() {
	var sourcePath, xslPath, outputPath, initialMode string
	var showVersion bool
	op := optionparser.NewOptionParser()
	op.Banner = "Usage: goxslt -s source.xml -t stylesheet.xsl [-o output.xml] [param=value ...]"
	op.On("-s", "--source FILE", "Source XML file", &sourcePath)
	op.On("-t", "--xsl FILE", "XSLT stylesheet file", &xslPath)
	op.On("-o", "--output FILE", "Write output to FILE (default: stdout)", &outputPath)
	op.On("-m", "--initial-mode MODE", "Apply templates to the source in MODE", &initialMode)
	op.On("-v", "--version", "Print version and exit", &showVersion)
	err := op.Parse()
	if errors.Is(err, optionparser.ErrHelp) {
		os.Exit(0)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if showVersion {
		fmt.Printf("goxslt version %s\n", Version)
		os.Exit(0)
	}

	if xslPath == "" {
		fmt.Fprintln(os.Stderr, "Error: --xsl is required")
		op.Help()
		os.Exit(1)
	}

	// Parse remaining arguments as stylesheet parameters (foo=bar).
	params := make(map[string]goxpath.Sequence)
	for _, arg := range op.Extra {
		key, value, ok := strings.Cut(arg, "=")
		if !ok {
			fmt.Fprintf(os.Stderr, "Error: invalid parameter %q (expected key=value)\n", arg)
			os.Exit(1)
		}
		params[key] = goxpath.Sequence{value}
	}

	ss, err := goxslt.CompileFileWithOptions(xslPath, goxslt.CompileOptions{StaticParameters: params})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error compiling stylesheet: %v\n", err)
		os.Exit(1)
	}

	// Check if the stylesheet has an xsl:initial-template. An explicit
	// initial mode takes precedence.
	_, hasInitialTemplate := ss.NamedTemplates["xsl:initial-template"]
	if initialMode != "" {
		hasInitialTemplate = false
	}

	if sourcePath == "" && !hasInitialTemplate {
		fmt.Fprintln(os.Stderr, "Error: --source is required (no xsl:initial-template found)")
		op.Help()
		os.Exit(1)
	}

	var sourceDoc *goxml.XMLDocument
	if sourcePath != "" {
		sourceFile, err := os.Open(sourcePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error opening source: %v\n", err)
			os.Exit(1)
		}
		defer sourceFile.Close()

		sourceDoc, err = goxml.Parse(sourceFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error parsing source XML: %v\n", err)
			os.Exit(1)
		}
		if abs, err := filepath.Abs(sourcePath); err == nil {
			uri := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
			sourceDoc.DocumentURI = uri.String()
		}
	} else {
		// Create an empty document for initial-template mode.
		sourceDoc = &goxml.XMLDocument{}
	}

	opts := goxslt.TransformOptions{}
	if len(params) > 0 {
		opts.Parameters = params
	}
	if hasInitialTemplate {
		opts.InitialTemplate = "xsl:initial-template"
	}
	opts.InitialMode = initialMode

	transformResult, err := goxslt.TransformWithOptions(ss, sourceDoc, opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error transforming: %v\n", err)
		os.Exit(1)
	}

	result, err := transformResult.Serialize()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error serializing the result: %v\n", err)
		os.Exit(1)
	}

	if outputPath != "" {
		if err := os.WriteFile(outputPath, result, 0644); err != nil {
			fmt.Fprintf(os.Stderr, "Error writing output file: %v\n", err)
			os.Exit(1)
		}
	} else if _, err := os.Stdout.Write(result); err != nil {
		fmt.Fprintf(os.Stderr, "Error writing output: %v\n", err)
		os.Exit(1)
	}

	// Write secondary documents (xsl:result-document).
	for href := range transformResult.SecondaryDocuments {
		secResult, err := transformResult.SerializeSecondary(href)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error serializing %s: %v\n", href, err)
			os.Exit(1)
		}
		secPath := href
		if outputPath != "" {
			secPath = filepath.Join(filepath.Dir(outputPath), href)
		}
		if err := os.MkdirAll(filepath.Dir(secPath), 0755); err != nil {
			fmt.Fprintf(os.Stderr, "Error creating directory for %s: %v\n", secPath, err)
			os.Exit(1)
		}
		if err := os.WriteFile(secPath, secResult, 0644); err != nil {
			fmt.Fprintf(os.Stderr, "Error writing secondary document %s: %v\n", secPath, err)
			os.Exit(1)
		}
	}
}
