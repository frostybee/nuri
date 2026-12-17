package fidelity_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/frostybee/nuri/internal/oniguruma"
	"github.com/frostybee/nuri/internal/registry"
	"github.com/frostybee/nuri/internal/tokenizer"
)

// The conformance suites are vscode-textmate's own tokenizer test cases (first-mate,
// suite1 and the while tests), with expected tokens produced by running
// vscode-textmate over them (tools/genfixtures/conformance.mjs). Each test brings
// its own grammars, so it gets its own repository.

type conformanceSuite struct {
	Grammars map[string]json.RawMessage `json:"grammars"`
	Tests    []conformanceCase          `json:"tests"`
}

type conformanceCase struct {
	Desc       string            `json:"desc"`
	ScopeName  string            `json:"scopeName"`
	Grammars   []string          `json:"grammars"`
	Injections []string          `json:"injections"`
	Lines      []conformanceLine `json:"lines"`
}

type conformanceLine struct {
	Line   string             `json:"line"`
	Tokens []conformanceToken `json:"tokens"`
}

type conformanceToken struct {
	Start  int      `json:"start"`
	End    int      `json:"end"`
	Scopes []string `json:"scopes"`
}

// conformanceHeld lists tests that are known to differ, as "suite/description", with
// the reason. A held test that passes fails the suite, so the list cannot go stale.
var conformanceHeld = map[string]string{}

// conformanceRepository holds the test's grammars. The test names the grammars that
// are injected into its own grammar; the engine reads that from injectTo.
func conformanceRepository(suite *conformanceSuite, tc *conformanceCase) (*registry.Repository, error) {
	// A later grammar with the same scope name replaces an earlier one.
	byScope := map[string]map[string]any{}
	for _, path := range tc.Grammars {
		var g map[string]any
		if err := json.Unmarshal(suite.Grammars[path], &g); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		scope, _ := g["scopeName"].(string)
		byScope[scope] = g
	}
	scopes := make([]string, 0, len(byScope))
	for scope := range byScope {
		scopes = append(scopes, scope)
	}
	sort.Strings(scopes)

	repo, err := registry.NewRepository(fstest.MapFS{})
	if err != nil {
		return nil, err
	}
	for i, scope := range scopes {
		g := byScope[scope]
		if slices.Contains(tc.Injections, scope) {
			g["injectTo"] = []string{tc.ScopeName}
		}
		data, err := json.Marshal(g)
		if err != nil {
			return nil, err
		}
		if err := repo.Register(fmt.Sprintf("g%d", i), data); err != nil {
			return nil, err
		}
	}
	return repo, nil
}

func runConformanceCase(ctx context.Context, suite *conformanceSuite, tc *conformanceCase, lib oniguruma.OnigLib) error {
	repo, err := conformanceRepository(suite, tc)
	if err != nil {
		return err
	}
	g, err := repo.GetByScope(tc.ScopeName)
	if err != nil {
		return err
	}
	lines := make([]string, len(tc.Lines))
	for i, l := range tc.Lines {
		lines[i] = l.Line
	}
	result, err := tokenizer.Tokenize(ctx, []byte(strings.Join(lines, "\n")), g, lib, tokenizer.TokenizeOptions{}, repo)
	if err != nil {
		return err
	}
	if len(result.Diagnostics) > 0 {
		return fmt.Errorf("diagnostics: %+v", result.Diagnostics)
	}
	for i, want := range tc.Lines {
		var got []conformanceToken
		// A trailing empty line is not a line of its own for the tokenizer.
		if i < len(result.Lines) {
			for _, tok := range result.Lines[i] {
				if tok.End > tok.Start {
					got = append(got, conformanceToken{Start: tok.Start, End: tok.End, Scopes: tok.Scopes})
				}
			}
		}
		for at := 0; at < max(len(got), len(want.Tokens)); at++ {
			if at >= len(got) || at >= len(want.Tokens) ||
				got[at].Start != want.Tokens[at].Start || got[at].End != want.Tokens[at].End ||
				!slices.Equal(got[at].Scopes, want.Tokens[at].Scopes) {
				var g, w any = "none", "none"
				if at < len(got) {
					g = got[at]
				}
				if at < len(want.Tokens) {
					w = want.Tokens[at]
				}
				return fmt.Errorf("line %d %q, token %d\n  want %+v\n  got  %+v", i, want.Line, at, w, g)
			}
		}
	}
	return nil
}

func runConformanceSuite(t *testing.T, name string) {
	data, err := os.ReadFile(filepath.Join("testdata", "conformance", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var suite conformanceSuite
	if err := json.Unmarshal(data, &suite); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	eng, err := oniguruma.NewEngine(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close(ctx)
	pool, err := oniguruma.NewPool(ctx, eng, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close(ctx)

	passed := 0
	for i := range suite.Tests {
		tc := &suite.Tests[i]
		_, held := conformanceHeld[name+"/"+tc.Desc]
		err := pool.Do(ctx, func(lib oniguruma.OnigLib) error {
			return runConformanceCase(ctx, &suite, tc, lib)
		})
		switch {
		case err == nil && held:
			t.Errorf("%s: held test now passes; remove it from conformanceHeld", tc.Desc)
		case err == nil:
			passed++
		case !held:
			t.Errorf("%s: %v", tc.Desc, err)
		}
	}
	t.Logf("Conformance (%s): %d/%d tests identical", name, passed, len(suite.Tests))
}

func TestConformanceFirstMate(t *testing.T) { runConformanceSuite(t, "first-mate") }
func TestConformanceSuite1(t *testing.T)    { runConformanceSuite(t, "suite1") }
func TestConformanceWhile(t *testing.T)     { runConformanceSuite(t, "while") }
