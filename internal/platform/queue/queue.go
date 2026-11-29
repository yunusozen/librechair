// Package queue wraps river (Postgres-backed job queue). Modules register workers and
// periodic jobs during wiring; the client is built once everything is registered.
package queue

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

type Queue struct {
	Workers  *river.Workers
	periodic []*river.PeriodicJob
	client   *river.Client[pgx.Tx]
}

func New() *Queue { return &Queue{Workers: river.NewWorkers()} }

// Every registers a job that runs periodically (e.g. reminders).
func (q *Queue) Every(interval time.Duration, makeArgs func() river.JobArgs) {
	q.periodic = append(q.periodic, river.NewPeriodicJob(river.PeriodicInterval(interval),
		func() (river.JobArgs, *river.InsertOpts) { return makeArgs(), nil },
		&river.PeriodicJobOpts{RunOnStart: false}))
}

// Build creates the client. When work is false the client can only insert jobs.
func (q *Queue) Build(pool *pgxpool.Pool, work bool, logger *slog.Logger) error {
	cfg := &river.Config{Workers: q.Workers, Logger: logger, MaxAttempts: 8}
	if work {
		cfg.Queues = map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}}
		cfg.PeriodicJobs = q.periodic
	}
	c, err := river.NewClient(riverpgxv5.New(pool), cfg)
	if err != nil {
		return err
	}
	q.client = c
	return nil
}

func (q *Queue) Start(ctx context.Context) error { return q.client.Start(ctx) }
func (q *Queue) Stop(ctx context.Context) error  { return q.client.Stop(ctx) }

var errNotBuilt = errors.New("queue: client not built")

// InsertTx enqueues a job atomically with the surrounding transaction.
func (q *Queue) InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	if q.client == nil {
		return nil, errNotBuilt
	}
	return q.client.InsertTx(ctx, tx, args, opts)
}

func (q *Queue) Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	if q.client == nil {
		return nil, errNotBuilt
	}
	return q.client.Insert(ctx, args, opts)
}
