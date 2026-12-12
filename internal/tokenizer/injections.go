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
// Compilation is memoized per injection index; selector matching stays per position
// because it depends on the live scope stack.
func matchInjections(
	ctx context.Context,
	injections []grammar.Injection,
	g *grammar.Grammar,
	state *StateStack,
	line []byte,
	pos int,
	memo *compileMemo,
	options oniguruma.SearchOptions,
) (*matchResult, grammar.Priority, error) {
	if len(injections) == 0 {
		return nil, grammar.PriorityNone, nil
	}

	scopeSlice := state.scopeSlice()
	var buf [16]injectionHit
	hits := buf[:0]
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

	var bestResult *matchResult
	var bestPriority grammar.Priority
	bestStart := len(line) + 1

	for _, hit := range hits {
		i, priority := hit.index, hit.priority
		inj := &injections[i]
		entry := memo.getOrCompileInjection(ctx, i, inj, g)
		if entry.err != nil || len(entry.rules) == 0 {
			continue
		}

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
		bestPriority = priority
		if matchStart == pos {
			break
		}
	}

	return bestResult, bestPriority, nil
}
