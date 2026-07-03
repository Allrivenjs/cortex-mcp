package store

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/allrivenjs/cortex/core/internal/leaks"
)

// LeakRule is a leak-detection pattern scoped to an org (builtin or custom).
type LeakRule struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Pattern   string    `json:"pattern"`
	Severity  string    `json:"severity"`
	Enabled   bool      `json:"enabled"`
	Builtin   bool      `json:"builtin"`
	CreatedAt time.Time `json:"created_at"`
}

// EnsureBuiltinLeakRules seeds the org with the builtin rule set. Idempotent
// (UNIQUE(org_id, name) + ON CONFLICT DO NOTHING) — safe to call on every org
// creation and again on every Core boot to backfill orgs from before a rule
// was added to leaks.Builtin.
func (s *Store) EnsureBuiltinLeakRules(ctx context.Context, orgID string) error {
	for _, r := range leaks.Builtin {
		if _, err := s.pool.Exec(ctx, `
			INSERT INTO leak_rules (org_id, name, pattern, severity, builtin)
			VALUES ($1, $2, $3, $4, true)
			ON CONFLICT (org_id, name) DO NOTHING`, orgID, r.Name, r.Pattern, r.Severity); err != nil {
			return fmt.Errorf("seed builtin leak rule %q: %w", r.Name, err)
		}
	}
	return nil
}

// ListLeakRules returns every rule (builtin + custom) for an org.
func (s *Store) ListLeakRules(ctx context.Context, orgID string) ([]LeakRule, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, pattern, severity, enabled, builtin, created_at
		FROM leak_rules WHERE org_id = $1 ORDER BY builtin DESC, name`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LeakRule{}
	for rows.Next() {
		var r LeakRule
		if err := rows.Scan(&r.ID, &r.Name, &r.Pattern, &r.Severity, &r.Enabled, &r.Builtin, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CreateLeakRule adds a custom regex rule for an org. Validates the pattern
// compiles before storing it, so a bad regex from the dashboard fails fast
// instead of silently never matching.
func (s *Store) CreateLeakRule(ctx context.Context, orgID, name, pattern, severity string) (LeakRule, error) {
	var r LeakRule
	if _, err := regexp.Compile(pattern); err != nil {
		return r, fmt.Errorf("invalid pattern: %w", err)
	}
	if severity != "low" && severity != "medium" && severity != "high" {
		severity = "medium"
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO leak_rules (org_id, name, pattern, severity, builtin)
		VALUES ($1, $2, $3, $4, false)
		RETURNING id, name, pattern, severity, enabled, builtin, created_at`,
		orgID, name, pattern, severity,
	).Scan(&r.ID, &r.Name, &r.Pattern, &r.Severity, &r.Enabled, &r.Builtin, &r.CreatedAt)
	return r, err
}

// SetLeakRuleEnabled toggles a rule on/off (builtin rules are toggled, not deleted).
func (s *Store) SetLeakRuleEnabled(ctx context.Context, orgID, ruleID string, enabled bool) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE leak_rules SET enabled = $3 WHERE org_id = $1 AND id = $2`, orgID, ruleID, enabled)
	return err
}

// DeleteLeakRule removes a custom rule. Builtin rules can't be deleted — only
// disabled — so EnsureBuiltinLeakRules never has to worry about re-creating
// something an admin explicitly removed.
func (s *Store) DeleteLeakRule(ctx context.Context, orgID, ruleID string) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM leak_rules WHERE org_id = $1 AND id = $2 AND builtin = false`, orgID, ruleID)
	return err
}

// LeakAlert is one rule trip, surfaced to the dashboard's "Fugas" page.
type LeakAlert struct {
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	RuleName  string    `json:"rule_name"`
	Severity  string    `json:"severity"`
	Source    string    `json:"source"`
	SourceID  string    `json:"source_id"`
	Excerpt   string    `json:"excerpt"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateLeakAlert records a rule trip against a project (looked up by name,
// since the caller already has a project name from the write it's scanning,
// not its id). ruleID may be empty if the compiled rule couldn't be traced
// back to a row (shouldn't happen in practice, but the FK is nullable).
func (s *Store) CreateLeakAlert(ctx context.Context, orgID, project, ruleID, ruleName, severity, source, sourceID, excerpt string) (LeakAlert, error) {
	var a LeakAlert
	a.Project = project
	projectID, found, err := s.lookupProjectID(ctx, orgID, project)
	if err != nil {
		return a, err
	}
	if !found {
		return a, fmt.Errorf("project %q: %w", project, ErrNotFound)
	}
	var nullableRuleID *string
	if ruleID != "" {
		nullableRuleID = &ruleID
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO leak_alerts (org_id, project_id, rule_id, rule_name, severity, source, source_id, excerpt)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, rule_name, severity, source, source_id, excerpt, status, created_at`,
		orgID, projectID, nullableRuleID, ruleName, severity, source, sourceID, excerpt,
	).Scan(&a.ID, &a.RuleName, &a.Severity, &a.Source, &a.SourceID, &a.Excerpt, &a.Status, &a.CreatedAt)
	return a, err
}

// ListLeakAlerts lists alerts for an org, newest first, optionally filtered
// by status ("" = all).
func (s *Store) ListLeakAlerts(ctx context.Context, orgID, status string) ([]LeakAlert, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, p.name, a.rule_name, a.severity, a.source, a.source_id, a.excerpt, a.status, a.created_at
		FROM leak_alerts a JOIN projects p ON p.id = a.project_id
		WHERE a.org_id = $1 AND ($2 = '' OR a.status = $2)
		ORDER BY a.created_at DESC LIMIT 200`, orgID, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LeakAlert{}
	for rows.Next() {
		var a LeakAlert
		if err := rows.Scan(&a.ID, &a.Project, &a.RuleName, &a.Severity, &a.Source, &a.SourceID, &a.Excerpt, &a.Status, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// CountLeakAlerts is a cheap count for the dashboard nav badge.
func (s *Store) CountLeakAlerts(ctx context.Context, orgID, status string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM leak_alerts WHERE org_id = $1 AND ($2 = '' OR status = $2)`, orgID, status).Scan(&n)
	return n, err
}

// SetLeakAlertStatus transitions an alert (open|dismissed|resolved).
func (s *Store) SetLeakAlertStatus(ctx context.Context, orgID, alertID, status string) error {
	if status != "open" && status != "dismissed" && status != "resolved" {
		return fmt.Errorf("invalid status %q (want open|dismissed|resolved)", status)
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE leak_alerts SET status = $3 WHERE org_id = $1 AND id = $2`, orgID, alertID, status)
	return err
}
