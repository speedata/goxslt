package goxslt

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/speedata/goxml"
	"github.com/speedata/goxpath"
)

// characterMap is an xsl:character-map declaration.
type characterMap struct {
	name       string   // as written, for error messages
	uses       []string // expanded names
	chars      []outputCharacter
	precedence int
	line       int
}

type outputCharacter struct {
	char        rune
	replacement string
}

// compileCharacterMap adds an xsl:character-map declaration (XSLT 3.0 §26.4).
func (cc *compileContext) compileCharacterMap(elt *goxml.Element) error {
	name := strings.TrimSpace(attrValue(elt, "name"))
	if name == "" {
		return fmt.Errorf("XTSE0010: xsl:character-map missing name attribute (line %d)", elt.Line)
	}
	key := expandAttributeSetName(name, elt.Namespaces)
	if old := cc.ss.characterMaps[key]; old != nil && old.precedence == cc.precedence {
		return fmt.Errorf("XTSE1580: there are two xsl:character-map declarations with the name '%s' (line %d)", name, elt.Line)
	}
	cm := &characterMap{name: name, precedence: cc.precedence, line: elt.Line}
	for _, use := range strings.Fields(attrValue(elt, "use-character-maps")) {
		cm.uses = append(cm.uses, expandAttributeSetName(use, elt.Namespaces))
	}
	for _, child := range elt.Children() {
		c, ok := child.(*goxml.Element)
		if !ok {
			if cd, ok := child.(goxml.CharData); ok && strings.TrimSpace(cd.Contents) != "" {
				return fmt.Errorf("XTSE0010: text is not allowed in xsl:character-map (line %d)", elt.Line)
			}
			continue
		}
		if c.Namespaces[c.Prefix] != xslNS || c.Name != "output-character" {
			return fmt.Errorf("XTSE0010: element %s is not allowed in xsl:character-map (line %d)", c.Name, c.Line)
		}
		char := attrValue(c, "character")
		if utf8.RuneCountInString(char) != 1 {
			return fmt.Errorf("XTSE0020: xsl:output-character character='%s' is not a single character (line %d)", char, c.Line)
		}
		if !slices.ContainsFunc(c.Attributes(), func(a *goxml.Attribute) bool { return a.Name == "string" && a.Namespace == "" }) {
			return fmt.Errorf("XTSE0010: xsl:output-character missing string attribute (line %d)", c.Line)
		}
		r, _ := utf8.DecodeRuneInString(char)
		cm.chars = append(cm.chars, outputCharacter{r, attrValue(c, "string")})
	}
	cc.ss.characterMaps[key] = cm
	return nil
}

// apply adds the characters to p, those of the maps that cm uses first.
func (cm *characterMap) apply(ss *Stylesheet, p *goxpath.SerializationParams) {
	for _, name := range cm.uses {
		ss.characterMaps[name].apply(ss, p)
	}
	for _, c := range cm.chars {
		p.MapCharacter(c.char, c.replacement)
	}
}

// checkCharacterMaps reports references to character maps that do not exist
// and maps that use themselves.
func (cc *compileContext) checkCharacterMaps() error {
	const active, done = 1, 2
	state := make(map[string]int)
	var visit func(name string) error
	visit = func(name string) error {
		cm := cc.ss.characterMaps[name]
		switch {
		case cm == nil:
			return fmt.Errorf("XTSE1590: there is no xsl:character-map with the name '%s'", name)
		case state[name] == active:
			return fmt.Errorf("XTSE1600: xsl:character-map '%s' uses itself (line %d)", cm.name, cm.line)
		case state[name] == done:
			return nil
		}
		state[name] = active
		for _, use := range cm.uses {
			if err := visit(use); err != nil {
				return err
			}
		}
		state[name] = done
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(cc.ss.characterMaps)) {
		if err := visit(name); err != nil {
			return err
		}
	}
	return nil
}
