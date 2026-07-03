// Cortex Core — the single, long-lived state owner. Speaks HTTP + SQL only.
// It does not run git, does not speak MCP, and never calls a model.
package main

import (
	"context"
	"log"
	"os"

	"github.com/gofiber/fiber/v3"

	"github.com/allrivenjs/cortex/core/internal/embed"
	"github.com/allrivenjs/cortex/core/internal/events"
	"github.com/allrivenjs/cortex/core/internal/httpapi"
	"github.com/allrivenjs/cortex/core/internal/license"
	"github.com/allrivenjs/cortex/core/internal/store"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	dsn := env("CORTEX_DSN", "postgres://cortex:cortex@localhost:5433/cortex?sslmode=disable")
	addr := env("CORTEX_ADDR", "127.0.0.1:8742")

	ctx := context.Background()
	st, err := store.New(ctx, dsn)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()
	log.Printf("cortex: schema ready, db connected")

	// Dev convenience: seed a known org + token so local flows authenticate
	// against the DB without manual bootstrap. Never enable in production.
	if os.Getenv("CORTEX_DEV") != "" {
		token := env("CORTEX_TOKEN", "dev-token")
		if err := st.SeedDev(ctx, "cortex", token, store.RoleAdmin); err != nil {
			log.Fatalf("seed-dev: %v", err)
		}
		log.Printf("cortex: dev mode — seeded org 'cortex' + token")
	}

	// Production bootstrap: if an admin token is provided, ensure an org 'default'
	// + an admin api_key for it, so a fresh deploy has a working token without a
	// separate CLI step. Idempotent. Use the CLI to mint per-agent tokens after.
	if adminTok := os.Getenv("CORTEX_ADMIN_TOKEN"); adminTok != "" {
		if err := st.EnsureToken(ctx, "default", adminTok, store.RoleAdmin, "bootstrap-admin"); err != nil {
			log.Fatalf("admin bootstrap: %v", err)
		}
		log.Printf("cortex: bootstrapped admin token for org 'default'")
	}

	pub, err := events.New(os.Getenv("CORTEX_REDIS"))
	if err != nil {
		log.Fatalf("events: %v", err)
	}
	defer pub.Close()
	if os.Getenv("CORTEX_REDIS") != "" {
		log.Printf("cortex: redis pub/sub enabled")
	}

	emb := embed.New(os.Getenv("CORTEX_OLLAMA"), os.Getenv("CORTEX_EMBED_MODEL"))
	if emb.Enabled() {
		log.Printf("cortex: embeddings enabled (hybrid search)")
	}

	// Licensing / remote kill-switch. Unconfigured (CORTEX_LICENSE empty) means
	// free self-host mode — the gate never blocks anything. See internal/license.
	pubKey := env("CORTEX_LICENSE_PUBKEY", license.DefaultPublicKeyB64)
	lic := license.NewManager(st, pubKey, os.Getenv("CORTEX_LICENSE_URL"))
	if err := lic.Start(ctx, os.Getenv("CORTEX_LICENSE")); err != nil {
		log.Fatalf("license: %v", err)
	}
	if lic.State().Enabled {
		log.Printf("cortex: licensing enabled")
	}

	app := fiber.New()
	srv := httpapi.New(st, pub, emb, lic)
	srv.Routes(app)
	srv.AdminRoutes(app)

	log.Printf("cortex: listening on %s", addr)
	if err := app.Listen(addr); err != nil {
		log.Fatalf("listen: %v", err)
	}
}
