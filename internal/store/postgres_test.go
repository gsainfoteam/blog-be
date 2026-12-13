package store

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Integration test: runs only when TEST_DATABASE_URL points at a disposable
// Postgres (e.g. `docker compose up -d db`). It creates and drops its own rows.
func TestPostgresIntegration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := NewPostgres(pool)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil { // idempotent
		t.Fatal(err)
	}
	const id = "ffffffffffffffffffffffffffffff01"
	t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM article_reactions WHERE article_id = $1`, id) })
	pool.Exec(ctx, `DELETE FROM article_reactions WHERE article_id = $1`, id)

	c, err := s.AddReaction(ctx, id, "like", -1) // new row, negative delta
	if err != nil || c["like"] != 0 {
		t.Fatalf("floor on insert: %v %v", c, err)
	}
	s.AddReaction(ctx, id, "like", 1)
	c, _ = s.AddReaction(ctx, id, "clap", 1)
	if c["like"] != 1 || c["clap"] != 1 {
		t.Fatalf("other types missing from result: %v", c)
	}
	c, _ = s.AddReaction(ctx, id, "like", -1)
	c, _ = s.AddReaction(ctx, id, "like", -1)
	if c["like"] != 0 || c["clap"] != 1 {
		t.Fatalf("floor on update: %v", c)
	}

	// concurrency: 50 parallel increments must all land.
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.AddReaction(ctx, id, "fire", 1) }()
	}
	wg.Wait()
	c, err = s.Reactions(ctx, id)
	if err != nil || c["fire"] != 50 {
		t.Fatalf("concurrent increments: %v %v", c, err)
	}
}

func TestPostgresViews(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := NewPostgres(pool)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const id = "ffffffffffffffffffffffffffffff02"
	clean := func() { pool.Exec(ctx, `DELETE FROM article_views WHERE article_id = $1`, id) }
	clean()
	t.Cleanup(clean)

	if n, err := s.Views(ctx, id); err != nil || n != 0 {
		t.Fatalf("unseen article: %d %v", n, err)
	}
	if n, err := s.AddView(ctx, id); err != nil || n != 1 {
		t.Fatalf("first view: %d %v", n, err)
	}
	if n, err := s.AddView(ctx, id); err != nil || n != 2 {
		t.Fatalf("second view: %d %v", n, err)
	}
	if n, err := s.Views(ctx, id); err != nil || n != 2 {
		t.Fatalf("read back: %d %v", n, err)
	}

	// concurrency: 50 parallel increments must all land (2 + 50).
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.AddView(ctx, id) }()
	}
	wg.Wait()
	if n, err := s.Views(ctx, id); err != nil || n != 52 {
		t.Fatalf("concurrent increments: %d %v", n, err)
	}
}
