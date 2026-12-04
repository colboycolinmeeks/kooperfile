package fsys

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Pattern is a FreeCommander style name filter, as typed into "Select
// group", "Set filter", "Search" and the "Include only files of this type"
// fields:
//
//	*.doc;a*.docx;*.txt   any of the terms (";" separates them)
//	pdf&inv               both parts (a term with "&")
//	~old                  not matching (a term starting with "~")
//	<RegExp>:^K.+\.txt$   a regular expression
//
// Matching ignores case. A term without * or ? matches as a whole name,
// unless the pattern was parsed as a substring filter (quick filter), when
// it matches anywhere in the name.
type Pattern struct {
	any  [][]string // OR of AND-groups of globs
	not  []string   // excluded globs
	re   *regexp.Regexp
	text string
}

// ParsePattern reads s. With substring set, plain words match anywhere in
// a name, as FreeCommander's quick filter does with "Auto add wildcards".
func ParsePattern(s string, substring bool) (Pattern, error) {
	p := Pattern{text: strings.TrimSpace(s)}
	if p.text == "" {
		return p, nil
	}
	for _, pre := range []string{"<RegExp>:", "<regexp>:", "re:"} {
		if strings.HasPrefix(p.text, pre) {
			re, err := regexp.Compile("(?i)" + strings.TrimPrefix(p.text, pre))
			if err != nil {
				return p, err
			}
			p.re = re
			return p, nil
		}
	}
	glob := func(t string) string {
		t = strings.ToLower(strings.TrimSpace(t))
		t = strings.ReplaceAll(t, `\&`, "&")
		if substring && !strings.ContainsAny(t, "*?[") {
			t = "*" + t + "*"
		}
		return t
	}
	for _, term := range strings.Split(p.text, ";") {
		term = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(term), `\`))
		if term == "" {
			continue
		}
		if strings.HasPrefix(term, "~") {
			p.not = append(p.not, glob(term[1:]))
			continue
		}
		var and []string
		for _, part := range strings.Split(strings.ReplaceAll(term, `\&`, "&"), "&") {
			if part = strings.TrimSpace(part); part != "" {
				and = append(and, glob(part))
			}
		}
		if len(and) > 0 {
			p.any = append(p.any, and)
		}
	}
	for _, g := range append(flatten(p.any), p.not...) {
		if _, err := filepath.Match(g, ""); err != nil {
			return p, err
		}
	}
	return p, nil
}

// MustPattern parses s and ignores errors (an invalid pattern matches
// everything), for patterns the program writes itself.
func MustPattern(s string, substring bool) Pattern {
	p, _ := ParsePattern(s, substring)
	return p
}

func flatten(g [][]string) []string {
	var out []string
	for _, and := range g {
		out = append(out, and...)
	}
	return out
}

// Empty reports whether the pattern matches everything.
func (p Pattern) Empty() bool { return p.re == nil && len(p.any) == 0 && len(p.not) == 0 }

// String returns the text the pattern was parsed from.
func (p Pattern) String() string { return p.text }

// Match reports whether name passes the filter.
func (p Pattern) Match(name string) bool {
	if p.re != nil {
		return p.re.MatchString(name)
	}
	n := strings.ToLower(name)
	for _, g := range p.not {
		if globMatch(g, n) {
			return false
		}
	}
	if len(p.any) == 0 {
		return true
	}
	for _, and := range p.any {
		ok := true
		for _, g := range and {
			if !globMatch(g, n) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// globMatch is filepath.Match, except that "*.*" also matches names
// without a dot, as it did on DOS and does in FreeCommander.
func globMatch(g, name string) bool {
	if g == "*.*" || g == "*" {
		return true
	}
	m, _ := filepath.Match(g, name)
	return m
}
