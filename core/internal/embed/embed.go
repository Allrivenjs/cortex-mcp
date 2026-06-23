// Package embed turns text into vectors via a local Ollama instance. No
// external API. When no Ollama URL is configured the embedder is disabled and
// callers fall back to FTS-only search — embeddings are always best-effort.
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Embedder produces embedding vectors. Enabled() reports whether a backend is
// configured; when false, Embed returns (nil, nil) so callers degrade quietly.
type Embedder interface {
	Enabled() bool
	Embed(ctx context.Context, text string) ([]float32, error)
}

type disabled struct{}

func (disabled) Enabled() bool                                    { return false }
func (disabled) Embed(context.Context, string) ([]float32, error) { return nil, nil }

type ollama struct {
	url    string
	model  string
	client *http.Client
}

// New returns an Ollama-backed embedder for the given base URL (e.g.
// http://localhost:11434). An empty URL yields a disabled embedder.
func New(url, model string) Embedder {
	if url == "" {
		return disabled{}
	}
	if model == "" {
		model = "nomic-embed-text"
	}
	return &ollama{
		url:    strings.TrimRight(url, "/"),
		model:  model,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

func (o *ollama) Enabled() bool { return true }

type embedRequest struct {
	Model string `json:"model"`
	Input string `json:"input"`
}

type embedResponse struct {
	Embeddings [][]float32 `json:"embeddings"`
}

func (o *ollama) Embed(ctx context.Context, text string) ([]float32, error) {
	body, err := json.Marshal(embedRequest{Model: o.model, Input: text})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.url+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama embed: status %d", resp.StatusCode)
	}
	var out embedResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Embeddings) == 0 {
		return nil, fmt.Errorf("ollama embed: empty response")
	}
	return out.Embeddings[0], nil
}

// Literal renders a vector as a pgvector text literal: "[0.1,0.2,...]".
func Literal(v []float32) string {
	if len(v) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, f := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(f), 'f', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}
