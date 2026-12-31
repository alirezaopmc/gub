package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/manovaspace/gub/server/core/transport"
)

// ProxiedHeader marks requests forwarded between gub-server nodes so loops are rejected.
const ProxiedHeader = "X-Gub-Proxied"

// StartPeerHeartbeat registers this node's internal URL in the peer registry,
// refreshes it periodically, and unregisters on context cancellation.
func (h *Hub) StartPeerHeartbeat(ctx context.Context, internalURL string, interval time.Duration) {
	if h.peers == nil || strings.TrimSpace(internalURL) == "" || interval <= 0 {
		return
	}
	if err := h.peers.Register(ctx, h.nodeID, internalURL); err != nil {
		slog.Warn("peer registration failed", "node", h.nodeID, "err", err)
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		defer func() {
			uctx, cancel := context.WithTimeout(context.Background(), leaseOpTimeout)
			defer cancel()
			_ = h.peers.Unregister(uctx, h.nodeID)
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				rctx, cancel := context.WithTimeout(ctx, leaseOpTimeout)
				if err := h.peers.Register(rctx, h.nodeID, internalURL); err != nil {
					slog.Warn("peer heartbeat failed", "node", h.nodeID, "err", err)
				}
				cancel()
			}
		}
	}()
}

// ProxyHTTP forwards an HTTP request (such as POST /api/rooms/start) to the node
// owning the room. It returns false when no peer target is available or when the
// request was already proxied.
func (h *Hub) ProxyHTTP(w http.ResponseWriter, r *http.Request, ownerNode string) bool {
	if h.peers == nil || ownerNode == "" || ownerNode == h.nodeID || r.Header.Get(ProxiedHeader) == "1" {
		return false
	}
	rawTarget, err := h.peers.Lookup(r.Context(), ownerNode)
	if err != nil {
		return false
	}
	target, err := url.Parse(rawTarget)
	if err != nil || target.Host == "" {
		return false
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origDirector(req)
		req.Header.Set(ProxiedHeader, "1")
	}
	proxy.ServeHTTP(w, r)
	return true
}

// proxyWebSocket relays a client WebSocket connection to the owning peer node.
// It returns true if the proxy session ran (caller should return), or false if
// no peer target could be dialed.
func (h *Hub) proxyWebSocket(ctx context.Context, clientWS *websocket.Conn, ownerNode, token string) bool {
	if h.peers == nil || ownerNode == "" || ownerNode == h.nodeID {
		return false
	}
	rawTarget, err := h.peers.Lookup(ctx, ownerNode)
	if err != nil {
		return false
	}
	target, err := url.Parse(rawTarget)
	if err != nil || target.Host == "" {
		return false
	}
	switch target.Scheme {
	case "https":
		target.Scheme = "wss"
	case "http":
		target.Scheme = "ws"
	}
	target.Path = "/ws"
	target.RawQuery = ""

	dialCtx, cancel := context.WithTimeout(ctx, leaseOpTimeout)
	defer cancel()
	headers := http.Header{}
	headers.Set(ProxiedHeader, "1")
	peerWS, _, err := websocket.Dial(dialCtx, target.String(), &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		slog.Warn("peer websocket dial failed", "owner", ownerNode, "err", err)
		return false
	}
	defer peerWS.Close(websocket.StatusNormalClosure, "closing proxy")
	peerWS.SetReadLimit(transport.MaxReadBytes)

	joinBytes, _ := json.Marshal(transport.ClientMessage{Type: transport.MsgJoin, Token: token})
	if err := peerWS.Write(dialCtx, websocket.MessageText, joinBytes); err != nil {
		slog.Warn("peer websocket join send failed", "owner", ownerNode, "err", err)
		return false
	}

	relayCtx, relayCancel := context.WithCancel(ctx)
	defer relayCancel()

	errCh := make(chan error, 2)
	pump := func(src, dst *websocket.Conn) {
		for {
			typ, data, err := src.Read(relayCtx)
			if err != nil {
				errCh <- err
				return
			}
			wctx, wcancel := context.WithTimeout(relayCtx, writeTimeout)
			err = dst.Write(wctx, typ, data)
			wcancel()
			if err != nil {
				errCh <- err
				return
			}
		}
	}
	go pump(clientWS, peerWS)
	go pump(peerWS, clientWS)
	<-errCh
	return true
}
