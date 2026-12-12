package grammar

import "testing"

func TestRewriteZAnchor(t *testing.T) {
	cases := map[string]string{
		`abc`:       `abc`,
		`a\z`:       `a$(?!\n)(?<!\n)`,
		`\z|\zb`:    `$(?!\n)(?<!\n)|$(?!\n)(?<!\n)b`,
		`a\\z`:      `a\\z`,
		`a\\\z`:     `a\\$(?!\n)(?<!\n)`,
		`\Z\A\G`:    `\Z\A\G`,
		`trailing\`: `trailing\`,
		`é\z`:       `é$(?!\n)(?<!\n)`,
	}
	for in, want := range cases {
		if got := rewriteZAnchor(in); got != want {
			t.Errorf("rewriteZAnchor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseRewritesZAnchorInEveryPatternKind(t *testing.T) {
	g, err := ParseGrammar([]byte(`{"scopeName": "source.t", "patterns": [
		{"match": "m\\z"},
		{"begin": "b\\z", "end": "e\\z"},
		{"begin": "w\\z", "while": "x\\z"}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	const z = `$(?!\n)(?<!\n)`
	if r := g.Patterns[0].(*MatchRule); r.Match != "m"+z {
		t.Errorf("match: %q", r.Match)
	}
	if r := g.Patterns[1].(*BeginEndRule); r.Begin != "b"+z || r.End != "e"+z {
		t.Errorf("begin/end: %q %q", r.Begin, r.End)
	}
	if r := g.Patterns[2].(*BeginWhileRule); r.Begin != "w"+z || r.While != "x"+z {
		t.Errorf("begin/while: %q %q", r.Begin, r.While)
	}
}
