package grammar

import "testing"

// compiledPatterns parses a grammar and returns the patterns its root scanner holds.
func compiledPatterns(t *testing.T, src string) []string {
	t.Helper()
	g, err := ParseGrammar([]byte(src))
	if err != nil {
		t.Fatalf("ParseGrammar: %v", err)
	}
	res, err := CompilePatterns(g.Patterns, g, g.Repository, nil, nil)
	if err != nil {
		t.Fatalf("CompilePatterns: %v", err)
	}
	var out []string
	for _, r := range res.Rules {
		out = append(out, string(r.Pattern))
	}
	return out
}

func TestHollowRulesAreSkipped(t *testing.T) {
	cases := []struct {
		name     string
		patterns string
		repo     string
		want     []string
	}{
		{"missing local include", `{"begin": "a", "end": "b", "patterns": [{"include": "#nope"}]}`, `{}`, nil},
		{"missing grammar include", `{"begin": "a", "end": "b", "patterns": [{"include": "source.nope#x"}]}`, `{}`, nil},
		{"one present child keeps the rule", `{"begin": "a", "end": "b", "patterns": [{"include": "#nope"}, {"match": "m"}]}`, `{}`, []string{"a"}},
		{"no declared patterns", `{"begin": "a", "end": "b"}`, `{}`, []string{"a"}},
		{"empty pattern list", `{"begin": "a", "end": "b", "patterns": []}`, `{}`, []string{"a"}},
		{"nested hollow rule cascades", `{"begin": "a", "end": "b", "patterns": [{"begin": "c", "end": "d", "patterns": [{"include": "#nope"}]}]}`, `{}`, nil},
		{"while rule", `{"begin": "a", "while": "b", "patterns": [{"include": "#nope"}]}`, `{}`, nil},
		{"include of a hollow rule", `{"begin": "a", "end": "b", "patterns": [{"include": "#hollow"}]}`,
			`{"hollow": {"begin": "c", "end": "d", "patterns": [{"include": "#nope"}]}}`, nil},
		{"include of a hollow collection", `{"begin": "a", "end": "b", "patterns": [{"include": "#group"}]}`,
			`{"group": {"patterns": [{"include": "#nope"}]}}`, nil},
		{"empty rule is a present child", `{"begin": "a", "end": "b", "patterns": [{}, {"include": "#nope"}]}`, `{}`, []string{"a"}},
		{"empty match is a present child", `{"begin": "a", "end": "b", "patterns": [{"match": ""}, {"include": "#nope"}]}`, `{}`, []string{"a"}},
		{"include of an empty repository entry", `{"begin": "a", "end": "b", "patterns": [{"include": "#placeholder"}]}`,
			`{"placeholder": {"patterns": []}}`, []string{"a"}},
		{"include of an empty repository array", `{"begin": "a", "end": "b", "patterns": [{"include": "#placeholder"}]}`,
			`{"placeholder": []}`, []string{"a"}},
		{"collection with an empty rule is present", `{"begin": "a", "end": "b", "patterns": [{"include": "#group"}]}`,
			`{"group": {"patterns": [{"include": "#nope"}, {}]}}`, []string{"a"}},
		{"self include is present", `{"begin": "a", "end": "b", "patterns": [{"include": "$self"}]}`, `{}`, []string{"a"}},
		{"cycle counts as present", `{"include": "#loop"}`,
			`{"loop": {"begin": "a", "end": "b", "patterns": [{"include": "#loop"}]}}`, []string{"a"}},
		{"local repository is seen", `{"include": "#outer"}`,
			`{"outer": {"patterns": [{"begin": "a", "end": "b", "patterns": [{"include": "#inner"}]}], "repository": {"inner": {"match": "m"}}}}`, []string{"a"}},
	}
	for _, tc := range cases {
		src := `{"scopeName": "source.t", "patterns": [` + tc.patterns + `], "repository": ` + tc.repo + `}`
		got := compiledPatterns(t, src)
		if len(got) != len(tc.want) || (len(got) > 0 && got[0] != tc.want[0]) {
			t.Errorf("%s: scanner patterns %q, want %q", tc.name, got, tc.want)
		}
	}
}
