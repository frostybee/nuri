package tokenizer

import (
	"context"
	"slices"

	"github.com/frostybee/nuri/internal/grammar"
	"github.com/frostybee/nuri/internal/oniguruma"
)

// collectInjections gathers all injections that apply to grammar g:
// its own self-injections plus external grammars that injectTo g's scope.
func collectInjections(g *grammar.Grammar, resolver grammar.GrammarResolver) []grammar.Injection {
	all := make([]grammar.Injection, len(g.Injections))
	copy(all, g.Injections)

	if resolver == nil {
		return all
	}

	provider, ok := resolver.(grammar.InjectionProvider)
	if !ok {
		return all
	}

	injectors, err := provider.GetInjectors(g.ScopeName)
	if err != nil || len(injectors) == 0 {
		return all
	}

	for _, ext := range injectors {
		if ext.InjectionSelector == nil || len(ext.Patterns) == 0 {
			continue
		}
		all = append(all, grammar.Injection{
			RawSelector: "",
			Selector:    ext.InjectionSelector,
			Rule:        &grammar.CollectionRule{Patterns: ext.Patterns},
			Grammar:     ext,
		})
	}

	return all
}

// injectionHit is an injection whose selector matches the current scope stack.
type injectionHit struct {
	index    int
	priority grammar.Priority
}

// matchInjections finds the best injection match for the current scope stack, as
// vscode-textmate does: injections are tried stably sorted by priority (L first,
// R last, source order within each), a later injection replaces the best only when
// it starts strictly earlier, and the search stops at a match starting at pos.
//
// The injections that match the scopes are searched as one scanner holding their
// patterns in that order. A scanner returns the leftmost match and, among matches
// starting together, the pattern listed first, which is the result of trying the
// injections one by one. The matching injections and their scanner are cached on the
// state stack until its scopes change, and the last search on the current line is
// reused where the result cannot differ (see findSetMatch). generation identifies the
// line being scanned.
func matchInjections(
	ctx context.Context,
	injections []grammar.Injection,
	g *grammar.Grammar,
	state *StateStack,
	line []byte,
	pos int,
	memo *compileMemo,
	options oniguruma.SearchOptions,
	generation uint64,
) (*matchResult, grammar.Priority, error) {
	if len(injections) == 0 {
		return nil, grammar.PriorityNone, nil
	}
	if disableInjectionCaches {
		return matchInjectionsOneByOne(ctx, injections, g, state, line, pos, memo, options)
	}

	if !state.injHitsValid {
		state.injHits = matchingInjections(injections, state, state.injHits[:0])
		state.injSet = memo.injectionSetFor(ctx, state.injHits, injections, g)
		state.injHitsValid = true
	}
	set := state.injSet
	if set.entry.err != nil || len(set.entry.rules) == 0 {
		return nil, grammar.PriorityNone, nil
	}
	mr, err := memo.findSetMatch(ctx, set, line, pos, options, generation)
	if err != nil || mr == nil {
		return nil, grammar.PriorityNone, nil
	}
	return mr, set.priorities[mr.match.Index], nil
}

// matchingInjections appends to hits the injections whose selector matches the
// current scopes, in the order vscode-textmate tries them.
func matchingInjections(injections []grammar.Injection, state *StateStack, hits []injectionHit) []injectionHit {
	scopeSlice := state.scopeSlice()
	for i := range injections {
		inj := &injections[i]
		if inj.Selector == nil {
			continue
		}
		if matches, priority := inj.Selector.Matches(scopeSlice); matches {
			hits = append(hits, injectionHit{index: i, priority: priority})
		}
	}
	slices.SortStableFunc(hits, func(a, b injectionHit) int {
		return int(a.priority) - int(b.priority)
	})
	return hits
}

// matchInjectionsOneByOne is the direct form of the algorithm, with one scanner per
// injection and no caches. Tests compare its tokens with the cached path.
func matchInjectionsOneByOne(
	ctx context.Context,
	injections []grammar.Injection,
	g *grammar.Grammar,
	state *StateStack,
	line []byte,
	pos int,
	memo *compileMemo,
	options oniguruma.SearchOptions,
) (*matchResult, grammar.Priority, error) {
	var bestResult *matchResult
	var bestPriority grammar.Priority
	bestStart := len(line) + 1

	for _, hit := range matchingInjections(injections, state, nil) {
		entry := memo.getOrCompileInjection(ctx, hit.index, &injections[hit.index], g)
		if entry.err != nil || len(entry.rules) == 0 {
			continue
		}
		memo.searchCount++
		mr, err := findNextMatch(ctx, entry, line, pos, options)
		if err != nil || mr == nil {
			continue
		}
		matchStart := mr.match.Captures[0].Start
		if matchStart >= bestStart {
			continue
		}
		bestStart = matchStart
		bestResult = mr
		bestPriority = hit.priority
		if matchStart == pos {
			break
		}
	}

	return bestResult, bestPriority, nil
}
