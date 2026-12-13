package tokenizer

import (
	"context"
	"slices"
	"testing"

	"github.com/frostybee/nuri/internal/grammar"
)

// tokenizeCounting tokenizes text with one injector grammar and returns the lines and
// the number of injection searches that reached the regex engine.
func tokenizeCounting(t *testing.T, hostSrc, injectorSrc, text string) ([][]Token, int) {
	t.Helper()
	host, err := grammar.ParseGrammar([]byte(hostSrc))
	if err != nil {
		t.Fatal(err)
	}
	injector, err := grammar.ParseGrammar([]byte(injectorSrc))
	if err != nil {
		t.Fatal(err)
	}
	searches := 0
	onTokenizeDone = func(m *compileMemo) { searches = m.searchCount }
	defer func() { onTokenizeDone = nil }()
	resolver := injectorResolver{injectors: map[string][]*grammar.Grammar{host.ScopeName: {injector}}}
	result, err := Tokenize(context.Background(), []byte(text), host, newTestOnigLib(t), TokenizeOptions{}, resolver)
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	return result.Lines, searches
}

const wordHost = `{"scopeName": "source.host", "patterns": [{"match": "\\b[a-z]+\\b", "name": "host.word"}]}`

func injectorWith(pattern string) string {
	return `{"scopeName": "inject.test", "injectionSelector": "L:source.host", "injectTo": ["source.host"],
		"patterns": [{"match": "` + pattern + `", "name": "inj.mark"}]}`
}

func withCachesOff(t *testing.T) {
	t.Helper()
	disableInjectionCaches = true
	t.Cleanup(func() { disableInjectionCaches = false })
}

func TestInjectionSearchIsReusedAlongALine(t *testing.T) {
	const text = "aa bb cc dd ee\nff gg"
	lines, cached := tokenizeCounting(t, wordHost, injectorWith("@@"), text)
	// One search per line, plus one on the first line: the search options change
	// there once, when the first match moves the scan off the start of the text.
	if cached != 3 {
		t.Errorf("searches with caches: %d, want 3", cached)
	}
	withCachesOff(t)
	direct, uncached := tokenizeCounting(t, wordHost, injectorWith("@@"), text)
	if uncached <= cached {
		t.Errorf("searches without caches: %d, want more than %d", uncached, cached)
	}
	if !slices.EqualFunc(lines, direct, func(a, b []Token) bool {
		return slices.EqualFunc(a, b, func(x, y Token) bool {
			return x.Start == y.Start && x.End == y.End && slices.Equal(x.Scopes, y.Scopes)
		})
	}) {
		t.Errorf("tokens differ: cached %v, direct %v", lines, direct)
	}
}

func TestInjectionSearchIsRepeatedPastACachedMatch(t *testing.T) {
	lines, searches := tokenizeCounting(t, wordHost, injectorWith("@@"), "aa @@ bb @@ cc")
	tokens := lines[0]
	for _, start := range []int{3, 9} {
		if got := tokenScopes(t, tokens, start); !slices.Contains(got, "inj.mark") {
			t.Errorf("token at %d: scopes %v, want inj.mark", start, got)
		}
	}
	// One search finds each mark and a last one finds nothing more. The first is
	// repeated once, when the search options change after the first match.
	if searches != 4 {
		t.Errorf("searches: %d, want 4", searches)
	}
}

func TestInjectionWithAnchorIsNeverCached(t *testing.T) {
	const text = "aa bb cc"
	_, cached := tokenizeCounting(t, wordHost, injectorWith(`\\G@`), text)
	withCachesOff(t)
	_, uncached := tokenizeCounting(t, wordHost, injectorWith(`\\G@`), text)
	if cached != uncached || cached < 3 {
		t.Errorf("searches for a \\G pattern: %d with caches, %d without; want equal and one per position", cached, uncached)
	}
}

// One injection can match with a different priority under different scopes, when
// another part of its selector is the one that matches. The cached scanner must not
// carry the priority from the first scopes it was built for.
func TestInjectionPriorityFollowsTheMatchingSelectorPart(t *testing.T) {
	host := `{"scopeName": "source.host", "patterns": [
		{"begin": "\\(", "end": "\\)", "name": "meta.a", "patterns": [{"match": "\\b[a-z]+\\b", "name": "host.word"}]},
		{"begin": "\\[", "end": "\\]", "name": "meta.b", "patterns": [{"match": "\\b[a-z]+\\b", "name": "host.word"}]}
	]}`
	injector := `{"scopeName": "inject.test", "injectTo": ["source.host"],
		"injectionSelector": "source.host meta.a, L:source.host meta.b",
		"patterns": [{"match": "\\b[a-z]+\\b", "name": "inj.word"}]}`
	check := func() {
		lines, _ := tokenizeCounting(t, host, injector, "(x) [y] (z) [w]")
		tokens := lines[0]
		for start, want := range map[int]string{1: "host.word", 5: "inj.word", 9: "host.word", 13: "inj.word"} {
			if got := tokenScopes(t, tokens, start); got[len(got)-1] != want {
				t.Errorf("token at %d: scopes %v, want innermost %s", start, got, want)
			}
		}
	}
	check()
	withCachesOff(t)
	check()
}

func TestInjectionHitCacheIsDroppedWhenTheStackChanges(t *testing.T) {
	s := newStateStack(nil, "source.t")
	s.injHitsValid = true
	s.push(StackFrame{NameScope: "meta.x"})
	if s.injHitsValid {
		t.Error("push kept the cache")
	}
	s.injHitsValid = true
	if c := s.clone(); c.injHitsValid || c.injSet != nil {
		t.Error("clone shares the cache")
	}
	s.pop()
	if s.injHitsValid {
		t.Error("pop kept the cache")
	}
	s.push(StackFrame{NameScope: "meta.y"})
	s.injHitsValid = true
	s.safePop()
	if s.injHitsValid {
		t.Error("safePop kept the cache")
	}
	s.pushBeginEnd(&grammar.BeginEndRule{}, nil, 0, 0, "meta.z", "", nil)
	s.injHitsValid = true
	s.pushBeginWhile(&grammar.BeginWhileRule{}, nil, 0, 0, "meta.w", "", nil)
	if s.injHitsValid {
		t.Error("pushBeginWhile kept the cache")
	}
}
