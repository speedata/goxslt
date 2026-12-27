package goxslt

import (
	"errors"

	"github.com/speedata/goxpath"
)

// Scope of local variables (XSLT 3.0 §9.9): a variable is visible to the
// following siblings of its declaration and their descendants. So each sequence
// constructor is a scope of its own. Most of them have no variables, and in a
// loop they run many times. That is why a scope does not copy the variables:
// a declaration records what it replaces, and the end of the scope undoes it.

// replacedVar is the variable that a declaration has replaced.
type replacedVar struct {
	name  string
	value goxpath.Sequence
	set   bool // false if there was no such variable
}

// declareVariable binds a local variable until the end of the scope.
func (ctx *TransformContext) declareVariable(name string, value goxpath.Sequence) {
	old, set := ctx.XPath.GetVariable(name)
	ctx.replacedVars = append(ctx.replacedVars, replacedVar{name, old, set})
	ctx.XPath.SetVariable(name, value)
}

// leaveScope undoes the declarations since the scope began, when replacedVars
// had the length start. The XPath context must be the one of that time.
func (ctx *TransformContext) leaveScope(start int) {
	if len(ctx.replacedVars) == start {
		return
	}
	for i := len(ctx.replacedVars) - 1; i >= start; i-- {
		if r := ctx.replacedVars[i]; r.set {
			ctx.XPath.SetVariable(r.name, r.value)
		} else {
			ctx.XPath.UnsetVariable(r.name)
		}
	}
	clear(ctx.replacedVars[start:]) // do not keep the values alive
	ctx.replacedVars = ctx.replacedVars[:start]
}

// executeAll runs a sequence constructor in a variable scope of its own.
func (ctx *TransformContext) executeAll(instructions []Instruction) error {
	start := len(ctx.replacedVars)
	var err error
	for _, instr := range instructions {
		if err = ctx.run(instr); err != nil {
			break
		}
	}
	ctx.leaveScope(start)
	return err
}

// attempt runs f for an instruction that recovers from errors. The instructions
// do not clean up when they fail, so after an error attempt restores the output
// stack, the focus and the rest of the dynamic context.
func (ctx *TransformContext) attempt(f func() error) error {
	saved := *ctx
	xpCtx := ctx.XPath.Ctx
	pos, size := xpCtx.Pos, xpCtx.Size()
	err := f()
	if err == nil || isIterateSignal(err) {
		return err
	}
	ctx.XPath.Ctx = xpCtx
	xpCtx.Pos = pos
	xpCtx.SetSize(size)
	for len(ctx.OutputStack) > len(saved.OutputStack) {
		ctx.popOutput()
	}
	ctx.CurrentNode, ctx.CurrentItem = saved.CurrentNode, saved.CurrentItem
	ctx.CurrentMode, ctx.CurrentRule = saved.CurrentMode, saved.CurrentRule
	ctx.tunnelParams, ctx.builtInParams = saved.tunnelParams, saved.builtInParams
	ctx.temporary, ctx.recursionDepth = saved.temporary, saved.recursionDepth
	return err
}

// isIterateSignal reports whether err is not an error, but stands for xsl:break
// or xsl:next-iteration.
func isIterateSignal(err error) bool {
	return errors.Is(err, errIterateBreak) || errors.Is(err, errNextIteration)
}

// clearRule makes the current template rule absent, which every instruction
// that changes the focus for its content must do (§6.8). The returned function
// restores the rule.
func (ctx *TransformContext) clearRule() func() {
	rule := ctx.CurrentRule
	ctx.CurrentRule = nil
	return func() { ctx.CurrentRule = rule }
}
