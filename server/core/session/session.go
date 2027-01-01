package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/manovaspace/gub/server/core/game"
)

var (
	ErrRoomNotFound      = errors.New("room not found")
	ErrRoomFull          = errors.New("room is full of players")
	ErrTooManyViewers    = errors.New("room viewer limit reached")
	ErrInvalidToken      = errors.New("invalid or expired session token")
	ErrSeatOccupied      = errors.New("seat already occupied")
	ErrInvalidSeatIndex  = errors.New("invalid seat index")
	ErrRoomStarted       = errors.New("room already started")
	ErrInvalidName       = errors.New("name must be 1-32 characters without control characters")
	ErrInvalidRole       = errors.New("role must be player or viewer")
	ErrInvalidMaxPlayers = errors.New("max players must be between 1 and 16")
	ErrTooManyRooms      = errors.New("too many active rooms")
	ErrCodeExhausted     = errors.New("could not allocate a unique room code")
)

const (
	codeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ" // 32 chars, no 0/O, 1/I
	codeLength   = 5

	// maxCodeAttempts bounds the join-code uniqueness loop.
	maxCodeAttempts = 100
	// maxRooms caps the number of rooms tracked at once.
	maxRooms = 10000
	// maxViewersPerRoom caps viewer sessions attached to a single room.
	maxViewersPerRoom = 20
	// maxNameRunes is the longest accepted player or host name.
	maxNameRunes = 32
	// minMaxPlayers and maxMaxPlayers bound a room's seat count.
	minMaxPlayers = 1
	maxMaxPlayers = 16

	// repoTimeout bounds one repository call. Manager methods take no context.
	repoTimeout = 5 * time.Second
)

func GenerateJoinCode() string {
	b := make([]byte, codeLength)
	for i := 0; i < codeLength; i++ {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		b[i] = codeAlphabet[n.Int64()]
	}
	return string(b)
}

// uniqueCode draws codes from gen until taken reports false, giving up after
// maxCodeAttempts draws.
func uniqueCode(gen func() string, taken func(string) bool) (string, error) {
	for i := 0; i < maxCodeAttempts; i++ {
		c := gen()
		if !taken(c) {
			return c, nil
		}
	}
	return "", ErrCodeExhausted
}

// normalizeName trims a name and validates it: 1..32 runes, no control characters.
func normalizeName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || !utf8.ValidString(n) || utf8.RuneCountInString(n) > maxNameRunes {
		return "", ErrInvalidName
	}
	for _, r := range n {
		if unicode.IsControl(r) {
			return "", ErrInvalidName
		}
	}
	return n, nil
}

func normalizeCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func GenerateSecretToken() (token string, hash string) {
	bytes := make([]byte, 32)
	_, _ = rand.Read(bytes)
	token = hex.EncodeToString(bytes)
	h := sha256.Sum256([]byte(token))
	hash = hex.EncodeToString(h[:])
	return token, hash
}

func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

type Member struct {
	ID        string    `json:"id"`
	RoomID    string    `json:"roomId"`
	Name      string    `json:"name"`
	Seat      int       `json:"seat"` // -1 for viewer
	Role      game.Role `json:"role"`
	TokenHash string    `json:"-"`
	Connected bool      `json:"connected"`
	LastSeen  time.Time `json:"lastSeen"`
}

// RoomSession's mutable fields are guarded by mu. Member fields that change
// after creation (Connected, LastSeen) are also guarded by the owning room's mu.
// config and seed are set once when the room is created or loaded.
type RoomSession struct {
	ID           string             `json:"id"`
	Code         string             `json:"code"`
	GameID       string             `json:"gameId"`
	HostMember   string             `json:"hostMemberId"`
	MaxPlayers   int                `json:"maxPlayers"`
	Started      bool               `json:"started"`
	Members      map[string]*Member `json:"members"` // memberID -> Member
	Seats        map[int]string     `json:"seats"`   // seatIndex -> memberID
	config       json.RawMessage
	seed         int64
	lastActivity time.Time
	mu           sync.RWMutex
}

// Manager holds rooms and tokens for this node. With a Repository, every
// creation, join, start and removal is written through, and a lookup that
// misses the cache loads the room from the Repository.
//
// Lock order: m.mu before rs.mu. Repository calls may run under rs.mu, but
// never under m.mu.
type Manager struct {
	mu            sync.RWMutex
	repo          Repository
	roomsByID     map[string]*RoomSession
	roomsByCode   map[string]*RoomSession
	tokenToMember map[string]*Member // tokenHash -> Member
	connCounts    map[string]int     // memberID -> active WebSocket count
	maxViewers    int
}

// NewManager returns a Manager that keeps all state in memory.
func NewManager() *Manager {
	return NewManagerWithRepo(nil)
}

// NewManagerWithRepo returns a Manager that persists through repo. A nil repo
// behaves exactly like NewManager.
func NewManagerWithRepo(repo Repository) *Manager {
	return &Manager{
		repo:          repo,
		roomsByID:     make(map[string]*RoomSession),
		roomsByCode:   make(map[string]*RoomSession),
		tokenToMember: make(map[string]*Member),
		connCounts:    make(map[string]int),
		maxViewers:    maxViewersPerRoom,
	}
}

// SetMaxViewersPerRoom overrides the per-room viewer cap (default 20).
func (m *Manager) SetMaxViewersPerRoom(limit int) {
	if limit <= 0 {
		limit = maxViewersPerRoom
	}
	m.mu.Lock()
	m.maxViewers = limit
	m.mu.Unlock()
}

func repoContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), repoTimeout)
}

// Snapshot returns a deep copy of the room taken under rs.mu. The copy has
// its own zero mutex and is safe to encode to JSON or mutate without affecting rs.
func (rs *RoomSession) Snapshot() *RoomSession {
	rs.mu.RLock()
	defer rs.mu.RUnlock()

	out := &RoomSession{
		ID:         rs.ID,
		Code:       rs.Code,
		GameID:     rs.GameID,
		HostMember: rs.HostMember,
		MaxPlayers: rs.MaxPlayers,
		Started:    rs.Started,
		Members:    make(map[string]*Member, len(rs.Members)),
		Seats:      make(map[int]string, len(rs.Seats)),
		config:     rs.config,
		seed:       rs.seed,
	}
	for id, member := range rs.Members {
		cp := *member
		out.Members[id] = &cp
	}
	for seat, id := range rs.Seats {
		out.Seats[seat] = id
	}
	return out
}

// Settings returns the game config and seed chosen when the room was created.
// They are passed to Game.Setup when the room starts.
func (rs *RoomSession) Settings() (json.RawMessage, int64) {
	rs.mu.RLock()
	defer rs.mu.RUnlock()
	return rs.config, rs.seed
}

// SeatIndexes returns the occupied player seat indexes in ascending order.
func (rs *RoomSession) SeatIndexes() []int {
	rs.mu.RLock()
	defer rs.mu.RUnlock()

	out := make([]int, 0, len(rs.Seats))
	for s := range rs.Seats {
		out = append(out, s)
	}
	sort.Ints(out)
	return out
}
