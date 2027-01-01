package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/manovaspace/gub/server/core/lease"
	"github.com/manovaspace/gub/server/core/room"
)

// GetRoom returns the room in memory. If it is not loaded, GetRoom coordinates
// a single in-flight load per room ID without holding h.mu across session,
// lease, or replay I/O, so unrelated rooms never block on one slow load.
// It returns *RoomOwnedElsewhereError when another node holds the lease.
func (h *Hub) GetRoom(roomID string) (*room.Room, error) {
	for {
		h.mu.Lock()
		if rm, exists := h.rooms[roomID]; exists {
			h.mu.Unlock()
			return rm, nil
		}
		if h.closing {
			h.mu.Unlock()
			return nil, ErrShuttingDown
		}
		if waitCh, inFlight := h.loading[roomID]; inFlight {
			h.mu.Unlock()
			<-waitCh
			continue
		}
		done := make(chan struct{})
		h.loading[roomID] = done
		h.mu.Unlock()

		rm, err := h.loadRoom(roomID)

		h.mu.Lock()
		delete(h.loading, roomID)
		if err == nil {
			if h.closing {
				h.mu.Unlock()
				close(done)
				rm.Close()
				h.releaseLease(roomID, rm.Epoch())
				return nil, ErrShuttingDown
			}
			h.rooms[roomID] = rm
			h.startWorkers(rm)
		}
		h.mu.Unlock()
		close(done)
		return rm, err
	}
}

// loadRoom performs session lookup, lease acquisition, and event replay outside h.mu.
func (h *Hub) loadRoom(roomID string) (*room.Room, error) {
	rs, err := h.sessions.GetRoomByID(roomID)
	if err != nil {
		return nil, err
	}

	g, err := h.reg.Get(rs.GameID)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), leaseOpTimeout)
	defer cancel()
	l, err := h.leases.Acquire(ctx, roomID, h.nodeID, LeaseTTL)
	if err != nil {
		if errors.Is(err, lease.ErrLeaseHeldByOther) {
			return nil, &RoomOwnedElsewhereError{RoomID: roomID, OwnerNode: h.ownerNode(ctx, roomID)}
		}
		return nil, fmt.Errorf("failed to acquire room lease: %w", err)
	}

	rm, err := room.New(room.Config{
		ID:               rs.ID,
		Game:             g,
		Store:            h.store,
		SnapshotInterval: h.snapshotInterval,
		Epoch:            l.Epoch,
	})
	if err != nil {
		h.releaseLease(roomID, l.Epoch)
		return nil, err
	}
	return rm, nil
}

// ownerNode returns the node that holds the room lease, or "" when unknown.
func (h *Hub) ownerNode(ctx context.Context, roomID string) string {
	l, err := h.leases.GetOwner(ctx, roomID)
	if err != nil {
		return ""
	}
	return l.OwnerNode
}

// attach registers a freshly leased room. It refuses when the hub is shutting
// down, and then the caller closes the room and releases the lease.
func (h *Hub) attach(rm *room.Room) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closing {
		return ErrShuttingDown
	}
	h.rooms[rm.ID()] = rm
	h.startWorkers(rm)
	return nil
}

// startWorkers starts the goroutines that keep a leased room alive and forget it
// when it closes. The caller holds h.mu.
func (h *Hub) startWorkers(rm *room.Room) {
	go h.watch(rm)
	go h.heartbeat(rm)
}

// watch forgets a room once it closes, however it closed.
func (h *Hub) watch(rm *room.Room) {
	<-rm.Done()
	h.forget(rm)
}

// heartbeat renews the room lease every LeaseTTL/3. A failed renewal means the
// lease is lost, so the room closes and another node may take it.
func (h *Hub) heartbeat(rm *room.Room) {
	interval := LeaseTTL / 3
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-rm.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), interval)
			_, err := h.leases.Renew(ctx, rm.ID(), h.nodeID, rm.Epoch(), LeaseTTL)
			cancel()
			if err != nil {
				slog.Error("room lease renewal failed; closing room",
					"room", rm.ID(), "epoch", rm.Epoch(), "node", h.nodeID, "err", err)
				rm.Close()
				h.forget(rm)
				return
			}
		}
	}
}

// forget removes a closed room from the hub and releases its lease. It runs
// under h.mu so a concurrent GetRoom cannot take the lease in between. It is
// safe to call more than once, and it does nothing for a room already replaced.
func (h *Hub) forget(rm *room.Room) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rooms[rm.ID()] != rm {
		return
	}
	delete(h.rooms, rm.ID())
	h.releaseLease(rm.ID(), rm.Epoch())
}

// releaseLease gives the lease back. A release that fails (for example because
// another node already took the room) is logged and otherwise ignored.
func (h *Hub) releaseLease(roomID string, epoch int64) {
	ctx, cancel := context.WithTimeout(context.Background(), leaseOpTimeout)
	defer cancel()
	if err := h.leases.Release(ctx, roomID, h.nodeID, epoch); err != nil {
		slog.Warn("room lease release failed", "room", roomID, "epoch", epoch, "node", h.nodeID, "err", err)
	}
}
