package goxslt

import (
	"fmt"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// keyIndex maps the key values of one xsl:key name to the matching nodes. The
// values are compared by type (see atomicKey).
type keyIndex struct {
	entries   map[string][]goxml.XMLNode
	composite bool
	coll      goxpath.Collation
	asStrings bool // XSLT 1.0 behavior: compare the string values
}

func (tc *TransformContext) newKeyIndex(keyName string) *keyIndex {
	idx := &keyIndex{entries: make(map[string][]goxml.XMLNode)}
	for _, kd := range tc.Stylesheet.Keys {
		if kd.Name == keyName {
			// All declarations of a name agree on the collation and on
			// composite (XTSE1220, XTSE1222).
			idx.composite = kd.Composite
			idx.coll = kd.Collation
			idx.asStrings = idx.asStrings || kd.BackwardsCompatible
		}
	}
	return idx
}

// entryKeys returns the index entries for a key value: one for each item, or
// with composite="yes" a single one for the whole sequence.
func (idx *keyIndex) entryKeys(value goxpath.Sequence) []string {
	keys := make([]string, 0, len(value))
	for _, item := range flattenArrays(value) {
		switch {
		case idx.asStrings:
			keys = append(keys, idx.coll.Key(goxpath.ItemStringvalue(item)))
		case !idx.composite && isNaN(item):
			// Single values are compared with eq, where NaN equals nothing,
			// composite ones with deep-equal().
		default:
			keys = append(keys, atomicKey(item, idx.coll))
		}
	}
	if !idx.composite {
		return keys
	}
	return []string{joinKeys(keys)}
}

// lookup returns the nodes with the given key value in document order, without
// duplicates.
func (idx *keyIndex) lookup(value goxpath.Sequence) []goxml.XMLNode {
	var nodes goxml.SortByDocumentOrder
	for _, key := range idx.entryKeys(value) {
		nodes = append(nodes, idx.entries[key]...)
	}
	return nodes.SortAndEliminateDuplicates()
}

// rootKeyIndex is the index for a key in the tree with the given root.
type rootKeyIndex struct {
	root goxml.XMLNode
	idx  *keyIndex
}

// keyIndexOf returns the index for the named key in the tree or subtree with the
// given root. Nil stands for the source document.
func (tc *TransformContext) keyIndexOf(keyName string, root goxml.XMLNode) *keyIndex {
	if root == nil || root == goxml.XMLNode(tc.SourceDoc) {
		idx, ok := tc.keyIndexCache[keyName]
		if !ok {
			idx = tc.buildKeyIndexFrom(keyName, tc.SourceDoc)
			tc.keyIndexCache[keyName] = idx
		}
		return idx
	}
	switch root.(type) {
	case *goxml.XMLDocument, *goxml.Element:
	default: // a single node
		return tc.buildKeyIndexFrom(keyName, root)
	}
	// There can be many temporary trees, but usually one after the other.
	if last := tc.otherKeyIndexes[keyName]; last.root == root {
		return last.idx
	}
	idx := tc.buildKeyIndexFrom(keyName, root)
	if !tc.buildingKeyIndex[keyName] { // otherwise the index is empty
		tc.otherKeyIndexes[keyName] = rootKeyIndex{root, idx}
	}
	return idx
}

// buildKeyIndexFrom builds the index for the named key by traversing the tree
// rooted at root and evaluating the key value for each matching node.
func (tc *TransformContext) buildKeyIndexFrom(keyName string, root goxml.XMLNode) *keyIndex {
	idx := tc.newKeyIndex(keyName)

	// Guard against recursive key index building (e.g. key() in a match pattern
	// of an xsl:key triggers building the same index).
	if tc.buildingKeyIndex == nil {
		tc.buildingKeyIndex = make(map[string]bool)
	}
	if tc.buildingKeyIndex[keyName] {
		return idx
	}
	tc.buildingKeyIndex[keyName] = true
	defer func() { delete(tc.buildingKeyIndex, keyName) }()

	// The index may be built in the middle of an XPath evaluation, so the
	// focus, current() and the variables must be intact afterwards.
	defer tc.enterGlobalScope()()
	tc.setCurrentGroup(nil)
	defer tc.enterTemplate(nil)()
	prevNode, prevItem := tc.CurrentNode, tc.CurrentItem
	defer func() { tc.CurrentNode, tc.CurrentItem = prevNode, prevItem }()

	for _, kd := range tc.Stylesheet.Keys {
		if kd.Name != keyName {
			continue
		}
		walkNodes(root, func(node goxml.XMLNode) {
			kd.scope.enter(tc.XPath.Ctx) // enterGlobalScope made a copy of the context
			if !kd.Match.Matches(node, tc.MatchCtx) {
				return
			}
			tc.CurrentNode, tc.CurrentItem = node, nil
			tc.XPath.Ctx.Pos = 1
			tc.XPath.Ctx.SetSize(1)
			var value goxpath.Sequence
			err := tc.attempt(func() (err error) {
				value, err = tc.keyValue(&kd)
				return err
			})
			if err != nil {
				return
			}
			for _, key := range idx.entryKeys(value) {
				idx.entries[key] = append(idx.entries[key], node)
			}
		})
	}
	return idx
}

// keyValue evaluates the key value for the current node.
func (tc *TransformContext) keyValue(kd *KeyDefinition) (value goxpath.Sequence, err error) {
	err = tc.withStaticContext(kd.BaseURI, kd.scope, func() error {
		if kd.Use != "" {
			value, err = tc.evalXPath(kd.Use)
		} else {
			tc.temporary++
			value, err = tc.evalSequence(kd.Children)
			tc.temporary--
		}
		return err
	})
	return value, err
}

// registerKeyFunction registers the key() XPath function for this transformation.
func (tc *TransformContext) registerKeyFunction(ss *Stylesheet) {
	tc.XPath.Ctx.RegisterFunction(&goxpath.Function{
		Name:      "key",
		Namespace: "http://www.w3.org/2005/xpath-functions",
		MinArg:    2,
		MaxArg:    3,
		F: func(xpCtx *goxpath.Context, args []goxpath.Sequence) (goxpath.Sequence, error) {
			keyName := expandQName(args[0].Stringvalue(), xpCtx.Namespaces)

			// XTDE1260: check that a key with this name has been defined.
			keyExists := false
			for _, kd := range ss.Keys {
				if kd.Name == keyName {
					keyExists = true
					break
				}
			}
			if !keyExists {
				return nil, fmt.Errorf("XTDE1260: no key named '%s' has been defined", keyName)
			}

			var idx *keyIndex
			if len(args) >= 3 && len(args[2]) > 0 {
				// 3-arg form: search the subtree of the node. More than one
				// node is tolerated.
				for _, item := range args[2] {
					node, ok := item.(goxml.XMLNode)
					if !ok {
						continue
					}
					subtree := tc.keyIndexOf(keyName, node)
					if idx == nil {
						idx = subtree
						continue
					}
					merged := tc.newKeyIndex(keyName)
					for _, entries := range []map[string][]goxml.XMLNode{idx.entries, subtree.entries} {
						for k, nodes := range entries {
							merged.entries[k] = append(merged.entries[k], nodes...)
						}
					}
					idx = merged
				}
				if idx == nil {
					idx = tc.newKeyIndex(keyName)
				}
			} else {
				// 2-arg form: determine document root from context node.
				var docRoot goxml.XMLNode
				ctxSeq := xpCtx.GetContextSequence()
				if len(ctxSeq) > 0 {
					if node, ok := ctxSeq[0].(goxml.XMLNode); ok {
						switch r := documentRoot(node).(type) {
						case *goxml.XMLDocument, *goxml.Element:
							docRoot = r
						}
					}
				}
				idx = tc.keyIndexOf(keyName, docRoot)
			}

			nodes := idx.lookup(args[1])
			seq := make(goxpath.Sequence, len(nodes))
			for i, n := range nodes {
				seq[i] = n
			}
			return seq, nil
		},
	})
}
