package tokenizer

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/frostybee/nuri/internal/grammar"
)

// tokenScopes returns the scopes of the token starting at start, or fails.
func tokenScopes(t *testing.T, tokens []Token, start int) []string {
	t.Helper()
	for _, tok := range tokens {
		if tok.Start == start {
			return tok.Scopes
		}
	}
	t.Fatalf("no token starts at %d", start)
	return nil
}

func TestEmptyBeginPatternOpensARule(t *testing.T) {
	ctx := context.Background()
	g := loadMiniGrammar(t, "begin_empty.json")
	result, err := Tokenize(ctx, []byte("if abc"), g, newTestOnigLib(t), TokenizeOptions{})
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	dumpTokens(t, result.Lines[0])
	want := []string{"source.test-begin-empty", "meta.flow.test", "embedded.test", "word.test"}
	if got := tokenScopes(t, result.Lines[0], 3); !slices.Equal(got, want) {
		t.Errorf("scopes of abc: %v, want %v", got, want)
	}
}

func TestZAnchorNeverEndsARuleOnALineWithANewline(t *testing.T) {
	ctx := context.Background()
	g := loadMiniGrammar(t, "z_anchor.json")
	result, err := Tokenize(ctx, []byte("open\nabc\nxyz"), g, newTestOnigLib(t), TokenizeOptions{})
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	want := []string{"source.test-z-anchor", "block.test", "word.test"}
	for line := 1; line <= 2; line++ {
		dumpTokens(t, result.Lines[line])
		if got := tokenScopes(t, result.Lines[line], 0); !slices.Equal(got, want) {
			t.Errorf("line %d scopes: %v, want %v", line+1, got, want)
		}
	}
}

type injectorResolver struct {
	injectors map[string][]*grammar.Grammar
}

func (r injectorResolver) GetGrammarByScope(string) (*grammar.Grammar, error) {
	return nil, errors.New("not found")
}

func (r injectorResolver) GetInjectors(scope string) ([]*grammar.Grammar, error) {
	return r.injectors[scope], nil
}

// A grammar injected through injectTo resolves its includes against its own
// repository, not the repository of the grammar it is injected into.
func TestInjectorGrammarUsesItsOwnRepository(t *testing.T) {
	ctx := context.Background()
	host, err := grammar.ParseGrammar([]byte(`{"scopeName": "source.host",
		"patterns": [{"match": "\\bhost\\b", "name": "host.word"}],
		"repository": {"thing": {"match": "\\binj\\b", "name": "wrong.repository"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	injector, err := grammar.ParseGrammar([]byte(`{"scopeName": "inject.test",
		"injectionSelector": "L:source.host", "injectTo": ["source.host"],
		"patterns": [{"include": "#thing"}, {"include": "#only_here"}],
		"repository": {
			"thing": {"match": "\\binj\\b", "name": "injected.word"},
			"only_here": {"match": "\\bmore\\b", "name": "injected.more"}
		}}`))
	if err != nil {
		t.Fatal(err)
	}
	resolver := injectorResolver{injectors: map[string][]*grammar.Grammar{"source.host": {injector}}}
	result, err := Tokenize(ctx, []byte("host inj more"), host, newTestOnigLib(t), TokenizeOptions{}, resolver)
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	tokens := result.Lines[0]
	dumpTokens(t, tokens)
	assertTokenScope(t, tokens, "host.word", "host")
	assertTokenScope(t, tokens, "injected.word", "inj")
	assertTokenScope(t, tokens, "injected.more", "more")
	assertNoTokenScope(t, tokens, "wrong.repository")
}
