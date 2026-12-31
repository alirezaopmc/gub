package hub_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/manovaspace/gub/server/core/event"
	"github.com/manovaspace/gub/server/core/hub"
	"github.com/manovaspace/gub/server/core/lease"
	"github.com/manovaspace/gub/server/core/registry"
	"github.com/manovaspace/gub/server/core/session"
	"github.com/manovaspace/gub/server/core/transport"
)

func TestHubMultiNodeWebSocketAndHTTPProxy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	reg := registry.New()
	if err := reg.Register(&clickerGame{}); err != nil {
		t.Fatalf("register: %v", err)
	}
	sharedStore := event.NewMemStore()
	sharedSessions := session.NewManager()
	sharedLeases := lease.NewMemManager()
	sharedPeers := hub.NewMemPeerRegistry()

	hubA := hub.New(hub.Config{
		NodeID:   "node-a",
		Registry: reg,
		Sessions: sharedSessions,
		Store:    sharedStore,
		Leases:   sharedLeases,
		Peers:    sharedPeers,
	})
	hubB := hub.New(hub.Config{
		NodeID:   "node-b",
		Registry: reg,
		Sessions: sharedSessions,
		Store:    sharedStore,
		Leases:   sharedLeases,
		Peers:    sharedPeers,
	})

	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws":
			hubA.HandleWebSocket(w, r)
		case "/api/rooms/start":
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if err := hubA.StartRoom(r.Context(), token); err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srvA.Close()

	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws":
			hubB.HandleWebSocket(w, r)
		case "/api/rooms/start":
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if err := hubB.StartRoom(r.Context(), token); err != nil {
				if owned, ok := err.(*hub.RoomOwnedElsewhereError); ok && hubB.ProxyHTTP(w, r, owned.OwnerNode) {
					return
				}
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srvB.Close()

	if err := sharedPeers.Register(ctx, "node-a", srvA.URL); err != nil {
		t.Fatalf("register peer a: %v", err)
	}
	if err := sharedPeers.Register(ctx, "node-b", srvB.URL); err != nil {
		t.Fatalf("register peer b: %v", err)
	}

	// Create room on Node A (acquires lease for node-a).
	resp, err := hubA.CreateRoom(ctx, hub.CreateRoomRequest{
		GameID:     "clicker",
		HostName:   "Alice",
		MaxPlayers: 2,
	})
	if err != nil {
		t.Fatalf("create on A: %v", err)
	}

	// Start room through Node B: must transparently proxy to Node A.
	req, _ := http.NewRequest(http.MethodPost, srvB.URL+"/api/rooms/start", nil)
	req.Header.Set("Authorization", "Bearer "+resp.Token)
	httpResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("start via B: %v", err)
	}
	httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusNoContent {
		t.Fatalf("start via B status = %d, want 204", httpResp.StatusCode)
	}

	// Connect WebSocket to Node B: must transparently relay to Node A!
	dialCtx, dialCancel := context.WithTimeout(ctx, 3*time.Second)
	defer dialCancel()
	wsURL := "ws" + strings.TrimPrefix(srvB.URL, "http") + "/ws"
	ws, _, err := websocket.Dial(dialCtx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial B ws: %v", err)
	}
	defer ws.Close(websocket.StatusNormalClosure, "")

	if err := writeWSJSON(dialCtx, ws, transport.ClientMessage{Type: transport.MsgJoin, Token: resp.Token}); err != nil {
		t.Fatalf("send join via B: %v", err)
	}
	var welcome transport.ServerMessage
	if err := readWSJSON(dialCtx, ws, &welcome); err != nil {
		t.Fatalf("read welcome via B: %v", err)
	}
	if welcome.Type != transport.MsgWelcome || welcome.Seq != 1 {
		t.Fatalf("unexpected welcome via B: %+v", welcome)
	}

	if err := writeWSJSON(dialCtx, ws, transport.ClientMessage{Type: transport.MsgCommand, CmdType: "click"}); err != nil {
		t.Fatalf("send command via B: %v", err)
	}
	var evMsg transport.ServerMessage
	if err := readWSJSON(dialCtx, ws, &evMsg); err != nil {
		t.Fatalf("read event via B: %v", err)
	}
	if evMsg.Type != transport.MsgEvent || evMsg.Seq != 2 {
		t.Errorf("expected proxied click event at seq 2, got %+v", evMsg)
	}
}
