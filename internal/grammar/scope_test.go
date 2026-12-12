package grammar

import (
	"errors"
	"testing"
)

type mapResolver map[string]*Grammar

func (m mapResolver) GetGrammarByScope(scope string) (*Grammar, error) {
	if g, ok := m[scope]; ok {
		return g, nil
	}
	return nil, errors.New("not found")
}

func mustParseGrammar(t *testing.T, src string) *Grammar {
	t.Helper()
	g, err := ParseGrammar([]byte(src))
	if err != nil {
		t.Fatalf("ParseGrammar: %v", err)
	}
	return g
}

func patternsOf(t *testing.T, res *CompileResult, err error) []string {
	t.Helper()
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	var out []string
	for _, r := range res.Rules {
		out = append(out, string(r.Pattern))
	}
	return out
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

// A rule defined under a collection with its own repository keeps those keys when
// its patterns are compiled on their own, as a stack frame's patterns are.
func TestRepositoryForKeepsTheEnclosingRepository(t *testing.T) {
	g := mustParseGrammar(t, `{"scopeName": "source.t",
		"patterns": [{"include": "#lang"}, {"begin": "r", "end": "s", "patterns": [{"include": "#inner"}]}],
		"repository": {
			"inner": {"match": "ROOT"},
			"lang": {
				"patterns": [{"begin": "a", "end": "b",
					"beginCaptures": {"0": {"patterns": [{"include": "#inner"}]}},
					"patterns": [{"include": "#inner"}, {"include": "#only_local"}]}],
				"repository": {"inner": {"match": "LOCAL"}, "only_local": {"match": "ONLY"}}
			}
		}}`)
	nested := g.Repository["lang"].(*CollectionRule).Patterns[0].(*BeginEndRule)
	res, err := CompilePatterns(nested.Patterns, g, RepositoryFor(nested, g), nil, nil)
	if got := patternsOf(t, res, err); !equalStrings(got, []string{"LOCAL", "ONLY"}) {
		t.Errorf("nested rule patterns: %q", got)
	}
	capture := nested.BeginCaptures["0"]
	res, err = CompilePatterns(capture.Patterns, g, RepositoryFor(capture, g), nil, nil)
	if got := patternsOf(t, res, err); !equalStrings(got, []string{"LOCAL"}) {
		t.Errorf("capture patterns: %q", got)
	}
	root := g.Patterns[1].(*BeginEndRule)
	if root.ScopeRepository != nil {
		t.Error("a rule at the root should use the grammar repository")
	}
	res, err = CompilePatterns(root.Patterns, g, RepositoryFor(root, g), nil, nil)
	if got := patternsOf(t, res, err); !equalStrings(got, []string{"ROOT"}) {
		t.Errorf("root rule patterns: %q", got)
	}
}

// $base is the grammar tokenization started with; $self is the grammar of the rule.
func TestBaseIncludeResolvesToTheBaseGrammar(t *testing.T) {
	base := mustParseGrammar(t, `{"scopeName": "source.base",
		"patterns": [{"match": "first"}, {"include": "source.inner"}]}`)
	inner := mustParseGrammar(t, `{"scopeName": "source.inner",
		"patterns": [{"begin": "open", "end": "close", "patterns": [{"include": "$base"}]},
			{"begin": "self", "end": "close", "patterns": [{"include": "$self"}]}]}`)
	resolver := mapResolver{"source.base": base, "source.inner": inner}
	viaBase := inner.Patterns[0].(*BeginEndRule)
	viaSelf := inner.Patterns[1].(*BeginEndRule)

	res, err := CompilePatternsWithBase(viaBase.Patterns, inner, inner.Repository, base, nil, resolver)
	if got := patternsOf(t, res, err); !equalStrings(got, []string{"first", "open", "self"}) {
		t.Errorf("$base with a base grammar: %q", got)
	}
	res, err = CompilePatternsWithBase(viaSelf.Patterns, inner, inner.Repository, base, nil, resolver)
	if got := patternsOf(t, res, err); !equalStrings(got, []string{"open", "self"}) {
		t.Errorf("$self with a base grammar: %q", got)
	}
	res, err = CompilePatterns(viaBase.Patterns, inner, inner.Repository, nil, resolver)
	if got := patternsOf(t, res, err); !equalStrings(got, []string{"open", "self"}) {
		t.Errorf("$base without a base grammar: %q", got)
	}
}

func TestEmptyBeginIsABeginRule(t *testing.T) {
	g := mustParseGrammar(t, `{"scopeName": "source.t", "patterns": [
		{"begin": "", "end": "$", "name": "zero"},
		{"begin": "", "while": "w", "name": "zero.while"},
		{"match": "", "name": "no.match"},
		{"begin": null, "name": "no.begin"}
	]}`)
	if r, ok := g.Patterns[0].(*BeginEndRule); !ok || r.Begin != "" || r.End != "$" {
		t.Errorf("empty begin with end: %#v", g.Patterns[0])
	}
	if _, ok := g.Patterns[1].(*BeginWhileRule); !ok {
		t.Errorf("empty begin with while: %#v", g.Patterns[1])
	}
	for _, i := range []int{2, 3} {
		if r, ok := g.Patterns[i].(*MatchRule); !ok || r.Match != "" {
			t.Errorf("pattern %d should stay a rule without a pattern: %#v", i, g.Patterns[i])
		}
	}
	res, err := CompilePatterns(g.Patterns, g, g.Repository, nil, nil)
	if got := patternsOf(t, res, err); !equalStrings(got, []string{"", ""}) {
		t.Errorf("scanner patterns: %q", got)
	}
}

func TestResolveScopeBackrefs(t *testing.T) {
	cases := []struct {
		name     string
		captures []string
		want     string
	}{
		{"meta.$1.x", []string{"all", "Tag"}, "meta.Tag.x"},
		{"meta.${1:/downcase}.x", []string{"all", "Tag"}, "meta.tag.x"},
		{"meta.${1:/upcase}.x", []string{"all", "Tag"}, "meta.TAG.x"},
		{"meta.$1.x", []string{"all", "..dots"}, "meta.dots.x"},
		// A group that exists but did not match gives an empty string.
		{"meta.svg.$2.end", []string{"all", "a", ""}, "meta.svg..end"},
		// A group the pattern does not have keeps the marker.
		{"meta.$3.x", []string{"all", "a"}, "meta.$3.x"},
		{"plain", []string{"all"}, "plain"},
	}
	for _, tc := range cases {
		if got := ResolveScopeBackrefs(tc.name, tc.captures); got != tc.want {
			t.Errorf("ResolveScopeBackrefs(%q, %q) = %q, want %q", tc.name, tc.captures, got, tc.want)
		}
	}
}
