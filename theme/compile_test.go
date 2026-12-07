package theme

import (
	"sync"
	"testing"
)

// TestHandBuiltThemeFallback verifies a Theme constructed without Parse
// (no cached rule trie) matches identically to its Parse-built equivalent.
func TestHandBuiltThemeFallback(t *testing.T) {
	data := []byte(`{
		"name": "test",
		"tokenColors": [
			{"scope": "keyword", "settings": {"foreground": "#aaaaaa"}},
			{"scope": "source.go keyword.control", "settings": {"foreground": "#bbbbbb"}},
			{"scope": "string", "settings": {"foreground": "#cccccc", "fontStyle": "italic"}}
		]
	}`)
	parsed, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	handBuilt := &Theme{
		TokenColors: []TokenColor{
			{Scopes: []string{"keyword"}, Settings: TokenSettings{Foreground: "#aaaaaa", FontStyle: FontStyleNotSet}},
			{Scopes: []string{"source.go keyword.control"}, Settings: TokenSettings{Foreground: "#bbbbbb", FontStyle: FontStyleNotSet}},
			{Scopes: []string{"string"}, Settings: TokenSettings{Foreground: "#cccccc", FontStyle: FontStyleItalic}},
			{Scopes: nil, Settings: TokenSettings{Foreground: "#dddddd", FontStyle: FontStyleNotSet}},
		},
	}

	stacks := [][]string{
		{"source.go", "keyword.control.go"},
		{"source.go", "string.quoted.double.go"},
		{"source.js", "keyword.operator.js"},
		{"source.go"},
	}
	for _, stack := range stacks {
		got := handBuilt.Match(stack)
		want := parsed.Match(stack)
		if got != want {
			t.Errorf("stack %v: hand-built %+v != parsed %+v", stack, got, want)
		}
	}
}

// TestInPlaceScopeMutation verifies that editing Scopes after Parse takes
// effect rather than serving the stale cached rule trie.
func TestInPlaceScopeMutation(t *testing.T) {
	data := []byte(`{
		"name": "test",
		"tokenColors": [
			{"scope": "keyword", "settings": {"foreground": "#aaaaaa"}}
		]
	}`)
	th, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if got := th.Match([]string{"string.quoted"}); got.Foreground == "#aaaaaa" {
		t.Fatal("string.quoted should not match selector keyword")
	}

	th.TokenColors[0].Scopes[0] = "string"

	if got := th.Match([]string{"string.quoted"}); got.Foreground != "#aaaaaa" {
		t.Errorf("after mutation, string.quoted should match: got %+v", got)
	}
	if got := th.Match([]string{"keyword.control"}); got.Foreground == "#aaaaaa" {
		t.Errorf("after mutation, keyword.control should no longer match: got %+v", got)
	}
}

// TestMatchConcurrent is a race-detector smoke test: Match on a shared
// parsed theme must be safe from many goroutines (the trie is published
// through an atomic pointer and never mutated after it is built).
// TestCopyWithAdjustedColorsReusesStructure mirrors contrast correction: a
// shallow copy whose rules change only in color values must report the copy's
// colors, not the original's.
func TestCopyWithAdjustedColorsReusesStructure(t *testing.T) {
	data := []byte(`{
		"name": "test",
		"tokenColors": [
			{"scope": "keyword", "settings": {"foreground": "#aaaaaa"}}
		]
	}`)
	th, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	stack := []string{"source", "keyword.control"}
	if got := th.Match(stack); got.Foreground != "#aaaaaa" {
		t.Fatalf("original: %+v", got)
	}
	cp := *th
	cp.TokenColors = append([]TokenColor(nil), th.TokenColors...)
	cp.TokenColors[0].Settings.Foreground = "#bbbbbb"
	if got := cp.Match(stack); got.Foreground != "#bbbbbb" {
		t.Errorf("copy: foreground = %q, want #bbbbbb", got.Foreground)
	}
	if got := th.Match(stack); got.Foreground != "#aaaaaa" {
		t.Errorf("original after copy: foreground = %q, want #aaaaaa", got.Foreground)
	}
}

func TestMatchConcurrent(t *testing.T) {
	data := []byte(`{
		"name": "test",
		"tokenColors": [
			{"scope": "keyword", "settings": {"foreground": "#aaaaaa"}},
			{"scope": "source.go string", "settings": {"foreground": "#bbbbbb"}}
		]
	}`)
	th, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	stacks := [][]string{
		{"source.go", "keyword.control.go"},
		{"source.go", "string.quoted.double.go"},
	}
	want := []TokenSettings{th.Match(stacks[0]), th.Match(stacks[1])}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				k := i % len(stacks)
				if got := th.Match(stacks[k]); got != want[k] {
					t.Errorf("concurrent Match mismatch: got %+v, want %+v", got, want[k])
					return
				}
			}
		}()
	}
	wg.Wait()
}
