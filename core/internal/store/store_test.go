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
	project := fmt.Sprintf("test-%d", time.Now().UnixNano())

	// register a change
	id, err := st.RegisterChange(ctx, Commit{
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
	id2, err := st.RegisterChange(ctx, Commit{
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
	hits, err := st.Search(ctx, project, "overselling checkout", "", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(hits) == 0 {
		t.Fatalf("expected commit search hit, got none")
	}

	// knowledge
	if _, err := st.AddKnowledge(ctx, Knowledge{
		Project: project, Title: "Stripe webhook retries",
		Content: "Stripe retries webhooks for up to 3 days; make handlers idempotent.",
		Tags:    []string{"payments", "webhooks"},
	}); err != nil {
		t.Fatalf("AddKnowledge: %v", err)
	}
	kh, err := st.SearchKnowledge(ctx, project, "idempotent webhook", "", 10)
	if err != nil {
		t.Fatalf("SearchKnowledge: %v", err)
	}
	if len(kh) == 0 {
		t.Fatalf("expected knowledge hit, got none")
	}

	// feature + decision + patterns + context
	if _, err := st.UpsertFeature(ctx, Feature{
		Project: project, Name: "checkout", Status: "active",
		RelatedPatterns: []string{"transactional-service"},
	}); err != nil {
		t.Fatalf("UpsertFeature: %v", err)
	}
	if _, err := st.AddDecision(ctx, Decision{
		Project: project, Title: "Pessimistic over optimistic locking", Status: "accepted",
	}); err != nil {
		t.Fatalf("AddDecision: %v", err)
	}

	pats, err := st.Patterns(ctx, project)
	if err != nil {
		t.Fatalf("Patterns: %v", err)
	}
	if !contains(pats, "pessimistic-locking") || !contains(pats, "transactional-service") {
		t.Fatalf("patterns missing union of commit+feature: %v", pats)
	}

	check, err := st.CheckFeature(ctx, project, "checkout payment")
	if err != nil {
		t.Fatalf("CheckFeature: %v", err)
	}
	if len(check.Features) == 0 {
		t.Fatalf("CheckFeature found no feature for 'checkout'")
	}

	cx, err := st.Context(ctx, project, 10)
	if err != nil {
		t.Fatalf("Context: %v", err)
	}
	if !cx.Exists || len(cx.Features) == 0 || len(cx.Decisions) == 0 || len(cx.RecentCommits) == 0 {
		t.Fatalf("Context incomplete: %+v", cx)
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
