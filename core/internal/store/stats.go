package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// statColumns whitelists the counter columns IncrementStats may touch. It's
// interpolated into SQL below, but ONLY from this fixed map — never from
// caller-supplied strings — so there's no injection surface.
var statColumns = map[string]string{
	"commits":   "commits",
	"knowledge": "knowledge",
	"decisions": "decisions",
	"features":  "features",
}

// IncrementStats bumps today's counters for a project after a write. keyID
// (the acting api_key) may be empty when the caller has no key context; when
// present it's recorded for the exact daily agents_active count. Called
// off the request's hot path — failures are logged by the caller, never
// surfaced to the agent.
func (s *Store) IncrementStats(ctx context.Context, orgID, project, keyID, kind string, breaking bool) error {
	col, ok := statColumns[kind]
	if !ok {
		return fmt.Errorf("invalid stat kind %q", kind)
	}
	projectID, found, err := s.lookupProjectID(ctx, orgID, project)
	if err != nil || !found {
		return err
	}

	breakingInc := 0
	if breaking {
		breakingInc = 1
	}
	sql := fmt.Sprintf(`
		INSERT INTO stats_daily (org_id, project_id, day, %s, breaking)
		VALUES ($1, $2, CURRENT_DATE, 1, $3)
		ON CONFLICT (org_id, project_id, day) DO UPDATE SET
			%s = stats_daily.%s + 1,
			breaking = stats_daily.breaking + EXCLUDED.breaking`, col, col, col)
	if _, err := s.pool.Exec(ctx, sql, orgID, projectID, breakingInc); err != nil {
		return err
	}

	if keyID == "" {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO stats_daily_agents (org_id, project_id, day, key_id)
		VALUES ($1, $2, CURRENT_DATE, $3)
		ON CONFLICT DO NOTHING`, orgID, projectID, keyID); err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE stats_daily SET agents_active = (
			SELECT count(*) FROM stats_daily_agents
			WHERE org_id = $1 AND project_id = $2 AND day = CURRENT_DATE
		) WHERE org_id = $1 AND project_id = $2 AND day = CURRENT_DATE`, orgID, projectID)
	return err
}

// DailyTotals is one day's org-wide activity (summed across projects).
type DailyTotals struct {
	Day       string `json:"day"`
	Commits   int    `json:"commits"`
	Knowledge int    `json:"knowledge"`
	Decisions int    `json:"decisions"`
	Features  int    `json:"features"`
	Breaking  int    `json:"breaking"`
}

// ProjectActivity ranks a project by total activity within a stats range.
type ProjectActivity struct {
	Project string `json:"project"`
	Total   int    `json:"total"`
}

// EmbeddingCoverage reports how much of the org's searchable text has a
// vector yet (hybrid search quality signal).
type EmbeddingCoverage struct {
	CommitsTotal      int `json:"commits_total"`
	CommitsEmbedded   int `json:"commits_embedded"`
	KnowledgeTotal    int `json:"knowledge_total"`
	KnowledgeEmbedded int `json:"knowledge_embedded"`
}

// StatsOverview is the payload behind the dashboard's "stacks" home panels.
type StatsOverview struct {
	Days              []DailyTotals     `json:"days"` // oldest first, always includes today
	TopProjects       []ProjectActivity `json:"top_projects"`
	AgentsActiveToday int               `json:"agents_active_today"`
	Embeddings        EmbeddingCoverage `json:"embeddings"`
}

// Stats assembles the dashboard overview for the last `days` days (including
// today), scoped to an org.
func (s *Store) Stats(ctx context.Context, orgID string, days int) (StatsOverview, error) {
	if days <= 0 || days > 90 {
		days = 7
	}
	out := StatsOverview{Days: []DailyTotals{}, TopProjects: []ProjectActivity{}}

	rows, err := s.pool.Query(ctx, `
		SELECT day::text, SUM(commits), SUM(knowledge), SUM(decisions), SUM(features), SUM(breaking)
		FROM stats_daily
		WHERE org_id = $1 AND day >= CURRENT_DATE - ($2::int - 1)
		GROUP BY day ORDER BY day`, orgID, days)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var d DailyTotals
		if err := rows.Scan(&d.Day, &d.Commits, &d.Knowledge, &d.Decisions, &d.Features, &d.Breaking); err != nil {
			rows.Close()
			return out, err
		}
		out.Days = append(out.Days, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT p.name, SUM(sd.commits + sd.knowledge + sd.decisions + sd.features) AS total
		FROM stats_daily sd JOIN projects p ON p.id = sd.project_id
		WHERE sd.org_id = $1 AND sd.day >= CURRENT_DATE - ($2::int - 1)
		GROUP BY p.name
		HAVING SUM(sd.commits + sd.knowledge + sd.decisions + sd.features) > 0
		ORDER BY total DESC
		LIMIT 8`, orgID, days)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var p ProjectActivity
		if err := rows.Scan(&p.Project, &p.Total); err != nil {
			rows.Close()
			return out, err
		}
		out.TopProjects = append(out.TopProjects, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	if err := s.pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT key_id) FROM stats_daily_agents
		WHERE org_id = $1 AND day = CURRENT_DATE`, orgID).Scan(&out.AgentsActiveToday); err != nil {
		return out, err
	}

	if err := s.pool.QueryRow(ctx, `
		SELECT count(*), count(c.embedding)
		FROM commits c
		JOIN repositories r ON r.id = c.repository_id
		JOIN projects p     ON p.id = r.project_id
		WHERE p.org_id = $1`, orgID).Scan(&out.Embeddings.CommitsTotal, &out.Embeddings.CommitsEmbedded); err != nil {
		return out, err
	}
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*), count(k.embedding)
		FROM knowledge k JOIN projects p ON p.id = k.project_id
		WHERE p.org_id = $1`, orgID).Scan(&out.Embeddings.KnowledgeTotal, &out.Embeddings.KnowledgeEmbedded); err != nil {
		return out, err
	}

	return out, nil
}

// --- configurable panels ---------------------------------------------------

// Panel is a dashboard widget an org admin configured. kind is restricted to
// a small predefined set (see validPanelKinds) — deliberately not free-form
// SQL, so this stays safe to expose to org admins directly.
type Panel struct {
	ID       string          `json:"id"`
	Title    string          `json:"title"`
	Kind     string          `json:"kind"`
	Params   json.RawMessage `json:"params"`
	Position int             `json:"position"`
}

var validPanelKinds = map[string]bool{"counter": true, "top_projects": true, "timeseries": true}

func ValidPanelKind(k string) bool { return validPanelKinds[k] }

func (s *Store) ListPanels(ctx context.Context, orgID string) ([]Panel, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, kind, params, position FROM panels
		WHERE org_id = $1 ORDER BY position, created_at`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Panel{}
	for rows.Next() {
		var p Panel
		if err := rows.Scan(&p.ID, &p.Title, &p.Kind, &p.Params, &p.Position); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CreatePanel(ctx context.Context, orgID, title, kind string, params json.RawMessage, position int) (Panel, error) {
	var p Panel
	if !validPanelKinds[kind] {
		return p, fmt.Errorf("invalid panel kind %q (want counter|top_projects|timeseries)", kind)
	}
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO panels (org_id, title, kind, params, position)
		VALUES ($1,$2,$3,$4,$5)
		RETURNING id, title, kind, params, position`,
		orgID, title, kind, params, position,
	).Scan(&p.ID, &p.Title, &p.Kind, &p.Params, &p.Position)
	return p, err
}

func (s *Store) DeletePanel(ctx context.Context, orgID, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM panels WHERE org_id = $1 AND id = $2`, orgID, id)
	return err
}
