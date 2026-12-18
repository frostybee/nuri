package tokenizer

import (
	"bytes"
	"context"
	"fmt"
	"strconv"

	"github.com/frostybee/nuri/internal/grammar"
	"github.com/frostybee/nuri/internal/oniguruma"
)

// memoKey identifies one compiled rule context within a single Tokenize call.
//
// Key completeness (verified):
//   - The resolver is constant per Tokenize, so it is excluded. Add it if
//     this memo ever becomes persistent across calls.
//   - $base currently resolves like $self (compile.go), so the base grammar
//     is not part of the key. Fixing $base later requires adding a
//     base-grammar key component here.
//   - hasEnd is required: backref resolution can legitimately produce
//     EndPattern == "", which must not collide with "no end rule".
type memoKey struct {
	rule       grammar.Rule     // state.top().Rule; nil = grammar root
	compileG   *grammar.Grammar // grammar whose repository resolves includes
	hasEnd     bool
	endPattern string
	applyLast  bool
}

// memoEntry is the compile result for one rule context: the flattened rule
// list (end rule already inserted) plus its compiled scanner. Compile and
// scanner-create errors are memoized too, preserving the per-position error
// behavior of the uncached path. The scanner is owned by the OnigLib's
// persistent cache — never closed here.
type memoEntry struct {
	rules   []grammar.CompiledRule
	scanner oniguruma.OnigScanner
	err     error
	// usesAnchor is true when a pattern contains \G, whose result depends on where
	// the search starts. Such an entry never reuses a search result.
	usesAnchor bool
}

// injectionCompile is the flattened rule list of one injection, or its error.
type injectionCompile struct {
	rules []grammar.CompiledRule
	err   error
}

// injectionSearch is the last search an injection set ran.
type injectionSearch struct {
	generation uint64
	options    oniguruma.SearchOptions
	start      int
	result     *matchResult
}

// onTokenizeDone, when set by a test, receives the memo of each finished Tokenize.
var onTokenizeDone func(*compileMemo)

// disableInjectionCaches turns off the injection hit and search caches. Tests use it
// to check that the caches never change the tokens.
var disableInjectionCaches bool

// compileMemo caches pattern flattening and scanner resolution for the
// duration of one Tokenize call, so the per-position loop does one map
// lookup instead of re-resolving includes and re-hashing pattern bytes.
// Plain maps, no locking: a Tokenize call is single-goroutine (the pool
// checkout guarantees exclusivity).
type compileMemo struct {
	onigLib      oniguruma.OnigLib
	resolver     grammar.GrammarResolver
	entries      map[memoKey]*memoEntry
	whiles       map[*grammar.WhileRule]*memoEntry
	injections   map[int]*memoEntry // keyed by index into the injections slice
	captureRoots map[*grammar.CaptureRule]*grammar.CollectionRule
	// base is the grammar tokenization started with, the target of $base includes.
	base *grammar.Grammar

	injectionCompiles map[int]injectionCompile
	injectionSets     map[string]*injectionSet
	generation        uint64
	// searchCount counts the injection searches that reached the regex engine.
	searchCount int
}

// nextGeneration returns a number that identifies one scan of one line. Each run of
// the line loop takes its own, so a nested capture scan cannot be confused with the
// line around it.
func (m *compileMemo) nextGeneration() uint64 {
	m.generation++
	return m.generation
}

// injectionSet is the combined scanner for one list of matching injections.
type injectionSet struct {
	entry *memoEntry
	// priorities holds, per pattern of the scanner, the priority of its injection.
	priorities []grammar.Priority
	search     injectionSearch
	searched   bool
}

// injectionRules returns the flattened rules of injections[idx], compiled once.
func (m *compileMemo) injectionRules(idx int, inj *grammar.Injection, g *grammar.Grammar) ([]grammar.CompiledRule, error) {
	if c, ok := m.injectionCompiles[idx]; ok {
		return c.rules, c.err
	}
	var rules []grammar.Rule
	switch r := inj.Rule.(type) {
	case *grammar.CollectionRule:
		rules = r.Patterns
	default:
		rules = []grammar.Rule{inj.Rule}
	}
	// An injector grammar's rules resolve includes against that grammar, as in
	// vscode-textmate, not against the grammar they are injected into. A grammar's
	// own injections belong to the grammar tokenization started with, also when they
	// are first reached inside a capture retokenized with another grammar's rules.
	switch {
	case inj.Grammar != nil:
		g = inj.Grammar
	case m.base != nil:
		g = m.base
	}
	var c injectionCompile
	compiled, err := grammar.CompilePatternsWithBase(rules, g, grammar.RepositoryFor(inj.Rule, g), m.base, nil, m.resolver)
	if err != nil {
		c.err = err
	} else {
		c.rules = compiled.Rules
	}
	m.injectionCompiles[idx] = c
	return c.rules, c.err
}

// injectionSetFor returns the combined scanner for hits, building it on first sight.
// An injection that fails to compile is left out, as it is skipped when injections
// are tried one by one.
func (m *compileMemo) injectionSetFor(ctx context.Context, hits []injectionHit, injections []grammar.Injection, g *grammar.Grammar) *injectionSet {
	key := make([]byte, 0, len(hits)*5)
	for _, hit := range hits {
		// The same injection can match with a different priority under other scopes,
		// when another part of its selector is the one that matches.
		key = strconv.AppendInt(key, int64(hit.index), 10)
		key = append(key, ':')
		key = strconv.AppendInt(key, int64(hit.priority), 10)
		key = append(key, ',')
	}
	if set, ok := m.injectionSets[string(key)]; ok {
		return set
	}
	set := m.buildInjectionSet(ctx, hits, injections, g, false)
	if set.entry.err != nil {
		// One pattern the engine rejects must not disable the other injections.
		set = m.buildInjectionSet(ctx, hits, injections, g, true)
	}
	m.injectionSets[string(key)] = set
	return set
}

func (m *compileMemo) buildInjectionSet(ctx context.Context, hits []injectionHit, injections []grammar.Injection, g *grammar.Grammar, checkEach bool) *injectionSet {
	set := &injectionSet{}
	var rules []grammar.CompiledRule
	for _, hit := range hits {
		inj := &injections[hit.index]
		compiled, err := m.injectionRules(hit.index, inj, g)
		if err != nil || len(compiled) == 0 {
			continue
		}
		if checkEach && m.getOrCompileInjection(ctx, hit.index, inj, g).err != nil {
			continue
		}
		rules = append(rules, compiled...)
		for range compiled {
			set.priorities = append(set.priorities, hit.priority)
		}
	}
	set.entry = m.resolveScanner(ctx, rules)
	set.entry.usesAnchor = usesAnchor(rules)
	return set
}

// usesAnchor reports whether any pattern contains \G.
func usesAnchor(rules []grammar.CompiledRule) bool {
	for _, cr := range rules {
		if bytes.Contains(cr.Pattern, []byte(`\G`)) {
			return true
		}
	}
	return false
}

// findSetMatch searches an injection set from pos. It reuses the set's previous
// search under the rule vscode-oniguruma applies per pattern: same line, same search
// options that matter, a start at or after the earlier start, and an earlier result
// that was either no match or a match starting at or after pos. In those cases a new
// search would return the same result. A set with a \G pattern is always searched.
func (m *compileMemo) findSetMatch(
	ctx context.Context,
	set *injectionSet,
	line []byte,
	pos int,
	options oniguruma.SearchOptions,
	generation uint64,
) (*matchResult, error) {
	cacheable := !set.entry.usesAnchor
	// The not at begin position option only makes \G fail. A set without \G gives
	// the same result with or without it, so the option is left out of the cache key.
	key := options &^ oniguruma.SearchOptionNotBeginPosition
	if cacheable && set.searched {
		c := &set.search
		if c.generation == generation && c.options == key && pos >= c.start {
			if c.result == nil || c.result.match.Captures[0].Start >= pos {
				return c.result, nil
			}
		}
	}
	m.searchCount++
	mr, err := findNextMatch(ctx, set.entry, line, pos, options)
	if err != nil {
		return nil, err
	}
	if cacheable {
		set.search = injectionSearch{generation: generation, options: key, start: pos, result: mr}
		set.searched = true
	}
	return mr, nil
}

func newCompileMemo(onigLib oniguruma.OnigLib, resolver grammar.GrammarResolver) *compileMemo {
	return &compileMemo{
		onigLib:      onigLib,
		resolver:     resolver,
		entries:      make(map[memoKey]*memoEntry),
		whiles:       make(map[*grammar.WhileRule]*memoEntry),
		injections:   make(map[int]*memoEntry),
		captureRoots: make(map[*grammar.CaptureRule]*grammar.CollectionRule),

		injectionCompiles: make(map[int]injectionCompile),
		injectionSets:     make(map[string]*injectionSet),
	}
}

// getOrCompile returns the memoized compile result for the current rule
// context, compiling it on first sight.
func (m *compileMemo) getOrCompile(
	ctx context.Context,
	rule grammar.Rule,
	activeRules []grammar.Rule,
	compileG *grammar.Grammar,
	endRule *grammar.EndRule,
) *memoEntry {
	key := memoKey{rule: rule, compileG: compileG}
	if endRule != nil {
		key.hasEnd = true
		key.endPattern = endRule.EndPattern
		key.applyLast = endRule.Parent != nil && endRule.Parent.ApplyEndPatternLast
	}
	if e, ok := m.entries[key]; ok {
		return e
	}

	e := m.compileContext(ctx, rule, activeRules, compileG, endRule, key.applyLast)
	m.entries[key] = e
	return e
}

func (m *compileMemo) compileContext(
	ctx context.Context,
	rule grammar.Rule,
	activeRules []grammar.Rule,
	compileG *grammar.Grammar,
	endRule *grammar.EndRule,
	applyLast bool,
) *memoEntry {
	compiled, err := grammar.CompilePatternsWithBase(activeRules, compileG, grammar.RepositoryFor(rule, compileG), m.base, nil, m.resolver)
	if err != nil {
		return &memoEntry{err: err}
	}

	// Build the combined slice once, as a copy. Never append the end rule
	// into a cached backing array per position — an ApplyEndPatternLast
	// append into shared capacity would shift the Match.Index mapping.
	rules := compiled.Rules
	if endRule != nil {
		endCR := grammar.CompiledRule{
			Pattern: []byte(endRule.EndPattern),
			Rule:    endRule,
		}
		rules = make([]grammar.CompiledRule, 0, len(compiled.Rules)+1)
		if applyLast {
			rules = append(rules, compiled.Rules...)
			rules = append(rules, endCR)
		} else {
			rules = append(rules, endCR)
			rules = append(rules, compiled.Rules...)
		}
	}

	return m.resolveScanner(ctx, rules)
}

// resolveScanner finishes an entry by resolving the scanner for a flattened
// rule list through the OnigLib's persistent cache.
func (m *compileMemo) resolveScanner(ctx context.Context, rules []grammar.CompiledRule) *memoEntry {
	if len(rules) == 0 {
		return &memoEntry{}
	}
	patterns := make([][]byte, len(rules))
	for i, cr := range rules {
		patterns[i] = cr.Pattern
	}
	scanner, err := m.onigLib.GetOrCreateScannerCtx(ctx, patterns)
	if err != nil {
		return &memoEntry{err: fmt.Errorf("tokenizer: create scanner: %w", err)}
	}
	return &memoEntry{rules: rules, scanner: scanner}
}

// getOrCompileWhile memoizes the single-pattern scanner for a resolved
// while rule (checked once per line per while frame).
func (m *compileMemo) getOrCompileWhile(ctx context.Context, wr *grammar.WhileRule) *memoEntry {
	if e, ok := m.whiles[wr]; ok {
		return e
	}
	e := m.resolveScanner(ctx, []grammar.CompiledRule{{
		Pattern: []byte(wr.WhilePattern),
		Rule:    wr,
	}})
	m.whiles[wr] = e
	return e
}

// getOrCompileInjection memoizes the compile result for injections[idx].
// Compile inputs are constant per Tokenize (root grammar + resolver);
// selector matching stays per-position because it depends on the live scope
// stack. Failed or empty compiles memoize as skippable entries, matching the
// uncached path's continue-on-error behavior.
func (m *compileMemo) getOrCompileInjection(
	ctx context.Context,
	idx int,
	inj *grammar.Injection,
	g *grammar.Grammar,
) *memoEntry {
	if e, ok := m.injections[idx]; ok {
		return e
	}

	var e *memoEntry
	compiled, err := m.injectionRules(idx, inj, g)
	if err != nil {
		e = &memoEntry{err: err}
	} else {
		e = m.resolveScanner(ctx, compiled)
		e.usesAnchor = usesAnchor(compiled)
	}
	m.injections[idx] = e
	return e
}

// captureRoot returns a stable CollectionRule for a capture rule's patterns,
// so capture retokenization memo-hits across calls within one Tokenize.
// Sharing one root across differing scope names is safe — the root rule only
// feeds getActivePatterns; scopes live in the stack frame.
func (m *compileMemo) captureRoot(cr *grammar.CaptureRule) *grammar.CollectionRule {
	if root, ok := m.captureRoots[cr]; ok {
		return root
	}
	root := &grammar.CollectionRule{
		ID:              grammar.InvalidRuleID,
		Patterns:        cr.Patterns,
		ScopeRepository: cr.ScopeRepository,
	}
	m.captureRoots[cr] = root
	return root
}
