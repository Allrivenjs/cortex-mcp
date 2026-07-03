package license

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/allrivenjs/cortex/core/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("CORTEX_TEST_DSN")
	if dsn == "" {
		t.Skip("CORTEX_TEST_DSN not set")
	}
	st, err := store.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(st.Close)
	return st
}

func signedFile(t *testing.T, priv string, expiresIn time.Duration) []byte {
	t.Helper()
	f, err := Sign(priv, Payload{
		InstanceID: "test-instance", Org: "acme", Plan: "pro",
		ExpiresAt: time.Now().Add(expiresIn),
	})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	body, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return body
}

func TestManagerApplyValidLicense(t *testing.T) {
	st := testStore(t)
	pub, priv, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	m := NewManager(st, pub, "")
	if err := m.Apply(context.Background(), signedFile(t, priv, 24*time.Hour)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	locked, reason := m.IsLocked()
	if locked {
		t.Fatalf("expected unlocked, got locked (%s)", reason)
	}
	if s := m.State(); s.Status != StatusActive || !s.Enabled {
		t.Fatalf("expected active+enabled, got %+v", s)
	}
}

func TestManagerApplyExpiredLicenseLocks(t *testing.T) {
	st := testStore(t)
	pub, priv, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	m := NewManager(st, pub, "")
	if err := m.Apply(context.Background(), signedFile(t, priv, -time.Hour)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	locked, reason := m.IsLocked()
	if !locked || reason != "license expired" {
		t.Fatalf("expected locked/license expired, got locked=%v reason=%q", locked, reason)
	}

	// A hard lock (expiry) must not be cleared by a heartbeat tick, even one
	// that would otherwise report "ok" — only a fresh Apply can clear it.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()
	m.heartbeatURL = srv.URL
	m.checkOnce(context.Background())
	locked, reason = m.IsLocked()
	if !locked || reason != "license expired" {
		t.Fatalf("expected still locked/license expired after heartbeat, got locked=%v reason=%q", locked, reason)
	}
}

func TestManagerApplyWrongSignatureLocks(t *testing.T) {
	st := testStore(t)
	pubA, _, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	_, privB, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	m := NewManager(st, pubA, "")
	// Signed with the WRONG private key — verifying against pubA must fail.
	if err := m.Apply(context.Background(), signedFile(t, privB, 24*time.Hour)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	locked, reason := m.IsLocked()
	if !locked || reason != "invalid signature" {
		t.Fatalf("expected locked/invalid signature, got locked=%v reason=%q", locked, reason)
	}
}

func TestManagerHeartbeatRevocation(t *testing.T) {
	st := testStore(t)
	pub, priv, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	revoked := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if revoked {
			_, _ = w.Write([]byte(`{"status":"revoked"}`))
		} else {
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		}
	}))
	defer srv.Close()

	m := NewManager(st, pub, srv.URL)
	if err := m.Apply(context.Background(), signedFile(t, priv, 24*time.Hour)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if locked, _ := m.IsLocked(); locked {
		t.Fatalf("expected unlocked before revocation")
	}

	revoked = true
	m.checkOnce(context.Background())
	locked, reason := m.IsLocked()
	if !locked || reason != "revoked by vendor" {
		t.Fatalf("expected locked/revoked by vendor after heartbeat, got locked=%v reason=%q", locked, reason)
	}

	// Applying a fresh valid license clears even a heartbeat-driven lock.
	if err := m.Apply(context.Background(), signedFile(t, priv, 24*time.Hour)); err != nil {
		t.Fatalf("Apply (unlock): %v", err)
	}
	if locked, reason := m.IsLocked(); locked {
		t.Fatalf("expected unlocked after re-apply, got locked (%s)", reason)
	}
}

func TestManagerHeartbeatUnreachableGoesToGrace(t *testing.T) {
	st := testStore(t)
	pub, priv, err := GenerateKeypair()
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	// A server that always fails — simulates network unreachability.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	m := NewManager(st, pub, srv.URL)
	if err := m.Apply(context.Background(), signedFile(t, priv, 24*time.Hour)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	// last_check was just set to now by Apply, so elapsed << 72h: grace, not locked.
	m.checkOnce(context.Background())
	if locked, reason := m.IsLocked(); locked {
		t.Fatalf("expected grace (not locked) shortly after a good check, got locked (%s)", reason)
	}
	if s := m.State(); s.Status != StatusGrace {
		t.Fatalf("expected status=grace, got %q", s.Status)
	}
}
