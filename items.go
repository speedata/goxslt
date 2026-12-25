package goxslt

import (
	"fmt"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// itemList is an output that stands for a sequence of items: the value of a
// sequence constructor that is not the content of a node. Atomic values, maps
// and arrays keep their type, nodes their identity and their parent.
type itemList struct {
	items goxpath.Sequence
}

// Append adds a node to the sequence. It implements goxml.Appender.
func (l *itemList) Append(n goxml.XMLNode) {
	l.items = append(l.items, n)
}

// finished gives the new nodes in the list IDs in document order and returns
// the items.
func (l *itemList) finished() goxpath.Sequence {
	for i, item := range l.items {
		if n, ok := item.(goxml.XMLNode); ok {
			l.items[i] = finishNode(n)
		}
	}
	return l.items
}

// collectItems runs fn with a new item list as the current output. The nodes
// in the list are not finished yet, so that they can be moved to other output.
func (ctx *TransformContext) collectItems(fn func(*itemList) error) (*itemList, error) {
	list := &itemList{}
	ctx.pushOutput(list)
	defer ctx.popOutput()
	return list, fn(list)
}

// evalSequence runs a sequence constructor and returns its items.
func (ctx *TransformContext) evalSequence(children []Instruction) (goxpath.Sequence, error) {
	list, err := ctx.collectItems(func(*itemList) error {
		return ctx.executeAll(children)
	})
	if err != nil {
		return nil, err
	}
	return list.finished(), nil
}

// appendItem appends an item to the current output. In the content of a node,
// atomic values become text, arrays are replaced by their members, and maps
// and functions are an error (XSLT 3.0 §5.7.1).
func (ctx *TransformContext) appendItem(item goxpath.Item) error {
	if n, ok := item.(goxml.XMLNode); ok {
		ctx.appendNode(n)
		return nil
	}
	if list, ok := ctx.output().(*itemList); ok {
		list.items = append(list.items, item)
		return nil
	}
	switch t := item.(type) {
	case *goxpath.XPathArray:
		for _, member := range t.Members {
			if err := ctx.appendSequence(member); err != nil {
				return err
			}
		}
	case *goxpath.XPathMap, *goxpath.XPathFunction:
		return fmt.Errorf("XTDE0450: a map or function item cannot be added to the content of a node")
	default:
		ctx.appendAtomicText(goxpath.ItemStringvalue(item))
	}
	return nil
}

// appendSequence appends all items of seq to the current output.
func (ctx *TransformContext) appendSequence(seq goxpath.Sequence) error {
	for _, item := range seq {
		if err := ctx.appendItem(item); err != nil {
			return err
		}
	}
	return nil
}
