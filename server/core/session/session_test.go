package session_test

import (
	"testing"

	"github.com/manovaspace/gub/server/core/game"
	"github.com/manovaspace/gub/server/core/session"
)

func TestSessionManager(t *testing.T) {
	mgr := session.NewManager()

	// 1. Host creates room
	rs, host, hostToken, err := mgr.CreateRoom("skull-king", "Host Alice", 3)
	if err != nil {
		t.Fatalf("failed to create room: %v", err)
	}
	if host.Seat != 0 || host.Role != game.RoleHost {
		t.Errorf("unexpected host member: %+v", host)
	}
	if len(rs.Code) != 5 {
		t.Errorf("expected 5-char code, got %s", rs.Code)
	}

	// 2. Auth host token
	authRS, authMember, err := mgr.AuthenticateToken(hostToken)
	if err != nil {
		t.Fatalf("auth token failed: %v", err)
	}
	if authRS.ID != rs.ID || authMember.ID != host.ID {
		t.Errorf("auth mismatch: got room %s member %s", authRS.ID, authMember.ID)
	}

	// 3. Player 2 joins
	rs2, p2, p2Token, err := mgr.JoinRoom(rs.Code, "Bob", game.RolePlayer)
	if err != nil {
		t.Fatalf("p2 join failed: %v", err)
	}
	if p2.Seat != 1 {
		t.Errorf("expected p2 seat 1, got %d", p2.Seat)
	}
	_ = rs2
	_ = p2Token

	// 4. Player 3 joins
	_, p3, _, err := mgr.JoinRoom(rs.Code, "Charlie", game.RolePlayer)
	if err != nil {
		t.Fatalf("p3 join failed: %v", err)
	}
	if p3.Seat != 2 {
		t.Errorf("expected p3 seat 2, got %d", p3.Seat)
	}

	// 5. Room is full for players (maxPlayers = 3)
	_, _, _, err = mgr.JoinRoom(rs.Code, "Dave", game.RolePlayer)
	if err != session.ErrRoomFull {
		t.Errorf("expected ErrRoomFull, got %v", err)
	}

	// 6. Viewer can still join (seat -1)
	_, viewer, viewerToken, err := mgr.JoinRoom(rs.Code, "Table TV", game.RoleViewer)
	if err != nil {
		t.Fatalf("viewer join failed: %v", err)
	}
	if viewer.Seat != -1 || viewer.Role != game.RoleViewer {
		t.Errorf("unexpected viewer member: %+v", viewer)
	}

	// 7. Viewer token auth
	_, vAuth, err := mgr.AuthenticateToken(viewerToken)
	if err != nil {
		t.Fatalf("auth viewer failed: %v", err)
	}
	if vAuth.ID != viewer.ID {
		t.Errorf("viewer auth ID mismatch")
	}

	// 8. Bad token
	if _, _, err := mgr.AuthenticateToken("invalid-token"); err != session.ErrInvalidToken {
		t.Errorf("expected ErrInvalidToken, got %v", err)
	}

	// 9. Privileged or unknown roles cannot join through JoinRoom
	for _, badRole := range []game.Role{game.RoleHost, game.RoleSystem, game.RoleBot, ""} {
		if _, _, _, err := mgr.JoinRoom(rs.Code, "Eve", badRole); err != session.ErrInvalidRole {
			t.Errorf("JoinRoom role=%q: expected ErrInvalidRole, got %v", badRole, err)
		}
	}
}

func TestViewerCapPresenceAndPrune(t *testing.T) {
	mgr := session.NewManager()
	rs, host, _, err := mgr.CreateRoom("skull-king", "Alice", 3)
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Presence is ref-counted across multiple connections/tabs.
	mgr.SetMemberConnected(rs.ID, host.ID, true)
	mgr.SetMemberConnected(rs.ID, host.ID, true)
	mgr.SetMemberConnected(rs.ID, host.ID, false)
	if !rs.Snapshot().Members[host.ID].Connected {
		t.Errorf("expected host still connected with 1 active tab")
	}
	mgr.SetMemberConnected(rs.ID, host.ID, false)
	if rs.Snapshot().Members[host.ID].Connected {
		t.Errorf("expected host disconnected after last tab closed")
	}

	// Room viewer cap is enforced.
	for i := 0; i < 20; i++ {
		if _, _, _, err := mgr.JoinRoom(rs.Code, "Viewer", game.RoleViewer); err != nil {
			t.Fatalf("viewer %d join failed: %v", i, err)
		}
	}
	if _, _, _, err := mgr.JoinRoom(rs.Code, "Overflow", game.RoleViewer); err != session.ErrTooManyViewers {
		t.Errorf("expected ErrTooManyViewers, got %v", err)
	}

	// Active rooms skipped by prune; inactive rooms evicted.
	if pruned := mgr.PruneInactiveRooms(0, nil); pruned != 0 {
		t.Errorf("expected 0 pruned for maxIdle=0, got %d", pruned)
	}
	if pruned := mgr.PruneInactiveRooms(1, func(id string) bool { return id == rs.ID }); pruned != 0 {
		t.Errorf("expected skipped room not pruned, got %d", pruned)
	}
}
