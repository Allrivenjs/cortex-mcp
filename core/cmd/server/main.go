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
	token := env("CORTEX_TOKEN", "dev-token")
	addr := env("CORTEX_ADDR", "127.0.0.1:8742")

	ctx := context.Background()
	st, err := store.New(ctx, dsn)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	defer st.Close()
	log.Printf("cortex: schema ready, db connected")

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

	app := fiber.New()
	httpapi.New(st, token, pub, emb).Routes(app)

	log.Printf("cortex: listening on %s", addr)
	if err := app.Listen(addr); err != nil {
		log.Fatalf("listen: %v", err)
	}
}
