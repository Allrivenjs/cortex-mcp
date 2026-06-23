package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// Integration test against a real Postgres. Gated on CORTEX_TEST_DSN so plain
// `go test ./...` stays hermetic. Run with:
//
//	CORTEX_TEST_DSN="postgres://cortex:cortex@localhost:5433/cortex?sslmode=disable" go test ./internal/store -run TestStore -v
func newTestStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	dsn := os.Getenv("CORTEX_TEST_DSN")
	if dsn == "" {
		t.Skip("CORTEX_TEST_DSN not set; skipping integration test")
	}
	ctx := context.Background()
	st, err := New(ctx, dsn)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(st.Close)
	return st, ctx
}

func TestStoreRoundTrip(t *testing.T) {
	st, ctx := newTestStore(t)
	org, err := st.CreateOrg(ctx, fmt.Sprintf("org-%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatalf("CreateOrg: %v", err)
	}
	orgID := org.ID
	project := fmt.Sprintf("test-%d", time.Now().UnixNano())

	// register a change
	id, err := st.RegisterChange(ctx, orgID, Commit{
		Project: project, Repo: project, SHA: "deadbeef", Branch: "main",
		What:     "Add pessimistic locking to checkout",
		Why:      "Prevent overselling when stock hits zero mid-checkout",
		Risks:    "Lock contention under high concurrency",
		Patterns: []string{"pessimistic-locking"},
		Status:   "done",
	})
	if err != nil || id == "" {
		t.Fatalf("RegisterChange: id=%q err=%v", id, err)
	}

	// idempotent upsert: same sha returns same id
	id2, err := st.RegisterChange(ctx, orgID, Commit{
		Project: project, Repo: project, SHA: "deadbeef", Branch: "main",
		What: "Add pessimistic locking to checkout (refined)", Status: "needs_review",
	})
	if err != nil {
		t.Fatalf("RegisterChange upsert: %v", err)
	}
	if id2 != id {
		t.Fatalf("upsert created a new row: %q != %q", id2, id)
	}

	// commit FTS
	hits, err := st.Search(ctx, orgID, project, "overselling checkout", "", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(hits) == 0 {
		t.Fatalf("expected commit search hit, got none")
	}

	// knowledge
	if _, err := st.AddKnowledge(ctx, orgID, Knowledge{
		Project: project, Title: "Stripe webhook retries",
		Content: "Stripe retries webhooks for up to 3 days; make handlers idempotent.",
		Tags:    []string{"payments", "webhooks"},
	}); err != nil {
		t.Fatalf("AddKnowledge: %v", err)
	}
	kh, err := st.SearchKnowledge(ctx, orgID, project, "idempotent webhook", "", 10)
	if err != nil {
		t.Fatalf("SearchKnowledge: %v", err)
	}
	if len(kh) == 0 {
		t.Fatalf("expected knowledge hit, got none")
	}

	// feature + decision + patterns + context
	if _, err := st.UpsertFeature(ctx, orgID, Feature{
		Project: project, Name: "checkout", Status: "active",
		RelatedPatterns: []string{"transactional-service"},
	}); err != nil {
		t.Fatalf("UpsertFeature: %v", err)
	}
	if _, err := st.AddDecision(ctx, orgID, Decision{
		Project: project, Title: "Pessimistic over optimistic locking", Status: "accepted",
	}); err != nil {
		t.Fatalf("AddDecision: %v", err)
	}

	pats, err := st.Patterns(ctx, orgID, project)
	if err != nil {
		t.Fatalf("Patterns: %v", err)
	}
	if !contains(pats, "pessimistic-locking") || !contains(pats, "transactional-service") {
		t.Fatalf("patterns missing union of commit+feature: %v", pats)
	}

	check, err := st.CheckFeature(ctx, orgID, project, "checkout payment")
	if err != nil {
		t.Fatalf("CheckFeature: %v", err)
	}
	if len(check.Features) == 0 {
		t.Fatalf("CheckFeature found no feature for 'checkout'")
	}

	cx, err := st.Context(ctx, orgID, project, 10)
	if err != nil {
		t.Fatalf("Context: %v", err)
	}
	if !cx.Exists || len(cx.Features) == 0 || len(cx.Decisions) == 0 || len(cx.RecentCommits) == 0 {
		t.Fatalf("Context incomplete: %+v", cx)
	}
}

// TestTenantIsolation is the security-critical test: org A must never see org
// B's data, even when both use the same project name and overlapping text.
func TestTenantIsolation(t *testing.T) {
	st, ctx := newTestStore(t)
	suffix := time.Now().UnixNano()
	orgA, err := st.CreateOrg(ctx, fmt.Sprintf("acme-%d", suffix))
	if err != nil {
		t.Fatalf("CreateOrg A: %v", err)
	}
	orgB, err := st.CreateOrg(ctx, fmt.Sprintf("globex-%d", suffix))
	if err != nil {
		t.Fatalf("CreateOrg B: %v", err)
	}

	// Same project name "backend" in both orgs, distinct content.
	if _, err := st.RegisterChange(ctx, orgA.ID, Commit{
		Project: "backend", Repo: "backend", SHA: "aaa111",
		What: "Acme secret rate limiter", Status: "done",
	}); err != nil {
		t.Fatalf("register A: %v", err)
	}
	if _, err := st.RegisterChange(ctx, orgB.ID, Commit{
		Project: "backend", Repo: "backend", SHA: "bbb222",
		What: "Globex secret rate limiter", Status: "done",
	}); err != nil {
		t.Fatalf("register B: %v", err)
	}

	// A searching "rate limiter" must get ONLY its own commit.
	hits, err := st.Search(ctx, orgA.ID, "backend", "rate limiter", "", 10)
	if err != nil {
		t.Fatalf("search A: %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("tenant leak: org A got %d hits, want 1: %+v", len(hits), hits)
	}
	for _, h := range hits {
		if h.SHA == "bbb222" {
			t.Fatalf("tenant LEAK: org A saw org B's commit %s", h.SHA)
		}
	}

	// Same project name resolves to different rows per org.
	cxA, err := st.Context(ctx, orgA.ID, "backend", 10)
	if err != nil {
		t.Fatalf("context A: %v", err)
	}
	if len(cxA.RecentCommits) != 1 || cxA.RecentCommits[0].SHA != "aaa111" {
		t.Fatalf("org A context leaked or wrong: %+v", cxA.RecentCommits)
	}
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}
