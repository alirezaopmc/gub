package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/manovaspace/gub/server/core/event"
	"github.com/manovaspace/gub/server/core/game"
	"github.com/manovaspace/gub/server/core/lease"
	"github.com/manovaspace/gub/server/core/registry"
	"github.com/manovaspace/gub/server/core/room"
	"github.com/manovaspace/gub/server/core/session"
)

// LeaseTTL is how long a room lease lasts without a heartbeat. The owner renews
// it every LeaseTTL/3. If it cannot, another node may adopt the room, so the
// room closes.
const LeaseTTL = 30 * time.Second

const (
	// leaseOpTimeout bounds one lease call (acquire, renew or release).
	leaseOpTimeout = 5 * time.Second
	// handshakeTimeout bounds waiting for the client's initial join message.
	handshakeTimeout = 10 * time.Second
	// writeTimeout bounds each WebSocket send so a stalled socket cannot block fan-out.
	writeTimeout = 5 * time.Second
	// maxDrainBatch bounds how many queued events are coalesced into one view push.
	maxDrainBatch = 16
	// wsCmdRatePerSec and wsCmdBurst cap inbound commands per WebSocket connection.
	wsCmdRatePerSec = 20.0
	wsCmdBurst      = 40.0
	// defaultSubscriberBuffer is the per-client event buffer. A client whose
	// buffer fills is closed by the room and resyncs.
	defaultSubscriberBuffer = 32
)

var (
	ErrGameNotRegistered  = errors.New("game not registered")
	ErrInvalidPlayerCount = errors.New("player count outside the game's allowed range")
	// ErrRoomOwnedElsewhere is returned when another node holds the room lease.
	// Use errors.As with *RoomOwnedElsewhereError to read the owner node.
	ErrRoomOwnedElsewhere = errors.New("room is owned by another node")
	// ErrShuttingDown is returned for new rooms and room loads once Shutdown has started.
	ErrShuttingDown = errors.New("server is shutting down")
)

// RoomOwnedElsewhereError names the node that holds the room lease. OwnerNode is
// empty when the owner could not be read.
type RoomOwnedElsewhereError struct {
	RoomID    string
	OwnerNode string
}

func (e *RoomOwnedElsewhereError) Error() string {
	if e.OwnerNode == "" {
		return fmt.Sprintf("room %s is owned by another node", e.RoomID)
	}
	return fmt.Sprintf("room %s is owned by node %s", e.RoomID, e.OwnerNode)
}

func (e *RoomOwnedElsewhereError) Is(target error) bool {
	return target == ErrRoomOwnedElsewhere
}

type Config struct {
	NodeID           string
	Registry         *registry.Registry
	Sessions         *session.Manager
	Store            event.Store
	Leases           lease.Manager
	SnapshotInterval int64
	// SubscriberBuffer is the event buffer per WebSocket client. Zero means 32.
	SubscriberBuffer int
	// DisableQueryToken rejects ?token= WebSocket auth so tokens stay out of proxy logs.
	DisableQueryToken bool
	// Peers resolves owner node IDs to internal HTTP URLs for transparent proxying.
	Peers PeerRegistry
}

type Hub struct {
	nodeID            string
	reg               *registry.Registry
	sessions          *session.Manager
	store             event.Store
	leases            lease.Manager
	peers             PeerRegistry
	snapshotInterval  int64
	subscriberBuffer  int
	disableQueryToken bool

	// mu guards rooms, loading, and closing. Every room in rooms holds this node's lease.
	// Never hold mu across database, lease, or replay I/O.
	mu      sync.RWMutex
	rooms   map[string]*room.Room
	loading map[string]chan struct{}
	closing bool
}

func New(cfg Config) *Hub {
	if cfg.Registry == nil {
		cfg.Registry = registry.Default
	}
	if cfg.Sessions == nil {
		cfg.Sessions = session.NewManager()
	}
	if cfg.Store == nil {
		cfg.Store = event.NewMemStore()
	}
	if cfg.Leases == nil {
		cfg.Leases = lease.NewMemManager()
	}
	if cfg.SnapshotInterval <= 0 {
		cfg.SnapshotInterval = 20
	}
	if cfg.SubscriberBuffer <= 0 {
		cfg.SubscriberBuffer = defaultSubscriberBuffer
	}

	return &Hub{
		nodeID:            cfg.NodeID,
		reg:               cfg.Registry,
		sessions:          cfg.Sessions,
		store:             cfg.Store,
		leases:            cfg.Leases,
		peers:             cfg.Peers,
		snapshotInterval:  cfg.SnapshotInterval,
		subscriberBuffer:  cfg.SubscriberBuffer,
		disableQueryToken: cfg.DisableQueryToken,
		rooms:             make(map[string]*room.Room),
		loading:           make(map[string]chan struct{}),
	}
}

type CreateRoomRequest struct {
	GameID     string          `json:"gameId"`
	HostName   string          `json:"hostName"`
	MaxPlayers int             `json:"maxPlayers"`
	Config     json.RawMessage `json:"config"`
}

type JoinRoomRequest struct {
	RoomCode string    `json:"roomCode"`
	Name     string    `json:"name"`
	Role     game.Role `json:"role"`
}

type RoomResponse struct {
	Room   *session.RoomSession `json:"room"`
	Member *session.Member      `json:"member"`
	Token  string               `json:"token"`
}

func (h *Hub) CreateRoom(ctx context.Context, req CreateRoomRequest) (*RoomResponse, error) {
	if h.isClosing() {
		return nil, ErrShuttingDown
	}

	g, err := h.reg.Get(req.GameID)
	if err != nil {
		return nil, ErrGameNotRegistered
	}

	maxPlayers := req.MaxPlayers
	if maxPlayers <= 0 {
		maxPlayers = g.Def().MaxPlayers
	}
	if err := checkPlayerCount(g.Def(), maxPlayers); err != nil {
		return nil, err
	}

	// The config and seed are persisted with the room, so a room loaded later
	// (after a restart or on another node) starts with the same settings.
	rs, host, token, err := h.sessions.CreateRoomWithSettings(req.GameID, req.HostName, maxPlayers, req.Config, time.Now().UnixNano())
	if err != nil {
		return nil, err
	}

	l, err := h.leases.Acquire(ctx, rs.ID, h.nodeID, LeaseTTL)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire room lease: %w", err)
	}

	// Initialize active room actor. It starts in the lobby until StartRoom.
	rm, err := room.New(room.Config{
		ID:               rs.ID,
		Game:             g,
		Store:            h.store,
		SnapshotInterval: h.snapshotInterval,
		Epoch:            l.Epoch,
	})
	if err != nil {
		h.releaseLease(rs.ID, l.Epoch)
		return nil, fmt.Errorf("failed to create room actor: %w", err)
	}

	if err := h.attach(rm); err != nil {
		rm.Close()
		h.releaseLease(rs.ID, l.Epoch)
		return nil, err
	}

	return &RoomResponse{
		Room:   rs,
		Member: host,
		Token:  token,
	}, nil
}

// StartRoom starts the room hosted by the member behind token. Only the host
// may start, and only once. The roster is locked by the session when the room
// starts, so players can no longer join while viewers still can.
func (h *Hub) StartRoom(ctx context.Context, token string) error {
	rs, member, err := h.sessions.AuthenticateToken(token)
	if err != nil {
		return err
	}
	if member.Role != game.RoleHost {
		return game.ErrUnauthorized
	}

	// Refresh roster from Postgres (if configured) so joins on other nodes are included.
	if refreshed, err := h.sessions.RefreshRoomByID(rs.ID); err == nil {
		rs = refreshed
	}

	g, err := h.reg.Get(rs.GameID)
	if err != nil {
		return ErrGameNotRegistered
	}
	if err := checkPlayerCount(g.Def(), len(rs.SeatIndexes())); err != nil {
		return err
	}

	rm, err := h.GetRoom(rs.ID)
	if err != nil {
		return err
	}

	// MarkStarted locks the roster. Joins check the same flag under the session
	// lock, so the seats read after it are final.
	if err := h.sessions.MarkStarted(rs.ID); err != nil {
		return err
	}
	started := false
	defer func() {
		if !started {
			_ = h.sessions.UnmarkStarted(rs.ID)
		}
	}()
	seats := rs.SeatIndexes()
	if err := checkPlayerCount(g.Def(), len(seats)); err != nil {
		return err
	}

	// The config and seed come from the session, which loads them from the
	// Repository for a room this node did not create.
	config, seed := rs.Settings()
	if err := rm.Start(ctx, seats, config, seed); err != nil {
		return err
	}
	started = true
	return nil
}

func checkPlayerCount(def game.GameDef, n int) error {
	if n < def.MinPlayers || n > def.MaxPlayers {
		return fmt.Errorf("%w: have %d, need %d to %d", ErrInvalidPlayerCount, n, def.MinPlayers, def.MaxPlayers)
	}
	return nil
}

func (h *Hub) JoinRoom(_ context.Context, req JoinRoomRequest) (*RoomResponse, error) {
	role := req.Role
	if role == "" {
		role = game.RolePlayer
	}
	if role != game.RolePlayer && role != game.RoleViewer {
		return nil, session.ErrInvalidRole
	}

	rs, member, token, err := h.sessions.JoinRoom(req.RoomCode, req.Name, role)
	if err != nil {
		return nil, err
	}

	h.mu.RLock()
	rm, exists := h.rooms[rs.ID]
	h.mu.RUnlock()
	if exists {
		rm.Notify(game.Event{
			Type:  "lobby_updated",
			Actor: game.Actor{ID: member.ID, Seat: member.Seat, Role: member.Role},
			Payload: map[string]any{
				"memberId": member.ID,
				"name":     member.Name,
				"seat":     member.Seat,
				"role":     member.Role,
			},
		})
	}

	return &RoomResponse{
		Room:   rs,
		Member: member,
		Token:  token,
	}, nil
}

func (h *Hub) isClosing() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.closing
}

func (h *Hub) hasRoom(roomID string) bool {
	h.mu.RLock()
	_, exists := h.rooms[roomID]
	h.mu.RUnlock()
	return exists
}

// StartReaper periodically evicts inactive room entries from the session cache
// while keeping any room with a live actor in memory untouched.
func (h *Hub) StartReaper(ctx context.Context, interval, maxIdle time.Duration) {
	if interval <= 0 || maxIdle <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if pruned := h.sessions.PruneInactiveRooms(maxIdle, h.hasRoom); pruned > 0 {
					slog.Info("pruned inactive room sessions from cache", "count", pruned, "node", h.nodeID)
				}
			}
		}
	}()
}

// Shutdown drains the hub. It refuses new rooms and room loads, closes every room
// (each saves a snapshot) and releases the leases. It returns ctx.Err() if the
// context ends first. Leases of rooms still closing then expire on their own.
func (h *Hub) Shutdown(ctx context.Context) error {
	h.mu.Lock()
	h.closing = true
	rooms := make([]*room.Room, 0, len(h.rooms))
	for _, rm := range h.rooms {
		rooms = append(rooms, rm)
	}
	h.mu.Unlock()

	done := make(chan struct{})
	var wg sync.WaitGroup
	for _, rm := range rooms {
		wg.Add(1)
		go func(rm *room.Room) {
			defer wg.Done()
			rm.Close()
			h.forget(rm)
		}(rm)
	}
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		slog.Info("hub drained", "rooms", len(rooms), "node", h.nodeID)
		return nil
	case <-ctx.Done():
		return fmt.Errorf("hub shutdown: %w", ctx.Err())
	}
}
