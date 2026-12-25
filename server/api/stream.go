package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const streamKeepAlive = 25 * time.Second

// eventHub fans out lightweight real-time notifications to connected
// Server-Sent Events clients.
type eventHub struct {
	mu      sync.Mutex
	clients map[chan streamEvent]struct{}
}

type streamEvent struct {
	Type string    `json:"type"`
	Data any       `json:"data,omitempty"`
	Time time.Time `json:"time"`
}

func newEventHub() *eventHub {
	return &eventHub{clients: make(map[chan streamEvent]struct{})}
}

func (h *eventHub) subscribe() chan streamEvent {
	ch := make(chan streamEvent, 16)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *eventHub) unsubscribe(ch chan streamEvent) {
	h.mu.Lock()
	delete(h.clients, ch)
	h.mu.Unlock()
}

// clientCount returns the number of currently connected SSE clients.
func (h *eventHub) clientCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

// publish sends an event to all subscribers without blocking on slow clients.
func (h *eventHub) publish(typ string, data any) {
	ev := streamEvent{Type: typ, Data: data, Time: time.Now().UTC()}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		select {
		case ch <- ev:
		default:
		}
	}
}

// handleStream implements GET /api/v1/stream as a Server-Sent Events endpoint.
// Clients receive "refresh" events after mutations and can refetch timeline or
// notification data.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		s.writeError(w, newAPIError(http.StatusInternalServerError, "stream_unsupported", "streaming is not supported by this server"))
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")

	ch := s.hub.subscribe()
	defer s.hub.unsubscribe(ch)

	fmt.Fprint(w, "retry: 3000\n\n")
	fmt.Fprint(w, "event: hello\ndata: {\"status\":\"connected\"}\n\n")
	flusher.Flush()

	ticker := time.NewTicker(streamKeepAlive)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, payload)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprint(w, ": keep-alive\n\n")
			flusher.Flush()
		}
	}
}
