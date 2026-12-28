# goxslt

An XSLT 3.0 processor written in Go, built on [goxml](https://github.com/speedata/goxml) and [goxpath](https://github.com/speedata/goxpath).

## Status

**Beta** — goxslt covers most commonly used XSLT features: template matching with priorities and modes, `xsl:apply-templates`, `xsl:call-template`, `xsl:next-match`, `xsl:apply-imports`, `xsl:for-each` / `xsl:for-each-group` (group-by, group-adjacent, group-starting-with, group-ending-with), `xsl:choose`, variables and parameters with type declarations, `xsl:copy` / `xsl:copy-of`, `xsl:number`, `xsl:perform-sort`, `xsl:iterate`, `xsl:evaluate`, `xsl:analyze-string`, `xsl:function`, `xsl:key`, `xsl:import` / `xsl:include`, `xsl:result-document`, `xsl:source-document`, `xsl:try`/`xsl:catch`, `xsl:fork`, `xsl:namespace`, `xsl:fallback`, `xsl:where-populated`, `xsl:mode`, Text Value Templates (`expand-text`), `fn:serialize()`, and JSON processing via `json-to-xml()` / `xml-to-json()`.

About 7300 of the 9669 applicable tests from the [W3C XSLT 3.0 conformance test suite](https://github.com/w3c/xslt30-test) pass (~76%). Tests that depend on features goxslt does not claim, such as streaming or schema awareness, are not counted.

### Not yet implemented

- **Streaming** (`xsl:stream`, streamable modes)
- **Schema-aware processing** (schema validation, typed values)
- **Full package support** (`xsl:use-package`, `xsl:accept`, `xsl:expose`)
- **`xsl:merge`**, **`xsl:accumulator`**, **`xsl:assert`**
- **`copy-of()`**, **`snapshot()`**, **`current-output-uri()`**, **`transform()`**
- **Unicode Collation Algorithm** is partially supported via `golang.org/x/text/collate`

See [Limitations](https://doc.speedata.de/goxml/xslt/limitations/) for the complete list and the [full documentation](https://doc.speedata.de/goxml/) for the supported features.

## Installation

With Homebrew on macOS and Linux:

```bash
brew install boxesandglue/tap/goxslt
```

The [releases page](https://github.com/speedata/goxslt/releases/latest) has binaries for macOS, Linux and Windows. With Go 1.25 or later you can also build from source:

```bash
go install github.com/speedata/goxslt/cmd/goxslt@latest
```

## Usage

```
goxslt -s source.xml -t stylesheet.xsl [-o output.xml] [param=value ...]
```

## Library Usage

```go
sourceDoc, _ := goxml.Parse(os.Stdin)
ss, _ := goxslt.CompileFile("style.xsl")
result, _ := goxslt.Transform(ss, sourceDoc)
output, _ := result.Serialize()
os.Stdout.Write(output)
```

See [pkg.go.dev](https://pkg.go.dev/github.com/speedata/goxslt) for the full Go API.

## Documentation

The full reference for supported XSLT instructions, functions, modes, and features is at:

**https://doc.speedata.de/goxml/**

## Testing

```bash
go test ./...                  # unit tests + whitelisted W3C tests (~1s)
```

### W3C XSLT 3.0 conformance suite

```bash
git clone https://github.com/w3c/xslt30-test.git testdata/w3c
go test -v -run TestW3C ./...  # run whitelisted tests (~1s)

# survey across all test sets except misc/unicode-90
W3C_SURVEY=1 go test -v -run 'TestW3CSurvey$' -timeout 3600s .

# include misc/unicode-90 (takes several minutes and gigabytes of memory)
W3C_SURVEY=1 W3C_SURVEY_FULL=1 go test -v -run 'TestW3CSurvey$' -timeout 3600s .
```

## License

BSD-3-Clause — see [LICENSE](LICENSE).
