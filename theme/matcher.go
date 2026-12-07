package theme

import (
	"sort"
	"strings"
	"sync/atomic"
)

// Match resolves the style for a token with the given scope stack.
// scopes[0] is the root scope, scopes[len-1] is the most specific.
//
// Resolution follows vscode-textmate: each scope of the stack, from the root
// down, is looked up in a trie of the theme's rules, and the most specific rule
// whose parent scopes match the stack above it overrides the properties it sets.
// An empty Foreground or Background and FontStyleNotSet mean no rule set them.
func (t *Theme) Match(scopes []string) TokenSettings {
	result := TokenSettings{FontStyle: FontStyleNotSet}
	trie := t.ruleTrie()
	for k := range scopes {
		candidates := trie.match(scopes[k])
		for i := range candidates {
			rule := &candidates[i]
			if !parentScopesMatch(scopes, k, rule.parents) {
				continue
			}
			if rule.fontStyle != FontStyleNotSet {
				result.FontStyle = rule.fontStyle
			}
			if rule.fg != noRule {
				result.Foreground = t.TokenColors[rule.fg].Settings.Foreground
			}
			if rule.bg != noRule {
				result.Background = t.TokenColors[rule.bg].Settings.Background
			}
			break
		}
	}
	return result
}

// ruleCache holds the trie built from a theme's rules. Copies of a Theme share
// it; the trie stores rule indices rather than colors, so a copy whose rules
// differ only in color values (contrast adjustment) reuses it, and any other
// change to the rules rebuilds it.
type ruleCache struct {
	trie atomic.Pointer[themeTrie]
}

func (t *Theme) ruleTrie() *themeTrie {
	if t.rules == nil {
		return buildTrie(t.TokenColors)
	}
	if trie := t.rules.trie.Load(); trie != nil && trie.builtFrom(t.TokenColors) {
		return trie
	}
	trie := buildTrie(t.TokenColors)
	t.rules.trie.Store(trie)
	return trie
}

// noRule marks a property no rule sets.
const noRule = -1

// trieRule is vscode-textmate's ThemeTrieElementRule. fg and bg are indices
// into Theme.TokenColors.
type trieRule struct {
	scopeDepth int
	parents    []string // nearest parent first; may contain ">" child combinators
	fontStyle  FontStyle
	fg, bg     int
}

func (r *trieRule) acceptOverwrite(scopeDepth int, fontStyle FontStyle, fg, bg int) {
	if r.scopeDepth <= scopeDepth {
		r.scopeDepth = scopeDepth
	}
	if fontStyle != FontStyleNotSet {
		r.fontStyle = fontStyle
	}
	if fg != noRule {
		r.fg = fg
	}
	if bg != noRule {
		r.bg = bg
	}
}

// trieNode is vscode-textmate's ThemeTrieElement.
type trieNode struct {
	main          trieRule
	withParents   []trieRule
	children      map[string]*trieNode
	bySpecificity []trieRule // withParents then main, sorted once after building
}

func (n *trieNode) insert(scopeDepth int, scope string, parents []string, fontStyle FontStyle, fg, bg int) {
	if scope == "" {
		n.insertHere(scopeDepth, parents, fontStyle, fg, bg)
		return
	}
	head, tail, _ := strings.Cut(scope, ".")
	child, ok := n.children[head]
	if !ok {
		// A new child starts from a copy of this node's rules, so rules inserted
		// earlier for a shorter scope are inherited.
		child = &trieNode{main: n.main, withParents: append([]trieRule(nil), n.withParents...)}
		if n.children == nil {
			n.children = make(map[string]*trieNode)
		}
		n.children[head] = child
	}
	child.insert(scopeDepth+1, tail, parents, fontStyle, fg, bg)
}

func (n *trieNode) insertHere(scopeDepth int, parents []string, fontStyle FontStyle, fg, bg int) {
	if parents == nil {
		n.main.acceptOverwrite(scopeDepth, fontStyle, fg, bg)
		return
	}
	for i := range n.withParents {
		if equalStrings(n.withParents[i].parents, parents) {
			n.withParents[i].acceptOverwrite(scopeDepth, fontStyle, fg, bg)
			return
		}
	}
	if fontStyle == FontStyleNotSet {
		fontStyle = n.main.fontStyle
	}
	if fg == noRule {
		fg = n.main.fg
	}
	if bg == noRule {
		bg = n.main.bg
	}
	n.withParents = append(n.withParents, trieRule{scopeDepth: scopeDepth, parents: parents, fontStyle: fontStyle, fg: fg, bg: bg})
}

func (n *trieNode) finish() {
	n.bySpecificity = append(append([]trieRule(nil), n.withParents...), n.main)
	sort.SliceStable(n.bySpecificity, func(i, j int) bool {
		return cmpBySpecificity(&n.bySpecificity[i], &n.bySpecificity[j]) < 0
	})
	for _, child := range n.children {
		child.finish()
	}
}

// cmpBySpecificity is vscode-textmate's ThemeTrieElement._cmpBySpecificity:
// deeper target scope first, then, parent by parent from the nearest, the
// longer parent scope name, then more parent scopes.
func cmpBySpecificity(a, b *trieRule) int {
	if a.scopeDepth != b.scopeDepth {
		return b.scopeDepth - a.scopeDepth
	}
	ai, bi := 0, 0
	for {
		if ai < len(a.parents) && a.parents[ai] == ">" {
			ai++
		}
		if bi < len(b.parents) && b.parents[bi] == ">" {
			bi++
		}
		if ai >= len(a.parents) || bi >= len(b.parents) {
			break
		}
		if d := len(b.parents[bi]) - len(a.parents[ai]); d != 0 {
			return d
		}
		ai++
		bi++
	}
	return len(b.parents) - len(a.parents)
}

// themeTrie is the compiled form of a theme's scoped rules.
type themeTrie struct {
	root  trieNode
	built []ruleShape // what the trie was built from, to detect edits
}

// ruleShape is the part of a TokenColor the trie depends on.
type ruleShape struct {
	scopes    []string
	fg, bg    bool
	fontStyle FontStyle
}

func shapeOf(tc *TokenColor) ruleShape {
	return ruleShape{
		scopes:    tc.Scopes,
		fg:        isValidColor(tc.Settings.Foreground),
		bg:        isValidColor(tc.Settings.Background),
		fontStyle: tc.Settings.FontStyle,
	}
}

func (tr *themeTrie) builtFrom(rules []TokenColor) bool {
	if len(rules) != len(tr.built) {
		return false
	}
	for i := range rules {
		got, want := shapeOf(&rules[i]), &tr.built[i]
		if got.fg != want.fg || got.bg != want.bg || got.fontStyle != want.fontStyle ||
			!equalStrings(got.scopes, want.scopes) {
			return false
		}
	}
	return true
}

func (tr *themeTrie) match(scope string) []trieRule {
	n := &tr.root
	for scope != "" {
		head, tail, _ := strings.Cut(scope, ".")
		child, ok := n.children[head]
		if !ok {
			break
		}
		n, scope = child, tail
	}
	return n.bySpecificity
}

// parsedRule is vscode-textmate's ParsedThemeRule for one selector of one rule.
type parsedRule struct {
	scope     string
	parents   []string
	index     int
	fontStyle FontStyle
	fg, bg    int
}

func buildTrie(rules []TokenColor) *themeTrie {
	tr := &themeTrie{
		root:  trieNode{main: trieRule{fontStyle: FontStyleNotSet, fg: noRule, bg: noRule}},
		built: make([]ruleShape, len(rules)),
	}
	var parsed []parsedRule
	for i := range rules {
		rule := &rules[i]
		shape := shapeOf(rule)
		// Keep a private copy so in-place edits to Scopes are detected.
		shape.scopes = append([]string(nil), rule.Scopes...)
		tr.built[i] = shape

		fg, bg := noRule, noRule
		if shape.fg {
			fg = i
		}
		if shape.bg {
			bg = i
		}
		for _, selector := range rule.Scopes {
			segments := strings.Split(strings.TrimSpace(selector), " ")
			var parents []string
			if len(segments) > 1 {
				parents = make([]string, len(segments)-1)
				for j := range parents {
					parents[j] = segments[len(segments)-2-j]
				}
			}
			parsed = append(parsed, parsedRule{
				scope:     segments[len(segments)-1],
				parents:   parents,
				index:     i,
				fontStyle: rule.Settings.FontStyle,
				fg:        fg,
				bg:        bg,
			})
		}
	}

	// vscode-textmate inserts rules sorted by scope, then parent scopes, then
	// rule order; insertion order decides what a new trie node inherits.
	sort.SliceStable(parsed, func(i, j int) bool {
		a, b := &parsed[i], &parsed[j]
		if a.scope != b.scope {
			return a.scope < b.scope
		}
		if c := cmpParentScopes(a.parents, b.parents); c != 0 {
			return c < 0
		}
		return a.index < b.index
	})
	for i := range parsed {
		p := &parsed[i]
		if p.scope == "" {
			// Scopeless selectors set the theme defaults (Theme.DefaultForeground
			// and DefaultBackground), not trie rules.
			continue
		}
		tr.root.insert(0, p.scope, p.parents, p.fontStyle, p.fg, p.bg)
	}
	tr.root.finish()
	return tr
}

// cmpParentScopes is vscode-textmate's strArrCmp: no parents sort first, then
// the shorter list, then element by element.
func cmpParentScopes(a, b []string) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	case len(a) != len(b):
		return len(a) - len(b)
	}
	for i := range a {
		if c := strings.Compare(a[i], b[i]); c != 0 {
			return c
		}
	}
	return 0
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// parentScopesMatch reports whether the scopes above scopes[k] satisfy a rule's
// parent scopes (nearest first), honouring the ">" child combinator, as
// vscode-textmate's _scopePathMatchesParentScopes does.
func parentScopesMatch(scopes []string, k int, parents []string) bool {
	at := k - 1
	for i := 0; i < len(parents); i++ {
		pattern := parents[i]
		mustMatch := false
		if pattern == ">" {
			if i == len(parents)-1 {
				return false
			}
			i++
			pattern = parents[i]
			mustMatch = true
		}
		for at >= 0 && !scopePrefixMatch(pattern, scopes[at]) {
			if mustMatch {
				return false
			}
			at--
		}
		if at < 0 {
			return false
		}
		at--
	}
	return true
}

// scopePrefixMatch checks if selector is a prefix of scope on dot boundaries.
// "keyword" matches "keyword", "keyword.control", "keyword.control.go"
// but not "keywordx" or "keywords".
func scopePrefixMatch(selector, scope string) bool {
	if scope == selector {
		return true
	}
	return len(scope) > len(selector) &&
		scope[:len(selector)] == selector &&
		scope[len(selector)] == '.'
}
