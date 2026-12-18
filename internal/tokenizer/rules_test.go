package tokenizer

import (
	"context"
	"errors"
	"slices"
	"strings"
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

// Expected tokens are vscode-textmate's own output for this grammar and input.
func TestEmptyRulesCountAsPresentChildren(t *testing.T) {
	ctx := context.Background()
	g := loadMiniGrammar(t, "empty_rules.json")
	text := "a( x ) y\nb( x ) y\nc( x ) y\nd( x ) y\ne( x ) y\nfff y\ng( x ) y\nh( x ) y\nz"
	result, err := Tokenize(ctx, []byte(text), g, newTestOnigLib(t), TokenizeOptions{})
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	const root = "source.test-empty-rules"
	kept := map[int]string{
		0: "kept.empty-object.test",
		1: "kept.empty-repository-entry.test",
		3: "kept.empty-match.test",
		4: "kept.name-only.test",
		6: "begin.beside-empty-match.test",
		7: "begin-end.beside-empty-while.test",
	}
	for line, scope := range kept {
		tokens := result.Lines[line]
		if len(tokens) != 4 {
			dumpTokens(t, tokens)
			t.Errorf("line %d: %d tokens, want 4", line+1, len(tokens))
			continue
		}
		for _, start := range []int{0, 2, 5} {
			if got := tokenScopes(t, tokens, start); !slices.Equal(got, []string{root, scope}) {
				t.Errorf("line %d token at %d: %v, want %v", line+1, start, got, []string{root, scope})
			}
		}
		if got := tokenScopes(t, tokens, 6); !slices.Equal(got, []string{root}) {
			t.Errorf("line %d after the rule: %v, want %v", line+1, got, []string{root})
		}
	}
	// A begin rule whose only child is a missing include is still removed.
	if tokens := result.Lines[2]; len(tokens) != 1 || !slices.Equal(tokens[0].Scopes, []string{root}) {
		dumpTokens(t, tokens)
		t.Errorf("line 3: want one token with the root scope only")
	}
	want := []string{root, "match.beside-empty-include.test"}
	if got := tokenScopes(t, result.Lines[5], 0); !slices.Equal(got, want) {
		t.Errorf("fff: %v, want %v", got, want)
	}
	if got := tokenScopes(t, result.Lines[8], 0); !slices.Equal(got, []string{root}) {
		t.Errorf("last line: %v, want %v", got, []string{root})
	}
}

// Expected scopes are vscode-textmate's own output for this grammar and input.
func TestIncludesResolveInTheRepositoryOfTheFirstVisit(t *testing.T) {
	ctx := context.Background()
	g := loadMiniGrammar(t, "repository_binding.json")
	text := "s( x )\nu( q )\nr( x )\nl( x )\nb( x )\nc[xx]\nd[xx]\ni( x )"
	result, err := Tokenize(ctx, []byte(text), g, newTestOnigLib(t), TokenizeOptions{})
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	const root = "source.test-binding"
	cases := []struct {
		line, start int
		scopes      []string
	}{
		// Written at the top level, first reached through a collection whose
		// repository shadows word.
		{0, 3, []string{"shared.test", "nested.word.test"}},
		// The key exists only in that collection's repository.
		{1, 3, []string{"user.test", "nested.only.test"}},
		// First reached from the root, so a later include from a collection with
		// its own word does not rebind it.
		{2, 3, []string{"rootfirst.test", "top.word.test"}},
		{3, 3, []string{"late.test", "late.word.test"}},
		// A repository on a begin rule is ignored.
		{4, 3, []string{"beginrepo.test", "top.word.test"}},
		// Capture patterns follow the repository of the rule they belong to.
		{5, 2, []string{"nestedcapture.test", "nested.word.test"}},
		{6, 2, []string{"rootcapture.test", "top.word.test"}},
		// Injections are compiled against the top-level repository.
		{7, 3, []string{"meta.injected.test", "top.word.test"}},
	}
	for _, tc := range cases {
		want := append([]string{root}, tc.scopes...)
		if got := tokenScopes(t, result.Lines[tc.line], tc.start); !slices.Equal(got, want) {
			dumpTokens(t, result.Lines[tc.line])
			t.Errorf("line %d: %v, want %v", tc.line+1, got, want)
		}
	}
}

// renderTokens returns each token as "text:scope scope" with the scopes below the
// root, "-" for none.
func renderTokens(line string, tokens []Token) []string {
	out := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		below := "-"
		if len(tok.Scopes) > 1 {
			below = strings.Join(tok.Scopes[1:], " ")
		}
		out = append(out, line[tok.Start:tok.End]+":"+below)
	}
	return out
}

// miniTokens tokenizes text with a mini grammar and renders every line.
func miniTokens(t *testing.T, grammarFile, text string) [][]string {
	t.Helper()
	g := loadMiniGrammar(t, grammarFile)
	result, err := Tokenize(context.Background(), []byte(text), g, newTestOnigLib(t), TokenizeOptions{})
	if err != nil {
		t.Fatalf("Tokenize: %v", err)
	}
	lines := strings.Split(text, "\n")
	out := make([][]string, len(result.Lines))
	for i, tokens := range result.Lines {
		out[i] = renderTokens(lines[i], tokens)
	}
	return out
}

func assertLines(t *testing.T, got, want [][]string) {
	t.Helper()
	for i := range want {
		if i >= len(got) || !slices.Equal(got[i], want[i]) {
			var line []string
			if i < len(got) {
				line = got[i]
			}
			t.Errorf("line %d:\n got  %q\n want %q", i+1, line, want[i])
		}
	}
}

// Expected tokens in the next three tests are vscode-textmate's own output.

func TestRulesOutsidePatternListsDispatchAsVscodeTextmate(t *testing.T) {
	// Outside a patterns list, match, begin and a patterns key win over include, and
	// an include resolves in the rule's own repository first. Inside a list the
	// include wins; an injection rule is outside one.
	assertLines(t, miniTokens(t, "rule_dispatch.json", "m w b( w ) z q\nl( m w y z )"), [][]string{
		{"m:entry.match.test", " :-", "w:plain.word.test", " :-", "b(:entry.begin.test", " w :entry.begin.test", "):entry.begin.test", " z :-", "q:local.q.test"},
		{"l(:list.test", " m :list.test", "w:list.test word.test", " :list.test", "y:list.test inj.y.test", " z :list.test", "):list.test"},
	})
}

func TestPoppingARuleRestoresTheAnchorOfItsParent(t *testing.T) {
	assertLines(t, miniTokens(t, "anchor_restore.json", "aa] x\naab x\naa x"), [][]string{
		{"aa:outer.test inner.test", "] :-", "x:x.test"},
		{"aa:outer.test inner.test", "b:outer.test inner.test b.test", " :-", "x:x.test"},
		{"aa :outer.test inner.test", "x:x.test"},
	})
}

func TestARetokenizedCaptureEndsWhereTheCaptureEnds(t *testing.T) {
	quote := "':string.test punctuation.begin.test"
	closing := "':string.test punctuation.end.test"
	assertLines(t, miniTokens(t, "capture_line_end.json", "k 'ab'\nn 'ab'\nk 'ab' z"), [][]string{
		{"k:k.test", " :-", quote, "ab':string.test"},
		{"n:n.test", " :-", quote, "ab:string.test", closing},
		{"k:k.test", " :-", quote, "ab:string.test", closing, " z:-"},
	})
}

func TestInjectionsApplyInsideARetokenizedCapture(t *testing.T) {
	assertLines(t, miniTokens(t, "capture_injection.json", "k wzy\nzy"), [][]string{
		{"k:k.test", " :rest.test", "w:rest.test w.test", "z:rest.test z.injected", "y:rest.test y.injected"},
		{"z:z.injected", "y:-"},
	})
}

func TestCaptureEdgeCasesFollowVscodeTextmate(t *testing.T) {
	assertLines(t, miniTokens(t, "capture_edge.json", "q ab <x>\ncdc efe q"), [][]string{
		{"q:first.q", " :-", "a:-", "b:obj.name", " :-", "<:meta.angle", "x:meta.angle", ">:meta.angle end.obj"},
		{"cdc:outer.name", " :-", "e:outer2.name", "f:outer2.name inner2.name", "e:outer2.name", " :-", "q:other.q"},
	})
	assertLines(t, miniTokens(t, "capture_edge.json", "zq"), [][]string{{"z:-", "q:other.q"}})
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
