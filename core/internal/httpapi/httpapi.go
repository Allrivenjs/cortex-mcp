// Package httpapi exposes the Cortex Core REST API over Fiber v3.
package httpapi

import (
	"context"
	"log"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/allrivenjs/cortex/core/internal/embed"
	"github.com/allrivenjs/cortex/core/internal/events"
	"github.com/allrivenjs/cortex/core/internal/store"
)

// Server holds dependencies for the HTTP handlers.
type Server struct {
	store    *store.Store
	token    string
	pub      events.Publisher
	embedder embed.Embedder
}

func New(st *store.Store, token string, pub events.Publisher, emb embed.Embedder) *Server {
	return &Server{store: st, token: token, pub: pub, embedder: emb}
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

	api := app.Group("/api/v1", s.bearer)
	api.Post("/commits", s.registerCommit)
	api.Get("/commits/recent", s.recentChanges)
	api.Get("/search", s.search)
	api.Post("/knowledge", s.addKnowledge)
	api.Get("/context", s.projectContext)
	api.Get("/patterns", s.patterns)
	api.Get("/features/check", s.checkFeature)
	api.Post("/features", s.upsertFeature)
	api.Post("/decisions", s.addDecision)
}

// bearer rejects requests without a matching Authorization: Bearer <token>.
func (s *Server) bearer(c fiber.Ctx) error {
	const prefix = "Bearer "
	auth := c.Get("Authorization")
	if len(auth) <= len(prefix) || auth[:len(prefix)] != prefix || auth[len(prefix):] != s.token {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
	}
	return c.Next()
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
	id, err := s.store.RegisterChange(c.Context(), cm)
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
		Project: cm.Project, ID: id, SHA: cm.SHA, Branch: cm.Branch,
		What: cm.What, Status: cm.Status,
	})

	// Generate the embedding off the write path; search still works via FTS
	// until it lands.
	text := strings.Join([]string{cm.What, cm.Why, cm.Decisions, cm.Risks}, " ")
	go s.embedCommit(id, text)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": id, "sha": cm.SHA, "status": cm.Status})
}

func (s *Server) search(c fiber.Ctx) error {
	project := c.Query("project")
	q := c.Query("q")
	if project == "" || q == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project and q are required"})
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	qvec := s.embedLiteral(c.Context(), q)
	commits, err := s.store.Search(c.Context(), project, q, qvec, limit)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	knowledge, err := s.store.SearchKnowledge(c.Context(), project, q, qvec, limit)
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
	id, err := s.store.AddKnowledge(c.Context(), k)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	go s.embedKnowledge(id, k.Title+" "+k.Content)
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": id, "title": k.Title})
}

func (s *Server) recentChanges(c fiber.Ctx) error {
	project := c.Query("project")
	if project == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project is required"})
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	out, err := s.store.RecentChanges(c.Context(), project, c.Query("branch"), c.Query("path"), limit)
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
	out, err := s.store.Context(c.Context(), project, limit)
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
	out, err := s.store.Patterns(c.Context(), project)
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
	out, err := s.store.CheckFeature(c.Context(), project, q)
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
	id, err := s.store.UpsertFeature(c.Context(), f)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": id, "name": f.Name})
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

func (s *Server) addDecision(c fiber.Ctx) error {
	var d store.Decision
	if err := c.Bind().Body(&d); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if d.Project == "" || d.Title == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project and title are required"})
	}
	id, err := s.store.AddDecision(c.Context(), d)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"id": id, "title": d.Title})
}
