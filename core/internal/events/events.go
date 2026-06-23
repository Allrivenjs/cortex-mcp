// Package events publishes change notifications so other agents working the
// same project can react. Redis pub/sub is the backbone; when no Redis is
// configured the publisher is a no-op and the write path is unaffected.
package events

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// ChangeEvent is broadcast after a change is registered.
type ChangeEvent struct {
	Project string `json:"project"`
	ID      string `json:"id"`
	SHA     string `json:"sha"`
	Branch  string `json:"branch"`
	What    string `json:"what"`
	Status  string `json:"status"`
}

// Publisher broadcasts change events. PublishChange must never block the
// caller's critical path for long and must tolerate being a no-op.
type Publisher interface {
	PublishChange(ctx context.Context, ev ChangeEvent) error
	Close() error
}

type noop struct{}

func (noop) PublishChange(context.Context, ChangeEvent) error { return nil }
func (noop) Close() error                                     { return nil }

type redisPublisher struct {
	rdb *redis.Client
}

// New returns a Redis-backed publisher for the given URL (e.g.
// redis://localhost:6380). An empty URL yields a no-op publisher.
func New(url string) (Publisher, error) {
	if url == "" {
		return noop{}, nil
	}
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}
	return &redisPublisher{rdb: redis.NewClient(opt)}, nil
}

// Channel returns the pub/sub channel for a project's changes.
func Channel(project string) string { return "cortex:" + project + ":changes" }

func (r *redisPublisher) PublishChange(ctx context.Context, ev ChangeEvent) error {
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return r.rdb.Publish(ctx, Channel(ev.Project), payload).Err()
}

func (r *redisPublisher) Close() error { return r.rdb.Close() }
