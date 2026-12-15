package oniguruma_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/frostybee/nuri"
	"github.com/frostybee/nuri/ast"
	"github.com/frostybee/nuri/bundle/full"
	"github.com/frostybee/nuri/internal/fidelity"
	"github.com/frostybee/nuri/internal/oniguruma"
)

// The per-pattern result cache must never change the tokens. Every fixture sample
// is tokenized with it on and off and the results compared.
func TestPatternCacheDoesNotChangeTokens(t *testing.T) {
	ctx := context.Background()
	h, err := nuri.New(ctx, nuri.WithFS(full.FS()), nuri.WithMinContrast(0))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close(ctx)
	defer oniguruma.SetPatternCache(oniguruma.SetPatternCache(true))

	samples := 0
	for _, dir := range []string{"golden", "regressions", "golden-all"} {
		path := filepath.Join("..", "fidelity", "testdata", dir)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		fixtures, err := fidelity.LoadFixtures(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, fix := range fixtures {
			opts := ast.CodeToTokensOptions{Lang: fix.Grammar, Theme: "github-dark"}
			oniguruma.SetPatternCache(true)
			cached, err := h.CodeToTokens(ctx, fix.Source, opts)
			if err != nil {
				t.Fatalf("%s/%s: %v", dir, fix.Grammar, err)
			}
			oniguruma.SetPatternCache(false)
			direct, err := h.CodeToTokens(ctx, fix.Source, opts)
			if err != nil {
				t.Fatalf("%s/%s: %v", dir, fix.Grammar, err)
			}
			samples++
			if len(cached.Tokens) != len(direct.Tokens) {
				t.Errorf("%s/%s: %d lines with the cache, %d without", dir, fix.Grammar, len(cached.Tokens), len(direct.Tokens))
				continue
			}
			for i := range direct.Tokens {
				if !reflect.DeepEqual(direct.Tokens[i], cached.Tokens[i]) {
					t.Errorf("%s/%s line %d differs\n direct: %+v\n cached: %+v", dir, fix.Grammar, i+1, direct.Tokens[i], cached.Tokens[i])
					break
				}
			}
		}
	}
	if samples == 0 {
		t.Fatal("no fixture samples found")
	}
	t.Logf("compared %d samples", samples)
}
