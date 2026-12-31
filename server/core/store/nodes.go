package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/manovaspace/gub/server/core/hub"
)

// PostgresPeerRegistry implements hub.PeerRegistry on the node_registry table.
type PostgresPeerRegistry struct {
	pool *pgxpool.Pool
}

var _ hub.PeerRegistry = (*PostgresPeerRegistry)(nil)

func NewPostgresPeerRegistry(pool *pgxpool.Pool) *PostgresPeerRegistry {
	return &PostgresPeerRegistry{pool: pool}
}

func (p *PostgresPeerRegistry) Register(ctx context.Context, nodeID, internalURL string) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO node_registry (node_id, internal_url, last_seen)
		VALUES ($1, $2, now())
		ON CONFLICT (node_id) DO UPDATE SET
			internal_url = EXCLUDED.internal_url,
			last_seen = now()`,
		nodeID, internalURL)
	if err != nil {
		return fmt.Errorf("failed to register node: %w", err)
	}
	return nil
}

func (p *PostgresPeerRegistry) Lookup(ctx context.Context, nodeID string) (string, error) {
	var internalURL string
	err := p.pool.QueryRow(ctx, `
		SELECT internal_url
		FROM node_registry
		WHERE node_id = $1 AND last_seen > now() - interval '60 seconds'`,
		nodeID).Scan(&internalURL)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", hub.ErrNodeNotFound
	}
	if err != nil {
		return "", fmt.Errorf("failed to lookup node: %w", err)
	}
	return internalURL, nil
}

func (p *PostgresPeerRegistry) Unregister(ctx context.Context, nodeID string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM node_registry WHERE node_id = $1`, nodeID)
	if err != nil {
		return fmt.Errorf("failed to unregister node: %w", err)
	}
	return nil
}
