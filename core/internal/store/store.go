// Package store owns all PostgreSQL access for Cortex Core. It is the only
// component that opens DB connections; handlers talk to it, never to pgx.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store wraps a pgx connection pool.
type Store struct {
	pool *pgxpool.Pool
}

// New connects to Postgres and applies the embedded schema (idempotent).
func New(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}
	if err := migrate(ctx, pool); err != nil {
		return nil, err
	}
	st := &Store{pool: pool}
	if err := st.backfillBuiltinLeakRules(ctx); err != nil {
		return nil, err
	}
	return st, nil
}

// backfillBuiltinLeakRules ensures every existing org has the current builtin
// rule set. Idempotent (ON CONFLICT DO NOTHING per rule), so this is cheap to
// run on every boot and is how an org created before a new builtin rule was
// added to leaks.Builtin picks it up.
func (s *Store) backfillBuiltinLeakRules(ctx context.Context) error {
	orgs, err := s.ListOrgs(ctx)
	if err != nil {
		return fmt.Errorf("list orgs for leak rule backfill: %w", err)
	}
	for _, o := range orgs {
		if err := s.EnsureBuiltinLeakRules(ctx, o.ID); err != nil {
			return err
		}
	}
	return nil
}

// migrate applies every embedded migration in filename order. Each file is
// idempotent (CREATE ... IF NOT EXISTS), so re-running on startup is safe.
func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		sql, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("migrate %s: %w", name, err)
		}
	}
	return nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Commit is the full mechanical+semantic payload for one registered change.
type Commit struct {
	Project      string     `json:"project"`
	Repo         string     `json:"repo"`
	RemoteURL    string     `json:"remote_url"`
	SHA          string     `json:"sha"`
	Branch       string     `json:"branch"`
	Author       string     `json:"author"`
	FilesChanged []string   `json:"files_changed"`
	DiffStat     string     `json:"diff_stat"`
	CommittedAt  *time.Time `json:"committed_at"`
	What         string     `json:"what"`
	Why          string     `json:"why"`
	Decisions    string     `json:"decisions"`
	Risks        string     `json:"risks"`
	Features     []string   `json:"features"`
	Patterns     []string   `json:"patterns"`
	Status       string     `json:"status"`
	Breaking     bool       `json:"breaking"`
}

// SearchHit is one ranked search result.
type SearchHit struct {
	ID           string   `json:"id"`
	SHA          string   `json:"sha"`
	Branch       string   `json:"branch"`
	What         string   `json:"what"`
	Why          string   `json:"why"`
	Risks        string   `json:"risks"`
	FilesChanged []string `json:"files_changed"`
	Rank         float32  `json:"rank"`
}

// RegisterChange upserts project, repository and commit in one transaction,
// scoped to orgID. Returns the commit id. Upsert key for commits is
// (repository_id, sha); the project is keyed by (org_id, name).
func (s *Store) RegisterChange(ctx context.Context, orgID string, c Commit) (string, error) {
	// Normalize nil slices to empty: array columns are NOT NULL, and an
	// omitted JSON field would otherwise send NULL on UPSERT.
	if c.FilesChanged == nil {
		c.FilesChanged = []string{}
	}
	if c.Features == nil {
		c.Features = []string{}
	}
	if c.Patterns == nil {
		c.Patterns = []string{}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	var projectID string
	err = tx.QueryRow(ctx, `
		INSERT INTO projects (org_id, name) VALUES ($1, $2)
		ON CONFLICT (org_id, name) DO UPDATE SET name = EXCLUDED.name
		RETURNING id`, orgID, c.Project).Scan(&projectID)
	if err != nil {
		return "", fmt.Errorf("upsert project: %w", err)
	}

	var repoID string
	err = tx.QueryRow(ctx, `
		INSERT INTO repositories (project_id, name, remote_url, default_branch)
		VALUES ($1, $2, NULLIF($3,''), $4)
		ON CONFLICT (project_id, name) DO UPDATE
		  SET remote_url = COALESCE(NULLIF(EXCLUDED.remote_url,''), repositories.remote_url)
		RETURNING id`, projectID, c.Repo, c.RemoteURL, c.Branch).Scan(&repoID)
	if err != nil {
		return "", fmt.Errorf("upsert repo: %w", err)
	}

	var commitID string
	err = tx.QueryRow(ctx, `
		INSERT INTO commits (
			repository_id, sha, branch, author, files_changed, diff_stat,
			committed_at, what, why, decisions, risks, features, patterns,
			status, breaking
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (repository_id, sha) DO UPDATE SET
			-- Mechanical fields: always refresh from the latest git read.
			branch        = EXCLUDED.branch,
			author        = EXCLUDED.author,
			diff_stat     = EXCLUDED.diff_stat,
			committed_at  = EXCLUDED.committed_at,
			-- Semantic fields: enrich, never erase. A partial re-register that
			-- omits a field must not wipe context an earlier call provided.
			what          = COALESCE(NULLIF(EXCLUDED.what, ''), commits.what),
			why           = COALESCE(NULLIF(EXCLUDED.why, ''), commits.why),
			decisions     = COALESCE(NULLIF(EXCLUDED.decisions, ''), commits.decisions),
			risks         = COALESCE(NULLIF(EXCLUDED.risks, ''), commits.risks),
			status        = COALESCE(NULLIF(EXCLUDED.status, ''), commits.status),
			-- Array fields: replace only when the incoming set is non-empty.
			files_changed = CASE WHEN cardinality(EXCLUDED.files_changed) > 0
			                     THEN EXCLUDED.files_changed ELSE commits.files_changed END,
			features      = CASE WHEN cardinality(EXCLUDED.features) > 0
			                     THEN EXCLUDED.features ELSE commits.features END,
			patterns      = CASE WHEN cardinality(EXCLUDED.patterns) > 0
			                     THEN EXCLUDED.patterns ELSE commits.patterns END,
			breaking      = EXCLUDED.breaking,
			updated_at    = now()
		RETURNING id`,
		repoID, c.SHA, c.Branch, c.Author, c.FilesChanged, c.DiffStat,
		c.CommittedAt, c.What, c.Why, c.Decisions, c.Risks, c.Features,
		c.Patterns, c.Status, c.Breaking,
	).Scan(&commitID)
	if err != nil {
		return "", fmt.Errorf("upsert commit: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return commitID, nil
}

// Search finds commits by semantic relevance. When queryVec is a non-empty
// pgvector literal it runs HYBRID search — fusing FTS and cosine rankings with
// Reciprocal Rank Fusion (k=60). When queryVec is empty (no embedder) it falls
// back to FTS only. The returned Rank is the RRF score in hybrid mode and the
// ts_rank in FTS mode.
func (s *Store) Search(ctx context.Context, orgID, project, query, queryVec string, limit int) ([]SearchHit, error) {
	if limit <= 0 || limit > 100 {
		limit = 10
	}

	sql := `
		SELECT c.id, c.sha, COALESCE(c.branch,''), COALESCE(c.what,''),
		       COALESCE(c.why,''), COALESCE(c.risks,''), c.files_changed,
		       ts_rank(c.search_vector, plainto_tsquery('english', $2)) AS rank
		FROM commits c
		JOIN repositories r ON r.id = c.repository_id
		JOIN projects p     ON p.id = r.project_id
		WHERE p.name = $1 AND p.org_id = $4
		  AND c.search_vector @@ plainto_tsquery('english', $2)
		ORDER BY rank DESC, c.committed_at DESC NULLS LAST
		LIMIT $3`
	args := []any{project, query, limit, orgID}

	if queryVec != "" {
		sql = `
		WITH fts AS (
			SELECT c.id, row_number() OVER (
				ORDER BY ts_rank(c.search_vector, plainto_tsquery('english', $2)) DESC) AS rnk
			FROM commits c
			JOIN repositories r ON r.id = c.repository_id
			JOIN projects p     ON p.id = r.project_id
			WHERE p.name = $1 AND p.org_id = $5 AND c.search_vector @@ plainto_tsquery('english', $2)
			LIMIT 50
		),
		vec AS (
			SELECT c.id, row_number() OVER (ORDER BY c.embedding <=> $3::vector) AS rnk
			FROM commits c
			JOIN repositories r ON r.id = c.repository_id
			JOIN projects p     ON p.id = r.project_id
			WHERE p.name = $1 AND p.org_id = $5 AND c.embedding IS NOT NULL
			ORDER BY c.embedding <=> $3::vector
			LIMIT 50
		),
		fused AS (
			SELECT id, SUM(1.0 / (60 + rnk)) AS score
			FROM (SELECT id, rnk FROM fts UNION ALL SELECT id, rnk FROM vec) u
			GROUP BY id
		)
		SELECT c.id, c.sha, COALESCE(c.branch,''), COALESCE(c.what,''),
		       COALESCE(c.why,''), COALESCE(c.risks,''), c.files_changed,
		       f.score::real AS rank
		FROM fused f JOIN commits c ON c.id = f.id
		ORDER BY f.score DESC
		LIMIT $4`
		args = []any{project, query, queryVec, limit, orgID}
	}

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hits := []SearchHit{}
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.ID, &h.SHA, &h.Branch, &h.What, &h.Why,
			&h.Risks, &h.FilesChanged, &h.Rank); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// --- project id helpers ---------------------------------------------------

// lookupProjectID returns (id, found, err) for a project within an org, without
// creating anything.
func (s *Store) lookupProjectID(ctx context.Context, orgID, name string) (string, bool, error) {
	var id string
	err := s.pool.QueryRow(ctx,
		`SELECT id FROM projects WHERE org_id = $1 AND name = $2`, orgID, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

// ensureProjectID upserts the project by (org_id, name) and returns its id.
func (s *Store) ensureProjectID(ctx context.Context, orgID, name string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO projects (org_id, name) VALUES ($1, $2)
		ON CONFLICT (org_id, name) DO UPDATE SET name = EXCLUDED.name
		RETURNING id`, orgID, name).Scan(&id)
	return id, err
}

// --- recent changes -------------------------------------------------------

// RecentChange is a compact commit row for timeline/recent listings.
type RecentChange struct {
	ID           string     `json:"id"`
	SHA          string     `json:"sha"`
	Branch       string     `json:"branch"`
	What         string     `json:"what"`
	Status       string     `json:"status"`
	DiffStat     string     `json:"diff_stat"`
	FilesChanged []string   `json:"files_changed"`
	CommittedAt  *time.Time `json:"committed_at"`
}

// RecentChanges lists the latest commits in a project, optionally filtered by
// branch and/or a path substring.
func (s *Store) RecentChanges(ctx context.Context, orgID, project, branch, path string, limit int) ([]RecentChange, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.sha, COALESCE(c.branch,''), COALESCE(c.what,''),
		       COALESCE(c.status,''), COALESCE(c.diff_stat,''), c.files_changed, c.committed_at
		FROM commits c
		JOIN repositories r ON r.id = c.repository_id
		JOIN projects p     ON p.id = r.project_id
		WHERE p.name = $1 AND p.org_id = $5
		  AND ($2 = '' OR c.branch = $2)
		  AND ($3 = '' OR EXISTS (
		        SELECT 1 FROM unnest(c.files_changed) f WHERE f ILIKE '%'||$3||'%'))
		ORDER BY c.committed_at DESC NULLS LAST, c.created_at DESC
		LIMIT $4`, project, branch, path, limit, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []RecentChange{}
	for rows.Next() {
		var rc RecentChange
		if err := rows.Scan(&rc.ID, &rc.SHA, &rc.Branch, &rc.What, &rc.Status,
			&rc.DiffStat, &rc.FilesChanged, &rc.CommittedAt); err != nil {
			return nil, err
		}
		out = append(out, rc)
	}
	return out, rows.Err()
}

// --- patterns -------------------------------------------------------------

// Patterns returns the distinct patterns in use across commits and features.
func (s *Store) Patterns(ctx context.Context, orgID, project string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT pat FROM (
			SELECT unnest(c.patterns) AS pat
			FROM commits c
			JOIN repositories r ON r.id = c.repository_id
			JOIN projects p     ON p.id = r.project_id
			WHERE p.name = $1 AND p.org_id = $2
			UNION
			SELECT unnest(f.related_patterns) AS pat
			FROM features f
			JOIN projects p ON p.id = f.project_id
			WHERE p.name = $1 AND p.org_id = $2
		) t
		WHERE pat <> ''
		ORDER BY pat`, project, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// --- features -------------------------------------------------------------

// Feature is a tracked functional area.
type Feature struct {
	ID              string    `json:"id,omitempty"`
	Project         string    `json:"project"`
	Name            string    `json:"name"`
	Status          string    `json:"status"`
	Description     string    `json:"description"`
	RelatedPatterns []string  `json:"related_patterns"`
	UpdatedAt       time.Time `json:"updated_at,omitempty"`
}

// UpsertFeature creates or updates a feature by (project, name) within an org
// and returns its id.
func (s *Store) UpsertFeature(ctx context.Context, orgID string, f Feature) (string, error) {
	if f.RelatedPatterns == nil {
		f.RelatedPatterns = []string{}
	}
	projectID, err := s.ensureProjectID(ctx, orgID, f.Project)
	if err != nil {
		return "", err
	}
	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO features (project_id, name, status, description, related_patterns)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (project_id, name) DO UPDATE SET
			status           = EXCLUDED.status,
			description       = EXCLUDED.description,
			related_patterns  = EXCLUDED.related_patterns,
			updated_at        = now()
		RETURNING id`, projectID, f.Name, f.Status, f.Description, f.RelatedPatterns).Scan(&id)
	return id, err
}

func (s *Store) listFeatures(ctx context.Context, projectID string, limit int) ([]Feature, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, COALESCE(status,''), COALESCE(description,''),
		       related_patterns, updated_at
		FROM features WHERE project_id = $1
		ORDER BY updated_at DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Feature{}
	for rows.Next() {
		var f Feature
		if err := rows.Scan(&f.ID, &f.Name, &f.Status, &f.Description,
			&f.RelatedPatterns, &f.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// FeatureCheck answers "does X already exist?" — feature rows by name plus
// matching commits by full-text search.
type FeatureCheck struct {
	Features []Feature   `json:"features"`
	Commits  []SearchHit `json:"commits"`
}

// CheckFeature looks for a feature/idea by fuzzy name and by commit FTS, scoped
// to an org.
func (s *Store) CheckFeature(ctx context.Context, orgID, project, q string) (FeatureCheck, error) {
	res := FeatureCheck{Features: []Feature{}, Commits: []SearchHit{}}
	projectID, found, err := s.lookupProjectID(ctx, orgID, project)
	if err != nil {
		return res, err
	}
	if !found {
		return res, nil
	}

	// Match on the whole phrase OR any individual query word, so "full text
	// search" still surfaces a feature named "fts-search" / described as
	// "full-text ...". Recall matters more than precision for a "does X exist?".
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, COALESCE(status,''), COALESCE(description,''),
		       related_patterns, updated_at
		FROM features
		WHERE project_id = $1
		  AND EXISTS (
		        SELECT 1
		        FROM unnest(string_to_array(lower($2), ' ')) AS w
		        WHERE length(w) > 2
		          AND (lower(name) LIKE '%'||w||'%' OR lower(coalesce(description,'')) LIKE '%'||w||'%')
		  )
		ORDER BY updated_at DESC LIMIT 10`, projectID, q)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	for rows.Next() {
		var f Feature
		if err := rows.Scan(&f.ID, &f.Name, &f.Status, &f.Description,
			&f.RelatedPatterns, &f.UpdatedAt); err != nil {
			return res, err
		}
		res.Features = append(res.Features, f)
	}
	if err := rows.Err(); err != nil {
		return res, err
	}

	commits, err := s.Search(ctx, orgID, project, q, "", 5)
	if err != nil {
		return res, err
	}
	res.Commits = commits
	return res, nil
}

// UpdateCommitEmbedding stores the embedding vector for a commit (pgvector
// literal, e.g. "[0.1,0.2,...]"). Called asynchronously after a register.
func (s *Store) UpdateCommitEmbedding(ctx context.Context, id, vec string) error {
	_, err := s.pool.Exec(ctx, `UPDATE commits SET embedding = $1::vector WHERE id = $2`, vec, id)
	return err
}

// UpdateKnowledgeEmbedding stores the embedding vector for a knowledge entry.
func (s *Store) UpdateKnowledgeEmbedding(ctx context.Context, id, vec string) error {
	_, err := s.pool.Exec(ctx, `UPDATE knowledge SET embedding = $1::vector WHERE id = $2`, vec, id)
	return err
}

// --- decisions ------------------------------------------------------------

// Decision is a formal architecture decision (ADR-style).
type Decision struct {
	ID           string    `json:"id,omitempty"`
	Project      string    `json:"project"`
	Title        string    `json:"title"`
	Status       string    `json:"status"`
	Context      string    `json:"context"`
	Decision     string    `json:"decision"`
	Consequences string    `json:"consequences"`
	CreatedAt    time.Time `json:"created_at,omitempty"`
}

// AddDecision records a new architecture decision and returns its id.
func (s *Store) AddDecision(ctx context.Context, orgID string, d Decision) (string, error) {
	projectID, err := s.ensureProjectID(ctx, orgID, d.Project)
	if err != nil {
		return "", err
	}
	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO decisions (project_id, title, status, context, decision, consequences)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id`, projectID, d.Title, d.Status, d.Context, d.Decision, d.Consequences).Scan(&id)
	return id, err
}

func (s *Store) listDecisions(ctx context.Context, projectID string, limit int) ([]Decision, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, COALESCE(status,''), COALESCE(context,''),
		       COALESCE(decision,''), COALESCE(consequences,''), created_at
		FROM decisions WHERE project_id = $1
		ORDER BY created_at DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Decision{}
	for rows.Next() {
		var d Decision
		if err := rows.Scan(&d.ID, &d.Title, &d.Status, &d.Context,
			&d.Decision, &d.Consequences, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// --- knowledge ------------------------------------------------------------

// Knowledge is a free-form entry not tied to a specific commit.
type Knowledge struct {
	ID        string    `json:"id,omitempty"`
	Project   string    `json:"project"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Source    string    `json:"source"`
	Tags      []string  `json:"tags"`
	CreatedAt time.Time `json:"created_at,omitempty"`
}

// KnowledgeHit is one ranked knowledge search result.
type KnowledgeHit struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Content string   `json:"content"`
	Tags    []string `json:"tags"`
	Source  string   `json:"source"`
	Rank    float32  `json:"rank"`
}

// AddKnowledge stores a knowledge entry and returns its id.
func (s *Store) AddKnowledge(ctx context.Context, orgID string, k Knowledge) (string, error) {
	if k.Tags == nil {
		k.Tags = []string{}
	}
	if k.Source == "" {
		k.Source = "agent"
	}
	projectID, err := s.ensureProjectID(ctx, orgID, k.Project)
	if err != nil {
		return "", err
	}
	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO knowledge (project_id, title, content, source, tags)
		VALUES ($1,$2,$3,$4,$5)
		RETURNING id`, projectID, k.Title, k.Content, k.Source, k.Tags).Scan(&id)
	return id, err
}

// SearchKnowledge runs full-text (or hybrid, when queryVec is provided) search
// over knowledge entries in a project. See Search for the RRF semantics.
func (s *Store) SearchKnowledge(ctx context.Context, orgID, project, query, queryVec string, limit int) ([]KnowledgeHit, error) {
	if limit <= 0 || limit > 100 {
		limit = 10
	}

	sql := `
		SELECT k.id, k.title, k.content, k.tags, COALESCE(k.source,''),
		       ts_rank(k.search_vector, plainto_tsquery('english', $2)) AS rank
		FROM knowledge k
		JOIN projects p ON p.id = k.project_id
		WHERE p.name = $1 AND p.org_id = $4
		  AND k.search_vector @@ plainto_tsquery('english', $2)
		ORDER BY rank DESC, k.created_at DESC
		LIMIT $3`
	args := []any{project, query, limit, orgID}

	if queryVec != "" {
		sql = `
		WITH fts AS (
			SELECT k.id, row_number() OVER (
				ORDER BY ts_rank(k.search_vector, plainto_tsquery('english', $2)) DESC) AS rnk
			FROM knowledge k JOIN projects p ON p.id = k.project_id
			WHERE p.name = $1 AND p.org_id = $5 AND k.search_vector @@ plainto_tsquery('english', $2)
			LIMIT 50
		),
		vec AS (
			SELECT k.id, row_number() OVER (ORDER BY k.embedding <=> $3::vector) AS rnk
			FROM knowledge k JOIN projects p ON p.id = k.project_id
			WHERE p.name = $1 AND p.org_id = $5 AND k.embedding IS NOT NULL
			ORDER BY k.embedding <=> $3::vector
			LIMIT 50
		),
		fused AS (
			SELECT id, SUM(1.0 / (60 + rnk)) AS score
			FROM (SELECT id, rnk FROM fts UNION ALL SELECT id, rnk FROM vec) u
			GROUP BY id
		)
		SELECT k.id, k.title, k.content, k.tags, COALESCE(k.source,''), f.score::real AS rank
		FROM fused f JOIN knowledge k ON k.id = f.id
		ORDER BY f.score DESC
		LIMIT $4`
		args = []any{project, query, queryVec, limit, orgID}
	}

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []KnowledgeHit{}
	for rows.Next() {
		var h KnowledgeHit
		if err := rows.Scan(&h.ID, &h.Title, &h.Content, &h.Tags, &h.Source, &h.Rank); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// --- project context ------------------------------------------------------

// ProjectContext is the at-a-glance summary an agent reads before working.
type ProjectContext struct {
	Project       string         `json:"project"`
	Exists        bool           `json:"exists"`
	Features      []Feature      `json:"features"`
	Patterns      []string       `json:"patterns"`
	Decisions     []Decision     `json:"decisions"`
	RecentCommits []RecentChange `json:"recent_commits"`
}

// Context assembles the project summary in one call, scoped to an org.
func (s *Store) Context(ctx context.Context, orgID, project string, recentLimit int) (ProjectContext, error) {
	if recentLimit <= 0 || recentLimit > 50 {
		recentLimit = 10
	}
	out := ProjectContext{
		Project:       project,
		Features:      []Feature{},
		Patterns:      []string{},
		Decisions:     []Decision{},
		RecentCommits: []RecentChange{},
	}
	projectID, found, err := s.lookupProjectID(ctx, orgID, project)
	if err != nil {
		return out, err
	}
	out.Exists = found
	if !found {
		return out, nil
	}

	if out.Features, err = s.listFeatures(ctx, projectID, 50); err != nil {
		return out, err
	}
	if out.Patterns, err = s.Patterns(ctx, orgID, project); err != nil {
		return out, err
	}
	if out.Decisions, err = s.listDecisions(ctx, projectID, 10); err != nil {
		return out, err
	}
	if out.RecentCommits, err = s.RecentChanges(ctx, orgID, project, "", "", recentLimit); err != nil {
		return out, err
	}
	return out, nil
}

// --- context digest (cheap agent startup read) -----------------------------

// DigestStats is the 7-day activity summary for one project — a straight
// SUM over the existing stats_daily rollup, so this costs nothing extra to
// compute (no scanning commits/knowledge/decisions tables).
type DigestStats struct {
	Commits   int `json:"commits"`
	Knowledge int `json:"knowledge"`
	Decisions int `json:"decisions"`
	Features  int `json:"features"`
	Breaking  int `json:"breaking"`
}

// Digest is a deliberately small alternative to Context: capped lists, no
// full commit/decision bodies. It's what an agent should read on startup
// instead of the full ProjectContext — see internal/leaks-sized token
// budgeting rationale in the MCP get_context_digest tool.
type Digest struct {
	Project        string      `json:"project"`
	Exists         bool        `json:"exists"`
	Stats7d        DigestStats `json:"stats_7d"`
	ActiveFeatures []string    `json:"active_features"` // "name (status)", capped
	Patterns       []string    `json:"patterns"`        // capped
	OpenRisks      []string    `json:"open_risks"`      // "sha: risk excerpt", capped
}

// Digest assembles the compact summary for a project, scoped to an org.
func (s *Store) Digest(ctx context.Context, orgID, project string) (Digest, error) {
	out := Digest{Project: project, ActiveFeatures: []string{}, Patterns: []string{}, OpenRisks: []string{}}
	projectID, found, err := s.lookupProjectID(ctx, orgID, project)
	if err != nil {
		return out, err
	}
	out.Exists = found
	if !found {
		return out, nil
	}

	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(commits),0), COALESCE(SUM(knowledge),0), COALESCE(SUM(decisions),0),
		       COALESCE(SUM(features),0), COALESCE(SUM(breaking),0)
		FROM stats_daily WHERE org_id = $1 AND project_id = $2 AND day >= CURRENT_DATE - 6`,
		orgID, projectID,
	).Scan(&out.Stats7d.Commits, &out.Stats7d.Knowledge, &out.Stats7d.Decisions, &out.Stats7d.Features, &out.Stats7d.Breaking); err != nil {
		return out, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT name, COALESCE(status,'')
		FROM features
		WHERE project_id = $1 AND COALESCE(status,'') NOT IN ('done','deprecated')
		ORDER BY updated_at DESC LIMIT 8`, projectID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var name, status string
		if err := rows.Scan(&name, &status); err != nil {
			rows.Close()
			return out, err
		}
		if status != "" {
			name += " (" + status + ")"
		}
		out.ActiveFeatures = append(out.ActiveFeatures, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	patterns, err := s.Patterns(ctx, orgID, project)
	if err != nil {
		return out, err
	}
	if len(patterns) > 10 {
		patterns = patterns[:10]
	}
	out.Patterns = patterns

	rows, err = s.pool.Query(ctx, `
		SELECT c.sha, LEFT(c.risks, 140)
		FROM commits c
		JOIN repositories r ON r.id = c.repository_id
		WHERE r.project_id = $1 AND c.risks IS NOT NULL AND c.risks <> '' AND COALESCE(c.status,'') <> 'done'
		ORDER BY c.committed_at DESC NULLS LAST LIMIT 5`, projectID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var sha, risk string
		if err := rows.Scan(&sha, &risk); err != nil {
			return out, err
		}
		if len(sha) > 8 {
			sha = sha[:8]
		}
		out.OpenRisks = append(out.OpenRisks, sha+": "+risk)
	}
	return out, rows.Err()
}

// --- project listing (dashboard) -------------------------------------------

// ProjectSummary is one row of the dashboard's project list: enough to sort by
// activity without pulling every commit.
type ProjectSummary struct {
	Name         string     `json:"name"`
	CommitCount  int        `json:"commit_count"`
	LastActivity *time.Time `json:"last_activity"`
}

// ListProjects lists every project in an org, most recently active first.
func (s *Store) ListProjects(ctx context.Context, orgID string) ([]ProjectSummary, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.name, COUNT(c.id), MAX(c.committed_at)
		FROM projects p
		LEFT JOIN repositories r ON r.project_id = p.id
		LEFT JOIN commits c ON c.repository_id = r.id
		WHERE p.org_id = $1
		GROUP BY p.name
		ORDER BY MAX(c.committed_at) DESC NULLS LAST, p.name`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProjectSummary{}
	for rows.Next() {
		var p ProjectSummary
		if err := rows.Scan(&p.Name, &p.CommitCount, &p.LastActivity); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
