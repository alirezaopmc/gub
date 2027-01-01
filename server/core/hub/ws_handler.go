package hub

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"github.com/manovaspace/gub/server/core/event"
	"github.com/manovaspace/gub/server/core/game"
	"github.com/manovaspace/gub/server/core/room"
	"github.com/manovaspace/gub/server/core/session"
	"github.com/manovaspace/gub/server/core/transport"
)

func roomSummary(rs *session.RoomSession) *transport.RoomSummary {
	snap := rs.Snapshot()
	players := make([]transport.RoomPlayer, 0, len(snap.Seats))
	seats := make([]int, 0, len(snap.Seats))
	for s := range snap.Seats {
		seats = append(seats, s)
	}
	sort.Ints(seats)
	for _, s := range seats {
		id := snap.Seats[s]
		m, ok := snap.Members[id]
		if !ok {
			continue
		}
		players = append(players, transport.RoomPlayer{
			ID:        m.ID,
			Name:      m.Name,
			Seat:      m.Seat,
			Role:      m.Role,
			IsHost:    m.ID == snap.HostMember,
			Connected: m.Connected,
		})
	}
	return &transport.RoomSummary{
		ID:           snap.ID,
		Code:         snap.Code,
		GameID:       snap.GameID,
		HostMemberID: snap.HostMember,
		MaxPlayers:   snap.MaxPlayers,
		Started:      snap.Started,
		Players:      players,
	}
}

func sendWithTimeout(ctx context.Context, conn *transport.WSConn, msg transport.ServerMessage) error {
	wctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return conn.Send(wctx, msg)
}

type tokenBucket struct {
	tokens float64
	last   time.Time
	rate   float64
	burst  float64
}

func newTokenBucket(rate, burst float64) *tokenBucket {
	return &tokenBucket{tokens: burst, last: time.Now(), rate: rate, burst: burst}
}

func (b *tokenBucket) allow(now time.Time) bool {
	elapsed := now.Sub(b.last).Seconds()
	b.last = now
	if elapsed > 0 {
		b.tokens += elapsed * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// HandleWebSocket handles incoming WebSocket connections.
func (h *Hub) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := transport.AcceptWS(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Initial handshake: first message is join (or deprecated ?token= when enabled).
	var rs *session.RoomSession
	var member *session.Member
	var authToken string

	if token := r.URL.Query().Get("token"); token != "" {
		if h.disableQueryToken {
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("INVALID_MESSAGE", "Query token auth is disabled; send join message"))
			return
		}
		rs, member, err = h.sessions.AuthenticateToken(token)
		if err != nil || rs == nil || member == nil {
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("AUTH_FAILED", "Invalid session token"))
			return
		}
		authToken = token
	}

	if rs == nil || member == nil {
		hsCtx, hsCancel := context.WithTimeout(ctx, handshakeTimeout)
		msg, err := conn.Receive(hsCtx)
		hsCancel()
		if err != nil {
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("BAD_HANDSHAKE", "Expected join message"))
			return
		}
		if msg.Type != transport.MsgJoin {
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("INVALID_MESSAGE", "First message must be join"))
			return
		}
		if msg.Token == "" {
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("MISSING_TOKEN", "Session token required"))
			return
		}
		rs, member, err = h.sessions.AuthenticateToken(msg.Token)
		if err != nil {
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("AUTH_FAILED", "Invalid session token"))
			return
		}
		authToken = msg.Token
	}

	rm, err := h.GetRoom(rs.ID)
	if err != nil {
		var owned *RoomOwnedElsewhereError
		switch {
		case errors.As(err, &owned):
			if r.Header.Get(ProxiedHeader) != "1" && h.proxyWebSocket(ctx, conn.Raw(), owned.OwnerNode, authToken) {
				return
			}
			msg := "room is owned by another node"
			if owned.OwnerNode != "" {
				msg = "room is owned by node " + owned.OwnerNode
			}
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("ROOM_OWNED_ELSEWHERE", msg))
		case errors.Is(err, ErrShuttingDown):
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("SHUTTING_DOWN", "Server is shutting down; reconnect shortly"))
		default:
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("ROOM_ERROR", "Failed to load room"))
		}
		return
	}

	audience := game.Audience{
		ID:   member.ID,
		Seat: member.Seat,
		Role: member.Role,
	}

	// Subscribe before the welcome view, so no event is missed between them.
	eventsCh, unsubscribe := rm.Subscribe(h.subscriberBuffer)

	h.sessions.SetMemberConnected(rs.ID, member.ID, true)
	defer h.sessions.SetMemberConnected(rs.ID, member.ID, false)

	// Send initial welcome message with current view and sequence number.
	curView, curSeq, err := rm.ViewWithSeq(ctx, audience)
	if err != nil {
		unsubscribe()
		if errors.Is(err, room.ErrRoomClosed) {
			_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("ROOM_CLOSED", "Room closed; reconnect to continue"))
			return
		}
		_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("ROOM_ERROR", "Failed to load room view"))
		return
	}
	welcome := transport.WelcomeMessage(member, curView, audience, curSeq).WithRoom(roomSummary(rs))
	if err := sendWithTimeout(ctx, conn, welcome); err != nil {
		unsubscribe()
		return
	}

	// The pump owns the subscription from here and releases it on exit.
	sendErrCh := make(chan error, 1)
	go func() {
		err := h.pumpEvents(ctx, conn, rs, rm, audience, eventsCh, unsubscribe)
		// Cancelling ends the blocked Receive below, so the connection closes.
		cancel()
		sendErrCh <- err
	}()

	cmdLimiter := newTokenBucket(wsCmdRatePerSec, wsCmdBurst)

	// Loop to receive commands from client
	for {
		select {
		case <-ctx.Done():
			return
		case err := <-sendErrCh:
			_ = err
			return
		default:
			msg, err := conn.Receive(ctx)
			if err != nil {
				return
			}

			switch msg.Type {
			case transport.MsgPing:
				_ = sendWithTimeout(ctx, conn, transport.ServerMessage{Type: transport.MsgPong, Timestamp: time.Now()})

			case transport.MsgCommand:
				if member.Role == game.RoleViewer {
					_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("COMMAND_ERROR", game.ErrUnauthorized.Error()))
					continue
				}
				if !cmdLimiter.allow(time.Now()) {
					_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("RATE_LIMITED", "Too many commands; slow down"))
					continue
				}
				h.sessions.TouchRoom(rs.ID)
				actor := game.Actor{
					ID:   member.ID,
					Seat: member.Seat,
					Role: member.Role,
				}
				cmd := game.Command{
					Type:    msg.CmdType,
					Payload: msg.Payload,
				}
				if err := rm.Dispatch(ctx, actor, cmd); err != nil {
					_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("COMMAND_ERROR", err.Error()))
				}

			case transport.MsgResync:
				v, seq, err := rm.ViewWithSeq(ctx, audience)
				if err != nil {
					if errors.Is(err, room.ErrRoomClosed) {
						_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("ROOM_CLOSED", "Room closed; reconnect to continue"))
						return
					}
					_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("ROOM_ERROR", "Failed to resync room view"))
					continue
				}
				_ = sendWithTimeout(ctx, conn, transport.ViewMessage(v, audience, seq).WithRoom(roomSummary(rs)))
			}
		}
	}
}

// pumpEvents sends one client the room's events, coalescing bursts so at most
// one fresh view is computed and sent per batch. When the room closes the
// client's subscription (it fell behind), the pump subscribes again and sends a
// fresh view. When the room itself has closed, it sends ROOM_CLOSED and returns.
func (h *Hub) pumpEvents(ctx context.Context, conn *transport.WSConn, rs *session.RoomSession, rm *room.Room, aud game.Audience, ch <-chan event.StoredEvent, unsubscribe func()) error {
	defer func() { unsubscribe() }()

	pushView := func(seqPtr *int64) error {
		v, seq, err := rm.ViewWithSeq(ctx, aud)
		if err != nil {
			if errors.Is(err, room.ErrRoomClosed) {
				_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("ROOM_CLOSED", "Room closed; reconnect to continue"))
				return room.ErrRoomClosed
			}
			slog.Warn("failed to compute room view for push", "room", rm.ID(), "err", err)
			return nil
		}
		if seq > *seqPtr {
			*seqPtr = seq
		}
		return sendWithTimeout(ctx, conn, transport.ViewMessage(v, aud, seq).WithRoom(roomSummary(rs)))
	}

	var lastSeq int64
	for {
		select {
		case <-ctx.Done():
			return nil

		case ev, ok := <-ch:
			if !ok {
				if roomClosed(rm) {
					_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("ROOM_CLOSED", "Room closed; reconnect to continue"))
					return room.ErrRoomClosed
				}
				unsubscribe()
				ch, unsubscribe = rm.Subscribe(h.subscriberBuffer)
				if err := pushView(&lastSeq); err != nil {
					return err
				}
				slog.Info("client resynced after slow subscriber close", "room", rm.ID(), "seq", lastSeq)
				continue
			}

			batch := make([]event.StoredEvent, 1, maxDrainBatch)
			batch[0] = ev
		drain:
			for len(batch) < maxDrainBatch {
				select {
				case next, ok := <-ch:
					if !ok {
						if roomClosed(rm) {
							_ = sendWithTimeout(ctx, conn, transport.ErrorMessage("ROOM_CLOSED", "Room closed; reconnect to continue"))
							return room.ErrRoomClosed
						}
						unsubscribe()
						ch, unsubscribe = rm.Subscribe(h.subscriberBuffer)
						break drain
					}
					batch = append(batch, next)
				default:
					break drain
				}
			}

			for _, item := range batch {
				if item.Seq > lastSeq {
					lastSeq = item.Seq
				}
				if err := sendWithTimeout(ctx, conn, transport.EventMessage(item)); err != nil {
					return err
				}
			}

			if err := pushView(&lastSeq); err != nil {
				return err
			}
		}
	}
}

// roomClosed reports whether the room has closed.
func roomClosed(rm *room.Room) bool {
	select {
	case <-rm.Done():
		return true
	default:
		return false
	}
}
