# W3C XSLT 3.0 Test Survey — 2026-12-25

Stand: goxslt `0dde4ce`, goxpath v1.0.24, goxml v1.0.13, gebaut ohne
`go.work` (wie die CI). Laufzeit 528 s, maximal 10,9 GB RSS.

**Nachtrag:** Mit `xsl:attribute-set`, `separator` an `xsl:attribute
select` und einem Harness, der Attribute vor dem Vergleich sortiert,
bestehen 4485 Fälle (+66, keine Regression). decl/attribute-set steht
bei 43 von 48; die Tabellen unten zeigen den Stand davor.

## Gesamtergebnis

| Metrik | Wert |
|--------|------|
| Testfälle im Katalog | 15704 |
| Nicht anwendbar (N/A) | 6062 |
| **Anwendbar** | **9642** |
| Pass | **4419 (45,8 % der anwendbaren)** |
| Fail | 4895 |
| Panic/Timeout | 5 |
| Skip | 323 |

Seit 2026-12-24 wertet der Survey die `<dependencies>` der Kataloge aus
(`w3c_deps_test.go`). Die Zahlen vom April (4985 von 14714) sind deshalb
nicht vergleichbar: Damals zählten XSLT-2.0-only-Fälle und Streaming mit,
dafür fehlte `misc/regex-syntax`.

### Nicht anwendbar (erste nicht erfüllte Abhängigkeit)

| Grund | Fälle |
|-------|-------|
| feature=streaming | 2910 |
| spec=XSLT20 | 1097 |
| supports-sweep-and-posture-assessments | 919 |
| feature=schema_aware | 672 |
| feature=backwards_compatibility | 121 |
| feature=namespace_axis | 71 |
| feature=dtd | 70 |
| feature=XML_1.1 | 64 |
| feature=dynamic_evaluation | 59 |

## Sets mit den meisten Fehlschlägen

Fail enthält Panics; „anwendbar“ ist Total minus N/A.

| Test-Set | Pass | Fail | anwendbar |
|----------|------|------|-----------|
| misc/unicode-90 | 313 | 1147 | 1460 |
| misc/error | 193 | 317 | 510 |
| insn/number | 70 | 198 | 268 |
| decl/output | 33 | 192 | 225 |
| fn/system-property-gen | 0 | 166 | 166 |
| type/namespace | 54 | 133 | 187 |
| attr/match | 64 | 115 | 179 |
| misc/regex-syntax | 880 | 107 | 987 |
| insn/result-document | 37 | 106 | 143 |
| fn/xml-to-json | 21 | 93 | 114 |
| type/date | 51 | 87 | 138 |
| insn/copy | 43 | 85 | 128 |
| insn/on-empty | 1 | 71 | 72 |
| attr/use-when | 34 | 65 | 99 |
| type/arrays | 2 | 60 | 62 |
| decl/accumulator | 7 | 60 | 67 |
| expr/axes | 132 | 58 | 190 |
| attr/mode | 66 | 57 | 141 |
| attr/as | 54 | 57 | 111 |
| misc/seqtor | 18 | 54 | 72 |
| fn/position | 155 | 53 | 208 |
| insn/for-each-group | 31 | 50 | 81 |
| decl/function | 40 | 48 | 88 |
| decl/attribute-set | 2 | 47 | 49 |
| expr/higher-order-functions | 29 | 46 | 75 |

## Fehlerursachen

Grundlage ist ein zweiter Lauf mit `W3C_SURVEY_DETAIL=1`, der pro Fall die
Fehlermeldung ausgibt (ohne `misc/unicode-90`): 3753 Fehlschläge.

| Ursache | Fälle |
|---------|-------|
| xml mismatch (falsche Ausgabe) | 1181 |
| expected error but succeeded | 852 |
| assertion failed | 454 |
| serialization mismatch | 192 |
| `xsl:evaluate` fehlt (fn/system-property-gen) | 165 |
| unsupported assertion type (Harness) | 117 |
| string value mismatch | 104 |
| any-of: no match | 61 |
| `accumulator-before()`/`-after()` fehlen | 54 |
| `snapshot()` / `copy-of()` fehlen | 40 |
| `fn:base-uri()` fehlt | 39 |
| `fn:xml-to-json()` fehlt | 38 |
| `xsl:merge` fehlt | 31 |
| `xsl:sequence` ohne `select` mit Inhalt abgelehnt | 29 |

### Fehlende Features, gemessen an den Stylesheets der Fehlschläge

So viele gescheiterte Tests benutzen das Feature. Das heißt nicht, dass
jeder davon allein daran scheitert, zeigt aber die Größenordnung.

| Feature | gescheiterte Tests | Stand im Code |
|---------|--------------------|---------------|
| statische Parameter (`static="yes"`) | 361 | fehlt |
| Tunnel-Parameter | 242 | fehlt |
| `xsl:number` | 221 | vorhanden, viele Lücken |
| Shadow-Attribute (`_select=` usw.) | 151 | fehlt |
| `xsl:attribute-set` / `use-attribute-sets` | 81 | seit dem Nachtrag umgesetzt |
| `xsl:on-empty` / `xsl:on-non-empty` | 90 | nur Platzhalter, `select` wird ignoriert |
| `copy-namespaces` | 26 | fehlt |
| `[xsl:]default-mode` | 22 | fehlt |

Beispiel: `<out><xsl:on-empty select="23"/></out>` ergibt `<out />` statt
`<out>23</out>`. `<test1 xsl:use-attribute-sets="set1"/>` ergibt
`<test1 />`.

### Fehlende statische und dynamische Fehler

Erwartete Fehlercodes der 852 Fälle „expected error but succeeded“
(häufigste zuerst):

| Code | Fälle | Sets |
|------|-------|------|
| XTSE0010 | 64 (+6 mit XTSE0090) | misc/error, attr/static, decl/context-item |
| FORX0002 | 63 | misc/regex-syntax (ungültige Regexe werden akzeptiert) |
| XTSE0020 | 59 | misc/error, decl/output, attr/package-version |
| XPTY0004 | 34 | fn/json-to-xml, misc/error |
| XPST0017 | 29 | type/maps |
| XTSE0090 | 28 | misc/error, decl/param, attr/use-when |
| FOJS0006 | 23 | fn/xml-to-json |
| FORG0001 | 20 | type/date |
| XPST0003 | 17 | misc/error |
| XPST0008 | 15 | misc/error, attr/use-when |
| XTSE3085 | 14 | attr/declared-modes |

XTSE0010 (unerlaubtes Element im Stylesheet) und XTSE0090 (unbekanntes
Attribut an einem XSLT-Element) sind statische Prüfungen beim Kompilieren
und betreffen zusammen fast 100 Fälle.

## Empfohlene Reihenfolge

1. ~~**`xsl:attribute-set`**~~ — umgesetzt (siehe Nachtrag oben).
2. **`xsl:on-empty` / `xsl:on-non-empty` / `xsl:where-populated`**
   richtig umsetzen (XSLT 3.0 §8.4) — insn/on-empty allein hat 71
   Fehlschläge.
3. **Tunnel-Parameter** — 242 Tests, auch für Initial-Mode-Parameter im
   Harness nötig.
4. **Statische Prüfungen XTSE0010/XTSE0090/XTSE0020** — viele billige
   Treffer in misc/error.
5. **Statische Parameter und Shadow-Attribute** — größerer Umbau, weil
   sie zur Compile-Zeit ausgewertet werden müssen.
6. **`xsl:evaluate`** — 165 Fälle in einem Set.

## Reproduzieren

```bash
# Survey ohne misc/unicode-90, vergleicht mit testdata/w3c_baseline.txt
GOWORK=off W3C_SURVEY=1 go test -v -run 'TestW3CSurvey$' -timeout 3600s .

# Voller Survey einschließlich misc/unicode-90 (mehrere Minuten länger)
GOWORK=off W3C_SURVEY=1 W3C_SURVEY_FULL=1 go test -v -run 'TestW3CSurvey$' -timeout 3600s .

# Ein Set mit Fehlermeldung pro Fall
go test -c -o survey.test .
W3C_SURVEY_SET_FILE=$PWD/testdata/w3c/tests/insn/on-empty/_on-empty-test-set.xml \
  W3C_SURVEY_DETAIL=1 ./survey.test -test.run 'TestW3CSurveyOneSet$'
```
