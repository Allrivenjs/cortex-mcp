// Package httpapi exposes the Cortex Core REST API over Fiber v3.
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/allrivenjs/cortex/core/internal/embed"
	"github.com/allrivenjs/cortex/core/internal/events"
	"github.com/allrivenjs/cortex/core/internal/leaks"
	"github.com/allrivenjs/cortex/core/internal/license"
	"github.com/allrivenjs/cortex/core/internal/store"
)

// Server holds dependencies for the HTTP handlers.
type Server struct {
	store    *store.Store
	pub      events.Publisher
	embedder embed.Embedder
	lic      *license.Manager
}

func New(st *store.Store, pub events.Publisher, emb embed.Embedder, lic *license.Manager) *Server {
	return &Server{store: st, pub: pub, embedder: emb, lic: lic}
}

// lockGate blocks a request when the instance is licensed AND locked
// (expired / revoked / bad signature / no heartbeat for 72h). Unlicensed
// self-host instances (no CORTEX_LICENSE configured) always pass — the
// kill-switch only ever applies to instances the vendor issued a license
// for in the first place.
func (s *Server) lockGate(c fiber.Ctx) error {
	locked, reason := s.lic.IsLocked()
	if !locked {
		return c.Next()
	}
	return c.Status(fiber.StatusLocked).JSON(fiber.Map{"error": "instance locked", "reason": reason})
}

// Locals keys for the authenticated principal.
const (
	localOrgID  = "orgID"
	localRole   = "role"
	localTeamID = "teamID"
	localKeyID  = "keyID"
)

func orgID(c fiber.Ctx) string {
	v, _ := c.Locals(localOrgID).(string)
	return v
}

func teamID(c fiber.Ctx) string {
	v, _ := c.Locals(localTeamID).(string)
	return v
}

func keyID(c fiber.Ctx) string {
	v, _ := c.Locals(localKeyID).(string)
	return v
}

// teamWriteGate enforces project-level write grants for team-scoped tokens.
// Org-wide tokens (no team) always pass — the grant system only restricts
// team-scoped tokens, it never widens access beyond the token's role.
// Returns proceed=false with resp already written when access is denied.
func (s *Server) teamWriteGate(c fiber.Ctx, project string) (proceed bool, resp error) {
	tid := teamID(c)
	if tid == "" {
		return true, nil
	}
	can, err := s.store.TeamCanWrite(c.Context(), orgID(c), tid, project)
	if err != nil {
		return false, c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	if !can {
		return false, c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "team lacks write grant for this project"})
	}
	return true, nil
}

// embedLiteral returns the pgvector literal for text, or "" if embeddings are
// disabled or the call fails (callers then degrade to FTS).
func (s *Server) embedLiteral(ctx context.Context, text string) string {
	if !s.embedder.Enabled() || strings.TrimSpace(text) == "" {
		return ""
	}
	vec, err := s.embedder.Embed(ctx, text)
	if err != nil {
		log.Printf("embed: %v", err)
		return ""
	}
	return embed.Literal(vec)
}

// Routes registers all endpoints on the app.
func (s *Server) Routes(app *fiber.App) {
	app.Get("/health", s.health)

	api := app.Group("/api/v1", s.lockGate, s.bearer)
	// Reads require the `read` role; writes require `write`.
	api.Get("/commits/recent", s.recentChanges)
	api.Get("/search", s.search)
	api.Get("/context", s.projectContext)
	api.Get("/digest", s.projectDigest)
	api.Get("/patterns", s.patterns)
	api.Get("/features/check", s.checkFeature)

	api.Post("/commits", s.requireRole(store.RoleWrite), s.registerCommit)
	api.Post("/knowledge", s.requireRole(store.RoleWrite), s.addKnowledge)
	api.Post("/features", s.requireRole(store.RoleWrite), s.upsertFeature)
	api.Post("/decisions", s.requireRole(store.RoleWrite), s.addDecision)
}

// bearer authenticates the request against the api_keys table and stores the
// resolved org + role in Locals. Unknown/revoked tokens get 401.
func (s *Server) bearer(c fiber.Ctx) error {
	const prefix = "Bearer "
	auth := c.Get("Authorization")
	if len(auth) <= len(prefix) || !strings.HasPrefix(auth, prefix) {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
	}
	p, err := s.store.LookupToken(c.Context(), auth[len(prefix):])
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
		}
		log.Printf("auth lookup: %v", err)
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "auth unavailable"})
	}
	c.Locals(localOrgID, p.OrgID)
	c.Locals(localRole, p.Role)
	c.Locals(localTeamID, p.TeamID)
	c.Locals(localKeyID, p.KeyID)
	return c.Next()
}

// requireRole gates a route on a minimum role (read < write < admin).
func (s *Server) requireRole(min string) fiber.Handler {
	return func(c fiber.Ctx) error {
		role, _ := c.Locals(localRole).(string)
		if !store.RoleAtLeast(role, min) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "insufficient role"})
		}
		return c.Next()
	}
}

func (s *Server) health(c fiber.Ctx) error {
	if err := s.store.Ping(c.Context()); err != nil {
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "down", "error": err.Error()})
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func (s *Server) registerCommit(c fiber.Ctx) error {
	var cm store.Commit
	if err := c.Bind().Body(&cm); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if cm.Project == "" || cm.Repo == "" || cm.SHA == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project, repo and sha are required"})
	}
	if ok, resp := s.teamWriteGate(c, cm.Project); !ok {
		return resp
	}
	id, err := s.store.RegisterChange(c.Context(), orgID(c), cm)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}

	// Notify other agents. Fire-and-forget: a publish failure must not fail the
	// write, and the fiber.Ctx is not safe to use once the handler returns.
	go func(ev events.ChangeEvent) {
		if err := s.pub.PublishChange(context.Background(), ev); err != nil {
			log.Printf("publish change: %v", err)
		}
	}(events.ChangeEvent{
		OrgID: orgID(c), Project: cm.Project, ID: id, SHA: cm.SHA, Branch: cm.Branch,
		What: cm.What, Status: cm.Status,
	})

	// Bump today's counters for the dashboard "stacks" panels. Off the hot
	// path: resolves the project id and increments in a background goroutine.
	go s.bumpStats(orgID(c), cm.Project, keyID(c), "commits", cm.Breaking)

	// Generate the embedding off the write path; search still works via FTS
	// until it lands.
	text := strings.Join([]string{cm.What, cm.Why, cm.Decisions, cm.Risks}, " ")
	go s.embedCommit(id, text)

	// Leak scan runs inline (cheap regex) so the response itself can warn the
	// agent; persisting the alert + publishing it is off the hot path.
	matches := s.scanForLeaks(c.Context(), orgID(c), cm.What, cm.Why, cm.Decisions, cm.Risks)
	if len(matches) > 0 {
		go s.recordLeakAlerts(orgID(c), cm.Project, "commit", id, matches)
	}

	resp := fiber.Map{"id": id, "sha": cm.SHA, "status": cm.Status}
	if len(matches) > 0 {
		resp["leak_warnings"] = leakWarnings(matches)
	}
	return c.Status(fiber.StatusCreated).JSON(resp)
}

// leakWarnings renders scan matches as short agent-facing strings.
func leakWarnings(matches []leaks.Match) []string {
	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = fmt.Sprintf("possible secret detected (%s, %s severity): %s", m.RuleName, m.Severity, m.Excerpt)
	}
	return out
}

func (s *Server) search(c fiber.Ctx) error {
	project := c.Query("project")
	q := c.Query("q")
	if project == "" || q == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project and q are required"})
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	qvec := s.embedLiteral(c.Context(), q)
	commits, err := s.store.Search(c.Context(), orgID(c), project, q, qvec, limit)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	knowledge, err := s.store.SearchKnowledge(c.Context(), orgID(c), project, q, qvec, limit)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	// `results` kept for backward compatibility (commits only).
	return c.JSON(fiber.Map{"results": commits, "commits": commits, "knowledge": knowledge})
}

func (s *Server) addKnowledge(c fiber.Ctx) error {
	var k store.Knowledge
	if err := c.Bind().Body(&k); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if k.Project == "" || k.Title == "" || k.Content == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project, title and content are required"})
	}
	if ok, resp := s.teamWriteGate(c, k.Project); !ok {
		return resp
	}
	id, err := s.store.AddKnowledge(c.Context(), orgID(c), k)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	go s.embedKnowledge(id, k.Title+" "+k.Content)
	go s.bumpStats(orgID(c), k.Project, keyID(c), "knowledge", false)
	if matches := s.scanForLeaks(c.Context(), orgID(c), k.Title, k.Content); len(matches) > 0 {
		go s.recordLeakAlerts(orgID(c), k.Project, "knowledge", id, matches)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": id, "title": k.Title})
}

func (s *Server) recentChanges(c fiber.Ctx) error {
	project := c.Query("project")
	if project == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project is required"})
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	out, err := s.store.RecentChanges(c.Context(), orgID(c), project, c.Query("branch"), c.Query("path"), limit)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"results": out})
}

func (s *Server) projectContext(c fiber.Ctx) error {
	project := c.Query("project")
	if project == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project is required"})
	}
	limit, _ := strconv.Atoi(c.Query("recent_limit"))
	out, err := s.store.Context(c.Context(), orgID(c), project, limit)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(out)
}

func (s *Server) projectDigest(c fiber.Ctx) error {
	project := c.Query("project")
	if project == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project is required"})
	}
	out, err := s.store.Digest(c.Context(), orgID(c), project)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(out)
}

func (s *Server) patterns(c fiber.Ctx) error {
	project := c.Query("project")
	if project == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project is required"})
	}
	out, err := s.store.Patterns(c.Context(), orgID(c), project)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"patterns": out})
}

func (s *Server) checkFeature(c fiber.Ctx) error {
	project := c.Query("project")
	q := c.Query("q")
	if project == "" || q == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project and q are required"})
	}
	out, err := s.store.CheckFeature(c.Context(), orgID(c), project, q)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(out)
}

func (s *Server) upsertFeature(c fiber.Ctx) error {
	var f store.Feature
	if err := c.Bind().Body(&f); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if f.Project == "" || f.Name == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project and name are required"})
	}
	if ok, resp := s.teamWriteGate(c, f.Project); !ok {
		return resp
	}
	id, err := s.store.UpsertFeature(c.Context(), orgID(c), f)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	go s.bumpStats(orgID(c), f.Project, keyID(c), "features", false)
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": id, "name": f.Name})
}

func (s *Server) addDecision(c fiber.Ctx) error {
	var d store.Decision
	if err := c.Bind().Body(&d); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if d.Project == "" || d.Title == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project and title are required"})
	}
	if ok, resp := s.teamWriteGate(c, d.Project); !ok {
		return resp
	}
	id, err := s.store.AddDecision(c.Context(), orgID(c), d)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	go s.bumpStats(orgID(c), d.Project, keyID(c), "decisions", false)
	if matches := s.scanForLeaks(c.Context(), orgID(c), d.Context, d.Decision, d.Consequences); len(matches) > 0 {
		go s.recordLeakAlerts(orgID(c), d.Project, "decision", id, matches)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": id, "title": d.Title})
}

// bumpStats increments today's dashboard counters. Runs in its own goroutine
// with a fresh context, after the response is already sent — a failure here
// must never affect the write it's counting.
func (s *Server) bumpStats(orgID, project, keyID, kind string, breaking bool) {
	if err := s.store.IncrementStats(context.Background(), orgID, project, keyID, kind, breaking); err != nil {
		log.Printf("bump stats (%s/%s): %v", project, kind, err)
	}
}

// scanForLeaks runs the org's enabled leak rules against the given text
// fields. It's plain regex matching — cheap enough to run inline on the
// request path so the caller (register_change's response, in particular)
// can warn the agent immediately, unlike stats/embeddings which are
// deferred to goroutines.
func (s *Server) scanForLeaks(ctx context.Context, orgID string, texts ...string) []leaks.Match {
	rules, err := s.store.ListLeakRules(ctx, orgID)
	if err != nil {
		log.Printf("list leak rules: %v", err)
		return nil
	}
	var compiled []leaks.CompiledRule
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		cr, err := leaks.Compile(r.ID, r.Name, r.Pattern, r.Severity)
		if err != nil {
			// A bad custom regex shouldn't break every write in the org — skip it.
			continue
		}
		compiled = append(compiled, cr)
	}
	if len(compiled) == 0 {
		return nil
	}
	return leaks.Scan(strings.Join(texts, "\n"), compiled)
}

// recordLeakAlerts persists scan matches and publishes one alert event per
// match. Runs off the request's hot path (own goroutine, fresh context) —
// the agent-facing warning was already computed synchronously in scanForLeaks.
func (s *Server) recordLeakAlerts(orgID, project, source, sourceID string, matches []leaks.Match) {
	ctx := context.Background()
	for _, m := range matches {
		alert, err := s.store.CreateLeakAlert(ctx, orgID, project, m.RuleID, m.RuleName, m.Severity, source, sourceID, m.Excerpt)
		if err != nil {
			log.Printf("record leak alert (%s/%s): %v", project, m.RuleName, err)
			continue
		}
		if err := s.pub.PublishAlert(ctx, events.LeakAlertEvent{
			OrgID: orgID, Project: project, ID: alert.ID, RuleName: m.RuleName,
			Severity: m.Severity, Source: source, Excerpt: m.Excerpt,
		}); err != nil {
			log.Printf("publish alert: %v", err)
		}
	}
}

// embedCommit / embedKnowledge run in their own goroutine after a write. They
// use a fresh context (the request is already done) and are best-effort: if the
// embedder is disabled or Ollama is down, the row keeps its NULL embedding and
// search relies on FTS.
func (s *Server) embedCommit(id, text string) {
	vec := s.embedLiteral(context.Background(), text)
	if vec == "" {
		return
	}
	if err := s.store.UpdateCommitEmbedding(context.Background(), id, vec); err != nil {
		log.Printf("embed commit %s: %v", id, err)
	}
}

func (s *Server) embedKnowledge(id, text string) {
	vec := s.embedLiteral(context.Background(), text)
	if vec == "" {
		return
	}
	if err := s.store.UpdateKnowledgeEmbedding(context.Background(), id, vec); err != nil {
		log.Printf("embed knowledge %s: %v", id, err)
	}
}
