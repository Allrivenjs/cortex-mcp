package store

import (
	"fmt"
	"testing"
	"time"
)

// TestTeamGrants proves the security-critical property of Fase A: a
// team-scoped token can write to a project ONLY once its team has been
// granted access, and org-wide tokens are unaffected by grants entirely.
func TestTeamGrants(t *testing.T) {
	st, ctx := newTestStore(t)
	suffix := time.Now().UnixNano()
	orgName := fmt.Sprintf("grants-org-%d", suffix)
	org, err := st.CreateOrg(ctx, orgName)
	if err != nil {
		t.Fatalf("CreateOrg: %v", err)
	}

	u, err := st.CreateUser(ctx, orgName, fmt.Sprintf("u%d@example.com", suffix), "s3cret-pass", "Dev One", UserMember)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	team, err := st.CreateTeam(ctx, orgName, "backend-team")
	if err != nil {
		t.Fatalf("CreateTeam: %v", err)
	}
	if err := st.AddTeamMember(ctx, orgName, "backend-team", u.Email, "lead"); err != nil {
		t.Fatalf("AddTeamMember: %v", err)
	}
	members, err := st.ListTeamMembers(ctx, orgName, "backend-team")
	if err != nil || len(members) != 1 || members[0].Email != u.Email {
		t.Fatalf("ListTeamMembers: %v members=%+v", err, members)
	}

	// Before any grant: team cannot write to "api".
	can, err := st.TeamCanWrite(ctx, org.ID, team.ID, "api")
	if err != nil {
		t.Fatalf("TeamCanWrite (pre-grant): %v", err)
	}
	if can {
		t.Fatalf("team should NOT be able to write before a grant exists")
	}

	// Register the project first (RegisterChange creates it), then grant.
	if _, err := st.RegisterChange(ctx, org.ID, Commit{
		Project: "api", Repo: "api", SHA: "seed1", What: "seed project", Status: "done",
	}); err != nil {
		t.Fatalf("seed RegisterChange: %v", err)
	}
	if err := st.GrantProject(ctx, orgName, "backend-team", "api"); err != nil {
		t.Fatalf("GrantProject: %v", err)
	}

	can, err = st.TeamCanWrite(ctx, org.ID, team.ID, "api")
	if err != nil {
		t.Fatalf("TeamCanWrite (post-grant): %v", err)
	}
	if !can {
		t.Fatalf("team should be able to write after a grant")
	}

	// A different, ungranted project stays denied.
	can, err = st.TeamCanWrite(ctx, org.ID, team.ID, "other-service")
	if err != nil {
		t.Fatalf("TeamCanWrite (other project): %v", err)
	}
	if can {
		t.Fatalf("team should NOT have write on an ungranted project")
	}

	// Revoke and confirm it's gone.
	if err := st.RevokeGrant(ctx, orgName, "backend-team", "api"); err != nil {
		t.Fatalf("RevokeGrant: %v", err)
	}
	can, err = st.TeamCanWrite(ctx, org.ID, team.ID, "api")
	if err != nil {
		t.Fatalf("TeamCanWrite (post-revoke): %v", err)
	}
	if can {
		t.Fatalf("team should NOT be able to write after revoke")
	}

	// Token minting: org-wide vs team-scoped.
	orgWideTok, err := st.CreateToken(ctx, orgName, "", RoleWrite, "org-wide")
	if err != nil {
		t.Fatalf("CreateToken org-wide: %v", err)
	}
	p, err := st.LookupToken(ctx, orgWideTok)
	if err != nil || p.TeamID != "" {
		t.Fatalf("org-wide token should have empty TeamID: p=%+v err=%v", p, err)
	}

	teamTok, err := st.CreateToken(ctx, orgName, "backend-team", RoleWrite, "team-scoped")
	if err != nil {
		t.Fatalf("CreateToken team-scoped: %v", err)
	}
	p, err = st.LookupToken(ctx, teamTok)
	if err != nil || p.TeamID != team.ID {
		t.Fatalf("team-scoped token should resolve TeamID=%s: p=%+v err=%v", team.ID, p, err)
	}
}

// TestLoginFlow covers user creation, successful login, session validation,
// wrong password, and logout.
func TestLoginFlow(t *testing.T) {
	st, ctx := newTestStore(t)
	suffix := time.Now().UnixNano()
	orgName := fmt.Sprintf("login-org-%d", suffix)
	if _, err := st.CreateOrg(ctx, orgName); err != nil {
		t.Fatalf("CreateOrg: %v", err)
	}
	email := fmt.Sprintf("owner%d@example.com", suffix)
	if _, err := st.CreateUser(ctx, orgName, email, "correct-horse", "Owner", UserOwner); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	// Wrong password fails.
	if _, _, err := st.Login(ctx, email, "wrong-password"); err == nil {
		t.Fatalf("expected login failure with wrong password")
	}

	// Correct password succeeds and yields a valid session.
	cookie, u, err := st.Login(ctx, email, "correct-horse")
	if err != nil || cookie == "" {
		t.Fatalf("Login: cookie=%q err=%v", cookie, err)
	}
	if u.Role != UserOwner {
		t.Fatalf("expected role owner, got %q", u.Role)
	}

	sess, err := st.ValidateSession(ctx, cookie)
	if err != nil || sess.OrgID != u.OrgID {
		t.Fatalf("ValidateSession: sess=%+v err=%v", sess, err)
	}

	if err := st.Logout(ctx, cookie); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := st.ValidateSession(ctx, cookie); err == nil {
		t.Fatalf("expected session invalid after logout")
	}
}
