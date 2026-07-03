package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Roles, in increasing privilege. read < write < admin.
const (
	RoleRead  = "read"
	RoleWrite = "write"
	RoleAdmin = "admin"
)

var roleRank = map[string]int{RoleRead: 1, RoleWrite: 2, RoleAdmin: 3}

// ValidRole reports whether r is a known role.
func ValidRole(r string) bool { _, ok := roleRank[r]; return ok }

// RoleAtLeast reports whether have satisfies the want minimum.
func RoleAtLeast(have, want string) bool {
	return roleRank[have] >= roleRank[want] && roleRank[have] > 0
}

// hashToken returns the hex sha256 of a plaintext token — what we store and
// look up by. The plaintext is never persisted.
func hashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// Org is a tenant.
type Org struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// APIKey is a token record (never carries the plaintext).
type APIKey struct {
	ID         string     `json:"id"`
	Org        string     `json:"org"`
	Team       string     `json:"team,omitempty"`
	Label      string     `json:"label"`
	Role       string     `json:"role"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
}

// Principal is the identity resolved from a bearer token by the auth middleware.
// TeamID is empty for org-wide tokens; when set, writes are limited to
// projects the team has been granted (see Store.TeamCanWrite). KeyID
// identifies the specific api_key, used for the "active agents" stat.
type Principal struct {
	OrgID  string
	Role   string
	TeamID string
	KeyID  string
}

// ErrNotFound is returned by admin lookups when nothing matches.
var ErrNotFound = errors.New("not found")

// CreateOrg inserts an org by name (idempotent) and returns it. Also seeds
// the builtin leak-detection rules, so a brand-new org is protected from the
// first write onward, not just after someone visits the dashboard.
func (s *Store) CreateOrg(ctx context.Context, name string) (Org, error) {
	var o Org
	err := s.pool.QueryRow(ctx, `
		INSERT INTO orgs (name) VALUES ($1)
		ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
		RETURNING id, name, created_at`, name).Scan(&o.ID, &o.Name, &o.CreatedAt)
	if err != nil {
		return o, err
	}
	if err := s.EnsureBuiltinLeakRules(ctx, o.ID); err != nil {
		return o, err
	}
	return o, nil
}

// ListOrgs returns all orgs, newest first.
func (s *Store) ListOrgs(ctx context.Context) ([]Org, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, created_at FROM orgs ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Org{}
	for rows.Next() {
		var o Org
		if err := rows.Scan(&o.ID, &o.Name, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) orgIDByName(ctx context.Context, name string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `SELECT id FROM orgs WHERE name = $1`, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("org %q: %w", name, ErrNotFound)
	}
	return id, err
}

// OrgNameByID resolves an org id to its name (the admin HTTP API deals in
// session-scoped org ids; the identity store methods deal in names to match
// the CLI's ergonomics).
func (s *Store) OrgNameByID(ctx context.Context, id string) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `SELECT name FROM orgs WHERE id = $1`, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return name, err
}

// newToken generates a fresh plaintext token like "ctx_live_<43 url-safe chars>".
func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "ctx_live_" + base64.RawURLEncoding.EncodeToString(b), nil
}

// CreateToken mints a token for an org with a role, stores its hash, and returns
// the PLAINTEXT once. The plaintext cannot be recovered later. teamName may be
// empty for an org-wide token, or name a team to scope write access to that
// team's granted projects.
func (s *Store) CreateToken(ctx context.Context, orgName, teamName, role, label string) (string, error) {
	if !ValidRole(role) {
		return "", fmt.Errorf("invalid role %q (want read|write|admin)", role)
	}
	orgID, err := s.orgIDByName(ctx, orgName)
	if err != nil {
		return "", err
	}
	var teamID *string
	if teamName != "" {
		id, err := s.teamIDByName(ctx, orgName, teamName)
		if err != nil {
			return "", err
		}
		teamID = &id
	}
	plain, err := newToken()
	if err != nil {
		return "", err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO api_keys (org_id, team_id, token_hash, label, role)
		VALUES ($1, $2, $3, NULLIF($4,''), $5)`, orgID, teamID, hashToken(plain), label, role)
	if err != nil {
		return "", err
	}
	return plain, nil
}

// ListTokens lists token metadata (no plaintext), optionally filtered by org.
func (s *Store) ListTokens(ctx context.Context, orgName string) ([]APIKey, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT k.id, o.name, COALESCE(t.name,''), COALESCE(k.label,''), k.role,
		       k.created_at, k.last_used_at, k.revoked_at
		FROM api_keys k
		JOIN orgs o ON o.id = k.org_id
		LEFT JOIN teams t ON t.id = k.team_id
		WHERE ($1 = '' OR o.name = $1)
		ORDER BY k.created_at DESC`, orgName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIKey{}
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.Org, &k.Team, &k.Label, &k.Role,
			&k.CreatedAt, &k.LastUsedAt, &k.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// RevokeToken revokes the key whose id starts with idPrefix (a full UUID or a
// unique prefix). Errors if the prefix matches zero or multiple keys.
func (s *Store) RevokeToken(ctx context.Context, idPrefix string) error {
	idPrefix = strings.TrimSpace(idPrefix)
	if len(idPrefix) < 4 {
		return fmt.Errorf("id prefix too short (min 4 chars)")
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE api_keys SET revoked_at = now()
		WHERE revoked_at IS NULL AND id::text LIKE $1 || '%'`, idPrefix)
	if err != nil {
		return err
	}
	switch tag.RowsAffected() {
	case 0:
		return fmt.Errorf("no active token matches %q: %w", idPrefix, ErrNotFound)
	case 1:
		return nil
	default:
		return fmt.Errorf("ambiguous prefix %q matches %d tokens", idPrefix, tag.RowsAffected())
	}
}

// LookupToken resolves a plaintext bearer token to a Principal. Returns
// ErrNotFound for unknown or revoked tokens. Updates last_used_at best-effort.
func (s *Store) LookupToken(ctx context.Context, plain string) (Principal, error) {
	var p Principal
	var teamID *string
	err := s.pool.QueryRow(ctx, `
		SELECT id, org_id, role, team_id FROM api_keys
		WHERE token_hash = $1 AND revoked_at IS NULL`, hashToken(plain)).Scan(&p.KeyID, &p.OrgID, &p.Role, &teamID)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	if teamID != nil {
		p.TeamID = *teamID
	}
	// Best-effort touch; ignore errors.
	_, _ = s.pool.Exec(ctx, `UPDATE api_keys SET last_used_at = now() WHERE token_hash = $1`, hashToken(plain))
	return p, nil
}

// EnsureToken makes sure an org exists and that a specific plaintext token maps
// to it with the given role. Idempotent (keyed by token hash). Used both for the
// dev seed and the production admin bootstrap.
func (s *Store) EnsureToken(ctx context.Context, orgName, token, role, label string) error {
	if !ValidRole(role) {
		return fmt.Errorf("invalid role %q", role)
	}
	if _, err := s.CreateOrg(ctx, orgName); err != nil {
		return err
	}
	orgID, err := s.orgIDByName(ctx, orgName)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO api_keys (org_id, token_hash, label, role)
		VALUES ($1, $2, NULLIF($3,''), $4)
		ON CONFLICT (token_hash) DO NOTHING`, orgID, hashToken(token), label, role)
	return err
}

// SeedDev ensures a development org + a known plaintext token exist, so local
// dev/test flows keep working under DB-backed auth. Never use in production.
func (s *Store) SeedDev(ctx context.Context, orgName, token, role string) error {
	return s.EnsureToken(ctx, orgName, token, role, "dev-seed")
}
