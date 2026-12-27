package goxslt

import "github.com/speedata/goxpath"

// Instruction is a compiled XSLT instruction that can be executed during
// transformation.
type Instruction interface {
	Execute(ctx *TransformContext) error
}

// LiteralElement creates an element in the result tree, then executes its
// child instructions inside it.
type LiteralElement struct {
	location
	Name       string
	Namespace  string
	Prefix     string
	Attributes []LiteralAttribute
	// UseAttributeSets holds the expanded names from xsl:use-attribute-sets.
	UseAttributeSets []string
	Children         []Instruction
	namespaces       literalNamespaces
}

// AVTPart represents one piece of an Attribute Value Template.
// Exactly one of Text or Expr is non-empty.
type AVTPart struct {
	Text string // static text
	Expr string // XPath expression (from {...})
}

// AVT is a parsed Attribute Value Template.
type AVT struct {
	Parts []AVTPart
}

// LiteralAttribute is an attribute on a literal result element.
type LiteralAttribute struct {
	Name      string
	Namespace string
	Value     AVT
}

// LiteralText writes text to the result tree.
// When TVT is non-nil, the text is evaluated as a Text Value Template.
type LiteralText struct {
	Text string
	TVT  *AVT // non-nil when expand-text is active
}

// XSLValueOf evaluates an XPath expression or its child sequence constructor
// and writes the string value to the result tree.
type XSLValueOf struct {
	location
	Select    string        // XPath expression (optional if Children is set)
	Children  []Instruction // sequence constructor (used when Select is empty)
	Separator *AVT          // item separator; nil: a single space with select, "" with content
}

// XSLApplyTemplates selects nodes via an XPath expression and applies
// matching templates. Corresponds to <xsl:apply-templates select="..."/>.
type XSLApplyTemplates struct {
	location
	Select     string         // XPath expression; empty means "child::node()"
	Mode       string         // mode name; empty means default mode
	Sorts      []SortKey      // optional sort keys
	WithParams []XSLWithParam // xsl:with-param children
}

// XSLForEach iterates over a node set and executes child instructions.
// Corresponds to <xsl:for-each select="...">.
type XSLForEach struct {
	location
	Select   string
	Sorts    []SortKey
	Children []Instruction
}

// XSLIf conditionally executes child instructions.
// Corresponds to <xsl:if test="...">.
type XSLIf struct {
	location
	Test     string // XPath expression returning boolean
	Children []Instruction
}

// XSLCopyOf copies nodes selected by an XPath expression to the result tree.
// Corresponds to <xsl:copy-of select="..."/>.
type XSLCopyOf struct {
	location
	Select string
}

// XSLText writes literal text to the result tree.
// Corresponds to <xsl:text>...</xsl:text>.
// When TVT is non-nil, the text is evaluated as a Text Value Template.
type XSLText struct {
	location
	Text string
	TVT  *AVT // non-nil when expand-text is active
}

// XSLChoose implements conditional processing with multiple branches.
// Corresponds to <xsl:choose>.
type XSLChoose struct {
	location
	When      []XSLWhen     // one or more xsl:when branches
	Otherwise []Instruction // optional xsl:otherwise body (nil if absent)
}

// XSLWhen is a single branch inside xsl:choose.
type XSLWhen struct {
	location
	Test     string        // XPath boolean expression
	Children []Instruction // body to execute if test is true
	scope    staticScope   // what the element changes
}

// XSLVariable binds a variable in the current scope.
// Corresponds to <xsl:variable name="..." select="..."> or with a body.
type XSLVariable struct {
	location
	Name     string        // variable name (without $)
	Select   string        // XPath expression (used if Children is empty)
	Children []Instruction // body (used if Select is empty, produces an RTF)
	As       *SequenceType // optional type declaration (as attribute)
}

// XSLCopy performs a shallow copy of the current node.
// Corresponds to <xsl:copy>...</xsl:copy>.
type XSLCopy struct {
	location
	UseAttributeSets []string // applied only when copying an element
	Children         []Instruction
}

// XSLAttribute creates an attribute on the current result element.
// Corresponds to <xsl:attribute name="..." namespace="..." select="...">.
type XSLAttribute struct {
	location
	Name      AVT
	Namespace AVT
	Select    string
	Children  []Instruction
	Separator *AVT // separator between items of Select; nil means a single space

	namespaces map[string]string // for the prefix in Name
}

// XSLCallTemplate calls a named template.
// Corresponds to <xsl:call-template name="...">.
type XSLCallTemplate struct {
	location
	Name       string
	WithParams []XSLWithParam
}

// XSLWithParam passes a parameter to a called template.
type XSLWithParam struct {
	location
	Name     string
	Select   string
	Children []Instruction
	As       *SequenceType // optional type declaration (as attribute)
	Tunnel   string        // canonical name of a tunnel parameter, otherwise ""
	scope    staticScope   // what the element changes
}

// XSLNextMatch finds the next matching template rule (lower priority/precedence)
// and executes it. Corresponds to <xsl:next-match/>.
type XSLNextMatch struct {
	location
	WithParams []XSLWithParam // xsl:with-param children
}

// XSLApplyImports applies imported template rules. Corresponds to <xsl:apply-imports/>.
type XSLApplyImports struct {
	location
	WithParams []XSLWithParam // xsl:with-param children
}

// XSLSequence evaluates an XPath expression and adds items to the current
// sequence constructor. Corresponds to <xsl:sequence select="..."/>. An
// xsl:sequence with content is compiled to an XSLSequenceConstructor.
type XSLSequence struct {
	location
	Select string
}

// SortKey defines a sort criterion for xsl:sort.
type SortKey struct {
	Select           string        // XPath expression; "." without select and content
	Children         []Instruction // content, used if Select is empty
	Order            AVT           // "ascending" (default) or "descending"
	DataType         AVT           // "text" (default) or "number"
	DataTypeExplicit bool          // true if data-type was explicitly set in the stylesheet
	Lang             string        // language tag for collation (e.g. "en", "de")
	CaseOrder        AVT           // "upper-first" or "lower-first"
	Stable           string        // "yes" or "no"
	Collation        string        // collation URI
	scope            staticScope   // what the element changes
}

// XSLPerformSort sorts a sequence and writes it to the result tree.
// Corresponds to <xsl:perform-sort select="...">.
type XSLPerformSort struct {
	location
	Select   string        // XPath expression for the input sequence (optional)
	Sorts    []SortKey     // sort keys
	Children []Instruction // sequence constructor (used when Select is empty)
}

// XSLElement creates an element with a computed name.
// Corresponds to <xsl:element name="..." namespace="...">.
type XSLElement struct {
	location
	Name             AVT
	Namespace        *AVT // nil without a namespace attribute
	UseAttributeSets []string
	Children         []Instruction
	inScope          map[string]string // the namespaces in scope, must not be modified
}

// XSLComment creates a comment node in the result tree.
// Corresponds to <xsl:comment>.
type XSLComment struct {
	location
	Select   string        // optional select expression
	Children []Instruction // body (used if Select is empty)
}

// XSLProcessingInstruction creates a processing instruction in the result tree.
// Corresponds to <xsl:processing-instruction name="...">.
type XSLProcessingInstruction struct {
	location
	Name     AVT
	Select   string
	Children []Instruction
}

// XSLMessage outputs a message during transformation.
// Corresponds to <xsl:message terminate="yes|no">.
type XSLMessage struct {
	location
	Terminate AVT           // "yes" to halt the transformation after the message
	ErrorCode *AVT          // EQName for the error of a terminating message, may be nil
	Select    string        // optional select expression
	Children  []Instruction // body (used if Select is empty)
}

// XSLMap creates an XPath map from xsl:map-entry children.
// Corresponds to <xsl:map>.
type XSLMap struct {
	location
	Children []Instruction
}

// XSLMapEntry creates a single map entry within xsl:map.
// Corresponds to <xsl:map-entry key="..." select="...">.
type XSLMapEntry struct {
	location
	Key      string        // XPath expression for the key
	Select   string        // XPath expression for the value (optional)
	Children []Instruction // body for value (used if Select is empty)
}

// XSLIterate processes a sequence with accumulating parameters.
// Corresponds to <xsl:iterate select="...">.
type XSLIterate struct {
	location
	Select       string          // XPath expression selecting the input sequence
	Params       []TemplateParam // iteration parameters (xsl:param)
	Children     []Instruction   // body to execute per item
	OnCompletion []Instruction   // xsl:on-completion body (executed when sequence is exhausted)
}

// XSLNextIteration updates iteration parameters for the next iteration.
// Corresponds to <xsl:next-iteration>.
type XSLNextIteration struct {
	location
	WithParams []XSLWithParam
}

// XSLBreak terminates an xsl:iterate loop early.
// Corresponds to <xsl:break>.
type XSLBreak struct {
	location
	Children []Instruction // optional content to produce on break
}

// XSLForEachGroup groups items and iterates over groups.
// Corresponds to <xsl:for-each-group select="..." group-by="...">.
type XSLForEachGroup struct {
	location
	Select           string        // XPath expression selecting the population
	GroupBy          string        // XPath expression for grouping key
	GroupAdjacent    string        // XPath expression for adjacent grouping key
	GroupStartingPat Pattern       // compiled pattern for group-starting-with
	GroupEndingPat   Pattern       // compiled pattern for group-ending-with
	Composite        bool          // the key is the whole value of the expression
	Collation        AVT           // collation URI for the keys; empty means the default
	Sorts            []SortKey     // optional sort keys
	Children         []Instruction // body to execute per group
}

// XSLResultDocument redirects output to a secondary result document.
// Corresponds to <xsl:result-document href="...">.
type XSLResultDocument struct {
	location
	Href     AVT
	Format   AVT // AVT → name of an output definition (optional)
	Children []Instruction

	parameterDocument AVT
	characterMaps     string            // use-character-maps
	output            map[string]AVT    // values of the outputAttributes
	namespaces        map[string]string // for the name in Format
}

// XSLSourceDocument loads an external document and executes its body with
// that document as the context node.
// Corresponds to <xsl:source-document href="..." streamable="yes|no">.
type XSLSourceDocument struct {
	location
	Href     AVT
	Children []Instruction
}

// XSLTry executes a sequence constructor and catches dynamic errors.
type XSLTry struct {
	location
	Children []Instruction // try body
	Catches  []XSLCatch    // xsl:catch clauses
	Select   string        // optional select expression (alternative to Children)
}

// XSLCatch handles errors caught by xsl:try.
type XSLCatch struct {
	Errors   []ErrorTest   // the errors attribute; empty for all errors
	Children []Instruction // catch body
	Select   string        // optional select expression
	scope    staticScope   // what the element changes
}

// XSLWherePopulated evaluates its content and drops the items that are
// deemed empty (XSLT 3.0 §8.6).
type XSLWherePopulated struct {
	location
	Children []Instruction
}

// XSLOnEmpty supplies the result of its sequence constructor if the other
// instructions produce only vacuous items (§8.4). See XSLConditionalContent.
type XSLOnEmpty struct {
	location
	Select   string
	Children []Instruction
	scope    staticScope // what the element changes
}

// XSLOnNonEmpty contributes to the result only if the other instructions
// produce a non-vacuous item (§8.5). See XSLConditionalContent.
type XSLOnNonEmpty struct {
	location
	Select   string
	Children []Instruction
	scope    staticScope // what the element changes
}

// XSLDocument represents xsl:document, which constructs a document node.
type XSLDocument struct {
	location
	Children []Instruction
}

// XSLSequenceConstructor is a generic wrapper for a sequence of instructions.
type XSLSequenceConstructor struct {
	location
	Children []Instruction
}

// XSLNamespace creates a namespace node on the current output element.
type XSLNamespace struct {
	location
	Name     AVT
	Select   string
	Children []Instruction
}

// XSLAnalyzeString splits a string by a regular expression and processes
// matching and non-matching substrings separately.
// Corresponds to <xsl:analyze-string select="..." regex="...">.
type XSLAnalyzeString struct {
	location
	Select      string        // XPath expression → input string
	Regex       AVT           // AVT → regex pattern
	Flags       AVT           // AVT → regex flags (optional)
	Matching    []Instruction // body of xsl:matching-substring
	NonMatching []Instruction // body of xsl:non-matching-substring
}

// KeyDefinition holds a compiled xsl:key declaration.
type KeyDefinition struct {
	Name                string            // key name (QName)
	Match               Pattern           // pattern for nodes to index
	Use                 string            // XPath expression for the key value
	Children            []Instruction     // sequence constructor for the key value, if there is no use attribute
	Composite           bool              // composite="yes" means the key value is a sequence
	Collation           goxpath.Collation // collation for strings
	BaseURI             string            // static base URI of the declaration
	scope               staticScope       // namespaces and default collation of the declaration
	BackwardsCompatible bool              // effective version below 2.0: key values are compared as strings
}

// XSLNumber generates a formatted number in the result tree.
// Corresponds to <xsl:number>.
type XSLNumber struct {
	location
	Select   string  // XPath expression selecting the node to count from (default: context node)
	Value    string  // XPath expression → direct number (bypasses count/from/level)
	Count    string  // match pattern string: which nodes to count
	From     string  // match pattern string: where to start counting
	Level    string  // "single" (default), "multiple", "any"
	Format   string  // format picture string (default "1")
	CountPat Pattern // compiled count pattern (nil means use default)
	FromPat  Pattern // compiled from pattern (nil means no from)
}
