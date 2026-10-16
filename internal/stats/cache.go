package stats

import (
	"context"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Cache keeps the figures of each level until the published data changes:
// a new Dataset version, a licence status, or the territories.
type Cache struct {
	mu      sync.Mutex
	entries map[Level]cached
}

type cached struct {
	key     string
	figures figures
}

func NewCache() *Cache { return &Cache{entries: map[Level]cached{}} }

func (c *Cache) get(ctx context.Context, pool *pgxpool.Pool, level Level, compute func() (figures, error)) (figures, error) {
	var key string
	err := pool.QueryRow(ctx, `
		SELECT coalesce(string_agg(id || '@' || coalesce(published_version_id::text, '-') || ':' || validation_status, ',' ORDER BY id), '')
			|| '|' || (SELECT count(*) FROM regions) || '|' || (SELECT count(*) FROM departements)
		FROM datasets`).Scan(&key)
	if err != nil {
		return figures{}, fmt.Errorf("stats versions: %w", err)
	}
	c.mu.Lock()
	e, ok := c.entries[level]
	c.mu.Unlock()
	if ok && e.key == key {
		return e.figures, nil
	}
	f, err := compute()
	if err != nil {
		return figures{}, err
	}
	c.mu.Lock()
	c.entries[level] = cached{key: key, figures: f}
	c.mu.Unlock()
	return f, nil
}
