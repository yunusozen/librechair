package review

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/librechair/librechair/internal/modules/review/db"
	pdb "github.com/librechair/librechair/internal/platform/db"
)

func itoa(i int) string { return strconv.Itoa(i) }

func intPtr(v pgtype.Int2) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int16)
	return &i
}

func int2(v *int) pgtype.Int2 {
	if v == nil {
		return pgtype.Int2{}
	}
	return pgtype.Int2{Int16: int16(*v), Valid: true}
}

// pgxTx runs fn with queries bound to a new transaction.
func pgxTx(ctx context.Context, s *Service, fn func(q *db.Queries) error) error {
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error { return fn(s.q.WithTx(tx)) })
}

// inTx runs fn in a new transaction (for publishing events).
func inTx(ctx context.Context, s *Service, fn func(tx pgx.Tx, q *db.Queries) error) error {
	return pdb.InTx(ctx, s.pool, func(tx pgx.Tx) error { return fn(tx, s.q.WithTx(tx)) })
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
