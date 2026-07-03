// Package leaks scans agent-submitted text for things that look like leaked
// secrets (API keys, tokens, private keys, passwords). It never sees or
// returns the full secret — only a redacted excerpt — so a false positive
// doesn't itself become a leak.
package leaks

import (
	"regexp"
	"strings"
)

// Rule is a leak-detection pattern before it's tied to an org/DB row.
type Rule struct {
	Name     string
	Pattern  string
	Severity string
}

// Builtin is the seed set of rules every org gets (see store.EnsureBuiltinLeakRules).
// Kept here — not in SQL — so there is exactly one source of truth for the regexes.
var Builtin = []Rule{
	{"AWS Access Key", `AKIA[0-9A-Z]{16}`, "high"},
	{"GitHub Token", `gh[pousr]_[A-Za-z0-9]{36,}`, "high"},
	{"PEM Private Key", `-----BEGIN (RSA |EC |OPENSSH |DSA |)PRIVATE KEY-----`, "high"},
	{"Connection string with credentials", `[a-zA-Z][a-zA-Z0-9+.-]*://[^\s:@/]+:[^\s@/]+@[^\s]+`, "high"},
	{"Password assignment", `(?i)(password|passwd|pwd)\s*[:=]\s*\S{6,}`, "medium"},
	{"JWT", `eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`, "medium"},
	{"Generic API key", `(?i)(api[_-]?key|secret[_-]?key|access[_-]?token)\s*[:=]\s*['"]?[A-Za-z0-9_\-]{20,}`, "medium"},
}

// CompiledRule is a rule ready to scan, tied back to its DB id.
type CompiledRule struct {
	ID, Name, Severity string
	re                 *regexp.Regexp
}

// Compile validates and compiles a rule's pattern. Callers (custom rules from
// the dashboard) should call this at creation time to reject bad regex early.
func Compile(id, name, pattern, severity string) (CompiledRule, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return CompiledRule{}, err
	}
	return CompiledRule{ID: id, Name: name, Severity: severity, re: re}, nil
}

// Match is one rule tripping on the scanned text.
type Match struct {
	RuleID, RuleName, Severity, Excerpt string
}

// Scan runs every rule against text and returns one Match per rule that hits
// (first occurrence only — this flags for review, it doesn't need to find
// every instance). Excerpts are redacted via Redact, never the raw match.
func Scan(text string, rules []CompiledRule) []Match {
	var out []Match
	for _, r := range rules {
		loc := r.re.FindStringIndex(text)
		if loc == nil {
			continue
		}
		out = append(out, Match{
			RuleID:   r.ID,
			RuleName: r.Name,
			Severity: r.Severity,
			Excerpt:  Redact(text[loc[0]:loc[1]]),
		})
	}
	return out
}

// Redact keeps a few characters on each end and masks the middle, so an
// alert is identifiable without ever storing the usable secret.
func Redact(s string) string {
	const keep = 4
	if len(s) <= keep*2 {
		return strings.Repeat("*", len(s))
	}
	return s[:keep] + strings.Repeat("*", len(s)-keep*2) + s[len(s)-keep:]
}
