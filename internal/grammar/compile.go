package grammar

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// GrammarResolver resolves foreign grammars by scope name.
// Used by CompilePatterns to resolve cross-grammar includes.
type GrammarResolver interface {
	GetGrammarByScope(scope string) (*Grammar, error)
}

// InjectionProvider extends GrammarResolver with the ability to discover
// grammars that inject into a given target scope via injectTo.
type InjectionProvider interface {
	GrammarResolver
	GetInjectors(targetScope string) ([]*Grammar, error)
}

// CompiledRule pairs a regex pattern (ready for the scanner) with the
// rule that produced it, so the tokenizer knows how to dispatch a match.
type CompiledRule struct {
	Pattern []byte
	Rule    Rule
	Grammar *Grammar
}

// CompileResult holds the flattened pattern list for a set of rules.
type CompileResult struct {
	Rules []CompiledRule
}

type resolveResult struct {
	rules   []Rule
	grammar *Grammar
	repo    map[string]Rule
}

// CompilePatterns flattens a set of rules into a list of compiled patterns,
// resolving includes along the way. The grammar and repository are needed
// for include resolution ($self, $base, #key). The resolver is optional
// (nil skips cross-grammar includes).
func CompilePatterns(rules []Rule, grammar *Grammar, repo map[string]Rule, visited map[RuleID]bool, resolver GrammarResolver) (*CompileResult, error) {
	return CompilePatternsWithBase(rules, grammar, repo, grammar, visited, resolver)
}

// CompilePatternsWithBase is CompilePatterns with an explicit base grammar, the one
// tokenization started with. A $base include resolves to the base grammar's patterns,
// as in vscode-textmate, while $self stays the grammar the rule belongs to. The two
// differ once a grammar is reached through an include from another grammar.
func CompilePatternsWithBase(rules []Rule, grammar *Grammar, repo map[string]Rule, base *Grammar, visited map[RuleID]bool, resolver GrammarResolver) (*CompileResult, error) {
	if visited == nil {
		visited = make(map[RuleID]bool)
	}
	if base == nil {
		base = grammar
	}
	result := &CompileResult{}
	for _, rule := range rules {
		if err := compileRule(rule, grammar, repo, base, visited, resolver, result); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func compileRule(rule Rule, g *Grammar, repo map[string]Rule, base *Grammar, visited map[RuleID]bool, resolver GrammarResolver, result *CompileResult) error {
	switch r := rule.(type) {
	case *MatchRule:
		if r.Match != "" {
			result.Rules = append(result.Rules, CompiledRule{
				Pattern: []byte(r.Match),
				Rule:    r,
				Grammar: g,
			})
		}

	case *BeginEndRule:
		if !isHollow(r, g, repo, resolver, map[Rule]bool{}) {
			result.Rules = append(result.Rules, CompiledRule{
				Pattern: []byte(r.Begin),
				Rule:    r,
				Grammar: g,
			})
		}

	case *BeginWhileRule:
		if !isHollow(r, g, repo, resolver, map[Rule]bool{}) {
			result.Rules = append(result.Rules, CompiledRule{
				Pattern: []byte(r.Begin),
				Rule:    r,
				Grammar: g,
			})
		}

	case *IncludeRule:
		res, err := resolveInclude(r.Include, g, repo, base, visited, resolver)
		if err != nil {
			return err
		}
		childG, childRepo := g, repo
		if res.grammar != nil {
			childG = res.grammar
			childRepo = res.repo
		} else if res.repo != nil {
			childRepo = res.repo
		}
		for _, child := range res.rules {
			if err := compileRule(child, childG, childRepo, base, visited, resolver, result); err != nil {
				return err
			}
		}

	case *CollectionRule:
		for _, child := range r.Patterns {
			if err := compileRule(child, g, repo, base, visited, resolver, result); err != nil {
				return err
			}
		}

	case *CaptureRule:
		// CaptureRules don't produce top-level patterns

	default:
		// Unknown rule type — skip
	}
	return nil
}

// isHollow reports whether a rule declared child patterns and every one of them fell
// away. vscode-textmate drops such a rule from the scanner (hasMissingPatterns &&
// patterns.length === 0 in rule.ts). A child falls away when it is an include whose
// target does not exist, an include of a hollow rule, or a nested hollow rule, so the
// check cascades upward. A rule met again while it is being checked counts as present.
func isHollow(rule Rule, g *Grammar, repo map[string]Rule, resolver GrammarResolver, visiting map[Rule]bool) bool {
	var patterns []Rule
	switch r := rule.(type) {
	case *BeginEndRule:
		patterns = r.Patterns
	case *BeginWhileRule:
		patterns = r.Patterns
	case *CollectionRule:
		patterns = r.Patterns
		repo = mergeRepository(repo, r.Repository)
	default:
		return false
	}
	return allFellAway(rule, patterns, g, repo, resolver, visiting)
}

// allFellAway reports whether patterns has entries and every one fell away. The
// key guards against include cycles; nil skips the guard.
func allFellAway(key Rule, patterns []Rule, g *Grammar, repo map[string]Rule, resolver GrammarResolver, visiting map[Rule]bool) bool {
	if len(patterns) == 0 {
		return false
	}
	if key != nil {
		if visiting[key] {
			return false
		}
		visiting[key] = true
		defer delete(visiting, key)
	}
	for _, child := range patterns {
		if !fellAway(child, g, repo, resolver, visiting) {
			return false
		}
	}
	return true
}

func fellAway(child Rule, g *Grammar, repo map[string]Rule, resolver GrammarResolver, visiting map[Rule]bool) bool {
	inc, ok := child.(*IncludeRule)
	if !ok {
		return isHollow(child, g, repo, resolver, visiting)
	}
	include := inc.Include
	switch {
	case include == "$self" || include == "$base":
		return false

	case strings.HasPrefix(include, "#"):
		target, ok := repo[include[1:]]
		if !ok {
			return true
		}
		return isHollow(target, g, repo, resolver, visiting)

	default:
		if resolver == nil {
			return true
		}
		scope, key, _ := strings.Cut(include, "#")
		foreign, err := resolver.GetGrammarByScope(scope)
		if err != nil || foreign == nil {
			return true
		}
		if key == "" {
			return allFellAway(nil, foreign.Patterns, foreign, foreign.Repository, resolver, visiting)
		}
		target, ok := foreign.Repository[key]
		if !ok {
			return true
		}
		return isHollow(target, foreign, foreign.Repository, resolver, visiting)
	}
}

// RepositoryFor returns the repository a rule's child patterns resolve includes
// against. vscode-textmate compiles a rule with the repository chain in force where
// the rule is defined, so a rule nested under a collection that carries its own
// repository keeps those keys when its patterns are compiled later, on their own.
func RepositoryFor(rule Rule, g *Grammar) map[string]Rule {
	var scoped map[string]Rule
	switch r := rule.(type) {
	case *BeginEndRule:
		scoped = r.ScopeRepository
	case *BeginWhileRule:
		scoped = r.ScopeRepository
	case *CollectionRule:
		scoped = r.ScopeRepository
	case *CaptureRule:
		scoped = r.ScopeRepository
	}
	if scoped != nil {
		return scoped
	}
	return g.Repository
}

// assignScopeRepositories records, for every rule defined under a collection that
// carries its own repository, the merged repository in force there.
func assignScopeRepositories(g *Grammar) {
	for _, r := range g.Patterns {
		scopeRule(r, g.Repository, false)
	}
	for _, r := range g.Repository {
		scopeRule(r, g.Repository, false)
	}
	for i := range g.Injections {
		scopeRule(g.Injections[i].Rule, g.Repository, false)
	}
}

func scopeRule(rule Rule, repo map[string]Rule, local bool) {
	switch r := rule.(type) {
	case *MatchRule:
		scopeCaptures(r.Captures, repo, local)
	case *BeginEndRule:
		if local {
			r.ScopeRepository = repo
		}
		scopeCaptures(r.BeginCaptures, repo, local)
		scopeCaptures(r.EndCaptures, repo, local)
		for _, child := range r.Patterns {
			scopeRule(child, repo, local)
		}
	case *BeginWhileRule:
		if local {
			r.ScopeRepository = repo
		}
		scopeCaptures(r.BeginCaptures, repo, local)
		scopeCaptures(r.WhileCaptures, repo, local)
		for _, child := range r.Patterns {
			scopeRule(child, repo, local)
		}
	case *CollectionRule:
		if len(r.Repository) > 0 {
			repo = mergeRepository(repo, r.Repository)
			local = true
		}
		if local {
			r.ScopeRepository = repo
		}
		for _, child := range r.Patterns {
			scopeRule(child, repo, local)
		}
		for _, child := range r.Repository {
			scopeRule(child, repo, local)
		}
	}
}

func scopeCaptures(captures Captures, repo map[string]Rule, local bool) {
	for _, c := range captures {
		if c == nil {
			continue
		}
		if local {
			c.ScopeRepository = repo
		}
		for _, child := range c.Patterns {
			scopeRule(child, repo, local)
		}
	}
}

// mergeRepository returns repo extended with a rule's local repository, whose keys
// shadow the outer ones. It returns repo itself when there is nothing to add.
func mergeRepository(repo, local map[string]Rule) map[string]Rule {
	if len(local) == 0 {
		return repo
	}
	merged := make(map[string]Rule, len(repo)+len(local))
	for k, v := range repo {
		merged[k] = v
	}
	for k, v := range local {
		merged[k] = v
	}
	return merged
}

const maxIncludeDepth = 256

func resolveInclude(include string, g *Grammar, repo map[string]Rule, base *Grammar, visited map[RuleID]bool, resolver GrammarResolver) (resolveResult, error) {
	if len(visited) > maxIncludeDepth {
		return resolveResult{}, fmt.Errorf("%w: depth exceeded %d", ErrGrammarDepth, maxIncludeDepth)
	}

	switch {
	case include == "$self":
		return resolveResult{rules: g.Patterns}, nil

	case include == "$base":
		if base != nil && base != g {
			return resolveResult{rules: base.Patterns, grammar: base, repo: base.Repository}, nil
		}
		return resolveResult{rules: g.Patterns}, nil

	case strings.HasPrefix(include, "#"):
		key := include[1:]
		r, ok := repo[key]
		if !ok {
			return resolveResult{}, nil
		}
		id := r.GetID()
		if visited[id] {
			return resolveResult{}, fmt.Errorf("%w: %s", ErrGrammarCycle, include)
		}
		visited[id] = true
		defer delete(visited, id)

		switch v := r.(type) {
		case *CollectionRule:
			var childRepo map[string]Rule
			if len(v.Repository) > 0 {
				childRepo = mergeRepository(repo, v.Repository)
			}
			return resolveResult{repo: childRepo, rules: v.Patterns}, nil
		default:
			return resolveResult{rules: []Rule{r}}, nil
		}

	default:
		if resolver == nil {
			return resolveResult{}, nil
		}
		return resolveCrossGrammar(include, resolver)
	}
}

func resolveCrossGrammar(include string, resolver GrammarResolver) (resolveResult, error) {
	scope, key, _ := strings.Cut(include, "#")

	foreign, err := resolver.GetGrammarByScope(scope)
	if err != nil {
		return resolveResult{}, nil
	}

	var rules []Rule
	if key == "" {
		rules = foreign.Patterns
	} else {
		r, ok := foreign.Repository[key]
		if !ok {
			return resolveResult{}, nil
		}
		switch v := r.(type) {
		case *CollectionRule:
			rules = v.Patterns
		default:
			rules = []Rule{r}
		}
	}

	return resolveResult{
		rules:   rules,
		grammar: foreign,
		repo:    foreign.Repository,
	}, nil
}

var backrefRegexp = regexp.MustCompile(`\\(\d)`)

// hasBackrefMarker reports whether ResolveBackrefs would do anything to
// pattern. Computed once at parse time so the tokenizer can skip capture
// text extraction for the common no-backref case.
func hasBackrefMarker(pattern string) bool {
	return backrefRegexp.MatchString(pattern)
}

// hasScopeBackrefMarker reports whether ResolveScopeBackrefs could do
// anything to name. ContainsRune is conservative (a bare $ never resolves)
// but errs only toward extracting texts that turn out unused.
func hasScopeBackrefMarker(name string) bool {
	return strings.ContainsRune(name, '$')
}

// ResolveBackrefs substitutes backreferences (\1, \2, ...) in an end/while
// pattern with the text captured by the begin match. The captured text is
// escaped to be used as a literal in a regex.
func ResolveBackrefs(pattern string, captures []string) string {
	return backrefRegexp.ReplaceAllStringFunc(pattern, func(match string) string {
		idx := int(match[1] - '0')
		if idx >= 0 && idx < len(captures) && captures[idx] != "" {
			return escapeRegex(captures[idx])
		}
		return ""
	})
}

var scopeBackrefRegexp = regexp.MustCompile(`\$(\d+)|\$\{(\d+):/(downcase|upcase)\}`)

// ResolveScopeBackrefs substitutes $1, $2, ${1:/downcase}, ${1:/upcase} in a
// scope name with text from capture groups. Matches vscode-textmate's
// RegexSource.replaceCaptures (src/utils.ts:69-90).
func ResolveScopeBackrefs(name string, captureTexts []string) string {
	if !strings.ContainsRune(name, '$') {
		return name
	}
	return scopeBackrefRegexp.ReplaceAllStringFunc(name, func(match string) string {
		subs := scopeBackrefRegexp.FindStringSubmatch(match)
		indexStr := subs[1]
		if indexStr == "" {
			indexStr = subs[2]
		}
		idx, _ := strconv.Atoi(indexStr)
		// Only a group the pattern does not have keeps the marker. A group that exists
		// but did not take part in the match gives an empty string, as in vscode-textmate.
		if idx >= len(captureTexts) {
			return match
		}
		result := strings.TrimLeft(captureTexts[idx], ".")
		switch subs[3] {
		case "downcase":
			return strings.ToLower(result)
		case "upcase":
			return strings.ToUpper(result)
		default:
			return result
		}
	})
}

func escapeRegex(s string) string {
	var b strings.Builder
	for _, ch := range s {
		switch ch {
		case '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|', '^', '$':
			b.WriteByte('\\')
		}
		b.WriteRune(ch)
	}
	return b.String()
}
