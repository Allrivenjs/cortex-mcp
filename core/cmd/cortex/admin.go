// `cortex admin` — org, user, team and token management. Talks straight to
// Postgres via CORTEX_DSN (like the migrations), so it works for the initial
// bootstrap without the API being reachable. Never goes through HTTP auth.
package main

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/allrivenjs/cortex/core/internal/store"
)

func adminUsage() {
	fmt.Fprintln(os.Stderr, `usage: cortex admin <command> (requires CORTEX_DSN)

  org create <name>                         create an org
  org list                                  list orgs

  user create --org <n> --email <e> --password <p> [--name <n>] [--role <r>]
                                            create a dashboard login (role: owner|admin|member)
  user list --org <name>                    list users
  user promote-superadmin --email <e>       grant cross-org platform admin (CLI-only, see docs)
  user demote-superadmin --email <e>        revoke it

  team create --org <name> <team-name>      create a team
  team list --org <name>                    list teams
  team add-member --org <n> <team> --email <e> [--role <lead|member>]
                                            add a user to a team
  team members --org <n> <team>             list team members

  grant --org <n> <team> <project>          grant a team write access to a project
  revoke-grant --org <n> <team> <project>   revoke that grant

  token create --org <n> [--team <t>] --role <r> [--label <l>]
                                            mint a token (role: admin|write|read)
  token list [--org <name>]                 list tokens (metadata only)
  token revoke <id-prefix>                  revoke a token by id prefix

  seed-dev                                  create org 'cortex' + token 'dev-token' (admin)`)
}

func dsn() string {
	if v := os.Getenv("CORTEX_DSN"); v != "" {
		return v
	}
	return "postgres://cortex:cortex@localhost:5433/cortex?sslmode=disable"
}

// openStore connects to Postgres (applying migrations, which is harmless and
// keeps the CLI usable on a fresh DB).
func openStore(ctx context.Context) (*store.Store, error) {
	return store.New(ctx, dsn())
}

// parseFlags reads a flat --key value ... list into a map, returning the
// remaining positional args.
func parseFlags(args []string, known map[string]*string) ([]string, error) {
	var positional []string
	for i := 0; i < len(args); i++ {
		if dst, ok := known[args[i]]; ok {
			if i+1 >= len(args) {
				return nil, fmt.Errorf("missing value for %s", args[i])
			}
			i++
			*dst = args[i]
			continue
		}
		positional = append(positional, args[i])
	}
	return positional, nil
}

func runAdmin(args []string) error {
	if len(args) == 0 {
		adminUsage()
		os.Exit(2)
	}
	ctx := context.Background()
	switch args[0] {
	case "org":
		return adminOrg(ctx, args[1:])
	case "user":
		return adminUser(ctx, args[1:])
	case "team":
		return adminTeam(ctx, args[1:])
	case "grant":
		return adminGrant(ctx, args[1:], false)
	case "revoke-grant":
		return adminGrant(ctx, args[1:], true)
	case "token":
		return adminToken(ctx, args[1:])
	case "seed-dev":
		st, err := openStore(ctx)
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.SeedDev(ctx, "cortex", "dev-token", store.RoleAdmin); err != nil {
			return err
		}
		fmt.Println("seeded org 'cortex' + token 'dev-token' (admin)")
		return nil
	default:
		adminUsage()
		os.Exit(2)
		return nil
	}
}

func adminOrg(ctx context.Context, args []string) error {
	if len(args) == 0 {
		adminUsage()
		os.Exit(2)
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()

	switch args[0] {
	case "create":
		if len(args) < 2 {
			return fmt.Errorf("usage: cortex admin org create <name>")
		}
		o, err := st.CreateOrg(ctx, args[1])
		if err != nil {
			return err
		}
		fmt.Printf("org %q ready (id %s)\n", o.Name, o.ID)
		return nil
	case "list":
		orgs, err := st.ListOrgs(ctx)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tCREATED")
		for _, o := range orgs {
			fmt.Fprintf(w, "%s\t%s\t%s\n", o.ID[:8], o.Name, o.CreatedAt.Format("2006-01-02"))
		}
		return w.Flush()
	default:
		return fmt.Errorf("unknown org subcommand %q", args[0])
	}
}

func adminUser(ctx context.Context, args []string) error {
	if len(args) == 0 {
		adminUsage()
		os.Exit(2)
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()

	switch args[0] {
	case "create":
		var org, email, password, name, role string
		if _, err := parseFlags(args[1:], map[string]*string{
			"--org": &org, "--email": &email, "--password": &password,
			"--name": &name, "--role": &role,
		}); err != nil {
			return err
		}
		if role == "" {
			role = store.UserMember
		}
		if org == "" || email == "" || password == "" {
			return fmt.Errorf("usage: cortex admin user create --org <n> --email <e> --password <p> [--name <n>] [--role <owner|admin|member>]")
		}
		u, err := st.CreateUser(ctx, org, email, password, name, role)
		if err != nil {
			return err
		}
		fmt.Printf("user %q created in org %q (role %s)\n", u.Email, u.Org, u.Role)
		return nil

	case "list":
		var org string
		if _, err := parseFlags(args[1:], map[string]*string{"--org": &org}); err != nil {
			return err
		}
		if org == "" {
			return fmt.Errorf("usage: cortex admin user list --org <name>")
		}
		users, err := st.ListUsers(ctx, org)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "EMAIL\tNAME\tROLE\tSTATUS\tCREATED")
		for _, u := range users {
			status := "active"
			if u.Disabled {
				status = "disabled"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", u.Email, u.Name, u.Role, status, u.CreatedAt.Format("2006-01-02"))
		}
		return w.Flush()

	case "promote-superadmin":
		return setSuperadmin(ctx, st, args[1:], true)

	case "demote-superadmin":
		return setSuperadmin(ctx, st, args[1:], false)

	default:
		return fmt.Errorf("unknown user subcommand %q", args[0])
	}
}

// setSuperadmin flips a user's platform-superadmin flag. Deliberately CLI-only
// (no HTTP endpoint) — see migration 0010.
func setSuperadmin(ctx context.Context, st *store.Store, args []string, val bool) error {
	var email string
	if _, err := parseFlags(args, map[string]*string{"--email": &email}); err != nil {
		return err
	}
	if email == "" {
		return fmt.Errorf("usage: cortex admin user promote-superadmin --email <e>")
	}
	if err := st.SetSuperadmin(ctx, email, val); err != nil {
		return err
	}
	verb := "promoted to"
	if !val {
		verb = "demoted from"
	}
	fmt.Printf("%q %s platform superadmin\n", email, verb)
	return nil
}

func adminTeam(ctx context.Context, args []string) error {
	if len(args) == 0 {
		adminUsage()
		os.Exit(2)
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()

	switch args[0] {
	case "create":
		var org string
		rest, err := parseFlags(args[1:], map[string]*string{"--org": &org})
		if err != nil {
			return err
		}
		if org == "" || len(rest) < 1 {
			return fmt.Errorf("usage: cortex admin team create --org <name> <team-name>")
		}
		t, err := st.CreateTeam(ctx, org, rest[0])
		if err != nil {
			return err
		}
		fmt.Printf("team %q ready in org %q (id %s)\n", t.Name, org, t.ID)
		return nil

	case "list":
		var org string
		if _, err := parseFlags(args[1:], map[string]*string{"--org": &org}); err != nil {
			return err
		}
		if org == "" {
			return fmt.Errorf("usage: cortex admin team list --org <name>")
		}
		teams, err := st.ListTeams(ctx, org)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tCREATED")
		for _, t := range teams {
			fmt.Fprintf(w, "%s\t%s\t%s\n", t.ID[:8], t.Name, t.CreatedAt.Format("2006-01-02"))
		}
		return w.Flush()

	case "add-member":
		var org, email, role string
		rest, err := parseFlags(args[1:], map[string]*string{
			"--org": &org, "--email": &email, "--role": &role,
		})
		if err != nil {
			return err
		}
		if org == "" || email == "" || len(rest) < 1 {
			return fmt.Errorf("usage: cortex admin team add-member --org <n> <team> --email <e> [--role <lead|member>]")
		}
		if err := st.AddTeamMember(ctx, org, rest[0], email, role); err != nil {
			return err
		}
		fmt.Printf("added %q to team %q\n", email, rest[0])
		return nil

	case "members":
		var org string
		rest, err := parseFlags(args[1:], map[string]*string{"--org": &org})
		if err != nil {
			return err
		}
		if org == "" || len(rest) < 1 {
			return fmt.Errorf("usage: cortex admin team members --org <n> <team>")
		}
		members, err := st.ListTeamMembers(ctx, org, rest[0])
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "EMAIL\tNAME\tROLE")
		for _, m := range members {
			fmt.Fprintf(w, "%s\t%s\t%s\n", m.Email, m.Name, m.Role)
		}
		return w.Flush()

	default:
		return fmt.Errorf("unknown team subcommand %q", args[0])
	}
}

func adminGrant(ctx context.Context, args []string, revoke bool) error {
	var org string
	rest, err := parseFlags(args, map[string]*string{"--org": &org})
	if err != nil {
		return err
	}
	if org == "" || len(rest) < 2 {
		verb := "grant"
		if revoke {
			verb = "revoke-grant"
		}
		return fmt.Errorf("usage: cortex admin %s --org <n> <team> <project>", verb)
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()

	if revoke {
		if err := st.RevokeGrant(ctx, org, rest[0], rest[1]); err != nil {
			return err
		}
		fmt.Printf("revoked write grant: team %q -> project %q\n", rest[0], rest[1])
		return nil
	}
	if err := st.GrantProject(ctx, org, rest[0], rest[1]); err != nil {
		return err
	}
	fmt.Printf("granted write: team %q -> project %q\n", rest[0], rest[1])
	return nil
}

func adminToken(ctx context.Context, args []string) error {
	if len(args) == 0 {
		adminUsage()
		os.Exit(2)
	}
	st, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()

	switch args[0] {
	case "create":
		var org, team, role, label string
		if _, err := parseFlags(args[1:], map[string]*string{
			"--org": &org, "--team": &team, "--role": &role, "--label": &label,
		}); err != nil {
			return err
		}
		if org == "" || role == "" {
			return fmt.Errorf("usage: cortex admin token create --org <name> [--team <t>] --role <admin|write|read> [--label <l>]")
		}
		plain, err := st.CreateToken(ctx, org, team, role, label)
		if err != nil {
			return err
		}
		scope := "org-wide"
		if team != "" {
			scope = "team " + team
		}
		fmt.Printf("token for org %q (%s, role %s) — shown once, store it now:\n\n  %s\n\n", org, scope, role, plain)
		return nil

	case "list":
		var org string
		if len(args) >= 3 && args[1] == "--org" {
			org = args[2]
		}
		keys, err := st.ListTokens(ctx, org)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tORG\tTEAM\tROLE\tLABEL\tSTATUS\tCREATED")
		for _, k := range keys {
			status := "active"
			if k.RevokedAt != nil {
				status = "revoked"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				k.ID[:8], k.Org, k.Team, k.Role, k.Label, status, k.CreatedAt.Format("2006-01-02"))
		}
		return w.Flush()

	case "revoke":
		if len(args) < 2 {
			return fmt.Errorf("usage: cortex admin token revoke <id-prefix>")
		}
		if err := st.RevokeToken(ctx, args[1]); err != nil {
			return err
		}
		fmt.Printf("revoked token %s\n", args[1])
		return nil

	default:
		return fmt.Errorf("unknown token subcommand %q", args[0])
	}
}
