package goxslt

import (
	"fmt"

	"github.com/speedata/goxpath"
)

// Global variables and parameters are evaluated on first use, so that their
// order in the stylesheet does not matter: a declaration can refer to another
// one directly, but also by way of a function, a template or a key.
//
// Their values are never set in an XPath context, which contains the local
// variables only. goxpath asks for those it does not find there.

// globalVar is a global variable or parameter during a transformation.
type globalVar struct {
	decl  GlobalDecl
	state globalState
	value goxpath.Sequence
	err   error
}

type globalState int

const (
	globalUnused globalState = iota
	globalRunning
	globalDone
)

// evalGlobals makes the global variables and parameters available and evaluates
// all of them, also those that are not used.
func (tc *TransformContext) evalGlobals() error {
	tc.globals = make(map[string]*globalVar, len(tc.Stylesheet.GlobalDecls))
	for _, decl := range tc.Stylesheet.GlobalDecls {
		tc.globals[declName(decl)] = &globalVar{decl: decl}
	}
	tc.XPath.Ctx.LookupVariable = tc.lookupGlobal
	tc.globalCtx = goxpath.CopyContext(tc.XPath.Ctx)
	for _, decl := range tc.Stylesheet.GlobalDecls {
		if _, _, err := tc.lookupGlobal(declName(decl)); err != nil {
			return err
		}
	}
	return nil
}

// lookupGlobal returns the value of a global variable or parameter and
// evaluates it if necessary. ok is false if there is no such declaration.
func (tc *TransformContext) lookupGlobal(name string) (value goxpath.Sequence, ok bool, err error) {
	g, ok := tc.globals[name]
	if !ok {
		return nil, false, nil
	}
	switch g.state {
	case globalUnused:
		g.state = globalRunning
		g.value, g.err = tc.evalGlobal(g.decl)
		g.state = globalDone
	case globalRunning:
		return nil, true, fmt.Errorf("XTDE0640: the value of the global variable or parameter $%s depends on itself", name)
	}
	return g.value, true, g.err
}

// evalGlobal evaluates a global declaration. This can happen anywhere in the
// transformation, but the declaration must not see anything of that place.
func (tc *TransformContext) evalGlobal(decl GlobalDecl) (goxpath.Sequence, error) {
	saved := *tc
	xpCtx := tc.XPath.Ctx
	defer func() {
		tc.XPath.Ctx = xpCtx
		tc.CurrentNode, tc.CurrentItem = saved.CurrentNode, saved.CurrentItem
		tc.CurrentMode, tc.CurrentRule = saved.CurrentMode, saved.CurrentRule
		tc.tunnelParams, tc.builtInParams = saved.tunnelParams, saved.builtInParams
	}()
	tc.XPath.Ctx = goxpath.CopyContext(tc.globalCtx)
	tc.XPath.Ctx.Pos = 1
	tc.XPath.Ctx.SetSize(1)
	tc.CurrentNode, tc.CurrentItem = tc.SourceDoc, nil
	tc.CurrentMode, tc.CurrentRule = tc.DefaultMode, nil
	tc.tunnelParams, tc.builtInParams = nil, nil

	err := tc.withStaticContext(decl.BaseURI, decl.DefaultCollation, func() error { return tc.evalGlobalDecl(decl) })
	if err != nil {
		return nil, err
	}
	value, _ := tc.XPath.GetVariable(declName(decl))
	return value, nil
}

// enterGlobalScope starts a variable scope for a template, a function or another
// declaration that is evaluated in the middle of a template: only the global
// variables are visible. The returned function restores the previous scope.
func (tc *TransformContext) enterGlobalScope() func() {
	origCtx := tc.XPath.Ctx
	tc.XPath.Ctx = goxpath.CopyContext(origCtx)
	tc.XPath.Ctx.ClearVariables()
	return func() { tc.XPath.Ctx = origCtx }
}
