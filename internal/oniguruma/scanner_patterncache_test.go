package oniguruma

import (
	"context"
	"testing"
)

// searchCount returns how many pattern searches reached the regex engine on inst.
func searchCount(t *testing.T, inst *instance) int {
	t.Helper()
	results, err := inst.fnSearchCount.Call(context.Background())
	if err != nil {
		t.Fatalf("get_onig_search_count: %v", err)
	}
	return int(uint32(results[0]))
}

// find searches and returns the match start, or -1, with the number of engine
// searches the call needed.
func find(t *testing.T, inst *instance, s *Scanner, text []byte, pos int, options SearchOptions) (start, index, searches int) {
	t.Helper()
	before := searchCount(t, inst)
	m, err := s.FindNextMatch(context.Background(), text, pos, options)
	if err != nil {
		t.Fatalf("FindNextMatch: %v", err)
	}
	searches = searchCount(t, inst) - before
	if m == nil {
		return -1, -1, searches
	}
	return m.Captures[0].Start, m.Index, searches
}

func TestPatternCacheReusesAResultAheadOfTheStart(t *testing.T) {
	inst, s := newTestScanner(t, `c`, `zz`)
	text := []byte("ab c")

	if start, _, searches := find(t, inst, s, text, 0, SearchOptionNone); start != 3 || searches != 2 {
		t.Fatalf("first search: start %d with %d searches, want 3 with 2", start, searches)
	}
	// The match at 3 is still ahead and the no-match holds for any later start.
	for _, pos := range []int{1, 2, 3} {
		if start, _, searches := find(t, inst, s, text, pos, SearchOptionNone); start != 3 || searches != 0 {
			t.Errorf("from %d: start %d with %d searches, want 3 with 0", pos, start, searches)
		}
	}
}

func TestPatternCacheSearchesAgainPastACachedMatch(t *testing.T) {
	inst, s := newTestScanner(t, `c`)
	text := []byte("c c")

	if start, _, _ := find(t, inst, s, text, 0, SearchOptionNone); start != 0 {
		t.Fatalf("first search: start %d, want 0", start)
	}
	if start, _, searches := find(t, inst, s, text, 1, SearchOptionNone); start != 2 || searches != 1 {
		t.Errorf("past the match: start %d with %d searches, want 2 with 1", start, searches)
	}
	if start, _, searches := find(t, inst, s, text, 3, SearchOptionNone); start != -1 || searches != 1 {
		t.Errorf("past the last match: start %d with %d searches, want -1 with 1", start, searches)
	}
}

func TestPatternCacheIsNotUsedFromAnEarlierStart(t *testing.T) {
	inst, s := newTestScanner(t, `c`)
	text := []byte("c c")

	if start, _, _ := find(t, inst, s, text, 1, SearchOptionNone); start != 2 {
		t.Fatalf("first search: start %d, want 2", start)
	}
	if start, _, searches := find(t, inst, s, text, 0, SearchOptionNone); start != 0 || searches != 1 {
		t.Errorf("from an earlier start: start %d with %d searches, want 0 with 1", start, searches)
	}
}

func TestPatternCacheNeverReusesALiveGAnchor(t *testing.T) {
	inst, s := newTestScanner(t, `\Ga`)
	text := []byte("ba")

	if start, _, _ := find(t, inst, s, text, 0, SearchOptionNone); start != -1 {
		t.Fatalf("at 0: start %d, want no match", start)
	}
	if start, _, searches := find(t, inst, s, text, 1, SearchOptionNone); start != 1 || searches != 1 {
		t.Errorf("at 1: start %d with %d searches, want 1 with 1", start, searches)
	}
}

func TestPatternCacheReusesADeadGAnchor(t *testing.T) {
	inst, s := newTestScanner(t, `\Ga|c`)
	text := []byte("ba c")

	opts := SearchOptionNotBeginPosition
	if start, _, _ := find(t, inst, s, text, 0, opts); start != 3 {
		t.Fatalf("first search: start %d, want 3", start)
	}
	if start, _, searches := find(t, inst, s, text, 1, opts); start != 3 || searches != 0 {
		t.Errorf("with the anchor off: start %d with %d searches, want 3 with 0", start, searches)
	}
	// With the anchor live again the same pattern matches at the start position.
	if start, _, searches := find(t, inst, s, text, 1, SearchOptionNone); start != 1 || searches != 1 {
		t.Errorf("with the anchor live: start %d with %d searches, want 1 with 1", start, searches)
	}
}

func TestPatternCacheKeysOnTheOptionAPatternReactsTo(t *testing.T) {
	inst, s := newTestScanner(t, `\Aa`, `c`)
	text := []byte("a c")

	if start, index, _ := find(t, inst, s, text, 0, SearchOptionNone); start != 0 || index != 0 {
		t.Fatalf("first search: start %d index %d, want 0 and 0", start, index)
	}
	// \A is searched again when not-begin-string changes; `c` has no anchor and
	// its first result was never taken, because the scan stopped at pattern 0.
	if start, index, searches := find(t, inst, s, text, 0, SearchOptionNotBeginString); start != 2 || index != 1 || searches != 2 {
		t.Errorf("with not-begin-string: start %d index %d with %d searches, want 2, 1 and 2", start, index, searches)
	}
	// Not-begin-position matters to neither pattern, so both results are reused.
	both := SearchOptionNotBeginString | SearchOptionNotBeginPosition
	if start, _, searches := find(t, inst, s, text, 1, both); start != 2 || searches != 0 {
		t.Errorf("with not-begin-position added: start %d with %d searches, want 2 with 0", start, searches)
	}
}

func TestPatternCacheTellsTextsOfEqualLengthApart(t *testing.T) {
	inst, s := newTestScanner(t, `c`)

	if start, _, _ := find(t, inst, s, []byte("abc"), 0, SearchOptionNone); start != 2 {
		t.Fatalf("first text: start %d, want 2", start)
	}
	if start, _, searches := find(t, inst, s, []byte("cab"), 0, SearchOptionNone); start != 0 || searches != 1 {
		t.Errorf("second text: start %d with %d searches, want 0 with 1", start, searches)
	}
}

func TestPatternCacheTellsAPrefixFromTheWholeText(t *testing.T) {
	inst, s := newTestScanner(t, `a$`)
	text := []byte("aab")

	if start, _, _ := find(t, inst, s, text, 0, SearchOptionNone); start != -1 {
		t.Fatalf("whole text: start %d, want no match", start)
	}
	// The prefix ends after the second a, so `a$` matches there.
	if start, _, searches := find(t, inst, s, text[:2], 0, SearchOptionNone); start != 1 || searches != 1 {
		t.Errorf("prefix: start %d with %d searches, want 1 with 1", start, searches)
	}
	if start, _, searches := find(t, inst, s, text[:1], 0, SearchOptionNone); start != 0 || searches != 1 {
		t.Errorf("shorter prefix: start %d with %d searches, want 0 with 1", start, searches)
	}
	if start, _, searches := find(t, inst, s, text, 0, SearchOptionNone); start != -1 || searches != 1 {
		t.Errorf("whole text again: start %d with %d searches, want no match with 1", start, searches)
	}
}

func TestScannerStopsAtAMatchAtTheStartPosition(t *testing.T) {
	inst, s := newTestScanner(t, `zz`, `a`, `a|b`, `b`)
	text := []byte("ab")

	// Pattern 1 matches at the start position: the lowest index wins the tie with
	// pattern 2, and patterns 2 and 3 are not searched.
	if start, index, searches := find(t, inst, s, text, 0, SearchOptionNone); start != 0 || index != 1 || searches != 2 {
		t.Errorf("start %d index %d with %d searches, want 0, 1 and 2", start, index, searches)
	}
}

func TestPatternCacheOff(t *testing.T) {
	defer SetPatternCache(SetPatternCache(false))
	inst, s := newTestScanner(t, `c`, `zz`)
	text := []byte("ab c")

	for _, pos := range []int{0, 1, 2} {
		if start, _, searches := find(t, inst, s, text, pos, SearchOptionNone); start != 3 || searches != 2 {
			t.Errorf("from %d: start %d with %d searches, want 3 with 2", pos, start, searches)
		}
	}
}

func TestPatternsAreSharedBetweenScanners(t *testing.T) {
	ctx := context.Background()
	inst, first := newTestScanner(t, `c`, `zz`)
	second, err := inst.NewScanner(ctx, [][]byte{[]byte(`zz`), []byte(`c`)})
	if err != nil {
		t.Fatalf("NewScanner: %v", err)
	}
	if got := len(inst.patterns); got != 2 {
		t.Fatalf("compiled patterns: %d, want 2", got)
	}
	text := []byte("ab c")

	if start, index, searches := find(t, inst, first, text, 0, SearchOptionNone); start != 3 || index != 0 || searches != 2 {
		t.Fatalf("first scanner: start %d index %d with %d searches, want 3, 0 and 2", start, index, searches)
	}
	// The second scanner lists the same patterns, so it reuses both results and
	// reports the match under its own index.
	if start, index, searches := find(t, inst, second, text, 1, SearchOptionNone); start != 3 || index != 1 || searches != 0 {
		t.Errorf("second scanner: start %d index %d with %d searches, want 3, 1 and 0", start, index, searches)
	}

	// Freeing a scanner leaves the patterns it shared in place.
	first.Free(ctx)
	if start, _, _ := find(t, inst, second, []byte("c"), 0, SearchOptionNone); start != 0 {
		t.Errorf("after freeing the first scanner: start %d, want 0", start)
	}
}

func TestFailedPatternIsNotRemembered(t *testing.T) {
	ctx := context.Background()
	inst := newTestInstance(t)
	for range 2 {
		if _, err := inst.NewScanner(ctx, [][]byte{[]byte(`ok`), []byte(`(`)}); err == nil {
			t.Fatal("NewScanner with an invalid pattern: no error")
		}
	}
	if got := len(inst.patterns); got != 1 {
		t.Errorf("compiled patterns: %d, want 1 (the valid one)", got)
	}
	s, err := inst.NewScanner(ctx, [][]byte{[]byte(`ok`), []byte(``)})
	if err != nil {
		t.Fatalf("NewScanner with an empty pattern: %v", err)
	}
	defer s.Free(ctx)
	if start, index, _ := find(t, inst, s, []byte("x ok"), 0, SearchOptionNone); start != 0 || index != 1 {
		t.Errorf("start %d index %d, want 0 and 1 (the empty pattern)", start, index)
	}
}
