// `cortex admin` — org and token management. Talks straight to Postgres via
// CORTEX_DSN (like the migrations), so it works for the initial bootstrap
// without the API being reachable. Never goes through HTTP auth.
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
  token create --org <name> --role <r> [--label <l>]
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

func runAdmin(args []string) error {
	if len(args) == 0 {
		adminUsage()
		os.Exit(2)
	}
	ctx := context.Background()
	switch args[0] {
	case "org":
		return adminOrg(ctx, args[1:])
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
		var org, role, label string
		rest := args[1:]
		for i := 0; i < len(rest); i++ {
			next := func() string { i++; return rest[i] }
			switch rest[i] {
			case "--org":
				org = next()
			case "--role":
				role = next()
			case "--label":
				label = next()
			default:
				return fmt.Errorf("unknown flag %q", rest[i])
			}
		}
		if org == "" || role == "" {
			return fmt.Errorf("usage: cortex admin token create --org <name> --role <admin|write|read> [--label <l>]")
		}
		plain, err := st.CreateToken(ctx, org, role, label)
		if err != nil {
			return err
		}
		fmt.Printf("token for org %q (role %s) — shown once, store it now:\n\n  %s\n\n", org, role, plain)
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
		fmt.Fprintln(w, "ID\tORG\tROLE\tLABEL\tSTATUS\tCREATED")
		for _, k := range keys {
			status := "active"
			if k.RevokedAt != nil {
				status = "revoked"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
				k.ID[:8], k.Org, k.Role, k.Label, status, k.CreatedAt.Format("2006-01-02"))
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
