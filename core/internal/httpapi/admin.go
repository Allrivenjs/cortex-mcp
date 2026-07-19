// Admin API — the dashboard's backend. Authenticated by a session cookie value
// sent as `Authorization: Bearer <session>`, resolved against the `sessions`
// table (distinct token space from agent api_keys — see store.ValidateSession).
// This is a BFF pattern: the Next.js dashboard is the only thing that ever
// talks to /admin/api; browsers never call the Core directly, so there is no
// CORS surface here at all.
package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/allrivenjs/cortex/core/internal/store"
)

const (
	localUserID         = "userID"
	localUserOrg        = "userOrgID"
	localUserRl         = "userRole"
	localUserEmail      = "userEmail"
	localUserSuperadmin = "userSuperadmin"
)

func sessionUserID(c fiber.Ctx) string { v, _ := c.Locals(localUserID).(string); return v }
func sessionOrgID(c fiber.Ctx) string  { v, _ := c.Locals(localUserOrg).(string); return v }
func sessionRole(c fiber.Ctx) string   { v, _ := c.Locals(localUserRl).(string); return v }
func sessionEmail(c fiber.Ctx) string  { v, _ := c.Locals(localUserEmail).(string); return v }
func sessionSuperadmin(c fiber.Ctx) bool {
	v, _ := c.Locals(localUserSuperadmin).(bool)
	return v
}

// AdminRoutes registers the dashboard-facing admin API under /admin/api.
func (s *Server) AdminRoutes(app *fiber.App) {
	admin := app.Group("/admin/api")
	admin.Post("/login", s.adminLogin)

	authed := admin.Group("", s.sessionAuth, s.cacheOrgName)
	authed.Post("/logout", s.adminLogout)
	authed.Get("/me", s.adminMe)
	// License status/apply must stay reachable while locked — otherwise an
	// admin who's just been locked out has no way to unlock the instance.
	authed.Get("/license", s.adminGetLicense)
	// license_state is GLOBAL to the instance, not per-org — applying a new
	// license must stay superadmin-only, or any tenant's org-admin could
	// unlock/relock the whole instance for every other tenant.
	authed.Post("/license", s.requireSuperadmin, s.adminApplyLicense)

	// Everything else requires the instance to be unlocked.
	auth := authed.Group("", s.lockGate)

	// Cross-org (platform superadmin only) — the vendor onboarding new companies.
	auth.Get("/platform/orgs", s.requireSuperadmin, s.platformListOrgs)
	auth.Post("/platform/orgs", s.requireSuperadmin, s.platformCreateOrg)

	auth.Get("/projects", s.adminListProjects)
	auth.Get("/projects/:name", s.adminProjectDetail)

	auth.Get("/users", s.requireUserRole(store.UserAdmin), s.adminListUsers)
	auth.Post("/users", s.requireUserRole(store.UserAdmin), s.adminCreateUser)
	auth.Post("/users/:email/disable", s.requireUserRole(store.UserAdmin), s.adminDisableUser)

	auth.Get("/teams", s.adminListTeams)
	auth.Post("/teams", s.requireUserRole(store.UserAdmin), s.adminCreateTeam)
	auth.Get("/teams/:team/members", s.adminListTeamMembers)
	auth.Post("/teams/:team/members", s.requireUserRole(store.UserAdmin), s.adminAddTeamMember)
	auth.Get("/teams/:team/grants", s.adminListTeamGrants)
	auth.Post("/teams/:team/grants", s.requireUserRole(store.UserAdmin), s.adminGrantProject)
	auth.Delete("/teams/:team/grants/:project", s.requireUserRole(store.UserAdmin), s.adminRevokeGrant)

	auth.Get("/tokens", s.requireUserRole(store.UserAdmin), s.adminListTokens)
	auth.Post("/tokens", s.requireUserRole(store.UserAdmin), s.adminCreateToken)
	auth.Delete("/tokens/:id", s.requireUserRole(store.UserAdmin), s.adminRevokeToken)

	auth.Get("/stats", s.adminStats)
	auth.Get("/panels", s.adminListPanels)
	auth.Post("/panels", s.requireUserRole(store.UserAdmin), s.adminCreatePanel)
	auth.Delete("/panels/:id", s.requireUserRole(store.UserAdmin), s.adminDeletePanel)
	auth.Get("/events", s.adminEvents)

	auth.Get("/leak-rules", s.adminListLeakRules)
	auth.Post("/leak-rules", s.requireUserRole(store.UserAdmin), s.adminCreateLeakRule)
	auth.Post("/leak-rules/:id/toggle", s.requireUserRole(store.UserAdmin), s.adminToggleLeakRule)
	auth.Delete("/leak-rules/:id", s.requireUserRole(store.UserAdmin), s.adminDeleteLeakRule)

	auth.Get("/leaks", s.adminListLeaks)
	auth.Get("/leaks/count", s.adminLeaksCount)
	auth.Post("/leaks/:id/status", s.adminSetLeakStatus)
}

// sessionAuth resolves the session bearer into locals. 401 on missing/invalid.
func (s *Server) sessionAuth(c fiber.Ctx) error {
	const prefix = "Bearer "
	auth := c.Get("Authorization")
	if len(auth) <= len(prefix) || !strings.HasPrefix(auth, prefix) {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
	}
	sess, err := s.store.ValidateSession(c.Context(), auth[len(prefix):])
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
		}
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"error": "auth unavailable"})
	}
	c.Locals(localUserID, sess.UserID)
	c.Locals(localUserOrg, sess.OrgID)
	c.Locals(localUserRl, sess.Role)
	c.Locals(localUserEmail, sess.Email)
	c.Locals(localUserSuperadmin, sess.IsSuperadmin)
	return c.Next()
}

// requireUserRole gates a dashboard route on a minimum human role.
func (s *Server) requireUserRole(min string) fiber.Handler {
	rank := map[string]int{store.UserMember: 1, store.UserAdmin: 2, store.UserOwner: 3}
	return func(c fiber.Ctx) error {
		if rank[sessionRole(c)] < rank[min] {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "insufficient role"})
		}
		return c.Next()
	}
}

// requireSuperadmin gates a route on the platform-superadmin flag — separate
// from requireUserRole because it's cross-org, not ranked within one org.
func (s *Server) requireSuperadmin(c fiber.Ctx) error {
	if !sessionSuperadmin(c) {
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "superadmin only"})
	}
	return c.Next()
}

func (s *Server) adminLogin(c fiber.Ctx) error {
	var body struct{ Email, Password string }
	if err := c.Bind().Body(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	token, u, err := s.store.Login(c.Context(), body.Email, body.Password)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "invalid credentials"})
	}
	return c.JSON(fiber.Map{"token": token, "user": u})
}

func (s *Server) adminLogout(c fiber.Ctx) error {
	auth := c.Get("Authorization")
	_ = s.store.Logout(c.Context(), strings.TrimPrefix(auth, "Bearer "))
	return c.JSON(fiber.Map{"ok": true})
}

func (s *Server) adminMe(c fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"user_id": sessionUserID(c), "org_id": sessionOrgID(c),
		"role": sessionRole(c), "email": sessionEmail(c), "org": sessionOrgName(c),
		"is_superadmin": sessionSuperadmin(c),
	})
}

// --- platform superadmin: cross-org onboarding ------------------------------

func (s *Server) platformListOrgs(c fiber.Ctx) error {
	out, err := s.store.ListOrgsWithStats(c.Context())
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"orgs": out})
}

func (s *Server) platformCreateOrg(c fiber.Ctx) error {
	var body struct {
		Org           string `json:"org"`
		OwnerEmail    string `json:"owner_email"`
		OwnerPassword string `json:"owner_password"`
		OwnerName     string `json:"owner_name"`
	}
	if err := c.Bind().Body(&body); err != nil || body.Org == "" || body.OwnerEmail == "" || body.OwnerPassword == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "org, owner_email and owner_password are required"})
	}
	_, owner, err := s.store.CreateOrgWithOwner(c.Context(), body.Org, body.OwnerEmail, body.OwnerPassword, body.OwnerName)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(owner)
}

func (s *Server) adminListProjects(c fiber.Ctx) error {
	out, err := s.store.ListProjects(c.Context(), sessionOrgID(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"projects": out})
}

func (s *Server) adminProjectDetail(c fiber.Ctx) error {
	out, err := s.store.Context(c.Context(), sessionOrgID(c), c.Params("name"), 30)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(out)
}

func (s *Server) adminListUsers(c fiber.Ctx) error {
	org := sessionOrgName(c)
	out, err := s.store.ListUsers(c.Context(), org)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"users": out})
}

func (s *Server) adminCreateUser(c fiber.Ctx) error {
	var body struct{ Email, Password, Name, Role string }
	if err := c.Bind().Body(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if body.Role == "" {
		body.Role = store.UserMember
	}
	if body.Email == "" || body.Password == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "email and password are required"})
	}
	u, err := s.store.CreateUser(c.Context(), sessionOrgName(c), body.Email, body.Password, body.Name, body.Role)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(u)
}

func (s *Server) adminDisableUser(c fiber.Ctx) error {
	uid, err := s.store.UserIDByEmail(c.Context(), sessionOrgName(c), c.Params("email"))
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "user not found"})
	}
	if err := s.store.DisableUser(c.Context(), uid); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (s *Server) adminListTeams(c fiber.Ctx) error {
	out, err := s.store.ListTeams(c.Context(), sessionOrgName(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"teams": out})
}

func (s *Server) adminCreateTeam(c fiber.Ctx) error {
	var body struct{ Name string }
	if err := c.Bind().Body(&body); err != nil || body.Name == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name is required"})
	}
	t, err := s.store.CreateTeam(c.Context(), sessionOrgName(c), body.Name)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(t)
}

func (s *Server) adminListTeamMembers(c fiber.Ctx) error {
	out, err := s.store.ListTeamMembers(c.Context(), sessionOrgName(c), c.Params("team"))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"members": out})
}

func (s *Server) adminAddTeamMember(c fiber.Ctx) error {
	var body struct{ Email, Role string }
	if err := c.Bind().Body(&body); err != nil || body.Email == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "email is required"})
	}
	if err := s.store.AddTeamMember(c.Context(), sessionOrgName(c), c.Params("team"), body.Email, body.Role); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (s *Server) adminListTeamGrants(c fiber.Ctx) error {
	out, err := s.store.ListTeamGrants(c.Context(), sessionOrgName(c), c.Params("team"))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"grants": out})
}

func (s *Server) adminGrantProject(c fiber.Ctx) error {
	var body struct{ Project string }
	if err := c.Bind().Body(&body); err != nil || body.Project == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "project is required"})
	}
	if err := s.store.GrantProject(c.Context(), sessionOrgName(c), c.Params("team"), body.Project); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"ok": true})
}

func (s *Server) adminRevokeGrant(c fiber.Ctx) error {
	if err := s.store.RevokeGrant(c.Context(), sessionOrgName(c), c.Params("team"), c.Params("project")); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (s *Server) adminListTokens(c fiber.Ctx) error {
	out, err := s.store.ListTokens(c.Context(), sessionOrgName(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"tokens": out})
}

func (s *Server) adminCreateToken(c fiber.Ctx) error {
	var body struct{ Team, Role, Label string }
	if err := c.Bind().Body(&body); err != nil || body.Role == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "role is required"})
	}
	plain, err := s.store.CreateToken(c.Context(), sessionOrgName(c), body.Team, body.Role, body.Label)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	// Shown once: the dashboard must display this immediately and never fetch
	// it again (ListTokens only returns metadata).
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"token": plain})
}

func (s *Server) adminRevokeToken(c fiber.Ctx) error {
	if err := s.store.RevokeToken(c.Context(), c.Params("id")); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"ok": true})
}

// sessionOrgName resolves the session's org id to its name. Store methods for
// teams/users/tokens are keyed by org NAME (matching the CLI, which never
// touches raw UUIDs), so the admin API bridges id -> name here rather than
// adding a parallel by-id API to the store.
func sessionOrgName(c fiber.Ctx) string {
	v, _ := c.Locals(localOrgNameCache).(string)
	return v
}

const localOrgNameCache = "orgName"

// cacheOrgName runs right after sessionAuth and resolves the session's org id
// to its name once per request, since the identity store methods (teams,
// users, tokens) are keyed by org NAME to match the CLI.
func (s *Server) cacheOrgName(c fiber.Ctx) error {
	name, err := s.store.OrgNameByID(c.Context(), sessionOrgID(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	c.Locals(localOrgNameCache, name)
	return c.Next()
}

// --- stacks: stats, panels, live feed --------------------------------------

func (s *Server) adminStats(c fiber.Ctx) error {
	days, _ := strconv.Atoi(c.Query("days"))
	out, err := s.store.Stats(c.Context(), sessionOrgID(c), days)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(out)
}

func (s *Server) adminListPanels(c fiber.Ctx) error {
	out, err := s.store.ListPanels(c.Context(), sessionOrgID(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"panels": out})
}

func (s *Server) adminCreatePanel(c fiber.Ctx) error {
	var body struct {
		Title    string          `json:"title"`
		Kind     string          `json:"kind"`
		Params   json.RawMessage `json:"params"`
		Position int             `json:"position"`
	}
	if err := c.Bind().Body(&body); err != nil || body.Title == "" || body.Kind == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "title and kind are required"})
	}
	p, err := s.store.CreatePanel(c.Context(), sessionOrgID(c), body.Title, body.Kind, body.Params, body.Position)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(p)
}

// --- licensing ---------------------------------------------------------------

func (s *Server) adminGetLicense(c fiber.Ctx) error {
	return c.JSON(s.lic.State())
}

func (s *Server) adminApplyLicense(c fiber.Ctx) error {
	var body struct {
		License json.RawMessage `json:"license"`
	}
	if err := c.Bind().Body(&body); err != nil || len(body.License) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "license is required"})
	}
	if err := s.lic.Apply(c.Context(), body.License); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	// A syntactically valid but expired/forged license isn't a request error —
	// it's a successful apply that results in a locked state. 200 either way;
	// the caller reads .status/.reason to see the outcome.
	return c.JSON(s.lic.State())
}

// --- leak detection ---------------------------------------------------------

func (s *Server) adminListLeakRules(c fiber.Ctx) error {
	out, err := s.store.ListLeakRules(c.Context(), sessionOrgID(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"rules": out})
}

func (s *Server) adminCreateLeakRule(c fiber.Ctx) error {
	var body struct{ Name, Pattern, Severity string }
	if err := c.Bind().Body(&body); err != nil || body.Name == "" || body.Pattern == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "name and pattern are required"})
	}
	r, err := s.store.CreateLeakRule(c.Context(), sessionOrgID(c), body.Name, body.Pattern, body.Severity)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(r)
}

func (s *Server) adminToggleLeakRule(c fiber.Ctx) error {
	var body struct{ Enabled bool }
	if err := c.Bind().Body(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "enabled is required"})
	}
	if err := s.store.SetLeakRuleEnabled(c.Context(), sessionOrgID(c), c.Params("id"), body.Enabled); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (s *Server) adminDeleteLeakRule(c fiber.Ctx) error {
	if err := s.store.DeleteLeakRule(c.Context(), sessionOrgID(c), c.Params("id")); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (s *Server) adminListLeaks(c fiber.Ctx) error {
	out, err := s.store.ListLeakAlerts(c.Context(), sessionOrgID(c), c.Query("status"))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"alerts": out})
}

func (s *Server) adminLeaksCount(c fiber.Ctx) error {
	n, err := s.store.CountLeakAlerts(c.Context(), sessionOrgID(c), c.Query("status"))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"count": n})
}

func (s *Server) adminSetLeakStatus(c fiber.Ctx) error {
	var body struct{ Status string }
	if err := c.Bind().Body(&body); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "status is required"})
	}
	if err := s.store.SetLeakAlertStatus(c.Context(), sessionOrgID(c), c.Params("id"), body.Status); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"ok": true})
}

func (s *Server) adminDeletePanel(c fiber.Ctx) error {
	if err := s.store.DeletePanel(c.Context(), sessionOrgID(c), c.Params("id")); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"ok": true})
}

// adminEvents streams this org's change events as Server-Sent Events.
//
// IMPORTANT: SendStreamWriter registers the writer with fasthttp and returns
// immediately — the handler function itself does NOT block for the
// connection's lifetime. All per-connection setup (the Redis subscription,
// its cancellation) therefore lives INSIDE the streamWriter closure, not in
// the handler body, or it would be torn down before a single byte is sent.
func (s *Server) adminEvents(c fiber.Ctx) error {
	org := sessionOrgID(c)
	c.Set("Content-Type", "text/event-stream")
	c.Set("Cache-Control", "no-cache")
	c.Set("Connection", "keep-alive")
	c.Set("X-Accel-Buffering", "no")

	return c.SendStreamWriter(func(w *bufio.Writer) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		msgs, closeSub, err := s.pub.Subscribe(ctx, org)
		if err != nil {
			return
		}
		defer closeSub()

		if _, err := fmt.Fprintf(w, ": connected\n\n"); err != nil || w.Flush() != nil {
			return
		}

		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case msg, ok := <-msgs:
				if !ok {
					return
				}
				if _, err := fmt.Fprintf(w, "data: %s\n\n", msg); err != nil {
					return
				}
				if w.Flush() != nil {
					return
				}
			case <-ticker.C:
				if _, err := fmt.Fprintf(w, ": ping\n\n"); err != nil {
					return
				}
				if w.Flush() != nil {
					return
				}
			}
		}
	})
}
