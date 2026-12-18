package grammar

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// rawGrammar is the top-level JSON structure of a TextMate grammar file.
type rawGrammar struct {
	ScopeName         string          `json:"scopeName"`
	Name              string          `json:"name"`
	Patterns          []rawRule       `json:"patterns"`
	Repository        json.RawMessage `json:"repository"`
	Injections        rawInjections   `json:"injections"`
	InjectTo          []string        `json:"injectTo"`
	InjectionSelector string          `json:"injectionSelector"`
}

// ParseGrammar parses a TextMate grammar JSON file into a Grammar.
// Unknown fields are silently ignored.
func ParseGrammar(data []byte) (*Grammar, error) {
	var raw rawGrammar
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("grammar json: %w", err)
	}

	if raw.ScopeName == "" {
		return nil, fmt.Errorf("grammar missing scopeName")
	}

	ids := newIDCounter()

	patterns, err := parseRules(raw.Patterns, ids)
	if err != nil {
		return nil, fmt.Errorf("grammar patterns: %w", err)
	}

	repo, err := parseRepository(raw.Repository, ids)
	if err != nil {
		return nil, fmt.Errorf("grammar repository: %w", err)
	}

	injections, err := parseInjections(raw.Injections, ids)
	if err != nil {
		return nil, fmt.Errorf("grammar injections: %w", err)
	}

	g := &Grammar{
		ScopeName:  raw.ScopeName,
		Name:       raw.Name,
		Patterns:   patterns,
		Repository: repo,
		Injections: injections,
		InjectTo:   raw.InjectTo,
	}

	if raw.InjectionSelector != "" {
		sel, err := ParseSelector(raw.InjectionSelector)
		if err != nil {
			return nil, fmt.Errorf("grammar injectionSelector: %w", err)
		}
		g.InjectionSelector = sel
	}

	assignScopeRepositories(g)

	return g, nil
}

func parseRules(raws []rawRule, ids *idCounter) ([]Rule, error) {
	rules := make([]Rule, 0, len(raws))
	for i, raw := range raws {
		r, err := parseRule(raw, ids, true)
		if err != nil {
			return nil, fmt.Errorf("rule[%d]: %w", i, err)
		}
		if r != nil {
			rules = append(rules, r)
		}
	}
	return rules, nil
}

// parseRule builds one rule. Dispatch follows vscode-textmate: inside a patterns
// list (inPatternList) an include overrides every other key; elsewhere match, then
// begin, then a patterns key (even an empty list) win over it, and an include is
// resolved with the rule's own repository merged in.
func parseRule(raw rawRule, ids *idCounter, inPatternList bool) (Rule, error) {
	switch {
	case raw.Include != "" && inPatternList:
		return &IncludeRule{
			ID:      ids.nextID(),
			Include: raw.Include,
		}, nil

	case raw.Match != "":
		caps, err := parseCaptures(raw.Captures, ids)
		if err != nil {
			return nil, fmt.Errorf("match captures: %w", err)
		}
		return &MatchRule{
			ID:       ids.nextID(),
			Name:     raw.Name,
			Match:    rewriteZAnchor(raw.Match),
			Captures: caps,
		}, nil

	// vscode-textmate treats a rule as a begin rule whenever begin is present, even
	// as an empty string, which is a zero width begin.
	case raw.Begin != nil && raw.While != "":
		beginCaps, err := parseCaptures(mergeCaptures(raw.BeginCaptures, raw.Captures), ids)
		if err != nil {
			return nil, fmt.Errorf("begin/while beginCaptures: %w", err)
		}
		whileCaps, err := parseCaptures(mergeCaptures(raw.WhileCaptures, raw.Captures), ids)
		if err != nil {
			return nil, fmt.Errorf("begin/while whileCaptures: %w", err)
		}
		children, err := parseRules(raw.Patterns, ids)
		if err != nil {
			return nil, fmt.Errorf("begin/while patterns: %w", err)
		}
		return &BeginWhileRule{
			ID:            ids.nextID(),
			Name:          raw.Name,
			ContentName:   raw.ContentName,
			Begin:         rewriteZAnchor(*raw.Begin),
			While:         rewriteZAnchor(raw.While),
			BeginCaptures: beginCaps,
			WhileCaptures: whileCaps,
			Patterns:      children,
			NeedsBeginCaptureTexts: hasBackrefMarker(raw.While) ||
				hasScopeBackrefMarker(raw.Name) || hasScopeBackrefMarker(raw.ContentName),
		}, nil

	case raw.Begin != nil:
		beginCaps, err := parseCaptures(mergeCaptures(raw.BeginCaptures, raw.Captures), ids)
		if err != nil {
			return nil, fmt.Errorf("begin/end beginCaptures: %w", err)
		}
		endCaps, err := parseCaptures(mergeCaptures(raw.EndCaptures, raw.Captures), ids)
		if err != nil {
			return nil, fmt.Errorf("begin/end endCaptures: %w", err)
		}
		children, err := parseRules(raw.Patterns, ids)
		if err != nil {
			return nil, fmt.Errorf("begin/end patterns: %w", err)
		}
		return &BeginEndRule{
			ID:                  ids.nextID(),
			Name:                raw.Name,
			ContentName:         raw.ContentName,
			Begin:               rewriteZAnchor(*raw.Begin),
			End:                 rewriteZAnchor(raw.End),
			BeginCaptures:       beginCaps,
			EndCaptures:         endCaps,
			Patterns:            children,
			ApplyEndPatternLast: bool(raw.ApplyEndPatternLast),
			NeedsBeginCaptureTexts: hasBackrefMarker(raw.End) ||
				hasScopeBackrefMarker(raw.Name) || hasScopeBackrefMarker(raw.ContentName),
		}, nil

	case len(raw.Patterns) > 0 || (raw.Patterns != nil && !inPatternList):
		children, err := parseRules(raw.Patterns, ids)
		if err != nil {
			return nil, fmt.Errorf("collection patterns: %w", err)
		}
		return collectionWithRepository(children, raw, ids)

	case raw.Include != "":
		include := &IncludeRule{ID: ids.nextID(), Include: raw.Include}
		if len(raw.Repository) == 0 {
			return include, nil
		}
		return collectionWithRepository([]Rule{include}, raw, ids)

	default:
		// Rules with only a name and no patterns/match/begin are valid
		// (e.g., repository entries that are just scope containers).
		if raw.Name != "" {
			return &MatchRule{
				ID:   ids.nextID(),
				Name: raw.Name,
			}, nil
		}
		// vscode-textmate keeps a rule without a usable match, begin or patterns
		// as a rule that adds nothing to a scanner. It still counts as a present
		// child, which keeps its parent from being skipped as hollow.
		return &CollectionRule{ID: ids.nextID()}, nil
	}
}

// collectionWithRepository wraps children in a collection carrying raw's own
// repository, whose keys shadow the outer ones for those children.
func collectionWithRepository(children []Rule, raw rawRule, ids *idCounter) (Rule, error) {
	var localRepo map[string]Rule
	if len(raw.Repository) > 0 {
		rawRepo, _ := json.Marshal(raw.Repository)
		var err error
		localRepo, err = parseRepository(rawRepo, ids)
		if err != nil {
			return nil, fmt.Errorf("collection repository: %w", err)
		}
	}
	return &CollectionRule{
		ID:         ids.nextID(),
		Patterns:   children,
		Repository: localRepo,
	}, nil
}

// isEmptyRule reports whether r is a rule that adds nothing to a scanner.
func isEmptyRule(r Rule) bool {
	c, ok := r.(*CollectionRule)
	return ok && len(c.Patterns) == 0 && len(c.Repository) == 0
}

func parseRepository(rawRepo json.RawMessage, ids *idCounter) (map[string]Rule, error) {
	if len(rawRepo) == 0 {
		return nil, nil
	}

	var entries map[string]json.RawMessage
	if err := json.Unmarshal(rawRepo, &entries); err != nil {
		return nil, err
	}

	repo := make(map[string]Rule, len(entries))
	for key, rawVal := range entries {
		// Repository values can be a single rule object or an array of rules
		var rr rawRule
		if err := json.Unmarshal(rawVal, &rr); err == nil {
			r, err := parseRule(rr, ids, false)
			if err != nil {
				return nil, fmt.Errorf("repository[%s]: %w", key, err)
			}
			if r != nil {
				repo[key] = r
			}
			continue
		}

		var arr []rawRule
		if err := json.Unmarshal(rawVal, &arr); err == nil {
			children, err := parseRules(arr, ids)
			if err != nil {
				return nil, fmt.Errorf("repository[%s]: %w", key, err)
			}
			repo[key] = &CollectionRule{ID: ids.nextID(), Patterns: children}
			continue
		}
	}
	return repo, nil
}

// rawInjection is one entry of a grammar's injections object.
type rawInjection struct {
	Selector string
	Rule     rawRule
}

// rawInjections keeps the injections object in source order. vscode-textmate tries
// injections of equal priority in that order, and a Go map would randomize it.
type rawInjections []rawInjection

// UnmarshalJSON reads the object key by key. A repeated key keeps its first position
// and takes the later value, as a JavaScript object does.
func (r *rawInjections) UnmarshalJSON(data []byte) error {
	*r = nil
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok == nil {
		return nil
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return fmt.Errorf("injections: expected an object")
	}
	index := make(map[string]int)
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := keyTok.(string)
		var rule rawRule
		if err := dec.Decode(&rule); err != nil {
			return fmt.Errorf("injection[%s]: %w", key, err)
		}
		if i, seen := index[key]; seen {
			(*r)[i].Rule = rule
			continue
		}
		index[key] = len(*r)
		*r = append(*r, rawInjection{Selector: key, Rule: rule})
	}
	_, err = dec.Token()
	return err
}

func parseInjections(raw rawInjections, ids *idCounter) ([]Injection, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	injections := make([]Injection, 0, len(raw))
	for _, entry := range raw {
		selectorStr, rr := entry.Selector, entry.Rule
		r, err := parseRule(rr, ids, false)
		if err != nil {
			return nil, fmt.Errorf("injection[%s]: %w", selectorStr, err)
		}
		// An injection without patterns can never match; skip its selector.
		if r == nil || isEmptyRule(r) {
			continue
		}
		sel, err := ParseSelector(selectorStr)
		if err != nil {
			return nil, fmt.Errorf("injection selector %q: %w", selectorStr, err)
		}
		injections = append(injections, Injection{
			RawSelector: selectorStr,
			Selector:    sel,
			Rule:        r,
		})
	}
	return injections, nil
}

// mergeCaptures returns beginCaptures/endCaptures if present,
// falling back to the shared captures field (vscode-textmate behavior:
// if beginCaptures is absent, captures applies to begin).
func mergeCaptures(specific, shared rawCaptures) rawCaptures {
	if len(specific) > 0 {
		return specific
	}
	return shared
}
