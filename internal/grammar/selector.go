package grammar

import "strings"

// Priority determines how an injection match interacts with grammar matches.
type Priority int

const (
	PriorityNone  Priority = 0
	PriorityLeft  Priority = -1 // L: injection wins ties
	PriorityRight Priority = 1  // R: grammar wins ties
)

// Selector is a parsed injection selector, read and evaluated as vscode-textmate's
// createMatchers does with nameMatcher.
//
// Grammar: selector = composite (',' composite)*, composite = priority? operand*,
// operand = '-' operand? | '(' conjunction (('|' | ',')+ conjunction)* ')'? | name+.
type Selector struct {
	Composites []Composite
}

// Composite is one comma separated part of a selector. Every operand must match.
type Composite struct {
	Priority Priority
	Operands []Operand
}

// OperandKind tells which fields of an Operand are set.
type OperandKind int

const (
	// OperandNames holds consecutive scope names, matched as an ordered subsequence.
	OperandNames OperandKind = iota
	// OperandNot negates the operand after a minus sign; Negated is nil when there is none.
	OperandNot
	// OperandOr is a parenthesized group: one of its conjunctions must match.
	OperandOr
)

// Operand is one term of a conjunction.
type Operand struct {
	Kind         OperandKind
	Names        []string
	Negated      *Operand
	Alternatives [][]Operand
}

// maxSelectorDepth bounds group and negation nesting. A deeper operand parses as
// missing, so a hostile selector cannot exhaust the stack.
const maxSelectorDepth = 64

// Matches tests whether this selector matches the given scope stack, outermost first.
// It returns true and the best (lowest) priority among the matching composites.
// vscode-textmate makes every composite its own injection and sorts them by priority,
// so the best matching composite decides where the rule is tried.
func (s *Selector) Matches(scopes []string) (bool, Priority) {
	matched := false
	best := PriorityRight
	for _, c := range s.Composites {
		if allMatch(c.Operands, scopes) {
			matched = true
			best = min(best, c.Priority)
		}
	}
	if !matched {
		return false, PriorityNone
	}
	return true, best
}

// allMatch evaluates a conjunction the way vscode-textmate does with every, so a
// conjunction without operands (L:* where the star is not a token) matches any stack.
func allMatch(operands []Operand, scopes []string) bool {
	for i := range operands {
		if !operands[i].matches(scopes) {
			return false
		}
	}
	return true
}

func (o *Operand) matches(scopes []string) bool {
	switch o.Kind {
	case OperandNames:
		return namesMatch(o.Names, scopes)
	case OperandNot:
		// A minus sign with nothing after it never matches.
		return o.Negated != nil && !o.Negated.matches(scopes)
	case OperandOr:
		for _, conjunction := range o.Alternatives {
			if allMatch(conjunction, scopes) {
				return true
			}
		}
	}
	return false
}

// namesMatch reports whether names appear in order as a subsequence of scopes.
func namesMatch(names, scopes []string) bool {
	next := 0
	for _, name := range names {
		found := false
		for next < len(scopes) {
			scope := scopes[next]
			next++
			if scopeMatches(name, scope) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// scopeMatches checks if selector is scope or a prefix of it ending at a dot.
func scopeMatches(selector, scope string) bool {
	if scope == "" || !strings.HasPrefix(scope, selector) {
		return false
	}
	return len(scope) == len(selector) || scope[len(selector)] == '.'
}

// ParseSelector parses an injection selector. It is lenient and never fails: bytes
// outside the token set are skipped and unterminated groups are tolerated.
func ParseSelector(input string) (*Selector, error) {
	p := &selectorParser{tokens: tokenizeSelector(input)}
	return p.parseSelector(), nil
}

func isNameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
		b == '_' || b == '.' || b == ':'
}

// tokenizeSelector returns the tokens of the vscode-textmate selector regex
// ([LR]:|[\w\.:][\w\.:\-]*|[\,\|\-\(\)]) with an ASCII word class. Bytes that no
// alternative matches at are skipped.
func tokenizeSelector(input string) []string {
	var tokens []string
	for pos := 0; pos < len(input); {
		b := input[pos]
		n := 0
		switch {
		case (b == 'L' || b == 'R') && pos+1 < len(input) && input[pos+1] == ':':
			n = 2
		case isNameByte(b):
			n = 1
			for pos+n < len(input) && (isNameByte(input[pos+n]) || input[pos+n] == '-') {
				n++
			}
		case b == ',' || b == '|' || b == '-' || b == '(' || b == ')':
			n = 1
		default:
			pos++
			continue
		}
		tokens = append(tokens, input[pos:pos+n])
		pos += n
	}
	return tokens
}

// isName mirrors isIdentifier: any token with a word character, dot or colon, which
// includes L: and R: when they do not start a composite.
func isName(token string) bool {
	for i := 0; i < len(token); i++ {
		if isNameByte(token[i]) {
			return true
		}
	}
	return false
}

type selectorParser struct {
	tokens []string
	pos    int
	depth  int
}

func (p *selectorParser) token() (string, bool) {
	if p.pos >= len(p.tokens) {
		return "", false
	}
	return p.tokens[p.pos], true
}

func (p *selectorParser) is(want string) bool {
	tok, ok := p.token()
	return ok && tok == want
}

func (p *selectorParser) parseSelector() *Selector {
	sel := &Selector{}
	for {
		tok, ok := p.token()
		if !ok {
			break
		}
		// Any two byte token ending in a colon is a priority; letters other than L
		// and R give none.
		priority := PriorityNone
		if len(tok) == 2 && tok[1] == ':' {
			p.pos++
			switch tok {
			case "L:":
				priority = PriorityLeft
			case "R:":
				priority = PriorityRight
			}
		}
		sel.Composites = append(sel.Composites, Composite{
			Priority: priority,
			Operands: p.parseConjunction(),
		})
		if !p.is(",") {
			break
		}
		p.pos++
	}
	return sel
}

func (p *selectorParser) parseConjunction() []Operand {
	var operands []Operand
	for {
		op, ok := p.parseOperand()
		if !ok {
			return operands
		}
		operands = append(operands, op)
	}
}

func (p *selectorParser) parseOperand() (Operand, bool) {
	tok, ok := p.token()
	if !ok {
		return Operand{}, false
	}
	if (tok == "-" || tok == "(") && p.depth >= maxSelectorDepth {
		return Operand{}, false
	}
	switch {
	case tok == "-":
		p.pos++
		p.depth++
		negated, ok := p.parseOperand()
		p.depth--
		op := Operand{Kind: OperandNot}
		if ok {
			op.Negated = &negated
		}
		return op, true
	case tok == "(":
		p.pos++
		p.depth++
		op := p.parseInnerExpression()
		p.depth--
		if p.is(")") {
			p.pos++
		}
		return op, true
	case isName(tok):
		var names []string
		for {
			t, ok := p.token()
			if !ok || !isName(t) {
				break
			}
			names = append(names, t)
			p.pos++
		}
		return Operand{Kind: OperandNames, Names: names}, true
	}
	return Operand{}, false
}

func (p *selectorParser) parseInnerExpression() Operand {
	alternatives := [][]Operand{p.parseConjunction()}
	for p.is("|") || p.is(",") {
		for p.is("|") || p.is(",") {
			p.pos++
		}
		alternatives = append(alternatives, p.parseConjunction())
	}
	return Operand{Kind: OperandOr, Alternatives: alternatives}
}
