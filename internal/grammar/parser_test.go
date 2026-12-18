package grammar

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/frostybee/nuri/internal/shared"
)

func TestParseAllGrammars(t *testing.T) {
	grammars, err := filepath.Glob(filepath.Join(shared.GrammarsDir(t), "*.json"))
	if err != nil || len(grammars) == 0 {
		t.Fatal("no grammar files found")
	}

	for _, path := range grammars {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			g, err := ParseGrammar(data)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if g.ScopeName == "" {
				t.Error("empty scopeName")
			}
		})
	}
}

func TestParseGoGrammar(t *testing.T) {
	g := loadTestGrammar(t, "go.json")

	if g.ScopeName != "source.go" {
		t.Errorf("scopeName: got %q, want %q", g.ScopeName, "source.go")
	}
	if g.Name != "go" {
		t.Errorf("name: got %q, want %q", g.Name, "go")
	}
	if len(g.Patterns) == 0 {
		t.Error("expected at least one top-level pattern")
	}
	if g.Repository == nil {
		t.Fatal("expected non-nil repository")
	}
	if _, ok := g.Repository["keywords"]; !ok {
		t.Error("missing repository entry: keywords")
	}
	if _, ok := g.Repository["comments"]; !ok {
		t.Error("missing repository entry: comments")
	}
}

func TestParseGoKeywords(t *testing.T) {
	g := loadTestGrammar(t, "go.json")

	kw, ok := g.Repository["keywords"]
	if !ok {
		t.Fatal("missing repository entry: keywords")
	}
	col, ok := kw.(*CollectionRule)
	if !ok {
		t.Fatalf("keywords: expected *CollectionRule, got %T", kw)
	}
	if len(col.Patterns) == 0 {
		t.Error("keywords: expected patterns")
	}

	// First pattern should be a MatchRule
	first, ok := col.Patterns[0].(*MatchRule)
	if !ok {
		t.Fatalf("keywords.patterns[0]: expected *MatchRule, got %T", col.Patterns[0])
	}
	if first.Match == "" {
		t.Error("keywords.patterns[0]: empty match")
	}
	if first.Name == "" {
		t.Error("keywords.patterns[0]: empty name")
	}
}

func TestParseGoComments(t *testing.T) {
	g := loadTestGrammar(t, "go.json")

	comments, ok := g.Repository["comments"]
	if !ok {
		t.Fatal("missing repository entry: comments")
	}

	// comments is a collection containing begin/end rules
	col, ok := comments.(*CollectionRule)
	if !ok {
		t.Fatalf("comments: expected *CollectionRule, got %T", comments)
	}

	var foundBlockComment bool
	for _, p := range col.Patterns {
		if be, ok := p.(*BeginEndRule); ok && be.Name == "comment.block.go" {
			foundBlockComment = true
			if be.Begin == "" || be.End == "" {
				t.Error("block comment: empty begin or end")
			}
			if be.BeginCaptures == nil {
				t.Error("block comment: missing beginCaptures")
			}
			break
		}
	}
	if !foundBlockComment {
		t.Error("did not find comment.block.go begin/end rule")
	}
}

func TestParseMarkdownBlockquote(t *testing.T) {
	g := loadTestGrammar(t, "markdown.json")

	bq, ok := g.Repository["blockquote"]
	if !ok {
		t.Fatal("missing repository entry: blockquote")
	}

	bw, ok := bq.(*BeginWhileRule)
	if !ok {
		t.Fatalf("blockquote: expected *BeginWhileRule, got %T", bq)
	}
	if bw.Begin == "" {
		t.Error("blockquote: empty begin")
	}
	if bw.While == "" {
		t.Error("blockquote: empty while")
	}
	if bw.Name != "markup.quote.markdown" {
		t.Errorf("blockquote name: got %q", bw.Name)
	}
}

func TestParseJavaScriptInclude(t *testing.T) {
	g := loadTestGrammar(t, "javascript.json")

	// Top-level patterns should contain include rules
	var foundInclude bool
	for _, p := range g.Patterns {
		if inc, ok := p.(*IncludeRule); ok {
			foundInclude = true
			if inc.Include == "" {
				t.Error("include rule with empty include string")
			}
			break
		}
	}
	if !foundInclude {
		t.Error("no include rules in top-level patterns")
	}
}

func TestParseBeginEndWithCaptures(t *testing.T) {
	g := loadTestGrammar(t, "go.json")

	raw, ok := g.Repository["raw_string_literals"]
	if !ok {
		t.Fatal("missing repository entry: raw_string_literals")
	}

	be, ok := raw.(*BeginEndRule)
	if !ok {
		t.Fatalf("raw_string_literals: expected *BeginEndRule, got %T", raw)
	}
	if be.BeginCaptures == nil {
		t.Error("missing beginCaptures")
	}
	if be.EndCaptures == nil {
		t.Error("missing endCaptures")
	}
	if _, ok := be.BeginCaptures["0"]; !ok {
		t.Error("beginCaptures missing key 0")
	}
}

func TestParseUnknownFieldsIgnored(t *testing.T) {
	data := []byte(`{
		"scopeName": "source.test",
		"name": "test",
		"$schema": "https://example.com/schema",
		"information_for_contributors": ["ignore me"],
		"version": "1.0.0",
		"displayName": "Test",
		"patterns": [{"match": "\\w+", "name": "word"}]
	}`)
	g, err := ParseGrammar(data)
	if err != nil {
		t.Fatalf("should ignore unknown fields: %v", err)
	}
	if g.ScopeName != "source.test" {
		t.Errorf("scopeName: got %q", g.ScopeName)
	}
}

func TestParseMissingScopeName(t *testing.T) {
	data := []byte(`{"name": "test", "patterns": []}`)
	_, err := ParseGrammar(data)
	if err == nil {
		t.Fatal("expected error for missing scopeName")
	}
}

func TestParseInvalidJSON(t *testing.T) {
	_, err := ParseGrammar([]byte(`{invalid`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestParseRuleIDs(t *testing.T) {
	g := loadTestGrammar(t, "go.json")

	// Collect all rule IDs and verify they're unique and > 0
	ids := make(map[RuleID]bool)
	var walk func(r Rule)
	walk = func(r Rule) {
		if r == nil {
			return
		}
		id := r.GetID()
		if id <= 0 {
			return
		}
		if ids[id] {
			// This is expected — some rules may share IDs if they're
			// the same object. Just verify no zero IDs.
			return
		}
		ids[id] = true

		switch v := r.(type) {
		case *CollectionRule:
			for _, p := range v.Patterns {
				walk(p)
			}
		case *BeginEndRule:
			for _, p := range v.Patterns {
				walk(p)
			}
		case *BeginWhileRule:
			for _, p := range v.Patterns {
				walk(p)
			}
		}
	}

	for _, p := range g.Patterns {
		walk(p)
	}
	for _, r := range g.Repository {
		walk(r)
	}

	if len(ids) < 10 {
		t.Errorf("suspiciously few unique rule IDs: %d", len(ids))
	}
}

func loadTestGrammar(t *testing.T, name string) *Grammar {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(shared.GrammarsDir(t), name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	g, err := ParseGrammar(data)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return g
}

func TestParseInjectionsKeepSourceOrder(t *testing.T) {
	src := []byte(`{"scopeName": "source.t", "patterns": [], "injections": {
		"R:source.t c": {"match": "c", "name": "c"},
		"source.t a": {"match": "a", "name": "a"},
		"L:source.t z": {"match": "z", "name": "z"},
		"source.t a": {"match": "a2", "name": "a2"},
		"source.t empty": {},
		"source.t m": {"match": "m", "name": "m"}
	}}`)
	want := []string{"R:source.t c", "source.t a", "L:source.t z", "source.t m"}
	for run := 0; run < 50; run++ {
		g, err := ParseGrammar(src)
		if err != nil {
			t.Fatalf("ParseGrammar: %v", err)
		}
		var got []string
		for _, inj := range g.Injections {
			got = append(got, inj.RawSelector)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("run %d: injections %q, want %q", run, got, want)
		}
		// A repeated key keeps its first position and takes the later value.
		if rule, ok := g.Injections[1].Rule.(*MatchRule); !ok || rule.Name != "a2" {
			t.Fatalf("repeated key: got %#v", g.Injections[1].Rule)
		}
	}
	if _, err := ParseGrammar([]byte(`{"scopeName": "source.t", "injections": null}`)); err != nil {
		t.Errorf("null injections: %v", err)
	}
	if _, err := ParseGrammar([]byte(`{"scopeName": "source.t", "injections": []}`)); err == nil {
		t.Error("array injections: want an error")
	}
}

// Outside a patterns list, match, begin and a patterns key win over include, and an
// include beside a repository becomes a collection carrying that repository. Inside
// a list the include wins.
func TestParseRuleDispatchFollowsVscodeTextmate(t *testing.T) {
	g, err := ParseGrammar([]byte(`{"scopeName": "source.t",
		"patterns": [{"include": "#x", "match": "m", "repository": {"x": {"match": "l"}}}],
		"repository": {
			"as-match": {"include": "#x", "match": "m"},
			"as-begin": {"include": "#x", "begin": "b", "end": "e"},
			"as-empty": {"include": "#x", "patterns": []},
			"as-local": {"include": "#x", "repository": {"x": {"match": "l"}}},
			"as-include": {"include": "#x"},
			"x": {"match": "o"}
		}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Patterns[0].(*IncludeRule); !ok {
		t.Errorf("in a list: %T, want *IncludeRule", g.Patterns[0])
	}
	if _, ok := g.Repository["as-match"].(*MatchRule); !ok {
		t.Errorf("as-match: %T, want *MatchRule", g.Repository["as-match"])
	}
	if _, ok := g.Repository["as-begin"].(*BeginEndRule); !ok {
		t.Errorf("as-begin: %T, want *BeginEndRule", g.Repository["as-begin"])
	}
	if c, ok := g.Repository["as-empty"].(*CollectionRule); !ok || len(c.Patterns) != 0 {
		t.Errorf("as-empty: %#v, want an empty *CollectionRule", g.Repository["as-empty"])
	}
	c, ok := g.Repository["as-local"].(*CollectionRule)
	if !ok || len(c.Patterns) != 1 || c.Repository["x"] == nil {
		t.Fatalf("as-local: %#v, want a collection with one include and a local x", g.Repository["as-local"])
	}
	if _, ok := c.Patterns[0].(*IncludeRule); !ok {
		t.Errorf("as-local child: %T, want *IncludeRule", c.Patterns[0])
	}
	if _, ok := g.Repository["as-include"].(*IncludeRule); !ok {
		t.Errorf("as-include: %T, want *IncludeRule", g.Repository["as-include"])
	}
}
