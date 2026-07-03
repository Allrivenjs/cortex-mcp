package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

// User roles, human side (distinct from api_keys roles).
const (
	UserOwner  = "owner"
	UserAdmin  = "admin"
	UserMember = "member"
)

var userRoleRank = map[string]int{UserMember: 1, UserAdmin: 2, UserOwner: 3}

func ValidUserRole(r string) bool { _, ok := userRoleRank[r]; return ok }

// User is a dashboard login identity, scoped to one org. IsSuperadmin is
// orthogonal to Role (which only ranks within Org) — see migration 0010.
type User struct {
	ID           string    `json:"id"`
	OrgID        string    `json:"org_id"`
	Org          string    `json:"org,omitempty"`
	Email        string    `json:"email"`
	Name         string    `json:"name"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
	Disabled     bool      `json:"disabled"`
	IsSuperadmin bool      `json:"is_superadmin"`
}

// Session is the resolved identity behind a dashboard cookie.
type Session struct {
	UserID       string
	OrgID        string
	Role         string
	Email        string
	IsSuperadmin bool
}

// Team groups users within an org and can be granted write access to projects.
type Team struct {
	ID        string    `json:"id"`
	OrgID     string    `json:"org_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

const sessionTTL = 30 * 24 * time.Hour

// CreateUser creates a login for an org. Returns ErrNotFound if the org
// doesn't exist.
func (s *Store) CreateUser(ctx context.Context, orgName, email, password, name, role string) (User, error) {
	var u User
	if !ValidUserRole(role) {
		return u, fmt.Errorf("invalid role %q", role)
	}
	orgID, err := s.orgIDByName(ctx, orgName)
	if err != nil {
		return u, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return u, err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (org_id, email, name, password_hash, role)
		VALUES ($1,$2,$3,$4,$5)
		RETURNING id, org_id, email, COALESCE(name,''), role, created_at`,
		orgID, email, name, string(hash), role,
	).Scan(&u.ID, &u.OrgID, &u.Email, &u.Name, &u.Role, &u.CreatedAt)
	u.Org = orgName
	return u, err
}

// CreateOrgWithOwner creates a brand-new org and its first (owner) user in
// one call — the "onboard a new company" flow a platform superadmin drives
// from the dashboard. CreateOrg already seeds the builtin leak-detection
// rules, so the new org is fully set up from this single call.
func (s *Store) CreateOrgWithOwner(ctx context.Context, orgName, ownerEmail, ownerPassword, ownerName string) (Org, User, error) {
	org, err := s.CreateOrg(ctx, orgName)
	if err != nil {
		return org, User{}, err
	}
	u, err := s.CreateUser(ctx, orgName, ownerEmail, ownerPassword, ownerName, UserOwner)
	return org, u, err
}

// ListUsers lists users in an org.
func (s *Store) ListUsers(ctx context.Context, orgName string) ([]User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.org_id, o.name, u.email, COALESCE(u.name,''), u.role,
		       u.created_at, (u.disabled_at IS NOT NULL), u.is_superadmin
		FROM users u JOIN orgs o ON o.id = u.org_id
		WHERE o.name = $1
		ORDER BY u.created_at DESC`, orgName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.OrgID, &u.Org, &u.Email, &u.Name, &u.Role, &u.CreatedAt, &u.Disabled, &u.IsSuperadmin); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// hashSessionToken mirrors hashToken but is kept distinct so the two token
// spaces (agent bearer tokens and dashboard session cookies) can never collide.
func hashSessionToken(plain string) string {
	sum := sha256.Sum256([]byte("session:" + plain))
	return hex.EncodeToString(sum[:])
}

func newSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Login verifies email/password and returns a fresh session cookie value.
// Constant-time-ish: bcrypt comparison always runs, even on user-not-found,
// using a fixed dummy hash, to avoid timing leaks about email existence.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcrypt.DefaultCost)

func (s *Store) Login(ctx context.Context, email, password string) (string, User, error) {
	var u User
	var hash string
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.org_id, o.name, u.email, COALESCE(u.name,''), u.role, u.password_hash, u.created_at,
		       (u.disabled_at IS NOT NULL), u.is_superadmin
		FROM users u JOIN orgs o ON o.id = u.org_id
		WHERE u.email = $1`, email,
	).Scan(&u.ID, &u.OrgID, &u.Org, &u.Email, &u.Name, &u.Role, &hash, &u.CreatedAt, &u.Disabled, &u.IsSuperadmin)

	if errors.Is(err, pgx.ErrNoRows) {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return "", u, ErrNotFound
	}
	if err != nil {
		return "", u, err
	}
	if u.Disabled {
		return "", u, fmt.Errorf("account disabled")
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", u, ErrNotFound
	}

	plain, err := newSessionToken()
	if err != nil {
		return "", u, err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO sessions (user_id, token_hash, expires_at)
		VALUES ($1, $2, $3)`, u.ID, hashSessionToken(plain), time.Now().Add(sessionTTL))
	return plain, u, err
}

// ValidateSession resolves a session cookie to a Session. ErrNotFound covers
// unknown/expired.
func (s *Store) ValidateSession(ctx context.Context, plain string) (Session, error) {
	var sess Session
	err := s.pool.QueryRow(ctx, `
		SELECT u.id, u.org_id, u.role, u.email, u.is_superadmin
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now() AND u.disabled_at IS NULL`,
		hashSessionToken(plain),
	).Scan(&sess.UserID, &sess.OrgID, &sess.Role, &sess.Email, &sess.IsSuperadmin)
	if errors.Is(err, pgx.ErrNoRows) {
		return sess, ErrNotFound
	}
	return sess, err
}

// Logout deletes a session by cookie value.
func (s *Store) Logout(ctx context.Context, plain string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hashSessionToken(plain))
	return err
}

// --- teams ------------------------------------------------------------

func (s *Store) CreateTeam(ctx context.Context, orgName, teamName string) (Team, error) {
	var t Team
	orgID, err := s.orgIDByName(ctx, orgName)
	if err != nil {
		return t, err
	}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO teams (org_id, name) VALUES ($1,$2)
		ON CONFLICT (org_id, name) DO UPDATE SET name = EXCLUDED.name
		RETURNING id, org_id, name, created_at`, orgID, teamName,
	).Scan(&t.ID, &t.OrgID, &t.Name, &t.CreatedAt)
	return t, err
}

func (s *Store) ListTeams(ctx context.Context, orgName string) ([]Team, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.org_id, t.name, t.created_at
		FROM teams t JOIN orgs o ON o.id = t.org_id
		WHERE o.name = $1 ORDER BY t.created_at DESC`, orgName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Team{}
	for rows.Next() {
		var t Team
		if err := rows.Scan(&t.ID, &t.OrgID, &t.Name, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) teamIDByName(ctx context.Context, orgName, teamName string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		SELECT t.id FROM teams t JOIN orgs o ON o.id = t.org_id
		WHERE o.name = $1 AND t.name = $2`, orgName, teamName).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("team %q in org %q: %w", teamName, orgName, ErrNotFound)
	}
	return id, err
}

// AddTeamMember adds a user (by email) to a team.
func (s *Store) AddTeamMember(ctx context.Context, orgName, teamName, email, role string) error {
	teamID, err := s.teamIDByName(ctx, orgName, teamName)
	if err != nil {
		return err
	}
	var userID string
	err = s.pool.QueryRow(ctx, `
		SELECT u.id FROM users u JOIN orgs o ON o.id = u.org_id
		WHERE o.name = $1 AND u.email = $2`, orgName, email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("user %q in org %q: %w", email, orgName, ErrNotFound)
	}
	if err != nil {
		return err
	}
	if role == "" {
		role = "member"
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO team_members (team_id, user_id, role) VALUES ($1,$2,$3)
		ON CONFLICT (team_id, user_id) DO UPDATE SET role = EXCLUDED.role`, teamID, userID, role)
	return err
}

// TeamMember is a user within a team listing.
type TeamMember struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	Role  string `json:"role"`
}

func (s *Store) ListTeamMembers(ctx context.Context, orgName, teamName string) ([]TeamMember, error) {
	teamID, err := s.teamIDByName(ctx, orgName, teamName)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.email, COALESCE(u.name,''), tm.role
		FROM team_members tm JOIN users u ON u.id = tm.user_id
		WHERE tm.team_id = $1 ORDER BY u.email`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamMember{}
	for rows.Next() {
		var m TeamMember
		if err := rows.Scan(&m.Email, &m.Name, &m.Role); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// --- project grants -----------------------------------------------------

// GrantProject grants a team write access to a project (both within the org).
func (s *Store) GrantProject(ctx context.Context, orgName, teamName, projectName string) error {
	teamID, err := s.teamIDByName(ctx, orgName, teamName)
	if err != nil {
		return err
	}
	orgID, err := s.orgIDByName(ctx, orgName)
	if err != nil {
		return err
	}
	projectID, err := s.ensureProjectID(ctx, orgID, projectName)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO project_grants (project_id, team_id, access) VALUES ($1,$2,'write')
		ON CONFLICT (project_id, team_id) DO NOTHING`, projectID, teamID)
	return err
}

func (s *Store) RevokeGrant(ctx context.Context, orgName, teamName, projectName string) error {
	teamID, err := s.teamIDByName(ctx, orgName, teamName)
	if err != nil {
		return err
	}
	orgID, err := s.orgIDByName(ctx, orgName)
	if err != nil {
		return err
	}
	projectID, found, err := s.lookupProjectID(ctx, orgID, projectName)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("project %q: %w", projectName, ErrNotFound)
	}
	_, err = s.pool.Exec(ctx, `DELETE FROM project_grants WHERE project_id=$1 AND team_id=$2`, projectID, teamID)
	return err
}

// TeamCanWrite reports whether teamID has a write grant on the named project
// within orgID. Used by the write-path auth check for team-scoped tokens.
func (s *Store) TeamCanWrite(ctx context.Context, orgID, teamID, projectName string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM project_grants g
			JOIN projects p ON p.id = g.project_id
			WHERE g.team_id = $1 AND p.org_id = $2 AND p.name = $3
		)`, teamID, orgID, projectName).Scan(&exists)
	return exists, err
}

// ListTeamGrants lists the project names a team currently has write access to.
func (s *Store) ListTeamGrants(ctx context.Context, orgName, teamName string) ([]string, error) {
	teamID, err := s.teamIDByName(ctx, orgName, teamName)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.name FROM project_grants g JOIN projects p ON p.id = g.project_id
		WHERE g.team_id = $1 ORDER BY p.name`, teamID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// DisableUser marks a user account disabled: it can no longer log in and every
// existing session for it is revoked immediately.
func (s *Store) DisableUser(ctx context.Context, userID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE users SET disabled_at = now() WHERE id = $1`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetSuperadmin promotes/demotes a user's platform-superadmin flag, by email
// (global, not org-scoped — emails are unique across the whole instance).
// CLI-only by design: never exposed over HTTP, so it can't be granted via a
// compromised session or an admin-API bug (see migration 0010).
func (s *Store) SetSuperadmin(ctx context.Context, email string, val bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE users SET is_superadmin = $2 WHERE email = $1`, email, val)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("user %q: %w", email, ErrNotFound)
	}
	return nil
}

// PlatformOrgSummary is one row of the superadmin's cross-org overview.
type PlatformOrgSummary struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Users     int       `json:"users"`
	Projects  int       `json:"projects"`
}

// ListOrgsWithStats lists every org on the instance with basic counts — the
// platform superadmin's dashboard view. Unlike every other list method in
// this file, this one is deliberately NOT org-scoped: it's the one place in
// the app that looks across tenants, gated entirely by the caller checking
// Session.IsSuperadmin before calling it.
func (s *Store) ListOrgsWithStats(ctx context.Context) ([]PlatformOrgSummary, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT o.name, o.created_at,
		       (SELECT count(*) FROM users u WHERE u.org_id = o.id),
		       (SELECT count(*) FROM projects p WHERE p.org_id = o.id)
		FROM orgs o ORDER BY o.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlatformOrgSummary{}
	for rows.Next() {
		var o PlatformOrgSummary
		if err := rows.Scan(&o.Name, &o.CreatedAt, &o.Users, &o.Projects); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// UserIDByEmail resolves an email to a user id within an org (dashboard admin
// convenience — CLI/HTTP identify users by email, not raw UUID).
func (s *Store) UserIDByEmail(ctx context.Context, orgName, email string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		SELECT u.id FROM users u JOIN orgs o ON o.id = u.org_id
		WHERE o.name = $1 AND u.email = $2`, orgName, email).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}
