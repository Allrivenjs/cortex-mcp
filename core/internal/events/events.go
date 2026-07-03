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
	OrgID   string `json:"org_id"`
	Project string `json:"project"`
	ID      string `json:"id"`
	SHA     string `json:"sha"`
	Branch  string `json:"branch"`
	What    string `json:"what"`
	Status  string `json:"status"`
}

// LeakAlertEvent is broadcast after a leak-detection rule trips on a write.
type LeakAlertEvent struct {
	OrgID    string `json:"org_id"`
	Project  string `json:"project"`
	ID       string `json:"id"`
	RuleName string `json:"rule_name"`
	Severity string `json:"severity"`
	Source   string `json:"source"`
	Excerpt  string `json:"excerpt"`
}

// Publisher broadcasts change/alert events. Publish methods must never block
// the caller's critical path for long and must tolerate being a no-op.
type Publisher interface {
	PublishChange(ctx context.Context, ev ChangeEvent) error
	// Subscribe returns a channel of raw JSON payloads for an org's changes.
	// Callers must call the returned close func when done. On a no-op
	// publisher (no Redis configured) the channel never receives anything.
	Subscribe(ctx context.Context, orgID string) (<-chan string, func(), error)

	PublishAlert(ctx context.Context, ev LeakAlertEvent) error
	// SubscribeAlerts is Subscribe's counterpart for the org's leak-alert channel.
	SubscribeAlerts(ctx context.Context, orgID string) (<-chan string, func(), error)

	Close() error
}

type noop struct{}

func (noop) PublishChange(context.Context, ChangeEvent) error { return nil }
func (noop) Subscribe(context.Context, string) (<-chan string, func(), error) {
	ch := make(chan string)
	return ch, func() {}, nil
}
func (noop) PublishAlert(context.Context, LeakAlertEvent) error { return nil }
func (noop) SubscribeAlerts(context.Context, string) (<-chan string, func(), error) {
	ch := make(chan string)
	return ch, func() {}, nil
}
func (noop) Close() error { return nil }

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

// Channel returns the pub/sub channel for an ORG's changes. Scoped by org, not
// project: project names are only unique per-org, so a per-project channel
// name would let two orgs with a same-named project cross-leak their live
// feeds into each other.
func Channel(orgID string) string { return "cortex:org:" + orgID + ":changes" }

// AlertChannel is Channel's counterpart for leak alerts — same org-scoping
// reasoning applies.
func AlertChannel(orgID string) string { return "cortex:org:" + orgID + ":alerts" }

func (r *redisPublisher) PublishChange(ctx context.Context, ev ChangeEvent) error {
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return r.rdb.Publish(ctx, Channel(ev.OrgID), payload).Err()
}

func (r *redisPublisher) Subscribe(ctx context.Context, orgID string) (<-chan string, func(), error) {
	sub := r.rdb.Subscribe(ctx, Channel(orgID))
	msgs := sub.Channel()
	out := make(chan string)
	go func() {
		defer close(out)
		for m := range msgs {
			select {
			case out <- m.Payload:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, func() { _ = sub.Close() }, nil
}

func (r *redisPublisher) PublishAlert(ctx context.Context, ev LeakAlertEvent) error {
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return r.rdb.Publish(ctx, AlertChannel(ev.OrgID), payload).Err()
}

func (r *redisPublisher) SubscribeAlerts(ctx context.Context, orgID string) (<-chan string, func(), error) {
	sub := r.rdb.Subscribe(ctx, AlertChannel(orgID))
	msgs := sub.Channel()
	out := make(chan string)
	go func() {
		defer close(out)
		for m := range msgs {
			select {
			case out <- m.Payload:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, func() { _ = sub.Close() }, nil
}

func (r *redisPublisher) Close() error { return r.rdb.Close() }
