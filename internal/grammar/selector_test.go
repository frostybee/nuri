package grammar

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/frostybee/nuri/internal/shared"
)

func mustParse(t *testing.T, input string) *Selector {
	t.Helper()
	sel, err := ParseSelector(input)
	if err != nil {
		t.Fatalf("ParseSelector(%q): %v", input, err)
	}
	return sel
}

func names(list ...string) Operand {
	return Operand{Kind: OperandNames, Names: list}
}

func not(op Operand) Operand {
	return Operand{Kind: OperandNot, Negated: &op}
}

func or(alternatives ...[]Operand) Operand {
	return Operand{Kind: OperandOr, Alternatives: alternatives}
}

// matchCase is a selector, a scope stack and the expected result.
type matchCase struct {
	selector string
	scopes   []string
	want     bool
}

func checkMatches(t *testing.T, cases []matchCase) {
	t.Helper()
	for _, tc := range cases {
		got, _ := mustParse(t, tc.selector).Matches(tc.scopes)
		if got != tc.want {
			t.Errorf("%q.Matches(%v) = %v, want %v", tc.selector, tc.scopes, got, tc.want)
		}
	}
}

func TestTokenizeSelectorMirrorsTheVscodeTextmateRegex(t *testing.T) {
	cases := []struct {
		input string
		want  []string
	}{
		{"L:source.ts#meta.decorator.ts -comment", []string{"L:", "source.ts", "meta.decorator.ts", "-", "comment"}},
		{"meta.tag-name -a_b.c", []string{"meta.tag-name", "-", "a_b.c"}},
		{"xL:a R:b", []string{"xL:a", "R:", "b"}},
		{"é.ü -(x*", []string{".", "-", "(", "x"}},
		{"meta.tag.*.*.html", []string{"meta.tag.", ".", ".html"}},
		{"* !", nil},
	}
	for _, tc := range cases {
		if got := tokenizeSelector(tc.input); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("tokenizeSelector(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestParseSelectorPriorities(t *testing.T) {
	sel := mustParse(t, "L:source.js")
	want := []Composite{{Priority: PriorityLeft, Operands: []Operand{names("source.js")}}}
	if !reflect.DeepEqual(sel.Composites, want) {
		t.Errorf("got %+v, want %+v", sel.Composites, want)
	}
	for input, priority := range map[string]Priority{
		"R:source.python": PriorityRight,
		"source.python":   PriorityNone,
		"x: a":            PriorityNone,
	} {
		if got := mustParse(t, input).Composites[0].Priority; got != priority {
			t.Errorf("%q: priority %d, want %d", input, got, priority)
		}
	}
	// An unknown two byte priority token is consumed like a known one.
	if got := mustParse(t, "x: a").Composites[0].Operands; !reflect.DeepEqual(got, []Operand{names("a")}) {
		t.Errorf("x: a operands: %+v", got)
	}
}

func TestParseSelectorStructure(t *testing.T) {
	cases := []struct {
		input string
		want  []Operand
	}{
		{"L:source.ts#meta.decorator.ts -comment", []Operand{names("source.ts", "meta.decorator.ts"), not(names("comment"))}},
		{"a L: b", []Operand{names("a", "L:", "b")}},
		{"x -a b", []Operand{names("x"), not(names("a", "b"))}},
		{"(a, | b)", []Operand{or([]Operand{names("a")}, []Operand{names("b")})}},
		{
			"L:(meta.script.svelte | meta.style.svelte) (meta.lang.ts | meta.lang.typescript) - (meta source)",
			[]Operand{
				or([]Operand{names("meta.script.svelte")}, []Operand{names("meta.style.svelte")}),
				or([]Operand{names("meta.lang.ts")}, []Operand{names("meta.lang.typescript")}),
				not(or([]Operand{names("meta", "source")})),
			},
		},
	}
	for _, tc := range cases {
		if got := mustParse(t, tc.input).Composites[0].Operands; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %+v, want %+v", tc.input, got, tc.want)
		}
	}
	if n := len(mustParse(t, "L:source.ts, L:source.js, L:source.coffee").Composites); n != 3 {
		t.Errorf("comma separated composites: got %d, want 3", n)
	}
}

func TestSelectorMatchesBasic(t *testing.T) {
	checkMatches(t, []matchCase{
		{"L:source.js", []string{"source.js"}, true},
		{"L:source.js", []string{"source.js", "meta.function"}, true},
		{"L:source.js", []string{"text.html", "source.js.embedded"}, true},
		{"L:source.js", []string{"source.python"}, false},
		{"L:source.js", []string{"source.jsx"}, false},
		{"L:source.js", []string{""}, false},
		{"L:text.html -comment.block", []string{"text.html", "meta.tag"}, true},
		{"L:text.html -comment.block", []string{"text.html.basic", "comment.block.html"}, false},
		{"L:source.ts#meta.decorator.ts -comment", []string{"source.ts.ng", "meta.decorator.ts", "meta.objectliteral.ts"}, true},
		{"L:source.ts#meta.decorator.ts -comment", []string{"source.ts.ng", "meta.decorator.ts", "comment.line"}, false},
	})
	sel := mustParse(t, "x, R:a")
	if ok, p := sel.Matches([]string{"a"}); !ok || p != PriorityRight {
		t.Errorf("x, R:a on [a]: %v %d", ok, p)
	}
	// The best matching composite sets the priority.
	if ok, p := mustParse(t, "a, R:a").Matches([]string{"a"}); !ok || p != PriorityNone {
		t.Errorf("a, R:a on [a]: %v %d", ok, p)
	}
	sel = mustParse(t, "R:a, L:a b")
	if ok, p := sel.Matches([]string{"a", "b"}); !ok || p != PriorityLeft {
		t.Errorf("R:a, L:a b on [a b]: %v %d", ok, p)
	}
	if ok, p := sel.Matches([]string{"a"}); !ok || p != PriorityRight {
		t.Errorf("R:a, L:a b on [a]: %v %d", ok, p)
	}
}

func TestSelectorNamesMatchAsAnOrderedSubsequence(t *testing.T) {
	checkMatches(t, []matchCase{
		{"a b", []string{"a", "x", "b"}, true},
		{"a b", []string{"b", "a"}, false},
		{"a b", []string{"a"}, false},
		{"a a", []string{"a"}, false},
		{"a a", []string{"a.b", "a"}, true},
		{"a L: b", []string{"a", "L:", "b"}, true},
		{"a L: b", []string{"a", "b"}, false},
	})
}

func TestSelectorNegationTakesTheNextOperand(t *testing.T) {
	checkMatches(t, []matchCase{
		{"x -a b", []string{"x", "a"}, true},
		{"x -a b", []string{"x", "b"}, true},
		{"x -a b", []string{"x", "a", "b"}, false},
		{"x - - a", []string{"x", "a"}, true},
		{"x - - a", []string{"x"}, false},
		{"-", []string{"a"}, false},
		{"a -", []string{"a"}, false},
	})
}

func TestSelectorGroupsMatchTheWholeStack(t *testing.T) {
	blade := "L:(text.html.php.blade meta.tag - (comment.block.blade | meta.embedded.block.blade))"
	glimmer := "L:source.gjs -comment -(string -meta.embedded)"
	svelte := "L:meta.script.svelte - meta.lang - (meta source)"
	checkMatches(t, []matchCase{
		{"L:(source.ts | source.js)", []string{"source.js"}, true},
		{"L:(source.ts | source.js)", []string{"source.python"}, false},
		{svelte, []string{"source.svelte", "meta.script.svelte"}, true},
		{svelte, []string{"source.svelte", "meta.script.svelte", "meta.embedded.block.svelte", "source.js"}, false},
		{svelte, []string{"source.svelte", "meta.script.svelte", "meta.lang.ts"}, false},
		// A positive group with a negation inside.
		{blade, []string{"text.html.php.blade", "meta.tag.x"}, true},
		{blade, []string{"text.html.php.blade"}, false},
		{blade, []string{"meta.tag.x"}, false},
		{blade, []string{"text.html.php.blade", "meta.tag.x", "comment.block.blade"}, false},
		// A negated group with a negation inside.
		{glimmer, []string{"source.gjs"}, true},
		{glimmer, []string{"source.gjs", "string.quoted"}, false},
		{glimmer, []string{"source.gjs", "string.template", "meta.embedded.x"}, true},
		{glimmer, []string{"source.gjs", "meta.embedded.x", "comment.line"}, false},
		// Separate operands match independently, in any order.
		{"(a) (b)", []string{"a", "b"}, true},
		{"(a) (b)", []string{"b", "a"}, true},
		{"(a) (b)", []string{"a"}, false},
	})
}

func TestSelectorEmptyConjunctionsMatchEverything(t *testing.T) {
	checkMatches(t, []matchCase{
		{"L:*", []string{"source.js"}, true},
		{"L:*", nil, true},
		{"R:", []string{"a"}, true},
		{"*", []string{"a"}, false},
		{"a, *", []string{"b"}, false},
		{"a, L:*", []string{"b"}, true},
		{", a", []string{"b"}, true},
		{"(a | )", []string{"b"}, true},
		{"(a | c)", []string{"b"}, false},
		{"", []string{"a"}, false},
	})
	if n := len(mustParse(t, "*").Composites); n != 0 {
		t.Errorf("* composites: %d, want 0", n)
	}
	for input, want := range map[string]int{"a,": 1, "a, *": 1, "a ) , b": 1} {
		if n := len(mustParse(t, input).Composites); n != want {
			t.Errorf("%q composites: %d, want %d", input, n, want)
		}
	}
	// A stray closing parenthesis ends the selector.
	checkMatches(t, []matchCase{{"a ) , b", []string{"b"}, false}})
}

func TestSelectorToleratesGarbageAndDeepNesting(t *testing.T) {
	if len(mustParse(t, "!!! ((( L: , | ) source.js").Composites) == 0 {
		t.Error("garbage selector produced no composites")
	}
	mustParse(t, "é.ü -(x")
	for _, input := range []string{
		strings.Repeat("(", 10000),
		strings.Repeat("-", 10000),
		strings.Repeat("(", 10000) + "a" + strings.Repeat(")", 10000),
		strings.Repeat("-(", 10000) + "a",
	} {
		mustParse(t, input).Matches([]string{"a", "b"})
	}
	nested := strings.Repeat("(", 60) + "a" + strings.Repeat(")", 60)
	checkMatches(t, []matchCase{{nested, []string{"a"}, true}, {nested, []string{"b"}, false}})
}

func FuzzParseSelector(f *testing.F) {
	for _, seed := range []string{
		"L:source.js -comment",
		"R:text.html - (comment.block, text.html meta.embedded, meta.tag.*.*.html)",
		"L:(text.html.php.blade meta.tag - (comment.block.blade | meta.embedded.block.blade))",
		"L:source.gjs -comment -(string -meta.embedded)",
		"((( L: , | ) -",
	} {
		f.Add(seed)
	}
	scopes := []string{"text.html.php.blade", "meta.tag.x", "source.js", "comment.block"}
	f.Fuzz(func(t *testing.T, input string) {
		sel, err := ParseSelector(input)
		if err != nil {
			t.Fatalf("ParseSelector(%q): %v", input, err)
		}
		sel.Matches(scopes)
		sel.Matches(nil)
	})
}

func TestParseAllGrammarInjectionSelectors(t *testing.T) {
	grammars, err := filepath.Glob(filepath.Join(shared.GrammarsDir(t), "*.json"))
	if err != nil || len(grammars) == 0 {
		t.Fatal("no grammar files found")
	}

	totalSelectors := 0
	for _, path := range grammars {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		var raw struct {
			Injections map[string]json.RawMessage `json:"injections"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			continue
		}
		for selectorStr := range raw.Injections {
			sel, err := ParseSelector(selectorStr)
			if err != nil {
				t.Errorf("%s: selector %q: %v", filepath.Base(path), selectorStr, err)
				continue
			}
			if len(sel.Composites) == 0 || len(sel.Composites[0].Operands) == 0 {
				t.Errorf("%s: selector %q parsed to nothing", filepath.Base(path), selectorStr)
			}
			totalSelectors++
		}
	}
	t.Logf("parsed %d injection selectors across all grammars", totalSelectors)
}
