package hub

import (
	"context"
	"errors"
	"sync"
)

// ErrNodeNotFound is returned when a peer node has no registered internal URL.
var ErrNodeNotFound = errors.New("node not found")

// PeerRegistry tracks active server nodes and their internal HTTP base URLs so
// requests for a room owned by another node can be proxied transparently.
type PeerRegistry interface {
	Register(ctx context.Context, nodeID, internalURL string) error
	Lookup(ctx context.Context, nodeID string) (string, error)
	Unregister(ctx context.Context, nodeID string) error
}

// MemPeerRegistry is an in-memory PeerRegistry for tests and single-node dev.
type MemPeerRegistry struct {
	mu    sync.RWMutex
	nodes map[string]string
}

func NewMemPeerRegistry() *MemPeerRegistry {
	return &MemPeerRegistry{nodes: make(map[string]string)}
}

func (m *MemPeerRegistry) Register(_ context.Context, nodeID, internalURL string) error {
	m.mu.Lock()
	m.nodes[nodeID] = internalURL
	m.mu.Unlock()
	return nil
}

func (m *MemPeerRegistry) Lookup(_ context.Context, nodeID string) (string, error) {
	m.mu.RLock()
	url, ok := m.nodes[nodeID]
	m.mu.RUnlock()
	if !ok {
		return "", ErrNodeNotFound
	}
	return url, nil
}

func (m *MemPeerRegistry) Unregister(_ context.Context, nodeID string) error {
	m.mu.Lock()
	delete(m.nodes, nodeID)
	m.mu.Unlock()
	return nil
}
