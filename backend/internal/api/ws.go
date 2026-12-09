package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"pulsegate/internal/store"
)

// Hub subscribes to Redis once and fans events out to WebSocket clients.
type Hub struct {
	rdb     *store.Redis
	mu      sync.Mutex
	clients map[chan []byte]struct{}
}

// NewHub builds an idle hub.
func NewHub(rdb *store.Redis) *Hub {
	return &Hub{rdb: rdb, clients: map[chan []byte]struct{}{}}
}

// Run forwards events until ctx ends, resubscribing if Redis drops.
func (h *Hub) Run(ctx context.Context) {
	for ctx.Err() == nil {
		sub := h.rdb.C.Subscribe(ctx, store.EventsChannel)
		for msg := range sub.Channel() {
			h.broadcast([]byte(msg.Payload))
		}
		sub.Close()
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (h *Hub) broadcast(b []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c <- b:
		default: // slow client: drop this message rather than block everyone
		}
	}
}

func (h *Hub) add() chan []byte {
	c := make(chan []byte, 64)
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	return c
}

func (h *Hub) remove(c chan []byte) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

// Clients is the number of connected dashboards.
func (h *Hub) Clients() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

func (s *Server) ws(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.parseToken(r.URL.Query().Get("token")); !ok {
		writeError(w, 401, "unauthorized", "invalid or expired token")
		return
	}
	opts := &websocket.AcceptOptions{}
	if s.corsOrigin == "*" {
		opts.InsecureSkipVerify = true
	} else {
		for _, o := range strings.Split(s.corsOrigin, ",") {
			o = strings.TrimSpace(o)
			o = strings.TrimPrefix(strings.TrimPrefix(o, "https://"), "http://")
			opts.OriginPatterns = append(opts.OriginPatterns, o)
		}
	}
	conn, err := websocket.Accept(w, r, opts)
	if err != nil {
		slog.Warn("ws accept", "err", err)
		return
	}
	defer conn.CloseNow()
	ctx := conn.CloseRead(r.Context()) // we only send; this also handles pings and close frames
	ch := s.hub.add()
	defer s.hub.remove(ch)
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-ch:
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(pctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
