// Package events is the in-process, durable event bus between modules.
//
// Publish inserts one river job per subscriber inside the caller's transaction, so an event is
// delivered (at least once) if and only if the transaction commits, and each subscriber retries
// independently. Event payload types are the contract between modules and live in catalog.go.
package events

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/platform/queue"
)

type Event interface{ EventType() string }

type handlerFunc func(ctx context.Context, payload json.RawMessage) error

type Bus struct {
	q    *queue.Queue
	subs map[string]map[string]handlerFunc // event type -> subscriber -> handler
}

func NewBus(q *queue.Queue) *Bus {
	b := &Bus{q: q, subs: map[string]map[string]handlerFunc{}}
	river.AddWorker(q.Workers, &deliveryWorker{bus: b})
	return b
}

// Subscribe registers a handler. subscriber must be stable (it is stored in queued jobs).
func Subscribe[E Event](b *Bus, subscriber string, fn func(ctx context.Context, e E) error) {
	var zero E
	t := zero.EventType()
	if b.subs[t] == nil {
		b.subs[t] = map[string]handlerFunc{}
	}
	b.subs[t][subscriber] = func(ctx context.Context, raw json.RawMessage) error {
		var e E
		if err := json.Unmarshal(raw, &e); err != nil {
			return fmt.Errorf("decode %s: %w", t, err)
		}
		return fn(ctx, e)
	}
}

// Publish enqueues delivery of e to every subscriber, within tx.
func (b *Bus) Publish(ctx context.Context, tx pgx.Tx, e Event) error {
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(b.subs[e.EventType()]))
	for name := range b.subs[e.EventType()] {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		args := deliveryArgs{Type: e.EventType(), Subscriber: name, Payload: payload}
		if _, err := b.q.InsertTx(ctx, tx, args, nil); err != nil {
			return fmt.Errorf("publish %s to %s: %w", e.EventType(), name, err)
		}
	}
	return nil
}

type deliveryArgs struct {
	Type       string          `json:"type"`
	Subscriber string          `json:"subscriber"`
	Payload    json.RawMessage `json:"payload"`
}

func (deliveryArgs) Kind() string { return "event_delivery" }

type deliveryWorker struct {
	river.WorkerDefaults[deliveryArgs]
	bus *Bus
}

func (w *deliveryWorker) Work(ctx context.Context, job *river.Job[deliveryArgs]) error {
	h, ok := w.bus.subs[job.Args.Type][job.Args.Subscriber]
	if !ok {
		// Probably queued by a newer version during a rolling upgrade; let a process that knows it pick it up.
		return river.JobSnooze(time.Minute)
	}
	return h(ctx, job.Args.Payload)
}
