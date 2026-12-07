package events

import (
	"sync"
	"time"

	"github.com/barath-207/zentflow/backend/internal/protocol"
)

// Subscriber receives real-time EventMessages.
type Subscriber struct {
	ID string
	Ch chan protocol.EventMessage
}

// Hub manages pub-sub event delivery with progress throttling to prevent UI floods.
type Hub struct {
	mu           sync.RWMutex
	subs         map[string]*Subscriber
	lastProgress map[string]time.Time
	minInterval  time.Duration
}

// NewHub initializes a real-time event broadcaster.
func NewHub(progressInterval time.Duration) *Hub {
	if progressInterval <= 0 {
		progressInterval = 100 * time.Millisecond
	}
	return &Hub{
		subs:         make(map[string]*Subscriber),
		lastProgress: make(map[string]time.Time),
		minInterval:  progressInterval,
	}
}

// Subscribe registers a new non-blocking event consumer.
func (h *Hub) Subscribe(id string) *Subscriber {
	sub := &Subscriber{
		ID: id,
		Ch: make(chan protocol.EventMessage, 64),
	}
	h.mu.Lock()
	h.subs[id] = sub
	h.mu.Unlock()
	return sub
}

// Unsubscribe removes a consumer and closes its channel.
func (h *Hub) Unsubscribe(id string) {
	h.mu.Lock()
	if sub, ok := h.subs[id]; ok {
		delete(h.subs, id)
		close(sub.Ch)
	}
	h.mu.Unlock()
}

// Publish broadcasts an event immediately to all connected listeners.
func (h *Hub) Publish(eventType string, payload interface{}) {
	msg := protocol.EventMessage{
		Type:      eventType,
		Timestamp: time.Now().UTC(),
		Payload:   payload,
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, sub := range h.subs {
		select {
		case sub.Ch <- msg:
		default:
			// Drop oldest event if consumer is lagging so fast transfers never stall.
			select {
			case <-sub.Ch:
			default:
			}
			select {
			case sub.Ch <- msg:
			default:
			}
		}
	}
}

// PublishProgress throttles high-frequency progress updates per transfer ID unless forced.
func (h *Hub) PublishProgress(transferID string, payload interface{}, force bool) {
	now := time.Now()
	if !force {
		h.mu.Lock()
		last, ok := h.lastProgress[transferID]
		if ok && now.Sub(last) < h.minInterval {
			h.mu.Unlock()
			return
		}
		h.lastProgress[transferID] = now
		h.mu.Unlock()
	} else {
		h.mu.Lock()
		h.lastProgress[transferID] = now
		h.mu.Unlock()
	}
	h.Publish("transfer.progress", payload)
}
