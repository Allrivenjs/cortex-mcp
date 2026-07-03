package license

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/allrivenjs/cortex/core/internal/store"
)

const (
	StatusActive = "active"
	StatusGrace  = "grace"
	StatusLocked = "locked"
)

// DefaultPublicKeyB64 is baked into the binary at build time
// (-ldflags "-X .../internal/license.DefaultPublicKeyB64=...") for vendor
// distributions. CORTEX_LICENSE_PUBKEY always overrides it, which is what
// self-hosters running their own fork with their own keypair would use.
var DefaultPublicKeyB64 string

// hardLockReasons are reasons that only clear when a brand-new license is
// applied — the hourly heartbeat tick must not touch them (an expired or
// forged license doesn't become valid again just because the vendor's
// revocation endpoint happens to say "ok").
var hardLockReasons = map[string]bool{
	"invalid signature": true,
	"license expired":   true,
}

// State is the licensing snapshot exposed to the admin API / dashboard.
type State struct {
	Enabled    bool       `json:"enabled"` // false = free mode, no CORTEX_LICENSE configured
	Status     string     `json:"status"`
	Reason     string     `json:"reason,omitempty"`
	InstanceID string     `json:"instance_id,omitempty"`
	Org        string     `json:"org,omitempty"`
	Plan       string     `json:"plan,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

// Manager owns the instance's licensing state: it validates the configured
// license at boot, persists state so a restart doesn't reset the grace-period
// clock, and (if a heartbeat URL is configured) polls the vendor's
// revocation endpoint hourly — this poll is the actual remote kill-switch.
type Manager struct {
	st           *store.Store
	pubKeyB64    string
	heartbeatURL string

	mu    sync.RWMutex
	state State
}

// NewManager builds a Manager. pubKeyB64 is the Ed25519 public key used to
// verify licenses (CORTEX_LICENSE_PUBKEY, or a build-time default). An empty
// heartbeatURL disables the remote-revocation check — the instance still
// locks on expiry, just not on vendor-initiated revocation.
func NewManager(st *store.Store, pubKeyB64, heartbeatURL string) *Manager {
	return &Manager{st: st, pubKeyB64: pubKeyB64, heartbeatURL: heartbeatURL}
}

// Start loads the license from licensePath (CORTEX_LICENSE). An empty path
// leaves the instance in free mode — Enabled=false, IsLocked always false —
// which is the correct behavior for a self-hosted, unlicensed deployment.
// Otherwise it verifies+persists the license, then launches the hourly
// heartbeat loop (returns immediately; the loop runs until ctx is done).
func (m *Manager) Start(ctx context.Context, licensePath string) error {
	if licensePath == "" {
		m.mu.Lock()
		m.state = State{Enabled: false, Status: StatusActive}
		m.mu.Unlock()
		return nil
	}

	raw, err := os.ReadFile(licensePath)
	if err != nil {
		return fmt.Errorf("read CORTEX_LICENSE file: %w", err)
	}
	if err := m.applyLocked(ctx, raw); err != nil {
		return fmt.Errorf("load CORTEX_LICENSE: %w", err)
	}
	// A bad/expired license still starts the instance — locked, with the
	// reason visible on the dashboard, rather than refusing to start at all.
	if st := m.State(); st.Status == StatusLocked {
		log.Printf("license: instance starting LOCKED (%s)", st.Reason)
	} else {
		log.Printf("license: valid, org %q, plan %q, expires %s", st.Org, st.Plan, st.ExpiresAt.Format(time.RFC3339))
	}

	go m.heartbeatLoop(ctx)
	return nil
}

// State returns the current snapshot (safe for concurrent use).
func (m *Manager) State() State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

// IsLocked reports whether writes/reads should be blocked right now.
func (m *Manager) IsLocked() (bool, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state.Enabled && m.state.Status == StatusLocked, m.state.Reason
}

// Apply validates and installs a new license (from the admin API's
// POST /admin/api/license), persists it, and unlocks the instance if it
// verifies and isn't expired. This is how an admin clears ANY lock reason —
// including the hard ones the heartbeat loop can't touch — without a restart.
func (m *Manager) Apply(ctx context.Context, raw json.RawMessage) error {
	return m.applyLocked(ctx, raw)
}

// applyLocked verifies+persists a raw License File JSON and updates in-memory
// state. Enabled becomes true the moment ANY license (even an invalid or
// expired one) has been supplied — that's what turns the gate on at all.
// The returned error is only for infrastructure failures (bad JSON, DB
// write failure) — a syntactically valid but expired/forged license is not
// an error, it's a successful apply that RESULTS in a locked State; callers
// should inspect State() to see that outcome.
func (m *Manager) applyLocked(ctx context.Context, raw []byte) error {
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("parse license: %w", err)
	}

	status, reason := StatusActive, ""
	verifyErr := Verify(m.pubKeyB64, f)
	switch {
	case verifyErr != nil:
		status, reason = StatusLocked, "invalid signature"
	case time.Now().After(f.Payload.ExpiresAt):
		status, reason = StatusLocked, "license expired"
	}

	if err := m.st.SetLicenseState(ctx, string(raw), status, reason); err != nil {
		return fmt.Errorf("persist license: %w", err)
	}

	expiresAt := f.Payload.ExpiresAt
	m.mu.Lock()
	m.state = State{
		Enabled: true, Status: status, Reason: reason,
		InstanceID: f.Payload.InstanceID, Org: f.Payload.Org, Plan: f.Payload.Plan,
		ExpiresAt: &expiresAt,
	}
	m.mu.Unlock()
	return nil
}

// heartbeatLoop re-validates expiry and (if configured) polls the vendor's
// revocation endpoint every hour. This is the actual remote kill-switch: a
// "revoked" response locks the instance on the vendor's say-so, no local
// action required.
func (m *Manager) heartbeatLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.checkOnce(ctx)
		}
	}
}

// checkOnce runs one heartbeat tick. Exported at package level (not just via
// the ticker) so tests/ops tooling can force an immediate check.
func (m *Manager) checkOnce(ctx context.Context) {
	st := m.State()
	if !st.Enabled || hardLockReasons[st.Reason] {
		return // free mode, or a lock only a fresh Apply can clear
	}
	if st.ExpiresAt != nil && time.Now().After(*st.ExpiresAt) {
		m.lockFromHeartbeat(ctx, "license expired", false)
		return
	}
	if m.heartbeatURL == "" {
		return // expiry-only licensing, no remote kill-switch configured
	}

	revoked, err := m.pollVendor(ctx, st.InstanceID)
	if err != nil {
		log.Printf("license heartbeat: %v", err)
		elapsed := time.Since(m.lastGoodCheck(ctx))
		if elapsed > 72*time.Hour {
			m.lockFromHeartbeat(ctx, "no heartbeat response for 72h", false)
		} else {
			m.setStatus(ctx, StatusGrace, "heartbeat unreachable", false)
		}
		return
	}
	if revoked {
		m.lockFromHeartbeat(ctx, "revoked by vendor", true)
		return
	}
	m.setStatus(ctx, StatusActive, "", true)
}

func (m *Manager) lastGoodCheck(ctx context.Context) time.Time {
	row, found, err := m.st.GetLicenseState(ctx)
	if err != nil || !found {
		return time.Now() // unknown: don't fail-open into an immediate lock
	}
	return row.LastCheck
}

func (m *Manager) lockFromHeartbeat(ctx context.Context, reason string, touchTime bool) {
	m.setStatus(ctx, StatusLocked, reason, touchTime)
}

func (m *Manager) setStatus(ctx context.Context, status, reason string, touchTime bool) {
	if err := m.st.TouchLicenseCheck(ctx, status, reason, touchTime); err != nil {
		log.Printf("license: persist status: %v", err)
	}
	m.mu.Lock()
	m.state.Status = status
	m.state.Reason = reason
	m.mu.Unlock()
}

// pollVendor calls the vendor's revocation endpoint. Response contract:
// {"status": "ok"} or {"status": "revoked"}.
func (m *Manager) pollVendor(ctx context.Context, instanceID string) (revoked bool, err error) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	url := m.heartbeatURL + "/v1/status/" + instanceID
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return false, err
	}
	if res.StatusCode != http.StatusOK {
		return false, fmt.Errorf("vendor status endpoint returned %d", res.StatusCode)
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return false, fmt.Errorf("parse vendor response: %w", err)
	}
	return payload.Status == "revoked", nil
}
