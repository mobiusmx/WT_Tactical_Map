package wtclient

import "sync"

// StateFrame is a pre-serialized /api/state snapshot with a monotonic sequence number.
type StateFrame struct {
	Seq  uint64
	JSON []byte
}

// StateHub broadcasts the latest StateFrame to connected SSE clients using a
// non-blocking capacity-1 channel per client: if a slow mobile client hasn't
// consumed the previous frame yet, the stale frame is evicted and overwritten
// with the newest frame so lag never accumulates.
type StateHub struct {
	mu     sync.Mutex
	nextID uint64
	subs   map[uint64]chan StateFrame
	latest StateFrame
}

func NewStateHub() *StateHub {
	return &StateHub{
		subs: make(map[uint64]chan StateFrame),
	}
}

func (h *StateHub) Subscribe() (id uint64, ch <-chan StateFrame, latest StateFrame, cancel func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextID++
	id = h.nextID
	c := make(chan StateFrame, 1)
	h.subs[id] = c
	latest = h.latest
	cancel = func() {
		h.mu.Lock()
		if existing, ok := h.subs[id]; ok {
			delete(h.subs, id)
			close(existing)
		}
		h.mu.Unlock()
	}
	return id, c, latest, cancel
}

func (h *StateHub) Publish(frame StateFrame) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.latest = frame
	for _, c := range h.subs {
		select {
		case c <- frame:
		default:
			// Evict stale unread frame, then push newest frame
			select {
			case <-c:
			default:
			}
			select {
			case c <- frame:
			default:
			}
		}
	}
}

func (h *StateHub) Latest() StateFrame {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.latest
}
