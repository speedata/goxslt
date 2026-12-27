package goxslt

import (
	"errors"

	"github.com/speedata/goxml"
)

// location is the place of an element in the stylesheet. The instructions embed
// it, so that xsl:catch can tell where an error occurred.
type location struct {
	module string // URI of the stylesheet module, "" if unknown
	line   int    // 0 if unknown
	column int
}

// locatable is implemented by the types that embed a location.
type locatable interface {
	setLocation(location)
	getLocation() location
}

func (l *location) setLocation(loc location) { *l = loc }
func (l *location) getLocation() location    { return *l }

// elementLocation returns the location of an element of the stylesheet: the end
// of its start tag, as in Saxon.
func elementLocation(elt *goxml.Element) location {
	return location{module: moduleOf(elt), line: elt.Line, column: elt.Pos}
}

// moduleOf returns the URI of the document that contains elt, or "". This is not
// the static base URI, which xml:base changes.
func moduleOf(elt *goxml.Element) string {
	var node goxml.XMLNode = elt
	for {
		switch n := node.(type) {
		case *goxml.Element:
			node = n.Parent
		case *goxml.XMLDocument:
			if n.DocumentURI != "" {
				return n.DocumentURI
			}
			return n.BaseURI // the document is a copy, see copyNode
		default:
			return ""
		}
	}
}

// locatedError is an error with the place where it occurred.
type locatedError struct {
	error
	location
}

func (e *locatedError) Unwrap() error { return e.error }

// locate adds a location to an error that has none, so the innermost one counts.
func locate(err error, loc location) error {
	var located *locatedError
	if err == nil || loc.line == 0 || isIterateSignal(err) || errors.As(err, &located) {
		return err
	}
	return &locatedError{err, loc}
}

// run executes an instruction. An error gets the location of the instruction.
func (ctx *TransformContext) run(instr Instruction) error {
	err := instr.Execute(ctx)
	if err != nil {
		if l, ok := instr.(locatable); ok {
			return locate(err, l.getLocation())
		}
	}
	return err
}
