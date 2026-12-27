package goxslt

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

const nsFN = "http://www.w3.org/2005/xpath-functions"

// systemProperties are the properties for system-property, all in the XSLT
// namespace.
var systemProperties = []struct{ name, value string }{
	{"version", "3.0"},
	{"vendor", "speedata"},
	{"vendor-url", "https://github.com/speedata/goxslt"},
	{"product-name", "goxslt"},
	{"product-version", "1.0"},
	{"is-schema-aware", "no"},
	{"supports-serialization", "yes"},
	{"supports-backwards-compatibility", "no"},
	{"supports-namespace-axis", "no"},
	{"supports-streaming", "no"},
	{"supports-dynamic-evaluation", "yes"},
	{"supports-higher-order-functions", "yes"},
	{"xpath-version", "3.1"},
	{"xsd-version", "1.1"},
}

func init() {
	goxpath.RegisterFunction(&goxpath.Function{
		Name:      "regex-group",
		Namespace: nsFN,
		MinArg:    1,
		MaxArg:    1,
		F: func(ctx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			n, err := goxpath.NumberValue(args[0])
			if err != nil {
				return nil, err
			}
			idx := int(n)
			if ctx.Store == nil {
				return goxpath.Sequence{""}, nil
			}
			groups, ok := ctx.Store["regex-groups"].([]string)
			if !ok || idx < 0 || idx >= len(groups) {
				return goxpath.Sequence{""}, nil
			}
			return goxpath.Sequence{groups[idx]}, nil
		},
	})
	goxpath.RegisterFunction(&goxpath.Function{
		Name:      "current",
		Namespace: nsFN,
		F: func(ctx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			if item := ctx.CurrentItem(); item != nil {
				return goxpath.Sequence{item}, nil
			}
			return goxpath.Sequence{}, nil
		},
	})
	goxpath.RegisterFunction(&goxpath.Function{
		Name:      "generate-id",
		Namespace: nsFN,
		MaxArg:    1,
		F: func(ctx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			var node any
			if len(args) > 0 && len(args[0]) == 0 {
				return goxpath.Sequence{""}, nil
			}
			// Of several nodes the first counts, as in XSLT 1.0. Stylesheets
			// use this for grouping: generate-id(key('k', @x)).
			if len(args) == 0 {
				seq := ctx.GetContextSequence()
				if len(seq) == 0 {
					return goxpath.Sequence{""}, nil
				}
				node = seq[0]
			} else {
				node = args[0][0]
			}
			type hasID interface {
				GetID() int
			}
			if n, ok := node.(hasID); ok {
				return goxpath.Sequence{fmt.Sprintf("d%d", n.GetID())}, nil
			}
			return goxpath.Sequence{""}, nil
		},
	})
	goxpath.RegisterFunction(&goxpath.Function{
		Name:      "system-property",
		Namespace: nsFN,
		MinArg:    1,
		MaxArg:    1,
		F: func(ctx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			name, err := goxpath.StringValue(args[0])
			if err != nil {
				return nil, err
			}
			local := ""
			if rest, ok := strings.CutPrefix(strings.TrimSpace(name), "Q{"+xslNS+"}"); ok {
				local = rest
			} else if prefix, rest, ok := strings.Cut(strings.TrimSpace(name), ":"); ok && (ctx.Namespaces[prefix] == xslNS || prefix == "xsl") {
				local = rest
			}
			for _, p := range systemProperties {
				if p.name == local {
					return goxpath.Sequence{p.value}, nil
				}
			}
			return goxpath.Sequence{""}, nil
		},
	})
	goxpath.RegisterFunction(&goxpath.Function{
		Name:      "available-system-properties",
		Namespace: nsFN,
		F: func(*goxpath.Context, []goxpath.Sequence) (goxpath.Sequence, error) {
			names := make(goxpath.Sequence, len(systemProperties))
			for i, p := range systemProperties {
				names[i] = goxpath.XSQName{Namespace: xslNS, Prefix: "xsl", Localname: p.name}
			}
			return names, nil
		},
	})
	goxpath.RegisterFunction(&goxpath.Function{
		Name:      "element-available",
		Namespace: nsFN,
		MinArg:    1,
		MaxArg:    1,
		F: func(ctx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			name, err := goxpath.StringValue(args[0])
			if err != nil {
				return nil, err
			}
			// Resolve QName and check if it's a known XSLT instruction.
			local := name
			ns := ""
			if before, after, ok := strings.Cut(name, ":"); ok {
				prefix := before
				local = after
				if uri, ok := ctx.Namespaces[prefix]; ok {
					ns = uri
				}
			}
			if ns != "http://www.w3.org/1999/XSL/Transform" {
				return goxpath.Sequence{false}, nil
			}
			switch local {
			case "apply-imports", "apply-templates", "attribute", "attribute-set",
				"break", "call-template", "choose",
				"copy", "copy-of", "element", "evaluate", "fallback", "for-each",
				"for-each-group", "if", "iterate", "message", "namespace",
				"next-iteration", "next-match", "on-completion", "perform-sort",
				"number", "otherwise", "param", "processing-instruction",
				"result-document", "sequence", "sort", "template", "text",
				"value-of", "variable", "when", "with-param",
				"analyze-string", "matching-substring", "non-matching-substring",
				"comment", "document", "function", "import", "include",
				"character-map", "decimal-format", "namespace-alias",
				"key", "mode", "output", "source-document", "strip-space",
				"preserve-space", "stylesheet", "transform", "try", "catch",
				"fork", "where-populated", "on-empty", "on-non-empty", "map",
				"map-entry":
				return goxpath.Sequence{true}, nil
			default:
				return goxpath.Sequence{false}, nil
			}
		},
	})
	goxpath.RegisterFunction(&goxpath.Function{
		Name:      "function-available",
		Namespace: nsFN,
		MinArg:    1,
		MaxArg:    2,
		F: func(ctx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			name, err := goxpath.StringValue(args[0])
			if err != nil {
				return nil, err
			}
			// Resolve QName: split prefix:local and look up namespace.
			ns := nsFN
			local := name
			if before, after, ok := strings.Cut(name, ":"); ok {
				prefix := before
				local = after
				if uri, ok := ctx.Namespaces[prefix]; ok {
					ns = uri
				}
			}
			if len(args) == 1 {
				return goxpath.Sequence{ctx.FunctionExists(ns, local)}, nil
			}
			arity, err := goxpath.NumberValue(args[1])
			if err != nil {
				return nil, err
			}
			return goxpath.Sequence{ctx.FunctionArityExists(ns, local, int(arity))}, nil
		},
	})
}

// TransformResult holds the primary and any secondary result documents.
type TransformResult struct {
	Document           *goxml.XMLDocument            // primary output
	SecondaryDocuments map[string]*goxml.XMLDocument // href → document
	Output             OutputProperties              // output properties of the primary output
	SecondaryOutputs   map[string]OutputProperties   // href → output properties of the secondary document

	// Items is the primary result if it is a sequence of items and not a tree:
	// with the methods json and adaptive, build-tree="no" or item-separator.
	// Otherwise it is nil.
	Items          goxpath.Sequence
	SecondaryItems map[string]goxpath.Sequence // href → items, like Items
}

// TransformContext holds the state during XSLT transformation.
type TransformContext struct {
	MatchCtx           *MatchContext
	CurrentMode        *Mode
	Modes              map[string]*Mode
	DefaultMode        *Mode
	CurrentNode        goxml.XMLNode
	CurrentItem        goxpath.Item // non-nil when iterating over non-node items (arrays, maps, atomics)
	SourceDoc          *goxml.XMLDocument
	XPath              *goxpath.Parser
	OutputStack        []goxml.Appender // stack of output targets
	Stylesheet         *Stylesheet
	MessageHandler     func(text string, terminate bool) // optional callback for xsl:message
	msgWriter          io.Writer                         // output for xsl:message (default os.Stderr)
	SecondaryDocuments map[string]*goxml.XMLDocument     // href → secondary result documents
	explicitPrimary    *resultDocument                   // primary result written by xsl:result-document
	secondaryItems     map[string]goxpath.Sequence       // href → items, see TransformResult
	temporary          int                               // > 0 in temporary output state (XSLT 3.0 §25.2)
	secondaryOutputs   map[string]OutputProperties       // href → output properties
	keyIndexCache      map[string]*keyIndex              // keyName → built index (lazy)
	documentCache      map[string]*goxml.XMLDocument     // absolute path → loaded document (for document())
	recursionDepth     int                               // current template recursion depth
	buildingKeyIndex   map[string]bool                   // guards against recursive key index building
	CurrentRule        *Rule                             // currently executing template rule (for xsl:next-match)
	tunnelParams       map[string]goxpath.Sequence       // tunnel parameters passed to the current template (tunnel.go)
	builtInParams      map[string]goxpath.Sequence       // parameters that the running built-in rule passes on
	globals            map[string]*globalVar             // global variables and params by name (globals.go)
	globalCtx          *goxpath.Context                  // initial XPath context, for the evaluation of globals
	params             map[string]goxpath.Sequence       // TransformOptions.Parameters
	evaluated          map[string]*goxpath.Expression    // parsed target expressions of xsl:evaluate
	privateFunctions   map[*goxpath.Function]bool        // stylesheet functions that xsl:evaluate must not call
	replacedVars       []replacedVar                     // variables to restore at the end of their scopes (scope.go)
	freePrefix         *goxml.Element                    // element whose prefix may change, see declareNamespace
	lastAtomic         map[goxml.Appender]atomicMark     // per node-content output: shape after its last atomic value
}

// atomicMark records the shape of an output right after an atomic value was
// written to it. If the shape is unchanged when the next atomic value arrives,
// nothing came in between and the two are adjacent.
type atomicMark struct {
	n       int // number of children
	tailLen int // length of the last child, a text node
}

// outputShape returns the number of children of out and the length of its
// last child if that is a text node (-1 otherwise).
func outputShape(out goxml.Appender) (n, tailLen int) {
	var children []goxml.XMLNode
	switch o := out.(type) {
	case *goxml.Element:
		children = o.Children()
	case *goxml.XMLDocument:
		children = o.Children()
	default:
		return -1, -1
	}
	if len(children) == 0 {
		return 0, -1
	}
	if cd, ok := children[len(children)-1].(goxml.CharData); ok {
		return len(children), len(cd.Contents)
	}
	return len(children), -1
}

// appendAtomicText writes an atomic value as text to the content of a node.
// Adjacent atomic values are separated by a single space (§5.7.1).
func (ctx *TransformContext) appendAtomicText(text string) {
	out := ctx.output()
	if m, ok := ctx.lastAtomic[out]; ok {
		if n, tailLen := outputShape(out); n == m.n && tailLen == m.tailLen {
			text = " " + text
		}
	}
	out.Append(goxml.CharData{Contents: text})
	if ctx.lastAtomic == nil {
		ctx.lastAtomic = make(map[goxml.Appender]atomicMark)
	}
	var m atomicMark
	m.n, m.tailLen = outputShape(out)
	ctx.lastAtomic[out] = m
}

// appendText writes a text node to the current output. A zero-length text
// node separates atomic values (they are no longer adjacent), but is dropped
// from node content (§5.7.1). A fragment that stands for a sequence keeps it.
func (ctx *TransformContext) appendText(text string) {
	out := ctx.output()
	if ctx.lastAtomic != nil {
		delete(ctx.lastAtomic, out)
	}
	if text == "" && ctx.isNodeContent(out) {
		return
	}
	out.Append(goxml.CharData{Contents: text})
}

// isNodeContent reports whether out collects the content of a node, as opposed
// to a sequence of items.
func (ctx *TransformContext) isNodeContent(out goxml.Appender) bool {
	_, isList := out.(*itemList)
	return !isList
}

// evalSimpleContent runs a sequence constructor and builds the string value of
// a simple content constructor: zero-length text nodes are dropped, adjacent
// text nodes merge, and the remaining items are joined by sep.
func (ctx *TransformContext) evalSimpleContent(children []Instruction, sep string) (string, error) {
	list, err := ctx.collectItems(func(*itemList) error {
		return ctx.executeAll(children)
	})
	if err != nil {
		return "", err
	}
	return joinSimpleContent(list.items, sep), nil
}

// joinSimpleContent builds the string value of a simple content constructor
// from the items of its sequence, see evalSimpleContent. Arrays are atomized
// after the text nodes are merged, so text nodes in an array stay separate.
func joinSimpleContent(seq goxpath.Sequence, sep string) string {
	var items []string
	inText := false // last item is a text node that may grow
	var add func(seq goxpath.Sequence, inArray bool)
	add = func(seq goxpath.Sequence, inArray bool) {
		for _, item := range seq {
			switch t := item.(type) {
			case goxml.CharData:
				if t.Contents == "" {
					continue
				}
				if inText {
					items[len(items)-1] += t.Contents
				} else {
					items = append(items, t.Contents)
					inText = !inArray
				}
			case *goxpath.XPathArray:
				inText = false
				for _, member := range t.Members {
					add(member, true)
				}
			default:
				inText = false
				items = append(items, goxpath.ItemStringvalue(item))
			}
		}
	}
	add(seq, false)
	return strings.Join(items, sep)
}

// TransformOptions configures optional behavior for the transformation.
type TransformOptions struct {
	MessageHandler  func(text string, terminate bool) // callback for xsl:message
	MessageWriter   io.Writer                         // output for xsl:message (default os.Stderr)
	Parameters      map[string]goxpath.Sequence       // stylesheet parameters (overrides xsl:param defaults)
	InitialTemplate string                            // if set, call this named template instead of apply-templates on the document root

	// InitialMode names the mode in which the initial apply-templates runs.
	// Empty, "#default" and "#unnamed" select the default mode. A name that
	// no template rule or xsl:mode declaration uses is error XTDE0045.
	InitialMode string

	// InitialMatchSelection is the sequence the initial apply-templates
	// processes. Nil means the source document node.
	InitialMatchSelection goxpath.Sequence
}

// Transform applies the compiled stylesheet to the source document and returns
// the result. If the stylesheet uses xsl:strip-space, sourceDoc is changed, see
// TransformWithOptions.
func Transform(ss *Stylesheet, sourceDoc *goxml.XMLDocument) (*TransformResult, error) {
	return TransformWithOptions(ss, sourceDoc, TransformOptions{})
}

// TransformWithOptions applies the stylesheet with configurable options.
//
// If the stylesheet has xsl:strip-space declarations, the whitespace-only text
// nodes they select are removed from sourceDoc itself, not from a copy. Parse
// the source again to use it with another stylesheet that needs these nodes,
// and do not share sourceDoc between concurrent transformations.
func TransformWithOptions(ss *Stylesheet, sourceDoc *goxml.XMLDocument, opts TransformOptions) (*TransformResult, error) {
	if len(ss.SpaceRules) > 0 && sourceDoc != nil {
		ss.stripSpace(sourceDoc, false)
	}

	primaryOutput, err := ss.outputs[""].instance(ss)
	if err != nil {
		return nil, err
	}
	primaryOutput.override(ss.Output)
	primary := newResultDocument(primaryOutput, ss.BaseURI)

	xp := &goxpath.Parser{Ctx: goxpath.NewContext(sourceDoc)}

	// The static base URI of the main module; templates, functions and the
	// other declarations set their own while they run.
	if xp.Ctx.Store == nil {
		xp.Ctx.Store = make(map[any]any)
	}
	if ss.BaseURI != "" {
		xp.Ctx.Store["baseURI"] = ss.BaseURI
	}

	matchCtx := &MatchContext{Namespaces: make(map[string]string), xpath: xp}

	tc := &TransformContext{
		MatchCtx:           matchCtx,
		CurrentMode:        ss.DefaultMode,
		DefaultMode:        ss.DefaultMode,
		Modes:              ss.Modes,
		CurrentNode:        sourceDoc,
		SourceDoc:          sourceDoc,
		XPath:              xp,
		OutputStack:        []goxml.Appender{primary.appender()},
		Stylesheet:         ss,
		MessageHandler:     opts.MessageHandler,
		msgWriter:          opts.MessageWriter,
		SecondaryDocuments: make(map[string]*goxml.XMLDocument),
		secondaryItems:     make(map[string]goxpath.Sequence),
		secondaryOutputs:   make(map[string]OutputProperties),
		params:             opts.Parameters,
	}

	// Set up XPath evaluation for match pattern predicates.
	matchCtx.XPathEval = func(expr string, node goxml.XMLNode) (bool, error) {
		tc.XPath.Ctx.SetContextSequence(goxpath.Sequence{node})
		// current() in pattern predicates returns the node being matched.
		tc.XPath.Ctx.SetCurrentItem(node)
		result, err := tc.XPath.Evaluate(expr)
		if err != nil {
			return false, err
		}
		return goxpath.BooleanValue(result)
	}
	matchCtx.XPathEvalSequence = func(expr string, node goxml.XMLNode) ([]any, error) {
		tc.XPath.Ctx.SetContextSequence(goxpath.Sequence{node})
		tc.XPath.Ctx.SetCurrentItem(node)
		result, err := tc.XPath.Evaluate(expr)
		if err != nil {
			return nil, err
		}
		items := make([]any, len(result))
		for i, v := range result {
			items[i] = v
		}
		return items, nil
	}

	for name, df := range ss.decimalFormats {
		xp.Ctx.SetDecimalFormat(name, df)
	}

	tc.keyIndexCache = make(map[string]*keyIndex)
	tc.documentCache = make(map[string]*goxml.XMLDocument)
	tc.registerKeyFunction(ss)
	tc.registerDocumentFunction()
	tc.registerIDFunction()

	// Set up key lookup for match pattern key() support.
	if len(ss.Keys) > 0 {
		matchCtx.KeyLookup = func(keyName, valueExpr string) []goxml.XMLNode {
			idx, ok := tc.keyIndexCache[keyName]
			if !ok {
				idx = tc.buildKeyIndex(keyName)
				tc.keyIndexCache[keyName] = idx
			}
			value, err := tc.XPath.Evaluate(valueExpr)
			if err != nil {
				return nil
			}
			return idx.lookup(value)
		}
	}

	// Register stylesheet functions with the XPath evaluator.
	tc.privateFunctions = make(map[*goxpath.Function]bool)
	for _, fdef := range ss.Functions {
		f := &goxpath.Function{
			Name:      fdef.LocalName,
			Namespace: fdef.Namespace,
			MinArg:    len(fdef.Params),
			MaxArg:    len(fdef.Params),
			F: func(xpCtx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
				tc.recursionDepth++
				if tc.recursionDepth > maxRecursionDepth {
					tc.recursionDepth--
					return nil, fmt.Errorf("XTDE0560: function recursion depth exceeds %d", maxRecursionDepth)
				}
				defer func() { tc.recursionDepth-- }()
				// Functions do not see the tunnel parameters of their caller.
				defer tc.enterTemplate(nil)()
				// The body sees the global variables, but not those of the caller.
				origCtx := tc.XPath.Ctx
				tc.enterGlobalScope()
				tc.setCurrentGroup(nil)

				// Bind positional parameters with optional type coercion.
				for i, p := range fdef.Params {
					arg := args[i]
					if p.As != nil {
						var coerceErr error
						arg, coerceErr = coerceSequence(p.As, arg, "XTTE0790")
						if coerceErr != nil {
							tc.XPath.Ctx = origCtx
							return nil, fmt.Errorf("xsl:function %s:%s param $%s: %w", fdef.Namespace, fdef.LocalName, p.Name, coerceErr)
						}
					}
					tc.XPath.SetVariable(p.Name, arg)
				}

				tc.temporary++
				list, err := tc.collectItems(func(*itemList) error {
					return tc.ExecuteTemplate(fdef.Body)
				})
				tc.temporary--

				// Restore original context.
				tc.XPath.Ctx = origCtx

				if err != nil {
					return nil, fmt.Errorf("xsl:function %s:%s: %w", fdef.Namespace, fdef.LocalName, err)
				}

				// Collect results.
				seq := list.finished()

				// Validate/coerce return type.
				if fdef.As != nil {
					seq, err = coerceSequence(fdef.As, seq, "XTTE0780")
					if err != nil {
						return nil, fmt.Errorf("xsl:function %s:%s return type: %w", fdef.Namespace, fdef.LocalName, err)
					}
				}

				return seq, nil
			},
		}
		tc.XPath.Ctx.RegisterFunction(f)
		if !fdef.Public {
			tc.privateFunctions[f] = true
		}
	}

	// The declarations can use everything that is set up above, such as
	// functions and keys.
	if err := tc.evalGlobals(); err != nil {
		return nil, err
	}

	// Start transformation.
	if opts.InitialTemplate != "" && (opts.InitialMode != "" || opts.InitialMatchSelection != nil) {
		return nil, fmt.Errorf("initial-template cannot be combined with initial-mode or initial match selection")
	}
	if opts.InitialTemplate != "" {
		// Call the named template directly.
		tmpl, ok := ss.NamedTemplates[opts.InitialTemplate]
		if !ok {
			return nil, fmt.Errorf("initial-template: no template named '%s'", opts.InitialTemplate)
		}
		for _, p := range tmpl.Params {
			if p.Required {
				return nil, missingParamError("XTDE0060", p.Name)
			}
		}
		if err := tc.bindTemplateParams(tmpl, nil); err != nil {
			return nil, err
		}
		if err := tc.ExecuteTemplate(tmpl); err != nil {
			return nil, err
		}
	} else {
		// Default: apply-templates to the document node.
		mode := ss.DefaultMode
		switch opts.InitialMode {
		case "", "#default", "#unnamed":
		default:
			m, ok := ss.Modes[opts.InitialMode]
			if !ok {
				return nil, fmt.Errorf("XTDE0045: initial mode '%s' is not declared in the stylesheet", opts.InitialMode)
			}
			mode = m
		}
		items := opts.InitialMatchSelection
		if items == nil {
			items = goxpath.Sequence{sourceDoc}
		}
		tc.CurrentMode = mode
		if err := tc.applyTemplates(mode, items, nil); err != nil {
			return nil, err
		}
	}

	if tc.explicitPrimary != nil {
		// xsl:result-document without href creates the primary result.
		if !primary.empty() {
			return nil, fmt.Errorf("XTDE1490: xsl:result-document writes to the primary output, which has other content")
		}
		primary = tc.explicitPrimary
	}
	items, output := primary.finish(tc)
	return &TransformResult{
		Items:              items,
		SecondaryItems:     tc.secondaryItems,
		Document:           primary.doc,
		SecondaryDocuments: tc.SecondaryDocuments,
		Output:             output,
		SecondaryOutputs:   tc.secondaryOutputs,
	}, nil
}

// MessageWriter returns the writer for xsl:message output (defaults to os.Stderr).
func (tc *TransformContext) MessageWriter() io.Writer {
	if tc.msgWriter != nil {
		return tc.msgWriter
	}
	return os.Stderr
}

// output returns the current output target.
func (tc *TransformContext) output() goxml.Appender {
	return tc.OutputStack[len(tc.OutputStack)-1]
}

// pushOutput pushes a new output target onto the stack.
func (tc *TransformContext) pushOutput(a goxml.Appender) {
	tc.OutputStack = append(tc.OutputStack, a)
}

// popOutput removes the top output target.
func (tc *TransformContext) popOutput() {
	if tc.lastAtomic != nil {
		delete(tc.lastAtomic, tc.output())
	}
	tc.OutputStack = tc.OutputStack[:len(tc.OutputStack)-1]
}

// ApplyTemplates selects the best template for each node and executes it.
func (tc *TransformContext) ApplyTemplates(mode *Mode, nodes []goxml.XMLNode) error {
	return tc.ApplyTemplatesWithParams(mode, nodes, nil)
}

const maxRecursionDepth = 10000

// ApplyTemplatesWithParams is like ApplyTemplates and passes parameters to the
// templates.
func (tc *TransformContext) ApplyTemplatesWithParams(mode *Mode, nodes []goxml.XMLNode, paramValues map[string]goxpath.Sequence) error {
	return tc.applyTemplates(mode, nodeSequence(nodes), paramValues)
}

// nodeSequence returns the nodes as a sequence of items.
func nodeSequence(nodes []goxml.XMLNode) goxpath.Sequence {
	seq := make(goxpath.Sequence, len(nodes))
	for i, n := range nodes {
		seq[i] = n
	}
	return seq
}

// applyTemplates selects the best template for each item and executes it.
func (tc *TransformContext) applyTemplates(mode *Mode, items goxpath.Sequence, paramValues map[string]goxpath.Sequence) error {
	tc.recursionDepth++
	defer func() { tc.recursionDepth-- }()
	if tc.recursionDepth > maxRecursionDepth {
		return fmt.Errorf("XTDE0560: template recursion depth exceeds %d", maxRecursionDepth)
	}
	// Neither the patterns nor the templates see the local variables.
	defer tc.enterGlobalScope()()
	for i, item := range items {
		if err := tc.applyTemplate(mode, item, i+1, len(items), paramValues); err != nil {
			return err
		}
	}
	return nil
}

// applyTemplate executes the best template for the item at position pos of the
// size selected ones.
func (tc *TransformContext) applyTemplate(mode *Mode, item goxpath.Item, pos, size int, paramValues map[string]goxpath.Sequence) error {
	var rule *Rule
	if node, ok := item.(goxml.XMLNode); ok {
		var err error
		if rule, err = mode.GetRule(node, tc.MatchCtx); err != nil {
			return err
		}
	} else {
		rule = mode.bestItemRule(func(r *Rule) bool { return tc.ruleMatchesItem(r, item) })
	}
	if rule == nil {
		defer tc.setFocus(item, pos, size)()
		return tc.processBuiltIn(mode, item, paramValues)
	}

	// Set the parameters in a scope of their own.
	origCtx, prevRule := tc.XPath.Ctx, tc.CurrentRule
	tc.XPath.Ctx = goxpath.CopyContext(origCtx)
	defer func() { tc.XPath.Ctx, tc.CurrentRule = origCtx, prevRule }()
	defer tc.setFocus(item, pos, size)()
	if err := tc.bindTemplateParams(rule.Template, paramValues); err != nil {
		return err
	}
	tc.CurrentRule = rule
	return tc.ExecuteTemplate(rule.Template)
}

// ruleMatchesItem reports whether the rule matches an item that is not a node.
func (tc *TransformContext) ruleMatchesItem(r *Rule, item goxpath.Item) bool {
	var matched bool
	_ = tc.withStaticContext("", r.Template.scope, func() error {
		matched = tc.matchesItem(r.pattern, item)
		return nil
	})
	return matched
}

// currentItem returns the context item, a node or another item.
func (tc *TransformContext) currentItem() goxpath.Item {
	if tc.CurrentItem != nil {
		return tc.CurrentItem
	}
	return tc.CurrentNode
}

// bestRule returns the best rule of the current mode among the eligible ones
// that match the context item, or nil.
func (tc *TransformContext) bestRule(eligible func(*Rule) bool) *Rule {
	defer tc.enterGlobalScope()()
	if item := tc.CurrentItem; item != nil {
		return tc.CurrentMode.bestItemRule(func(r *Rule) bool {
			return eligible(r) && tc.ruleMatchesItem(r, item)
		})
	}
	return tc.CurrentMode.bestRule(tc.CurrentNode, tc.MatchCtx, eligible)
}

// evalGlobalDecl binds a global parameter or variable.
func (tc *TransformContext) evalGlobalDecl(decl GlobalDecl) error {
	if decl.Static {
		if decl.IsParam {
			if err := tc.Stylesheet.checkStaticParam(decl.Param, tc.params); err != nil {
				return err
			}
		}
		tc.XPath.SetVariable(declName(decl), decl.Value)
		return nil
	}
	if !decl.IsParam {
		value, err := decl.Var.value(tc)
		if err != nil {
			return locate(err, decl.Var.location)
		}
		tc.XPath.SetVariable(decl.Var.Name, value)
		return nil
	}
	var values map[string]goxpath.Sequence
	if val, ok := suppliedParam(tc.params, decl.Param.Name, decl.Param.written); ok {
		values = map[string]goxpath.Sequence{decl.Param.Name: decl.Param.As.externalValue(val)}
	} else if decl.Param.Required {
		return missingParamError("XTDE0050", decl.Param.Name)
	}
	return tc.bindParams([]TemplateParam{*decl.Param}, values)
}

// ExecuteTemplate executes a compiled template body. The result of a template
// with an as attribute is collected and checked before it is written.
func (tc *TransformContext) ExecuteTemplate(tmpl *TemplateBody) error {
	if tmpl.As == nil || tmpl.As.Item == ItemTypeItem && tmpl.As.Cardinality == CardZeroOrMore {
		return tc.executeBody(tmpl)
	}
	list, err := tc.collectItems(func(*itemList) error {
		return tc.executeBody(tmpl)
	})
	if err != nil {
		return err
	}
	seq, err := coerceSequence(tmpl.As, list.items, "XTTE0505")
	if err != nil {
		return locate(fmt.Errorf("xsl:template %s: %w", tmpl.label, err), tmpl.location)
	}
	return tc.appendSequence(seq)
}

func (tc *TransformContext) executeBody(tmpl *TemplateBody) error {
	return tc.withStaticContext(tmpl.BaseURI, tmpl.scope, func() error {
		return tc.executeAll(tmpl.Instructions)
	})
}

// --------------------------------------------------------------------------
// Instruction Execute implementations
// --------------------------------------------------------------------------

func (instr *LiteralElement) Execute(ctx *TransformContext) error {
	ss := ctx.Stylesheet
	namespace, prefix := instr.Namespace, instr.Prefix
	elt := goxml.NewElement()
	if alias, ok := ss.namespaceAliases[namespace]; ok {
		namespace, prefix = alias.uri, alias.prefix
	} else if namespace != "" && instr.namespaces.copied[prefix] != namespace {
		// The namespace is excluded, so there is no namespace node for the prefix.
		defer func(prev *goxml.Element) { ctx.freePrefix = prev }(ctx.freePrefix)
		ctx.freePrefix = elt
	}
	elt.Name = instr.Name
	elt.Prefix = prefix
	// The children inherit the namespaces of their parent.
	_, hasParent := ctx.output().(*goxml.Element)
	ss.copyNamespaces(elt, instr, !hasParent)
	// The element carries the binding of its own prefix, so that its namespace
	// is known without its ancestors.
	switch {
	case namespace != "" && namespace != xmlNS:
		elt.Namespaces[prefix] = namespace
	case prefix == "":
		delete(elt.Namespaces, "")
	}
	inheritDefaultNamespace(ctx.output(), elt)
	// Attributes from attribute sets come first, so that the element's own
	// attributes override them.
	if len(instr.UseAttributeSets) > 0 {
		ctx.pushOutput(elt)
		err := ctx.applyAttributeSets(instr.UseAttributeSets)
		ctx.popOutput()
		if err != nil {
			return err
		}
	}
	for i := range instr.Attributes {
		attr := &instr.Attributes[i]
		val, err := ctx.evalAVT(attr.Value)
		if err != nil {
			return fmt.Errorf("literal element %s attribute %s: %w", instr.Name, attr.Name, err)
		}
		ss.setLiteralAttribute(elt, attr, val)
	}

	ctx.output().Append(elt)

	ctx.pushOutput(elt)
	if err := ctx.executeAll(instr.Children); err != nil {
		return err
	}
	ctx.popOutput()

	return nil
}

func (instr *LiteralText) Execute(ctx *TransformContext) error {
	text := instr.Text
	if instr.TVT != nil {
		var err error
		text, err = ctx.evalAVT(*instr.TVT)
		if err != nil {
			return fmt.Errorf("text value template: %w", err)
		}
	}
	ctx.appendText(text)
	return nil
}

func (instr *XSLText) Execute(ctx *TransformContext) error {
	text := instr.Text
	if instr.TVT != nil {
		var err error
		text, err = ctx.evalAVT(*instr.TVT)
		if err != nil {
			return fmt.Errorf("xsl:text value template: %w", err)
		}
	}
	ctx.appendText(text)
	return nil
}

func (instr *XSLValueOf) Execute(ctx *TransformContext) error {
	var text string
	if instr.Select != "" {
		result, err := ctx.evalXPath(instr.Select)
		if err != nil {
			return fmt.Errorf("xsl:value-of select='%s': %w", instr.Select, err)
		}
		sep := " "
		if instr.Separator != nil {
			if sep, err = ctx.evalAVT(*instr.Separator); err != nil {
				return fmt.Errorf("xsl:value-of separator: %w", err)
			}
		}
		text = joinSimpleContent(result, sep)
	} else if len(instr.Children) > 0 {
		sep := ""
		var err error
		if instr.Separator != nil {
			if sep, err = ctx.evalAVT(*instr.Separator); err != nil {
				return fmt.Errorf("xsl:value-of separator: %w", err)
			}
		}
		if text, err = ctx.evalSimpleContent(instr.Children, sep); err != nil {
			return err
		}
	}
	ctx.appendText(text)
	return nil
}

func (instr *XSLApplyTemplates) Execute(ctx *TransformContext) error {
	// Without a mode attribute the default mode applies, not the current one.
	mode := ctx.DefaultMode
	switch instr.Mode {
	case "", "#default", "#unnamed":
	case "#current":
		mode = ctx.CurrentMode
	default:
		if m, ok := ctx.Modes[instr.Mode]; ok {
			mode = m
		} else {
			// A mode no template names: only mode="#all" templates and
			// the built-in rules apply.
			mode = ctx.Stylesheet.UndeclaredMode
		}
	}

	var items goxpath.Sequence
	var err error
	if instr.Select == "" {
		// Default: select child nodes of current node.
		if ctx.CurrentItem != nil {
			return fmt.Errorf("XTTE0510: xsl:apply-templates without select needs a node as the context item")
		}
		if ctx.CurrentNode == nil {
			return nil
		}
		items = nodeSequence(ctx.CurrentNode.Children())
	} else if items, err = ctx.evalXPath(instr.Select); err != nil {
		return fmt.Errorf("xsl:apply-templates select='%s': %w", instr.Select, err)
	}
	if items, err = ctx.sortItems(items, instr.Sorts); err != nil {
		return err
	}

	// Evaluate with-param values in the caller's context.
	paramValues, tunnel, err := ctx.evalWithParams(instr.WithParams)
	if err != nil {
		return err
	}
	defer ctx.enterTemplate(tunnel)()

	prevMode := ctx.CurrentMode
	ctx.CurrentMode = mode
	err = ctx.applyTemplates(mode, items, paramValues)
	ctx.CurrentMode = prevMode
	return err
}

func (instr *XSLNextMatch) Execute(ctx *TransformContext) error {
	if ctx.CurrentRule == nil || ctx.CurrentMode == nil {
		return nil
	}
	return ctx.applyRule(ctx.bestRule(comesAfter(ctx.CurrentRule)), instr.WithParams)
}

func (instr *XSLApplyImports) Execute(ctx *TransformContext) error {
	if ctx.CurrentRule == nil || ctx.CurrentMode == nil {
		return nil
	}
	return ctx.applyRule(ctx.bestRule(importedBy(ctx.CurrentRule)), instr.WithParams)
}

// applyRule applies rule to the current item, or the built-in rule if rule is
// nil.
func (ctx *TransformContext) applyRule(rule *Rule, withParams []XSLWithParam) error {
	// Evaluate with-param values in the caller's context.
	paramValues, tunnel, err := ctx.evalWithParams(withParams)
	if err != nil {
		return err
	}
	defer ctx.enterTemplate(tunnel)()
	if rule == nil {
		return ctx.processBuiltIn(ctx.CurrentMode, ctx.currentItem(), paramValues)
	}

	ctx.recursionDepth++
	defer func() { ctx.recursionDepth-- }()
	if ctx.recursionDepth > maxRecursionDepth {
		return fmt.Errorf("XTDE0560: template recursion depth exceeds %d", maxRecursionDepth)
	}

	defer ctx.enterGlobalScope()()
	if err := ctx.bindTemplateParams(rule.Template, paramValues); err != nil {
		return err
	}

	prevRule := ctx.CurrentRule
	ctx.CurrentRule = rule
	defer func() { ctx.CurrentRule = prevRule }()
	return ctx.ExecuteTemplate(rule.Template)
}

func (instr *XSLForEach) Execute(ctx *TransformContext) error {
	result, err := ctx.evalXPath(instr.Select)
	if err != nil {
		return fmt.Errorf("xsl:for-each select='%s': %w", instr.Select, err)
	}

	if len(instr.Sorts) > 0 {
		if result, err = ctx.sortItems(result, instr.Sorts); err != nil {
			return err
		}
	}

	prevSize := ctx.XPath.Ctx.Size()
	prevPos := ctx.XPath.Ctx.Pos
	seqLen := len(result)

	for i, item := range result {
		prevNode := ctx.CurrentNode
		prevItem := ctx.CurrentItem

		if node, ok := item.(goxml.XMLNode); ok {
			ctx.CurrentNode = node
			ctx.CurrentItem = nil
		} else {
			ctx.CurrentItem = item
		}

		start := len(ctx.replacedVars)
		for _, child := range instr.Children {
			// Reset position/size before each child instruction,
			// because XPath evaluation may change ctx.size as a side effect.
			ctx.XPath.Ctx.Pos = i + 1
			ctx.XPath.Ctx.SetSize(seqLen)
			if err := ctx.run(child); err != nil {
				ctx.leaveScope(start)
				return err
			}
		}
		ctx.leaveScope(start)

		ctx.CurrentNode = prevNode
		ctx.CurrentItem = prevItem
	}
	ctx.XPath.Ctx.Pos = prevPos
	ctx.XPath.Ctx.SetSize(prevSize)
	return nil
}

// errIterateBreak is a sentinel error used by xsl:break to exit xsl:iterate.
var errIterateBreak = errors.New("xsl:break")

// errNextIteration is a sentinel used by xsl:next-iteration to signal
// that iteration should continue with updated parameters.
var errNextIteration = errors.New("xsl:next-iteration")

func (instr *XSLIterate) Execute(ctx *TransformContext) error {
	result, err := ctx.evalXPath(instr.Select)
	if err != nil {
		return fmt.Errorf("xsl:iterate select='%s': %w", instr.Select, err)
	}

	// Create an isolated variable scope for the iteration parameters.
	origCtx := ctx.XPath.Ctx
	newCtx := goxpath.CopyContext(origCtx)
	ctx.XPath.Ctx = newCtx

	// Evaluate initial parameter values.
	if err := ctx.bindParams(instr.Params, nil); err != nil {
		ctx.XPath.Ctx = origCtx
		return fmt.Errorf("xsl:iterate %w", err)
	}
	paramTypes := make(map[string]*SequenceType)
	for _, p := range instr.Params {
		paramTypes[p.Name] = p.As
	}

	prevSize := origCtx.Size()
	prevPos := origCtx.Pos

	broken := false
	for i, item := range result {
		prevNode := ctx.CurrentNode
		prevItem := ctx.CurrentItem

		if node, ok := item.(goxml.XMLNode); ok {
			ctx.CurrentNode = node
			ctx.CurrentItem = nil
		} else {
			ctx.CurrentItem = item
		}
		ctx.XPath.Ctx.Pos = i + 1
		ctx.XPath.Ctx.SetSize(len(result))

		// Store the current iteration's next-iteration params here.
		if ctx.XPath.Ctx.Store == nil {
			ctx.XPath.Ctx.Store = make(map[any]any)
		}
		ctx.XPath.Ctx.Store["xsl:iterate:next-params"] = nil

		if childErr := ctx.executeAll(instr.Children); childErr != nil {
			if !isIterateSignal(childErr) {
				ctx.CurrentNode = prevNode
				ctx.CurrentItem = prevItem
				ctx.XPath.Ctx = origCtx
				return childErr
			}
			broken = errors.Is(childErr, errIterateBreak)
		}

		ctx.CurrentNode = prevNode
		ctx.CurrentItem = prevItem

		if broken {
			break
		}

		// Apply next-iteration parameter updates.
		if nextParams, ok := ctx.XPath.Ctx.Store["xsl:iterate:next-params"]; ok && nextParams != nil {
			paramMap := nextParams.(map[string]goxpath.Sequence)
			for name, val := range paramMap {
				if as := paramTypes[name]; as != nil {
					if val, err = coerceSequence(as, val, "XTTE0590"); err != nil {
						ctx.XPath.Ctx = origCtx
						return fmt.Errorf("xsl:iterate xsl:param name='%s': %w", name, err)
					}
				}
				ctx.XPath.SetVariable(name, val)
			}
		}
	}

	// If not broken, execute on-completion.
	// Per spec, there is no context item in xsl:on-completion.
	if !broken && len(instr.OnCompletion) > 0 {
		prevNode := ctx.CurrentNode
		ctx.CurrentNode = nil
		if childErr := ctx.executeAll(instr.OnCompletion); childErr != nil {
			ctx.CurrentNode = prevNode
			ctx.XPath.Ctx = origCtx
			return childErr
		}
		ctx.CurrentNode = prevNode
	}

	ctx.XPath.Ctx = origCtx
	origCtx.Pos = prevPos
	origCtx.SetSize(prevSize)
	return nil
}

func (instr *XSLNextIteration) Execute(ctx *TransformContext) error {
	// Evaluate all with-param values in the current context.
	paramMap, _, err := ctx.evalWithParams(instr.WithParams)
	if err != nil {
		return fmt.Errorf("xsl:next-iteration %w", err)
	}
	ctx.XPath.Ctx.Store["xsl:iterate:next-params"] = paramMap
	return errNextIteration
}

func (instr *XSLBreak) Execute(ctx *TransformContext) error {
	// Execute any content children before breaking.
	if err := ctx.executeAll(instr.Children); err != nil {
		return err
	}
	return errIterateBreak
}

func (instr *XSLPerformSort) Execute(ctx *TransformContext) error {
	var items goxpath.Sequence
	var err error
	if instr.Select != "" {
		if items, err = ctx.evalXPath(instr.Select); err != nil {
			return fmt.Errorf("xsl:perform-sort select='%s': %w", instr.Select, err)
		}
	} else if items, err = ctx.evalSequence(instr.Children); err != nil {
		return err
	}
	if items, err = ctx.sortItems(items, instr.Sorts); err != nil {
		return err
	}
	return ctx.appendSequence(items)
}

func (instr *XSLIf) Execute(ctx *TransformContext) error {
	result, err := ctx.evalXPath(instr.Test)
	if err != nil {
		return fmt.Errorf("xsl:if test='%s': %w", instr.Test, err)
	}
	boolVal, err := goxpath.BooleanValue(result)
	if err != nil {
		return err
	}
	if !boolVal {
		return nil
	}
	return ctx.executeAll(instr.Children)
}

func (instr *XSLChoose) Execute(ctx *TransformContext) error {
	for _, when := range instr.When {
		var result goxpath.Sequence
		err := ctx.withStaticContext("", when.scope, func() (err error) {
			result, err = ctx.evalXPath(when.Test)
			return err
		})
		if err != nil {
			return locate(fmt.Errorf("xsl:when test='%s': %w", when.Test, err), when.location)
		}
		boolVal, err := goxpath.BooleanValue(result)
		if err != nil {
			return err
		}
		if boolVal {
			return ctx.withStaticContext("", when.scope, func() error {
				return ctx.executeAll(when.Children)
			})
		}
	}
	// No xsl:when matched → execute xsl:otherwise if present.
	return ctx.executeAll(instr.Otherwise)
}

// variableContent evaluates the sequence constructor of a variable. Without
// "as" the value is a temporary tree: a document node whose content follows
// the rules for node content (§5.7.1, §9.4). With "as" it is the sequence of
// items, to be coerced by the caller.
func (ctx *TransformContext) variableContent(children []Instruction, tree bool) (goxpath.Sequence, error) {
	if !tree {
		return ctx.evalSequence(children)
	}
	return ctx.treeContent(func() error { return ctx.executeAll(children) })
}

// treeContent returns a document node with the content that body writes.
func (ctx *TransformContext) treeContent(body func() error) (goxpath.Sequence, error) {
	doc := &goxml.XMLDocument{BaseURI: ctx.baseURI()}
	ctx.pushOutput(doc)
	defer ctx.popOutput()
	if err := body(); err != nil {
		return nil, err
	}
	finishTree(doc)
	return goxpath.Sequence{doc}, nil
}

func (instr *XSLVariable) Execute(ctx *TransformContext) error {
	val, err := instr.value(ctx)
	if err != nil {
		return err
	}
	ctx.declareVariable(instr.Name, val)
	return nil
}

// value evaluates the variable.
func (instr *XSLVariable) value(ctx *TransformContext) (goxpath.Sequence, error) {
	val, err := ctx.evalBinding(instr.Select, instr.Children, instr.As, "XTTE0570")
	if err != nil {
		return nil, fmt.Errorf("xsl:variable name='%s': %w", instr.Name, err)
	}
	return val, nil
}

func (instr *XSLCopyOf) Execute(ctx *TransformContext) error {
	result, err := ctx.evalXPath(instr.Select)
	if err != nil {
		return fmt.Errorf("xsl:copy-of select='%s': %w", instr.Select, err)
	}
	for _, item := range result {
		if n, ok := item.(goxml.XMLNode); ok {
			item = copyNode(n)
		}
		if err := ctx.appendItem(item); err != nil {
			return fmt.Errorf("xsl:copy-of select='%s': %w", instr.Select, err)
		}
	}
	return nil
}

func (instr *XSLSequence) Execute(ctx *TransformContext) error {
	result, err := ctx.evalXPath(instr.Select)
	if err != nil {
		return fmt.Errorf("xsl:sequence select='%s': %w", instr.Select, err)
	}
	if err := ctx.appendSequence(result); err != nil {
		return fmt.Errorf("xsl:sequence select='%s': %w", instr.Select, err)
	}
	return nil
}

func (instr *XSLElement) Execute(ctx *TransformContext) error {
	name, uri, err := instr.resolveName(ctx)
	if err != nil {
		return err
	}
	elt := goxml.NewElement()
	elt.Prefix, elt.Name = name.prefix, name.local
	if uri != "" {
		elt.Namespaces[elt.Prefix] = uri
	}
	inheritDefaultNamespace(ctx.output(), elt)

	// The prefix of this element is not a namespace node, see declareNamespace.
	defer func(prev *goxml.Element) { ctx.freePrefix = prev }(ctx.freePrefix)
	ctx.freePrefix = elt

	ctx.output().Append(elt)

	ctx.pushOutput(elt)
	if err := ctx.applyAttributeSets(instr.UseAttributeSets); err != nil {
		return err
	}
	if err := ctx.executeAll(instr.Children); err != nil {
		return err
	}
	ctx.popOutput()

	return nil
}

// lexicalQName is a QName with the prefix that it has in the stylesheet.
type lexicalQName struct {
	prefix, local string
}

// resolveName returns the name and the namespace of the new element. The prefix
// in the name attribute is a proposal if there is a namespace attribute.
func (instr *XSLElement) resolveName(ctx *TransformContext) (name lexicalQName, uri string, err error) {
	str, err := ctx.evalAVT(instr.Name)
	if err != nil {
		return name, "", fmt.Errorf("xsl:element name: %w", err)
	}
	str = strings.TrimSpace(str)
	before, after, hasPrefix := strings.Cut(str, ":")
	if hasPrefix {
		name = lexicalQName{before, after}
	} else {
		name = lexicalQName{"", str}
	}
	if !isNCName(name.local) || hasPrefix && !isNCName(name.prefix) {
		return name, "", fmt.Errorf("XTDE0820: xsl:element name='%s' is not a valid name", str)
	}
	if instr.Namespace == nil {
		if name.prefix == "xml" {
			return name, xmlNS, nil
		}
		uri, ok := instr.inScope[name.prefix]
		if !ok && hasPrefix {
			return name, "", fmt.Errorf("XTDE0830: xsl:element name='%s': the prefix is not declared", str)
		}
		return name, uri, nil
	}
	if uri, err = ctx.evalAVT(*instr.Namespace); err != nil {
		return name, "", fmt.Errorf("xsl:element namespace: %w", err)
	}
	switch {
	case uri == xmlnsNS:
		return name, "", fmt.Errorf("XTDE0835: xsl:element namespace='%s' is not allowed", uri)
	case uri == "":
		name.prefix = ""
	case uri == xmlNS:
		name.prefix = "xml"
	case name.prefix == "xml" || name.prefix == "xmlns":
		name.prefix = "ns"
	}
	return name, uri, nil
}

func (instr *XSLComment) Execute(ctx *TransformContext) error {
	var text string
	if instr.Select != "" {
		result, err := ctx.evalXPath(instr.Select)
		if err != nil {
			return fmt.Errorf("xsl:comment select='%s': %w", instr.Select, err)
		}
		text = joinSimpleContent(result, " ")
	} else if len(instr.Children) > 0 {
		var err error
		if text, err = ctx.evalSimpleContent(instr.Children, ""); err != nil {
			return err
		}
	}
	ctx.output().Append(goxml.Comment{Contents: text})
	return nil
}

func (instr *XSLProcessingInstruction) Execute(ctx *TransformContext) error {
	name, err := ctx.evalAVT(instr.Name)
	if err != nil {
		return fmt.Errorf("xsl:processing-instruction name: %w", err)
	}

	var text string
	if instr.Select != "" {
		result, err := ctx.evalXPath(instr.Select)
		if err != nil {
			return fmt.Errorf("xsl:processing-instruction select='%s': %w", instr.Select, err)
		}
		text = joinSimpleContent(result, " ")
	} else if len(instr.Children) > 0 {
		var err error
		if text, err = ctx.evalSimpleContent(instr.Children, ""); err != nil {
			return err
		}
	}

	ctx.output().Append(goxml.ProcInst{Target: name, Inst: []byte(text)})
	return nil
}

func (instr *XSLMessage) Execute(ctx *TransformContext) error {
	var text string
	code := goxpath.XSQName{Namespace: goxpath.ErrorNamespace, Prefix: "err", Localname: "XTMM9000"}
	var content goxpath.Sequence
	terminate, err := instr.terminates(ctx)
	if err != nil {
		return err
	}
	err = ctx.attempt(func() (err error) {
		if terminate && instr.ErrorCode != nil {
			if code, err = instr.errorCode(ctx, code); err != nil {
				return err
			}
		}
		if instr.Select != "" {
			result, err := ctx.evalXPath(instr.Select)
			if err != nil {
				return fmt.Errorf("xsl:message select='%s': %w", instr.Select, err)
			}
			text = joinSimpleContent(result, " ")
			if terminate {
				// A document node with this content, if there can be one.
				content, _ = ctx.treeContent(func() error { return ctx.appendSequence(result) })
			}
		} else if len(instr.Children) > 0 {
			// The message is a document node with this content.
			doc, err := ctx.variableContent(instr.Children, true)
			if err != nil {
				return err
			}
			text, content = doc.Stringvalue(), doc
		}
		return nil
	})
	if err != nil {
		if !terminate {
			// Per XSLT 3.0 spec, dynamic errors in non-terminating
			// xsl:message must not cause the transformation to fail.
			return nil
		}
		return err
	}

	if ctx.MessageHandler != nil {
		ctx.MessageHandler(text, terminate)
	} else {
		fmt.Fprintf(ctx.MessageWriter(), "XSLT message: %s\n", text)
	}

	if terminate {
		return &goxpath.XPathError{
			Code:        code.Localname,
			Name:        &code,
			Description: "xsl:message terminate='yes': " + text,
			Value:       content,
		}
	}
	return nil
}

// terminates returns the value of the terminate attribute.
func (instr *XSLMessage) terminates(ctx *TransformContext) (bool, error) {
	value, err := ctx.evalAVT(instr.Terminate)
	if err != nil {
		return false, fmt.Errorf("xsl:message terminate: %w", err)
	}
	switch strings.TrimSpace(value) {
	case "yes", "true", "1":
		return true, nil
	case "", "no", "false", "0":
		return false, nil
	}
	return false, fmt.Errorf("XTDE0030: xsl:message terminate='%s' is not a valid xs:boolean value", value)
}

// errorCode returns the value of the error-code attribute. If it is not the name
// of an error, this is no error, and the code is the default one.
func (instr *XSLMessage) errorCode(ctx *TransformContext, def goxpath.XSQName) (goxpath.XSQName, error) {
	str, err := ctx.evalAVT(*instr.ErrorCode)
	if err != nil {
		return def, fmt.Errorf("xsl:message error-code: %w", err)
	}
	str = strings.TrimSpace(str)
	name, ok := canonicalVariableName(str, ctx.XPath.Ctx.Namespaces)
	if !ok {
		return def, nil
	}
	code := goxpath.XSQName{Localname: name}
	if rest, found := strings.CutPrefix(name, "Q{"); found {
		code.Namespace, code.Localname, _ = strings.Cut(rest, "}")
		if prefix, _, found := strings.Cut(str, ":"); found && !strings.HasPrefix(str, "Q{") {
			code.Prefix = prefix
		}
	}
	if !isValidName(code.Localname) {
		return def, nil
	}
	return code, nil
}

// --------------------------------------------------------------------------
// XSLAnalyzeString
// --------------------------------------------------------------------------

func (instr *XSLAnalyzeString) Execute(ctx *TransformContext) error {
	// 1. Evaluate select → input string.
	result, err := ctx.evalXPath(instr.Select)
	if err != nil {
		return fmt.Errorf("xsl:analyze-string select='%s': %w", instr.Select, err)
	}
	input := result.Stringvalue()

	// 2. Evaluate regex AVT → pattern string.
	pattern, err := ctx.evalAVT(instr.Regex)
	if err != nil {
		return fmt.Errorf("xsl:analyze-string regex: %w", err)
	}

	// 3. Evaluate flags AVT and compile the regex.
	flags, err := ctx.evalAVT(instr.Flags)
	if err != nil {
		return fmt.Errorf("xsl:analyze-string flags: %w", err)
	}
	re, err := goxpath.CompileRegex(pattern, flags)
	if err != nil {
		code := "XTDE1140"
		var xpErr *goxpath.XPathError
		if errors.As(err, &xpErr) && xpErr.Code == "FORX0001" {
			code = "XTDE1145"
		}
		return fmt.Errorf("%s: xsl:analyze-string regex='%s' flags='%s': %w", code, pattern, flags, err)
	}

	// 4. Find all matches with subgroup positions.
	matches := re.FindAllStringSubmatchIndex(input, -1)

	// Save/restore Store for regex-groups.
	if ctx.XPath.Ctx.Store == nil {
		ctx.XPath.Ctx.Store = make(map[any]any)
	}
	prevGroups := ctx.XPath.Ctx.Store["regex-groups"]

	// 5. Build the sequence of segments (alternating non-matching and matching)
	// so we can assign correct position()/last() values.
	type segment struct {
		text     string
		matching bool
		match    []int // submatch indices (only for matching segments)
	}
	var segments []segment
	pos := 0
	for _, match := range matches {
		matchStart := match[0]
		matchEnd := match[1]
		if pos < matchStart {
			segments = append(segments, segment{text: input[pos:matchStart], matching: false})
		}
		segments = append(segments, segment{text: input[matchStart:matchEnd], matching: true, match: match})
		pos = matchEnd
	}
	if pos < len(input) {
		segments = append(segments, segment{text: input[pos:], matching: false})
	}

	prevSize := ctx.XPath.Ctx.Size()
	prevPos := ctx.XPath.Ctx.Pos
	totalSegments := len(segments)

	for segIdx, seg := range segments {
		ctx.XPath.Ctx.Pos = segIdx + 1
		ctx.XPath.Ctx.SetSize(totalSegments)

		if !seg.matching && len(instr.NonMatching) > 0 {
			prevNode := ctx.CurrentNode
			prevItem := ctx.CurrentItem
			ctx.CurrentItem = seg.text
			if err := ctx.executeAll(instr.NonMatching); err != nil {
				ctx.CurrentNode = prevNode
				ctx.CurrentItem = prevItem
				ctx.XPath.Ctx.Store["regex-groups"] = prevGroups
				ctx.XPath.Ctx.Pos = prevPos
				ctx.XPath.Ctx.SetSize(prevSize)
				return err
			}
			ctx.CurrentNode = prevNode
			ctx.CurrentItem = prevItem
		}

		if seg.matching && len(instr.Matching) > 0 {
			numGroups := len(seg.match)/2 - 1
			groups := make([]string, numGroups+1)
			groups[0] = seg.text
			for g := 1; g <= numGroups; g++ {
				start := seg.match[2*g]
				end := seg.match[2*g+1]
				if start >= 0 && end >= 0 {
					groups[g] = input[start:end]
				}
			}
			ctx.XPath.Ctx.Store["regex-groups"] = groups

			prevNode := ctx.CurrentNode
			prevItem := ctx.CurrentItem
			ctx.CurrentItem = seg.text
			if err := ctx.executeAll(instr.Matching); err != nil {
				ctx.CurrentNode = prevNode
				ctx.CurrentItem = prevItem
				ctx.XPath.Ctx.Store["regex-groups"] = prevGroups
				ctx.XPath.Ctx.Pos = prevPos
				ctx.XPath.Ctx.SetSize(prevSize)
				return err
			}
			ctx.CurrentNode = prevNode
			ctx.CurrentItem = prevItem
		}
	}

	ctx.XPath.Ctx.Pos = prevPos
	ctx.XPath.Ctx.SetSize(prevSize)

	// Restore previous regex-groups.
	ctx.XPath.Ctx.Store["regex-groups"] = prevGroups

	return nil
}

// --------------------------------------------------------------------------
// XSLNumber
// --------------------------------------------------------------------------

func (instr *XSLNumber) Execute(ctx *TransformContext) error {
	// Determine the source node for counting.
	sourceNode := ctx.CurrentNode
	if instr.Select == "" && sourceNode == nil {
		return fmt.Errorf("XTTE0990: xsl:number requires a context node")
	}
	if instr.Select != "" {
		result, err := ctx.evalXPath(instr.Select)
		if err != nil {
			return fmt.Errorf("xsl:number select='%s': %w", instr.Select, err)
		}
		nodes := sequenceToNodes(result)
		if len(nodes) == 0 {
			return nil
		}
		sourceNode = nodes[0]
	}

	var numbers []int

	if instr.Value != "" {
		// Direct value expression.
		prevNode := ctx.CurrentNode
		ctx.CurrentNode = sourceNode
		nums, err := numberValue(ctx, instr.Value)
		ctx.CurrentNode = prevNode
		if err != nil {
			return err
		}
		numbers = nums
	} else {
		// Count-based numbering: use pre-compiled patterns from compile time.
		countPat := instr.CountPat
		if countPat == nil {
			countPat = defaultCountPattern(sourceNode)
		}

		fromPat := instr.FromPat

		mc := ctx.MatchCtx

		switch instr.Level {
		case "single":
			numbers = numberSingle(sourceNode, countPat, fromPat, mc)
		case "multiple":
			numbers = numberMultiple(sourceNode, countPat, fromPat, mc)
		case "any":
			numbers = numberAny(sourceNode, countPat, fromPat, mc)
		default:
			return fmt.Errorf("xsl:number: unsupported level='%s'", instr.Level)
		}
	}

	if len(numbers) == 0 {
		return nil
	}

	text := formatNumbers(numbers, instr.Format)
	if text != "" {
		ctx.output().Append(goxml.CharData{Contents: text})
	}
	return nil
}

// --------------------------------------------------------------------------
// XSLMap + XSLMapEntry
// --------------------------------------------------------------------------

// BuildMap evaluates the content, a sequence of maps that xsl:map-entry and
// other instructions return, and merges the maps into one.
func (instr *XSLMap) BuildMap(ctx *TransformContext) (*goxpath.XPathMap, error) {
	items, err := ctx.evalSequence(instr.Children)
	if err != nil {
		return nil, err
	}
	m := &goxpath.XPathMap{}
	seen := make(map[string]bool)
	for _, item := range items {
		part, ok := item.(*goxpath.XPathMap)
		if !ok {
			return nil, fmt.Errorf("XTTE3375: the content of xsl:map must be a sequence of maps, got %T", item)
		}
		for _, entry := range part.Entries {
			key := atomicKey(entry.Key, nil)
			if seen[key] {
				return nil, fmt.Errorf("XTDE3365: duplicate key '%s' in xsl:map", goxpath.ItemStringvalue(entry.Key))
			}
			seen[key] = true
			m.Entries = append(m.Entries, entry)
		}
	}
	return m, nil
}

func (instr *XSLMap) Execute(ctx *TransformContext) error {
	m, err := instr.BuildMap(ctx)
	if err != nil {
		return err
	}
	return ctx.appendItem(m)
}

// Execute returns a map with a single entry.
func (instr *XSLMapEntry) Execute(ctx *TransformContext) error {
	keyResult, err := ctx.evalXPath(instr.Key)
	if err != nil {
		return fmt.Errorf("xsl:map-entry key='%s': %w", instr.Key, err)
	}
	if keyResult, err = anyAtomicType.Convert(keyResult); err != nil {
		return fmt.Errorf("xsl:map-entry key='%s': %w", instr.Key, err)
	}
	if len(keyResult) != 1 {
		return fmt.Errorf("XPTY0004: xsl:map-entry key='%s': one atomic value expected, got %d", instr.Key, len(keyResult))
	}
	key := keyResult[0]
	var value goxpath.Sequence
	if instr.Select != "" {
		value, err = ctx.evalXPath(instr.Select)
		if err != nil {
			return fmt.Errorf("xsl:map-entry select='%s': %w", instr.Select, err)
		}
	} else if value, err = ctx.evalSequence(instr.Children); err != nil {
		return err
	}
	return ctx.appendItem(&goxpath.XPathMap{Entries: []goxpath.MapEntry{{Key: key, Value: value}}})
}

// --------------------------------------------------------------------------
// XSLResultDocument — redirect output to a secondary document
// --------------------------------------------------------------------------

func (instr *XSLResultDocument) Execute(ctx *TransformContext) error {
	href, err := ctx.evalAVT(instr.Href)
	if err != nil {
		return fmt.Errorf("xsl:result-document href: %w", err)
	}

	if ctx.temporary > 0 {
		return fmt.Errorf("XTDE1480: xsl:result-document is not allowed in a variable, a parameter, a function or a key")
	}
	output, err := instr.outputInstance(ctx)
	if err != nil {
		return err
	}
	if _, dup := ctx.SecondaryDocuments[href]; dup || href == "" && ctx.explicitPrimary != nil {
		return fmt.Errorf("XTDE1490: xsl:result-document writes twice to the URI '%s'", href)
	}

	base := ctx.baseURI()
	if href != "" {
		if uri, err := resolveURI(base, href); err == nil {
			base = uri
		}
	}
	r := newResultDocument(output, base)
	// The document is stored before it is complete, so that its content cannot
	// write to the same URI. Without href, it is the primary result.
	if href == "" {
		ctx.explicitPrimary = r
	} else {
		ctx.SecondaryDocuments[href] = r.doc
	}
	ctx.pushOutput(r.appender())
	err = ctx.executeAll(instr.Children)
	ctx.popOutput()
	if err != nil {
		// xsl:try may recover from the error.
		if href == "" {
			ctx.explicitPrimary = nil
		} else {
			delete(ctx.SecondaryDocuments, href)
		}
		return err
	}
	if href == "" {
		return nil
	}
	items, props := r.finish(ctx)
	ctx.secondaryOutputs[href] = props
	if items != nil {
		ctx.SecondaryDocuments[href] = r.doc // finish may replace it
		ctx.secondaryItems[href] = items
	}
	return nil
}

// Execute implements xsl:source-document by loading the document referenced
// by href and executing the children with that document as context node.
func (instr *XSLSourceDocument) Execute(ctx *TransformContext) error {
	href, err := ctx.evalAVT(instr.Href)
	if err != nil {
		return fmt.Errorf("xsl:source-document href: %w", err)
	}
	if href == "" {
		return fmt.Errorf("xsl:source-document: href is empty")
	}

	doc, err := ctx.loadDocument(href, ctx.baseURI())
	if err != nil {
		return fmt.Errorf("xsl:source-document href='%s': %w", href, err)
	}

	// Save current context.
	prevNode := ctx.CurrentNode
	prevItem := ctx.CurrentItem
	prevPos := ctx.XPath.Ctx.Pos
	prevSize := ctx.XPath.Ctx.Size()
	prevSeq := ctx.XPath.Ctx.GetContextSequence()

	// Set loaded document as context.
	ctx.CurrentNode = doc
	ctx.CurrentItem = nil
	ctx.XPath.Ctx.SetContextSequence(goxpath.Sequence{doc})
	ctx.XPath.Ctx.Pos = 1
	ctx.XPath.Ctx.SetSize(1)

	// Execute children.
	if err := ctx.executeAll(instr.Children); err != nil {
		ctx.CurrentNode = prevNode
		ctx.CurrentItem = prevItem
		ctx.XPath.Ctx.SetContextSequence(prevSeq)
		ctx.XPath.Ctx.Pos = prevPos
		ctx.XPath.Ctx.SetSize(prevSize)
		return err
	}

	// Restore context.
	ctx.CurrentNode = prevNode
	ctx.CurrentItem = prevItem
	ctx.XPath.Ctx.SetContextSequence(prevSeq)
	ctx.XPath.Ctx.Pos = prevPos
	ctx.XPath.Ctx.SetSize(prevSize)
	return nil
}

// Execute implements xsl:try by executing the try body and catching errors.
func (instr *XSLTry) Execute(ctx *TransformContext) error {
	// The result counts only if there is no error.
	var list *itemList
	tryErr := ctx.attempt(func() (err error) {
		list, err = ctx.collectItems(func(*itemList) error {
			return runSelectOrChildren(ctx, instr.Select, instr.Children)
		})
		return err
	})
	if tryErr == nil || isIterateSignal(tryErr) {
		for _, item := range list.items {
			if err := ctx.transferItem(item); err != nil {
				return err
			}
		}
		return tryErr
	}

	// Find matching catch clause.
	tryErr = locate(tryErr, instr.location) // for an error in select
	info := newErrorInfo(tryErr)
	for i := range instr.Catches {
		catch := &instr.Catches[i]
		if catch.catches(info.code) {
			return ctx.withStaticContext("", catch.scope, func() error { return catch.execute(ctx, &info) })
		}
	}

	// No matching catch — propagate the error.
	return tryErr
}

// Execute implements a generic sequence constructor.
func (instr *XSLSequenceConstructor) Execute(ctx *TransformContext) error {
	return ctx.executeAll(instr.Children)
}

// Execute implements xsl:namespace by adding a namespace declaration to the
// current output element.
func (instr *XSLNamespace) Execute(ctx *TransformContext) error {
	prefix, err := ctx.evalAVT(instr.Name)
	if err != nil {
		return fmt.Errorf("xsl:namespace name: %w", err)
	}

	var uri string
	if instr.Select != "" {
		result, err := ctx.evalXPath(instr.Select)
		if err != nil {
			return fmt.Errorf("xsl:namespace select='%s': %w", instr.Select, err)
		}
		uri = result.Stringvalue()
	} else if len(instr.Children) > 0 {
		var err error
		if uri, err = ctx.evalSimpleContent(instr.Children, ""); err != nil {
			return err
		}
	}

	// Add namespace to current output element, or create a namespace node
	// if the output target is not an element (e.g. inside xsl:variable body).
	if elt, ok := ctx.output().(*goxml.Element); ok {
		return ctx.declareNamespace(elt, prefix, uri)
	}
	ctx.output().Append(goxml.NamespaceNode{
		ID:     goxml.NewID(),
		Prefix: prefix,
		URI:    uri,
	})
	return nil
}

// --------------------------------------------------------------------------
// evalAVT evaluates an Attribute Value Template.
// --------------------------------------------------------------------------

func (tc *TransformContext) evalAVT(avt AVT) (string, error) {
	// Fast path: single static part.
	if len(avt.Parts) == 1 && avt.Parts[0].Expr == "" {
		return avt.Parts[0].Text, nil
	}
	var sb strings.Builder
	for _, part := range avt.Parts {
		if part.Expr != "" {
			result, err := tc.evalXPath(part.Expr)
			if err != nil {
				return "", fmt.Errorf("AVT expression {%s}: %w", part.Expr, err)
			}
			// Simple content with a space as separator (§5.6.1).
			sb.WriteString(joinSimpleContent(result, " "))
		} else {
			sb.WriteString(part.Text)
		}
	}
	return sb.String(), nil
}

// --------------------------------------------------------------------------
// XSLCopy — shallow copy
// --------------------------------------------------------------------------

func (instr *XSLCopy) Execute(ctx *TransformContext) error {
	if ctx.CurrentItem != nil {
		return ctx.appendItem(ctx.CurrentItem)
	}
	if ctx.CurrentNode == nil {
		return nil
	}
	switch n := ctx.CurrentNode.(type) {
	case *goxml.Element:
		elt := goxml.NewElement()
		elt.Name = n.Name
		elt.Prefix = n.Prefix
		maps.Copy(elt.Namespaces, n.Namespaces)
		inheritDefaultNamespace(ctx.output(), elt)
		ctx.output().Append(elt)
		ctx.pushOutput(elt)
		if err := ctx.applyAttributeSets(instr.UseAttributeSets); err != nil {
			return err
		}
		if err := ctx.executeAll(instr.Children); err != nil {
			return err
		}
		ctx.popOutput()
	case *goxml.Attribute:
		switch out := ctx.output().(type) {
		case *goxml.Element:
			out.SetAttribute(xml.Attr{
				Name:  xml.Name{Local: n.Name, Space: n.Namespace},
				Value: n.Value,
			})
		case *itemList:
			out.Append(copyNode(n))
		}
	case goxml.CharData:
		ctx.output().Append(goxml.CharData{Contents: n.Contents})
	case goxml.Comment:
		ctx.output().Append(goxml.Comment{Contents: n.Contents})
	case goxml.ProcInst:
		ctx.output().Append(goxml.ProcInst{Target: n.Target, Inst: n.Inst})
	case *goxml.XMLDocument:
		return ctx.constructDocument(func() error {
			return ctx.executeAll(instr.Children)
		})
	}
	return nil
}

// --------------------------------------------------------------------------
// XSLAttribute
// --------------------------------------------------------------------------

func (instr *XSLAttribute) Execute(ctx *TransformContext) error {
	name, err := ctx.evalAVT(instr.Name)
	if err != nil {
		return fmt.Errorf("xsl:attribute name: %w", err)
	}

	var value string
	if instr.Select != "" {
		result, err := ctx.evalXPath(instr.Select)
		if err != nil {
			return fmt.Errorf("xsl:attribute select='%s': %w", instr.Select, err)
		}
		sep := " "
		if instr.Separator != nil {
			if sep, err = ctx.evalAVT(*instr.Separator); err != nil {
				return fmt.Errorf("xsl:attribute separator: %w", err)
			}
		}
		value = joinSimpleContent(result, sep)
	} else if len(instr.Children) > 0 {
		sep := ""
		if instr.Separator != nil {
			if sep, err = ctx.evalAVT(*instr.Separator); err != nil {
				return fmt.Errorf("xsl:attribute separator: %w", err)
			}
		}
		if value, err = ctx.evalSimpleContent(instr.Children, sep); err != nil {
			return err
		}
	}

	output := ctx.output()
	switch o := output.(type) {
	case *goxml.Element:
		return ctx.setAttribute(o, instr, name, value)
	case *goxml.XMLDocument:
		// If the output is a document, try to find the last element child.
		for i := len(o.Children()) - 1; i >= 0; i-- {
			if elt, ok := o.Children()[i].(*goxml.Element); ok {
				return ctx.setAttribute(elt, instr, name, value)
			}
		}
		return ctx.appendStandaloneAttribute(instr, name, value)
	case *itemList:
		return ctx.appendStandaloneAttribute(instr, name, value)
	default:
		return fmt.Errorf("xsl:attribute '%s': output is not an element (%T)", name, output)
	}
}

// setAttribute sets the attribute that instr creates on elt. If the attribute
// has a namespace, elt gets a declaration for the prefix (XSLT 3.0 §11.3).
func (ctx *TransformContext) setAttribute(elt *goxml.Element, instr *XSLAttribute, name, value string) error {
	attr, err := ctx.newAttribute(instr, name, value)
	if err != nil {
		return err
	}
	if attr.Namespace == "" {
		elt.SetAttribute(xml.Attr{Name: xml.Name{Local: attr.Name}, Value: value})
		return nil
	}
	attr.Prefix = declareAttributePrefix(elt, attr.Prefix, attr.Namespace)
	// SetAttribute would make the prefix a part of the name.
	elt.Append(attr)
	return nil
}

// newAttribute returns the attribute that instr creates. The namespace is the
// value of the attribute namespace or belongs to the prefix in name.
func (ctx *TransformContext) newAttribute(instr *XSLAttribute, name, value string) (*goxml.Attribute, error) {
	attr := &goxml.Attribute{Name: name, Value: value}
	if rest, ok := strings.CutPrefix(name, "Q{"); ok {
		if attr.Namespace, attr.Name, ok = strings.Cut(rest, "}"); !ok {
			return nil, fmt.Errorf("XTDE0850: xsl:attribute: '%s' is not a valid name", name)
		}
	} else if prefix, local, ok := strings.Cut(name, ":"); ok {
		attr.Prefix, attr.Name = prefix, local
	}
	if len(instr.Namespace.Parts) == 0 {
		switch {
		case name == "xmlns":
			return nil, fmt.Errorf("XTDE0855: xsl:attribute: the name must not be xmlns")
		case attr.Prefix == "xml":
			attr.Namespace = xmlNS
		case attr.Prefix != "":
			var ok bool
			if attr.Namespace, ok = instr.namespaces[attr.Prefix]; !ok {
				return nil, fmt.Errorf("XTDE0860: xsl:attribute name='%s': the prefix is not declared", name)
			}
		}
		return attr, nil
	}
	uri, err := ctx.evalAVT(instr.Namespace)
	if err != nil {
		return nil, fmt.Errorf("xsl:attribute namespace: %w", err)
	}
	if attr.Namespace = uri; uri == "" {
		attr.Prefix = ""
	}
	return attr, nil
}

// declareAttributePrefix returns a prefix that is bound to uri on elt, and
// declares it if necessary. This is the requested prefix, unless it is empty,
// reserved or bound to another namespace on elt.
func declareAttributePrefix(elt *goxml.Element, prefix, uri string) string {
	if uri == xmlNS {
		return "xml"
	}
	free := func(p string) bool {
		if bound, ok := elt.Namespaces[p]; ok {
			return bound == uri
		}
		// The element may use a prefix without a declaration of its own.
		return p != elt.Prefix
	}
	switch prefix {
	case "":
		// Prefer a prefix that elt already has for the namespace.
		for _, p := range slices.Sorted(maps.Keys(elt.Namespaces)) {
			if p != "" && elt.Namespaces[p] == uri {
				return p
			}
		}
		prefix = "ns"
	case "xml", "xmlns":
		prefix = "ns"
	}
	candidate := prefix
	for i := 1; !free(candidate); i++ {
		candidate = fmt.Sprintf("%s_%d", prefix, i)
	}
	elt.Namespaces[candidate] = uri
	return candidate
}

// appendStandaloneAttribute appends an attribute node without a parent.
func (ctx *TransformContext) appendStandaloneAttribute(instr *XSLAttribute, name, value string) error {
	attr, err := ctx.newAttribute(instr, name, value)
	if err != nil {
		return err
	}
	ctx.output().Append(attr)
	return nil
}

// --------------------------------------------------------------------------
// XSLCallTemplate
// --------------------------------------------------------------------------

func (instr *XSLCallTemplate) Execute(ctx *TransformContext) error {
	ctx.recursionDepth++
	if ctx.recursionDepth > maxRecursionDepth {
		ctx.recursionDepth--
		return fmt.Errorf("XTDE0560: call-template recursion depth exceeds %d", maxRecursionDepth)
	}
	defer func() { ctx.recursionDepth-- }()
	tmpl, ok := ctx.Stylesheet.NamedTemplates[instr.Name]
	if !ok {
		return fmt.Errorf("xsl:call-template: no template named '%s'", instr.Name)
	}

	// Evaluate with-param values in the caller's context.
	paramValues, tunnel, err := ctx.evalWithParams(instr.WithParams)
	if err != nil {
		return err
	}
	defer ctx.enterTemplate(tunnel)()

	defer ctx.enterGlobalScope()()

	// Set template parameters: with-param overrides, then defaults.
	if err := ctx.bindTemplateParams(tmpl, paramValues); err != nil {
		return err
	}
	return ctx.ExecuteTemplate(tmpl)
}

// asciiCaseOrderCollation implements goxpath.Collation by comparing strings
// case-insensitively under ASCII rules and breaking ties on case according to
// the XSLT @case-order attribute. It is used as a pragmatic fallback when
// xsl:sort sets @case-order but no UCA-capable @collation is available.
type asciiCaseOrderCollation struct {
	caseOrder string // "upper-first" or "lower-first"
}

func (c asciiCaseOrderCollation) URI() string {
	return "urn:goxslt:case-order:" + c.caseOrder
}

func (c asciiCaseOrderCollation) Compare(a, b string) int {
	la := strings.ToLower(a)
	lb := strings.ToLower(b)
	if cmp := strings.Compare(la, lb); cmp != 0 {
		return cmp
	}
	ra := []rune(a)
	rb := []rune(b)
	minLen := min(len(rb), len(ra))
	for i := range minLen {
		if ra[i] == rb[i] {
			continue
		}
		aUpper := ra[i] >= 'A' && ra[i] <= 'Z'
		bUpper := rb[i] >= 'A' && rb[i] <= 'Z'
		if aUpper != bUpper {
			if c.caseOrder == "upper-first" {
				if aUpper {
					return -1
				}
				return 1
			}
			if aUpper {
				return 1
			}
			return -1
		}
		if ra[i] < rb[i] {
			return -1
		}
		return 1
	}
	return len(ra) - len(rb)
}

func (c asciiCaseOrderCollation) Equal(a, b string) bool { return c.Compare(a, b) == 0 }
func (c asciiCaseOrderCollation) Contains(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}
func (c asciiCaseOrderCollation) StartsWith(s, p string) bool {
	return strings.HasPrefix(strings.ToLower(s), strings.ToLower(p))
}
func (c asciiCaseOrderCollation) EndsWith(s, suf string) bool {
	return strings.HasSuffix(strings.ToLower(s), strings.ToLower(suf))
}
func (c asciiCaseOrderCollation) Key(s string) string { return strings.ToLower(s) }
func (c asciiCaseOrderCollation) SubstringBefore(s, sub string) string {
	if sub == "" {
		return ""
	}
	if i := strings.Index(strings.ToLower(s), strings.ToLower(sub)); i >= 0 {
		return s[:i]
	}
	return ""
}
func (c asciiCaseOrderCollation) SubstringAfter(s, sub string) string {
	if sub == "" {
		return s
	}
	if i := strings.Index(strings.ToLower(s), strings.ToLower(sub)); i >= 0 {
		return s[i+len(sub):]
	}
	return ""
}

// resolveSortCollation maps an xsl:sort declaration to a goxpath.Collation.
//
// Resolution order:
//  1. an explicit @collation URI is used as-is (FOCH0002 if unknown).
//  2. if @case-order is set, an ASCII case-order collation is used; this is
//     the only locale-free way to honor @case-order, since the underlying
//     x/text/collate caseFirst extension is not honored in practice.
//  3. otherwise, if @lang is set, a UCA collation URI is synthesized.
//  4. otherwise the codepoint collation is used. The default-collation attribute
//     does not affect xsl:sort (XSLT 3.0 §3.7.1).
func resolveSortCollation(tc *TransformContext, sk SortKey, caseOrder string) (goxpath.Collation, error) {
	if sk.Collation != "" {
		return goxpath.ResolveCollation(sk.Collation)
	}
	if caseOrder == "upper-first" || caseOrder == "lower-first" {
		return asciiCaseOrderCollation{caseOrder: caseOrder}, nil
	}
	if sk.Lang != "" {
		return goxpath.ResolveCollation(goxpath.UCACollationURI + "?lang=" + sk.Lang)
	}
	return goxpath.CodepointCollation(), nil
}

// evalBinding evaluates the value of a variable-binding element (xsl:variable,
// xsl:param, xsl:with-param; XSLT 3.0 §9.3). Content without "as" gives a
// document node, content with "as" a sequence. Without select and content, the
// value is a zero-length string, or the empty sequence if there is an "as".
// A value that does not match "as" is an error with the given code.
func (ctx *TransformContext) evalBinding(sel string, children []Instruction, as *SequenceType, code string) (goxpath.Sequence, error) {
	var val goxpath.Sequence
	var err error
	switch {
	case sel != "":
		if val, err = ctx.evalXPath(sel); err != nil {
			err = fmt.Errorf("select='%s': %w", sel, err)
		}
	case len(children) > 0:
		// xsl:map produces a map, which cannot be the content of a tree.
		_, isMap := unwrapStaticContext(children[0]).(*XSLMap)
		ctx.temporary++
		defer func() { ctx.temporary-- }()
		val, err = ctx.variableContent(children, as == nil && !(isMap && len(children) == 1))
	case as == nil:
		val = goxpath.Sequence{""}
	}
	if err != nil {
		return nil, err
	}
	if as != nil {
		return coerceSequence(as, val, code)
	}
	return val, nil
}

// evalBindingIn is like evalBinding, with the static scope of the element.
func (ctx *TransformContext) evalBindingIn(scope staticScope, sel string, children []Instruction, as *SequenceType, code string) (val goxpath.Sequence, err error) {
	err = ctx.withStaticContext("", scope, func() error {
		val, err = ctx.evalBinding(sel, children, as, code)
		return err
	})
	return val, err
}

func missingParamError(code, name string) error {
	return fmt.Errorf("%s: no value for the required parameter $%s", code, name)
}

// bindTemplateParams binds the parameters of a template. The defaults have the
// static context of the template, not that of the caller.
func (ctx *TransformContext) bindTemplateParams(tmpl *TemplateBody, values map[string]goxpath.Sequence) error {
	if len(tmpl.Params) == 0 {
		return nil
	}
	return ctx.withStaticContext(tmpl.BaseURI, tmpl.scope, func() error {
		return ctx.bindParams(tmpl.Params, values)
	})
}

// bindParams sets the declared parameters in the current scope: to the
// supplied value, converted to the declared type, or else to the default.
func (ctx *TransformContext) bindParams(params []TemplateParam, values map[string]goxpath.Sequence) error {
	for _, p := range params {
		val, ok := values[p.Name]
		if p.Tunnel != "" {
			val, ok = ctx.tunnelParams[p.Tunnel]
		}
		var err error
		if !ok && p.Required {
			return missingParamError("XTDE0700", p.Name)
		}
		if !ok {
			code := "XTTE0600"
			if p.Select == "" && len(p.Children) == 0 {
				// The default is the empty sequence. If the type does not
				// allow it, the parameter is required.
				code = "XTDE0700"
			}
			val, err = ctx.evalBindingIn(p.scope, p.Select, p.Children, p.As, code)
		} else if p.As != nil {
			val, err = coerceSequence(p.As, val, "XTTE0590")
		}
		if err != nil {
			return locate(fmt.Errorf("xsl:param name='%s': %w", p.Name, err), p.location)
		}
		ctx.XPath.SetVariable(p.Name, val)
	}
	return nil
}

// --------------------------------------------------------------------------
// sortItems sorts items using sort keys.
// --------------------------------------------------------------------------

// itemTime returns the point in time of an xs:dateTime, xs:date or xs:time.
func itemTime(item goxpath.Item) (time.Time, bool) {
	switch t := item.(type) {
	case goxpath.XSDateTime:
		return time.Time(t), true
	case goxpath.XSDate:
		return time.Time(t), true
	case goxpath.XSTime:
		return time.Time(t), true
	}
	return time.Time{}, false
}

// sortItems returns the items in sorted order. It does not change its
// argument, which may be the value of a variable.
func (tc *TransformContext) sortItems(items goxpath.Sequence, sorts []SortKey) (goxpath.Sequence, error) {
	if len(items) == 0 || len(sorts) == 0 {
		return items, nil
	}
	order, err := tc.sortOrder(items, sorts, nil)
	if err != nil {
		return nil, err
	}
	sorted := make(goxpath.Sequence, len(items))
	for i, idx := range order {
		sorted[i] = items[idx]
	}
	return sorted, nil
}

// sortKeyValue evaluates the select attribute or the content of an xsl:sort
// for the current item.
func (tc *TransformContext) sortKeyValue(sk *SortKey) (goxpath.Sequence, error) {
	defer sk.scope.enter(tc.XPath.Ctx)()
	if sk.Select == "" {
		tc.temporary++
		value, err := tc.evalSequence(sk.Children)
		tc.temporary--
		if err != nil {
			return nil, fmt.Errorf("xsl:sort: %w", err)
		}
		return value, nil
	}
	value, err := tc.evalXPath(sk.Select)
	if err != nil {
		return nil, fmt.Errorf("xsl:sort select='%s': %w", sk.Select, err)
	}
	return value, nil
}

// sortOrder returns the indices of the items in sorted order. If prepare is
// not nil, it is called before each evaluation of a sort key, with the index of
// the item, and can change the XPath context.
func (tc *TransformContext) sortOrder(items goxpath.Sequence, sorts []SortKey, prepare func(i int)) ([]int, error) {

	// Resolve AVT values for sort keys (order, data-type, case-order).
	type resolvedSort struct {
		Key         *SortKey
		Order       string
		DataType    string
		CaseOrder   string
		AutoNumeric bool // true if data-type was not explicitly set (auto-detect from result type)
		Coll        goxpath.Collation
	}
	resolve := func(sk *SortKey) (rs resolvedSort, err error) {
		defer sk.scope.enter(tc.XPath.Ctx)()
		order, err := tc.evalAVT(sk.Order)
		if err != nil {
			return rs, fmt.Errorf("xsl:sort order: %w", err)
		}
		if order == "" {
			order = "ascending"
		}
		dataType, err := tc.evalAVT(sk.DataType)
		if err != nil {
			return rs, fmt.Errorf("xsl:sort data-type: %w", err)
		}
		caseOrder, _ := tc.evalAVT(sk.CaseOrder)
		coll, err := resolveSortCollation(tc, *sk, caseOrder)
		if err != nil {
			return rs, err
		}
		return resolvedSort{
			Key: sk, Order: order, DataType: dataType,
			CaseOrder: caseOrder, AutoNumeric: !sk.DataTypeExplicit,
			Coll: coll,
		}, nil
	}
	resolved := make([]resolvedSort, len(sorts))
	for j := range sorts {
		var err error
		if resolved[j], err = resolve(&sorts[j]); err != nil {
			return nil, err
		}
	}

	// Pre-compute sort values for each node and each sort key.
	type sortVal struct {
		str       string
		num       float64
		isNumeric bool
		time      time.Time
		isTime    bool
	}
	vals := make([][]sortVal, len(items))
	origXPCtx := tc.XPath.Ctx
	seqLen := len(items)
	for i, item := range items {
		vals[i] = make([]sortVal, len(sorts))
		prevNode, prevItem := tc.CurrentNode, tc.CurrentItem
		if node, ok := item.(goxml.XMLNode); ok {
			tc.CurrentNode, tc.CurrentItem = node, nil
		} else {
			tc.CurrentItem = item
		}
		for j, rs := range resolved {
			// Use a fresh XPath context for each evaluation to avoid state leaks.
			tc.XPath.Ctx = goxpath.CopyContext(origXPCtx)
			// Set position/size so position() and last() work in sort-key expressions.
			tc.XPath.Ctx.Pos = i + 1
			tc.XPath.Ctx.SetSize(seqLen)
			if prepare != nil {
				prepare(i)
			}
			result, err := tc.sortKeyValue(rs.Key)
			if err != nil {
				tc.CurrentNode, tc.CurrentItem = prevNode, prevItem
				tc.XPath.Ctx = origXPCtx
				return nil, err
			}
			// Detect numeric values: if data-type is explicitly "number" or if
			// it was not set and the result is a numeric type, use numeric sorting.
			isNumeric := rs.DataType == "number"
			if !isNumeric && rs.AutoNumeric && len(result) == 1 {
				switch result[0].(type) {
				case float64, int, goxpath.XSDouble, goxpath.XSFloat, goxpath.XSDecimal, goxpath.XSInteger:
					isNumeric = true
				}
				vals[i][j].time, vals[i][j].isTime = itemTime(result[0])
			}
			s := result.Stringvalue()
			vals[i][j].str = s
			vals[i][j].isNumeric = isNumeric
			if isNumeric {
				f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
				if err != nil {
					// Try direct numeric extraction from result.
					nv, nerr := goxpath.NumberValue(result)
					if nerr != nil {
						f = math.NaN()
					} else {
						f = nv
					}
				}
				vals[i][j].num = f
			}
		}
		tc.CurrentNode, tc.CurrentItem = prevNode, prevItem
	}
	tc.XPath.Ctx = origXPCtx

	// Build indices and sort them (avoids the vals/nodes index mismatch when
	// sort.SliceStable swaps nodes in place).
	indices := make([]int, len(items))
	for i := range indices {
		indices[i] = i
	}
	sort.SliceStable(indices, func(a, b int) bool {
		ia, ib := indices[a], indices[b]
		for j, rs := range resolved {
			va := vals[ia][j]
			vb := vals[ib][j]
			var cmp int
			if va.isNumeric || vb.isNumeric {
				aNaN := math.IsNaN(va.num)
				bNaN := math.IsNaN(vb.num)
				switch {
				case aNaN && bNaN:
					cmp = 0
				case aNaN:
					cmp = -1 // NaN sorts first (before all numbers)
				case bNaN:
					cmp = 1
				case va.num < vb.num:
					cmp = -1
				case va.num > vb.num:
					cmp = 1
				default:
					cmp = 0
				}
			} else if va.isTime && vb.isTime {
				cmp = va.time.Compare(vb.time)
			} else {
				cmp = rs.Coll.Compare(va.str, vb.str)
			}
			if rs.Order == "descending" {
				cmp = -cmp
			}
			if cmp != 0 {
				return cmp < 0
			}
		}
		return false
	})
	return indices, nil
}

// --------------------------------------------------------------------------
// XPath evaluation helper
// --------------------------------------------------------------------------

func (tc *TransformContext) evalXPath(expr string) (goxpath.Sequence, error) {
	if tc.CurrentItem != nil {
		tc.XPath.Ctx.SetContextSequence(goxpath.Sequence{tc.CurrentItem})
		tc.XPath.Ctx.SetCurrentItem(tc.CurrentItem)
	} else {
		tc.XPath.Ctx.SetContextSequence(goxpath.Sequence{tc.CurrentNode})
		tc.XPath.Ctx.SetCurrentItem(tc.CurrentNode)
	}
	// The evaluation may change the position and the size.
	xpCtx := tc.XPath.Ctx
	pos, size := xpCtx.Pos, xpCtx.Size()
	defer func() {
		xpCtx.Pos = pos
		xpCtx.SetSize(size)
	}()
	return tc.XPath.Evaluate(expr)
}

// sequenceToNodes extracts goxml.XMLNodes from a goxpath.Sequence.
// String items (produced by goxpath for text nodes) are wrapped in CharData.
func sequenceToNodes(seq goxpath.Sequence) []goxml.XMLNode {
	var nodes []goxml.XMLNode
	for _, item := range seq {
		switch v := item.(type) {
		case goxml.XMLNode:
			nodes = append(nodes, v)
		case string:
			nodes = append(nodes, goxml.CharData{Contents: v})
		case int:
			nodes = append(nodes, goxml.CharData{Contents: strconv.Itoa(v)})
		case float64:
			nodes = append(nodes, goxml.CharData{Contents: strconv.FormatFloat(v, 'f', -1, 64)})
		case bool:
			if v {
				nodes = append(nodes, goxml.CharData{Contents: "true"})
			} else {
				nodes = append(nodes, goxml.CharData{Contents: "false"})
			}
		default:
			nodes = append(nodes, goxml.CharData{Contents: goxpath.ItemStringvalue(v)})
		}
	}
	return nodes
}

// --------------------------------------------------------------------------
// TextOnlyCopyRuleSet — default built-in rules
// --------------------------------------------------------------------------

type TextOnlyCopyRuleSet struct{}

func (b *TextOnlyCopyRuleSet) Process(node goxml.XMLNode, ctx *TransformContext) error {
	switch n := node.(type) {
	case *goxml.XMLDocument:
		return ctx.ApplyTemplatesWithParams(ctx.CurrentMode, n.Children(), ctx.builtInParams)
	case *goxml.Element:
		return ctx.ApplyTemplatesWithParams(ctx.CurrentMode, n.Children(), ctx.builtInParams)
	case goxml.CharData:
		ctx.output().Append(goxml.CharData{Contents: n.Contents})
	case *goxml.Attribute:
		ctx.output().Append(goxml.CharData{Contents: n.Value})
	case goxml.Comment, goxml.ProcInst, goxml.NamespaceNode:
		// do nothing
	}
	return nil
}

// --------------------------------------------------------------------------
// ShallowCopyRuleSet — built-in rules for on-no-match="shallow-copy"
// --------------------------------------------------------------------------

type ShallowCopyRuleSet struct{}

func (b *ShallowCopyRuleSet) Process(node goxml.XMLNode, ctx *TransformContext) error {
	switch n := node.(type) {
	case *goxml.XMLDocument:
		return ctx.constructDocument(func() error {
			return ctx.ApplyTemplatesWithParams(ctx.CurrentMode, n.Children(), ctx.builtInParams)
		})
	case *goxml.Element:
		elt := goxml.NewElement()
		elt.Name = n.Name
		elt.Prefix = n.Prefix
		maps.Copy(elt.Namespaces, n.Namespaces)
		ctx.output().Append(elt)
		ctx.pushOutput(elt)
		// Apply templates to attributes and children.
		attrs := n.Attributes()
		children := n.Children()
		nodes := make([]goxml.XMLNode, 0, len(attrs)+len(children))
		for _, a := range attrs {
			nodes = append(nodes, a)
		}
		nodes = append(nodes, children...)
		err := ctx.ApplyTemplatesWithParams(ctx.CurrentMode, nodes, ctx.builtInParams)
		ctx.popOutput()
		return err
	case goxml.CharData:
		ctx.output().Append(goxml.CharData{Contents: n.Contents})
	case *goxml.Attribute:
		switch out := ctx.output().(type) {
		case *goxml.Element:
			out.SetAttribute(xml.Attr{
				Name:  xml.Name{Local: n.Name, Space: n.Namespace},
				Value: n.Value,
			})
		case *itemList:
			out.Append(copyNode(n))
		}
	case goxml.Comment:
		ctx.output().Append(goxml.Comment{Contents: n.Contents})
	case goxml.ProcInst:
		ctx.output().Append(goxml.ProcInst{Target: n.Target, Inst: n.Inst})
	case goxml.NamespaceNode:
		// Shallow-copy a namespace node: add the namespace declaration to the output element.
		if elt, ok := ctx.output().(*goxml.Element); ok {
			if elt.Namespaces == nil {
				elt.Namespaces = make(map[string]string)
			}
			elt.Namespaces[n.Prefix] = n.URI
		}
	}
	return nil
}

// loadDocument loads an external XML document by URI, resolving relative paths
// against the stylesheet's base path. document(”) returns the stylesheet itself.
// Documents are cached so that repeated calls return the same instance.
// xsl:strip-space applies to the loaded documents, but not to the stylesheet.
func (tc *TransformContext) loadDocument(uri, baseURI string) (*goxml.XMLDocument, error) {
	doc, err := tc.readDocument(uri, baseURI)
	if err != nil {
		return nil, fmt.Errorf("FODC0002: %w", err)
	}
	return doc, nil
}

func (tc *TransformContext) readDocument(uri, baseURI string) (*goxml.XMLDocument, error) {
	if uri == "" {
		// document('') returns the stylesheet document itself.
		if tc.Stylesheet.StylesheetDoc == nil {
			return nil, fmt.Errorf("document(''): stylesheet document not available")
		}
		return tc.Stylesheet.StylesheetDoc, nil
	}

	// Resolve a relative URI against the static base URI.
	absPath, err := resolvePath(baseURI, uri)
	if err != nil {
		return nil, err
	}
	absPath, _ = filepath.Abs(absPath)

	// Return cached document if already loaded.
	if doc, ok := tc.documentCache[absPath]; ok {
		return doc, nil
	}

	// Parse the document.
	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	doc, err := goxml.Parse(f)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", uri, err)
	}
	doc.DocumentURI = fileURI(absPath)

	if len(tc.Stylesheet.SpaceRules) > 0 {
		tc.Stylesheet.stripSpace(doc, false)
	}
	tc.documentCache[absPath] = doc
	return doc, nil
}

// registerDocumentFunction registers the document() XPath function.
func (tc *TransformContext) registerDocumentFunction() {
	tc.XPath.Ctx.RegisterFunction(&goxpath.Function{
		Name:      "document",
		Namespace: nsFN,
		MinArg:    1,
		MaxArg:    1,
		F: func(xpCtx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			var seq goxpath.Sequence
			for _, item := range args[0] {
				uri := goxpath.ItemStringvalue(item)
				doc, err := tc.loadDocument(uri, storeBaseURI(xpCtx))
				if err != nil {
					return nil, fmt.Errorf("document('%s'): %w", uri, err)
				}
				seq = append(seq, doc)
			}
			if len(args[0]) == 0 {
				return goxpath.Sequence{}, nil
			}
			return seq, nil
		},
	})
	// doc() replaces the function of goxpath, so that xsl:strip-space applies and
	// doc() and document() return the same node for the same URI.
	tc.XPath.Ctx.RegisterFunction(&goxpath.Function{
		Name:      "doc",
		Namespace: nsFN,
		MinArg:    1,
		MaxArg:    1,
		F: func(xpCtx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			uri, err := goxpath.StringValue(args[0])
			if err != nil {
				return nil, err
			}
			if uri == "" {
				return goxpath.Sequence{}, nil
			}
			doc, err := tc.loadDocument(uri, storeBaseURI(xpCtx))
			if err != nil {
				return nil, fmt.Errorf("doc('%s'): %w", uri, err)
			}
			return goxpath.Sequence{doc}, nil
		},
	})
}

// registerIDFunction registers the id() XPath function.
// id(value) returns elements with a matching xml:id attribute in the context document.
// id(value, node) returns elements in the document containing node.
func (tc *TransformContext) registerIDFunction() {
	tc.XPath.Ctx.RegisterFunction(&goxpath.Function{
		Name:      "id",
		Namespace: nsFN,
		MinArg:    1,
		MaxArg:    2,
		F: func(xpCtx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			// Determine the document to search.
			var root goxml.XMLNode
			if len(args) >= 2 && len(args[1]) > 0 {
				root = args[1][0].(goxml.XMLNode)
			} else {
				// Use the context node's document.
				root = tc.SourceDoc
			}
			// Walk up to document root.
			root = documentRoot(root)
			// Collect IDREFS (space-separated list of IDs).
			var ids []string
			for _, item := range args[0] {
				sv := goxpath.ItemStringvalue(item)
				for id := range strings.FieldsSeq(sv) {
					ids = append(ids, id)
				}
			}
			// Search for elements with matching xml:id.
			var seq goxpath.Sequence
			seen := make(map[int]bool)
			walkNodes(root, func(node goxml.XMLNode) {
				elt, ok := node.(*goxml.Element)
				if !ok {
					return
				}
				for _, attr := range elt.Attributes() {
					if attr.Name == "id" && attr.Namespace == xmlNS {
						if slices.Contains(ids, strings.TrimSpace(attr.Value)) {
							nid := elt.GetID()
							if !seen[nid] {
								seen[nid] = true
								seq = append(seq, elt)
							}
							return
						}
					}
				}
			})
			return seq, nil
		},
	})
}

// walkNodes calls fn for every node in the document tree (depth-first).
func walkNodes(node goxml.XMLNode, fn func(goxml.XMLNode)) {
	fn(node)
	// Also visit attributes so that match="@foo" patterns work in xsl:key.
	if elt, ok := node.(*goxml.Element); ok {
		for _, attr := range elt.Attributes() {
			fn(attr)
		}
	}
	for _, child := range node.Children() {
		walkNodes(child, fn)
	}
}

// --------------------------------------------------------------------------
// Result serialization
// --------------------------------------------------------------------------

// SerializeResult converts a result document to an XML string.
func SerializeResult(doc *goxml.XMLDocument) string {
	var sb strings.Builder
	serializeNode(&sb, doc, 0, "", goxml.NewNamespaceScope(nil))
	return sb.String()
}

// SerializeWithOutput converts a result document to a string using the given
// output properties. The string is meant to be written as UTF-8, whatever the
// encoding in output is.
//
// Deprecated: errors are not reported, the document is then written as XML.
// Use TransformResult.Serialize or Serialize.
func SerializeWithOutput(doc *goxml.XMLDocument, output OutputProperties) string {
	if output.params != nil {
		output.params = output.params.Clone()
		output.params.Set("encoding", "UTF-8", nil)
	}
	text, _, err := serializeText(doc, nil, output)
	if err != nil {
		output = OutputProperties{Method: "xml", Indent: output.Indent, OmitXMLDeclaration: output.OmitXMLDeclaration}
		text, _, _ = serializeText(doc, nil, output)
	}
	return text
}

// SerializeIndent converts a result document to an indented XML string. An
// empty indentStr produces compact output without any added whitespace.
func SerializeIndent(doc *goxml.XMLDocument, indentStr string) string {
	var sb strings.Builder
	serializeNode(&sb, doc, 0, indentStr, goxml.NewNamespaceScope(nil))
	return sb.String()
}

// serializeNode writes the XML representation of node to sb. An empty indent
// string produces compact output without any added whitespace; otherwise each
// node starts on its own line, indented by depth copies of indent.
func serializeNode(sb *strings.Builder, node goxml.XMLNode, depth int, indent string, scope goxml.NamespaceScope) {
	switch n := node.(type) {
	case *goxml.XMLDocument:
		for _, child := range n.Children() {
			serializeNode(sb, child, depth, indent, scope)
		}
	case *goxml.Element:
		serializeElement(sb, n, depth, indent, scope)
	case goxml.CharData:
		sb.WriteString(goxml.EscapeText(n.Contents))
	case goxml.Comment:
		writeIndent(sb, depth, indent)
		sb.WriteString("<!--")
		sb.WriteString(n.Contents)
		sb.WriteString("-->")
		endLine(sb, indent)
	case goxml.ProcInst:
		writeIndent(sb, depth, indent)
		sb.WriteString("<?")
		sb.WriteString(n.Target)
		if len(n.Inst) > 0 {
			sb.WriteByte(' ')
			sb.Write(n.Inst)
		}
		sb.WriteString("?>")
		endLine(sb, indent)
	}
}

func serializeElement(sb *strings.Builder, elt *goxml.Element, depth int, indent string, scope goxml.NamespaceScope) {
	compact := indent == ""
	children := elt.Children()

	// When indenting, an element with only a single text child is written on
	// one line.
	textOnly := !compact && len(children) == 1 && isCharData(children[0])

	tag, inner := elt.StartTag(scope)
	name := tag.Name
	attrs := append(slices.Clip(tag.Namespaces), tag.Attributes...)

	writeIndent(sb, depth, indent)
	sb.WriteByte('<')
	sb.WriteString(name)

	// When indenting: if the element tag (name + attrs) exceeds 80 chars, put
	// each attribute on its own line.
	multiLine := false
	attrIndent := ""
	if !compact {
		totalLen := 0
		for _, attr := range attrs {
			totalLen += 1 + len(attr.Name.Local) + 2 + len(goxml.EscapeAttr(attr.Value)) + 1 // ' name="value"'
		}
		const lineLimit = 80
		multiLine = totalLen > 0 && (len(name)+1+totalLen) > lineLimit
		if multiLine {
			// Indent to align under the first attribute (after "<name ").
			attrIndent = "\n" + strings.Repeat(" ", depth*len(indent)+1+len(name)+1)
		}
	}

	for i, attr := range attrs {
		if i == 0 || !multiLine {
			sb.WriteByte(' ')
		} else {
			sb.WriteString(attrIndent)
		}
		sb.WriteString(attr.Name.Local)
		sb.WriteString("=\"")
		sb.WriteString(goxml.EscapeAttr(attr.Value))
		sb.WriteByte('"')
	}

	if len(children) == 0 {
		sb.WriteString(" />")
		endLine(sb, indent)
		return
	}
	sb.WriteByte('>')

	if textOnly {
		sb.WriteString(goxml.EscapeText(children[0].(goxml.CharData).Contents))
		sb.WriteString("</")
		sb.WriteString(name)
		sb.WriteByte('>')
		endLine(sb, indent)
		return
	}

	endLine(sb, indent)
	for _, child := range children {
		if !compact {
			if cd, ok := child.(goxml.CharData); ok {
				if strings.TrimSpace(cd.Contents) == "" {
					continue // skip whitespace-only text between elements
				}
			}
		}
		serializeNode(sb, child, depth+1, indent, inner)
	}
	writeIndent(sb, depth, indent)
	sb.WriteString("</")
	sb.WriteString(name)
	sb.WriteByte('>')
	endLine(sb, indent)
}

func isCharData(n goxml.XMLNode) bool {
	_, ok := n.(goxml.CharData)
	return ok
}

func writeIndent(sb *strings.Builder, depth int, indent string) {
	for range depth {
		sb.WriteString(indent)
	}
}

// endLine terminates a line when indenting; compact mode adds no whitespace.
func endLine(sb *strings.Builder, indent string) {
	if indent != "" {
		sb.WriteByte('\n')
	}
}
