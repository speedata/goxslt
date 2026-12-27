// Package goxslt implements XSLT template matching and apply-templates logic.
// It uses goxml's node model and is designed to integrate with goxpath for
// pattern evaluation.
package goxslt

import (
	"fmt"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// NodeKind identifies the type of an XML node.
type NodeKind int

const (
	NodeDocument              NodeKind = iota // document-node()
	NodeElement                               // element()
	NodeAttribute                             // attribute()
	NodeText                                  // text()
	NodeComment                               // comment()
	NodeProcessingInstruction                 // processing-instruction()
	NodeGeneric               NodeKind = -1   // matches any node kind
)

// NodeKindOf returns the NodeKind for a goxml.XMLNode.
func NodeKindOf(node goxml.XMLNode) NodeKind {
	switch node.(type) {
	case *goxml.XMLDocument:
		return NodeDocument
	case *goxml.Element:
		return NodeElement
	case *goxml.Attribute:
		return NodeAttribute
	case goxml.CharData:
		return NodeText
	case goxml.Comment:
		return NodeComment
	case goxml.ProcInst:
		return NodeProcessingInstruction
	default:
		return NodeGeneric
	}
}

// Pattern is an interface for XSLT match patterns. Implementations test
// whether a given node matches the pattern.
type Pattern interface {
	// Matches returns true if the node matches this pattern.
	Matches(node goxml.XMLNode, ctx *MatchContext) bool
	// Fingerprint returns a unique element/attribute name for bucketing,
	// or "" if the pattern can match multiple names.
	Fingerprint() string
	// MatchesNodeKind returns the NodeKind this pattern can match, or
	// NodeGeneric if it can match multiple kinds.
	MatchesNodeKind() NodeKind
	// DefaultPriority returns the default priority per the XSLT spec.
	DefaultPriority() float64
}

// MatchContext provides the context needed during pattern matching (namespace
// resolution etc.). Can be extended to wrap a goxpath.Context.
type MatchContext struct {
	Namespaces        map[string]string
	XPathEvalSequence func(expr string, node, current goxml.XMLNode) ([]any, error)
	xpath             *goxpath.Parser                                                     // evaluates the predicates, nil outside of a transformation
	current           goxml.XMLNode                                                       // node that is matched against the whole pattern: current() in predicates
	KeyLookup         func(keyName, valueExpr string, node goxml.XMLNode) []goxml.XMLNode // searches the tree of node
}

// --------------------------------------------------------------------------
// Rule
// --------------------------------------------------------------------------

// Rule represents a single template rule (an xsl:template with a match
// pattern).
type Rule struct {
	pattern       Pattern
	Template      *TemplateBody
	Precedence    int     // import precedence (higher = imported later)
	Priority      float64 // explicit or default priority
	Sequence      int     // declaration order in the stylesheet
	Part          int     // part number when a union pattern is split
	rank          int     // precomputed rank for fast comparison
	alwaysMatches bool    // skip pattern test (bucketing guarantees match)
	next          *Rule   // linked list within a ruleChain
}

// Matches tests whether this rule's pattern matches the given node. The
// pattern has the static scope of its template.
func (r *Rule) Matches(node goxml.XMLNode, ctx *MatchContext) bool {
	if r.alwaysMatches {
		return true
	}
	if ctx == nil || ctx.xpath == nil {
		return r.pattern.Matches(node, ctx)
	}
	defer r.Template.scope.enter(ctx.xpath.Ctx)()
	return r.pattern.Matches(node, ctx)
}

func (r *Rule) compareRank(other *Rule) int {
	return r.rank - other.rank
}

func (r *Rule) compareComputedRank(other *Rule) int {
	if r.Precedence == other.Precedence {
		if r.Priority < other.Priority {
			return -1
		} else if r.Priority > other.Priority {
			return 1
		}
		return 0
	}
	if r.Precedence < other.Precedence {
		return -1
	}
	return 1
}

// --------------------------------------------------------------------------
// TemplateBody — placeholder for your template execution logic
// --------------------------------------------------------------------------

// TemplateParam is a declared parameter on a named template.
type TemplateParam struct {
	location
	Name     string // see variableName
	Select   string
	Children []Instruction
	As       *SequenceType // optional type declaration (as attribute)
	Tunnel   string        // canonical name of a tunnel parameter, otherwise ""
	Required bool          // required="yes"
	scope    staticScope   // what the element changes
	written  string        // the name attribute
}

// TemplateBody represents the body of an xsl:template.
type TemplateBody struct {
	location
	Name         string          // optional template name
	Params       []TemplateParam // declared xsl:param elements
	Instructions []Instruction   // compiled instruction tree (after params)
	As           *SequenceType   // optional return type declaration (as attribute)
	BaseURI      string          // static base URI of the declaration
	scope        staticScope     // namespaces and default collation of the declaration
	label        string          // name or match attribute, for error messages
	importsFrom  int             // lowest precedence of the modules that the declaring module imports
}

// --------------------------------------------------------------------------
// ruleChain — sorted linked list of rules
// --------------------------------------------------------------------------

type ruleChain struct {
	head *Rule
}

// RecoveryPolicy controls how ambiguous template matches are handled.
type RecoveryPolicy int

const (
	RecoverSilently    RecoveryPolicy = iota // first match wins, no warning
	RecoverWithWarning                       // warn, use last in declaration order
	DoNotRecover                             // error on ambiguity
)

// --------------------------------------------------------------------------
// Mode
// --------------------------------------------------------------------------

// Mode is a collection of template rules, equivalent to an XSLT named or
// unnamed mode. It uses bucketing by node kind and element/attribute name
// for efficient lookup.
type Mode struct {
	Name string

	// Per node kind:
	genericChain  *ruleChain
	documentChain *ruleChain
	textChain     *ruleChain
	commentChain  *ruleChain
	piChain       *ruleChain

	// Elements:
	namedElementChains  map[string]*ruleChain // key = local name
	unnamedElementChain *ruleChain            // match="*" etc.

	// Attributes:
	namedAttributeChains  map[string]*ruleChain
	unnamedAttributeChain *ruleChain

	BuiltInRules   BuiltInRuleSet
	RecoveryPolicy RecoveryPolicy
	typed          bool // the nodes must have a type (typed="yes")
	private        bool // visibility="private"
	rankComputed   bool
}

// NewMode creates a new empty Mode.
func NewMode(name string, builtIn BuiltInRuleSet) *Mode {
	return &Mode{
		Name:                  name,
		genericChain:          &ruleChain{},
		documentChain:         &ruleChain{},
		textChain:             &ruleChain{},
		commentChain:          &ruleChain{},
		piChain:               &ruleChain{},
		namedElementChains:    make(map[string]*ruleChain),
		unnamedElementChain:   &ruleChain{},
		namedAttributeChains:  make(map[string]*ruleChain),
		unnamedAttributeChain: &ruleChain{},
		BuiltInRules:          builtIn,
		RecoveryPolicy:        RecoverSilently,
	}
}

// label returns the name of the mode for messages.
func (m *Mode) label() string {
	if m.Name == "" {
		return "the unnamed mode"
	}
	return "the mode " + m.Name
}

// AddRule registers a new template rule in this mode.
func (m *Mode) AddRule(pattern Pattern, tmpl *TemplateBody, precedence int, priority float64, sequence int, part int) {
	r := &Rule{
		pattern:    pattern,
		Template:   tmpl,
		Precedence: precedence,
		Priority:   priority,
		Sequence:   sequence,
		Part:       part,
	}

	fp := pattern.Fingerprint()
	kind := pattern.MatchesNodeKind()
	guaranteed := !patternNeedsMatch(pattern)

	switch kind {
	case NodeElement:
		if fp != "" {
			r.alwaysMatches = guaranteed
			chain := m.namedElementChains[fp]
			if chain == nil {
				chain = &ruleChain{head: r}
				m.namedElementChains[fp] = chain
			} else {
				insertRule(r, chain)
			}
		} else {
			insertRule(r, m.unnamedElementChain)
		}
	case NodeAttribute:
		if fp != "" {
			r.alwaysMatches = guaranteed
			chain := m.namedAttributeChains[fp]
			if chain == nil {
				chain = &ruleChain{head: r}
				m.namedAttributeChains[fp] = chain
			} else {
				insertRule(r, chain)
			}
		} else {
			insertRule(r, m.unnamedAttributeChain)
		}
	case NodeDocument:
		insertRule(r, m.documentChain)
	case NodeText:
		insertRule(r, m.textChain)
	case NodeComment:
		insertRule(r, m.commentChain)
	case NodeProcessingInstruction:
		insertRule(r, m.piChain)
	default:
		insertRule(r, m.genericChain)
	}

	m.rankComputed = false
}

// ComputeRankings assigns integer ranks to all rules so that runtime
// comparison is a single integer subtraction. Call after all rules have been
// added.
func (m *Mode) ComputeRankings() {
	var all []*Rule
	collect := func(chain *ruleChain) {
		for r := chain.head; r != nil; r = r.next {
			all = append(all, r)
		}
	}

	collect(m.genericChain)
	collect(m.documentChain)
	collect(m.textChain)
	collect(m.commentChain)
	collect(m.piChain)
	collect(m.unnamedElementChain)
	collect(m.unnamedAttributeChain)
	for _, chain := range m.namedElementChains {
		collect(chain)
	}
	for _, chain := range m.namedAttributeChains {
		collect(chain)
	}

	if len(all) == 0 {
		m.rankComputed = true
		return
	}

	sortRulesByComputedRank(all)

	rank := 0
	all[0].rank = 0
	for i := 1; i < len(all); i++ {
		if all[i].compareComputedRank(all[i-1]) != 0 {
			rank++
		}
		all[i].rank = rank
	}

	m.rankComputed = true
}

// GetRule finds the best matching template rule for the given node.
func (m *Mode) GetRule(node goxml.XMLNode, ctx *MatchContext) (*Rule, error) {
	if !m.rankComputed {
		m.ComputeRankings()
	}

	var bestRule *Rule
	var err error

	switch n := node.(type) {
	case *goxml.XMLDocument:
		bestRule, err = m.searchChain(node, ctx, nil, m.documentChain)
		if err != nil {
			return nil, err
		}

	case *goxml.Element:
		if chain, ok := m.namedElementChains[n.Name]; ok {
			bestRule, err = m.searchChain(node, ctx, nil, chain)
			if err != nil {
				return nil, err
			}
		}
		bestRule, err = m.searchChain(node, ctx, bestRule, m.unnamedElementChain)
		if err != nil {
			return nil, err
		}

	case *goxml.Attribute:
		if chain, ok := m.namedAttributeChains[n.Name]; ok {
			bestRule, err = m.searchChain(node, ctx, nil, chain)
			if err != nil {
				return nil, err
			}
		}
		bestRule, err = m.searchChain(node, ctx, bestRule, m.unnamedAttributeChain)
		if err != nil {
			return nil, err
		}

	case goxml.CharData:
		bestRule, err = m.searchChain(node, ctx, nil, m.textChain)
		if err != nil {
			return nil, err
		}

	case goxml.Comment:
		bestRule, err = m.searchChain(node, ctx, nil, m.commentChain)
		if err != nil {
			return nil, err
		}

	case goxml.ProcInst:
		bestRule, err = m.searchChain(node, ctx, nil, m.piChain)
		if err != nil {
			return nil, err
		}
	}

	// Always also search the generic chain (match="node()").
	bestRule, err = m.searchChain(node, ctx, bestRule, m.genericChain)
	if err != nil {
		return nil, err
	}

	return bestRule, nil
}

// searchChain walks a sorted rule chain to find the best matching rule.
// This is the core algorithm from Saxon's SimpleMode.searchRuleChain().
func (m *Mode) searchChain(node goxml.XMLNode, ctx *MatchContext, bestRule *Rule, chain *ruleChain) (*Rule, error) {
	head := chain.head
	for head != nil {
		if bestRule != nil {
			cmp := head.compareRank(bestRule)
			if cmp < 0 {
				// Rest of chain has lower rank → done.
				break
			} else if cmp == 0 {
				// Same rank → ambiguity check.
				if head.Matches(node, ctx) {
					if head.Sequence != bestRule.Sequence {
						if err := m.reportAmbiguity(bestRule, head); err != nil {
							return nil, err
						}
					}
					if bestRule.Sequence > head.Sequence {
						// bestRule wins (later declaration)
					} else if bestRule.Sequence < head.Sequence {
						bestRule = head
					} else {
						// Same sequence (split union pattern) → higher part wins.
						if head.Part > bestRule.Part {
							bestRule = head
						}
					}
					break
				}
			} else {
				// Higher rank → try to match.
				if head.Matches(node, ctx) {
					bestRule = head
				}
			}
		} else if head.Matches(node, ctx) {
			bestRule = head
			if m.RecoveryPolicy == RecoverSilently {
				break
			}
		}
		head = head.next
	}
	return bestRule, nil
}

// GetNextRule returns the rule for xsl:next-match: the best matching rule that
// comes after currentRule in the order of precedence, priority and declaration.
func (m *Mode) GetNextRule(node goxml.XMLNode, ctx *MatchContext, currentRule *Rule) (*Rule, error) {
	return m.bestRule(node, ctx, comesAfter(currentRule)), nil
}

// comesAfter selects the rules for xsl:next-match, see GetNextRule.
func comesAfter(currentRule *Rule) func(*Rule) bool {
	return func(r *Rule) bool {
		cmp := r.compareRank(currentRule)
		return cmp < 0 || cmp == 0 && (r.Sequence < currentRule.Sequence || r.Sequence == currentRule.Sequence && r.Part < currentRule.Part)
	}
}

// importedBy selects the rules for xsl:apply-imports: those from the modules
// that the module of currentRule imports.
func importedBy(currentRule *Rule) func(*Rule) bool {
	return func(r *Rule) bool {
		return r.Precedence >= currentRule.Template.importsFrom && r.Precedence < currentRule.Precedence
	}
}

// bestRule returns the best rule among the eligible ones that match the node,
// or nil.
func (m *Mode) bestRule(node goxml.XMLNode, ctx *MatchContext, eligible func(*Rule) bool) *Rule {
	accept := func(r *Rule) bool { return eligible(r) && r.Matches(node, ctx) }
	switch n := node.(type) {
	case *goxml.XMLDocument:
		return m.bestOf(accept, m.documentChain, m.genericChain)
	case *goxml.Element:
		return m.bestOf(accept, m.namedElementChains[n.Name], m.unnamedElementChain, m.genericChain)
	case *goxml.Attribute:
		return m.bestOf(accept, m.namedAttributeChains[n.Name], m.unnamedAttributeChain, m.genericChain)
	case goxml.CharData:
		return m.bestOf(accept, m.textChain, m.genericChain)
	case goxml.Comment:
		return m.bestOf(accept, m.commentChain, m.genericChain)
	case goxml.ProcInst:
		return m.bestOf(accept, m.piChain, m.genericChain)
	}
	return m.bestOf(accept, m.genericChain)
}

// bestItemRule returns the best accepted rule for an item that is not a node,
// or nil. Only patterns for any kind of item can match it.
func (m *Mode) bestItemRule(accept func(*Rule) bool) *Rule {
	return m.bestOf(accept, m.genericChain)
}

// bestOf returns the best accepted rule in the chains, or nil. Of several rules
// with the same rank, the last one in declaration order wins.
func (m *Mode) bestOf(accept func(*Rule) bool, chains ...*ruleChain) *Rule {
	if !m.rankComputed {
		m.ComputeRankings()
	}
	var best *Rule
	for _, chain := range chains {
		if chain == nil {
			continue
		}
		for r := chain.head; r != nil; r = r.next {
			if best != nil {
				cmp := r.compareRank(best)
				if cmp < 0 {
					break // the rest of the chain has a lower rank
				}
				if cmp == 0 && (r.Sequence < best.Sequence || r.Sequence == best.Sequence && r.Part <= best.Part) {
					continue
				}
			}
			if accept(r) {
				best = r
			}
		}
	}
	return best
}

func (m *Mode) reportAmbiguity(rule1, rule2 *Rule) error {
	switch m.RecoveryPolicy {
	case DoNotRecover:
		if rule1.Sequence > rule2.Sequence {
			rule1, rule2 = rule2, rule1
		}
		return fmt.Errorf("XTDE0540: two template rules of %s match the same item: %s in line %d and %s in line %d", m.label(), rule1.Template.label, rule1.Template.line, rule2.Template.label, rule2.Template.line)
	case RecoverWithWarning:
		// TODO: log warning
	}
	return nil
}

// --------------------------------------------------------------------------
// insertRule: sorted insert into a chain (descending by precedence/priority)
// --------------------------------------------------------------------------

func insertRule(r *Rule, chain *ruleChain) {
	if chain.head == nil {
		chain.head = r
		return
	}

	head := chain.head
	var prev *Rule

	for head != nil {
		if head.Precedence < r.Precedence ||
			(head.Precedence == r.Precedence && head.Priority <= r.Priority) {
			r.next = head
			if prev == nil {
				chain.head = r
			} else {
				prev.next = r
			}
			return
		}
		prev = head
		head = head.next
	}

	prev.next = r
}

// patternNeedsMatch returns true for patterns that require actual matching
// even when the fingerprint matches. The buckets go by local name.
func patternNeedsMatch(p Pattern) bool {
	_, ok := p.(*LocalWildcardTest)
	return !ok
}

func sortRulesByComputedRank(rules []*Rule) {
	for i := 1; i < len(rules); i++ {
		key := rules[i]
		j := i - 1
		for j >= 0 && rules[j].compareComputedRank(key) > 0 {
			rules[j+1] = rules[j]
			j--
		}
		rules[j+1] = key
	}
}
