// Package store contains the Postgres-backed persistence layer.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gsainfoteam/blog-be/internal/reaction"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Postgres implements the reactions store on top of pgx.
type Postgres struct {
	pool *pgxpool.Pool
}

func NewPostgres(pool *pgxpool.Pool) *Postgres { return &Postgres{pool: pool} }

// Ping checks database connectivity.
func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

// Reactions returns the stored counts for an article (types never reacted to
// are absent from the result).
func (p *Postgres) Reactions(ctx context.Context, articleID string) (reaction.Counts, error) {
	rows, err := p.pool.Query(ctx,
		`SELECT type, count FROM article_reactions WHERE article_id = $1`, articleID)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

// AddReaction atomically applies delta to one counter (floored at 0) and
// returns all counters of the article, in a single statement.
//
// The CTE's RETURNING row carries the updated value; the second branch reads the
// other types from the pre-statement snapshot, which is exactly what we want
// since this statement does not modify them.
func (p *Postgres) AddReaction(ctx context.Context, articleID, typ string, delta int) (reaction.Counts, error) {
	rows, err := p.pool.Query(ctx, `
WITH up AS (
    INSERT INTO article_reactions (article_id, type, count)
    VALUES ($1, $2, GREATEST($3::bigint, 0))
    ON CONFLICT (article_id, type)
    DO UPDATE SET count = GREATEST(article_reactions.count + $3::bigint, 0)
    RETURNING type, count
)
SELECT type, count FROM up
UNION ALL
SELECT type, count FROM article_reactions WHERE article_id = $1 AND type <> $2`,
		articleID, typ, delta)
	if err != nil {
		return nil, err
	}
	return collect(rows)
}

// Views returns the stored view count for an article (0 if none).
func (p *Postgres) Views(ctx context.Context, articleID string) (int64, error) {
	var n int64
	err := p.pool.QueryRow(ctx,
		`SELECT count FROM article_views WHERE article_id = $1`, articleID).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// AddView atomically increments the counter and returns the new count.
func (p *Postgres) AddView(ctx context.Context, articleID string) (int64, error) {
	var n int64
	err := p.pool.QueryRow(ctx, `
INSERT INTO article_views (article_id, count) VALUES ($1, 1)
ON CONFLICT (article_id) DO UPDATE SET count = article_views.count + 1
RETURNING count`, articleID).Scan(&n)
	return n, err
}

func collect(rows pgx.Rows) (reaction.Counts, error) {
	defer rows.Close()
	out := reaction.Counts{}
	for rows.Next() {
		var t string
		var c int64
		if err := rows.Scan(&t, &c); err != nil {
			return nil, err
		}
		out[t] = c
	}
	return out, rows.Err()
}

// Migrate applies embedded *.sql files in filename order. Files must be
// idempotent; a Postgres advisory lock serialises concurrent replicas.
func (p *Postgres) Migrate(ctx context.Context) error {
	conn, err := p.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	const lockID = 7_461_203_001
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, lockID); err != nil {
		return err
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, lockID) //nolint:errcheck

	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		sql, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return err
		}
		if _, err := conn.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("migration %s: %w", e.Name(), err)
		}
	}
	return nil
}
