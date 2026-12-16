// Package realtime fans events out to browsers over Server-Sent Events.
//
// Delivery is best-effort and in-process: an event is dropped for a listener
// that is not connected or not keeping up. Every page that listens also
// polls, so a dropped event only delays an update.
package realtime

import (
	"encoding/json"
	"strconv"
	"sync"
)

const (
	// buffer is how many undelivered events a listener may have queued.
	buffer = 32
	// MaxPerTopic bounds the open streams on one topic, so one account
	// cannot hold an unbounded number of connections.
	MaxPerTopic = 500
	// MaxPerUser bounds the streams one signed-in user may hold open
	// (tabs and devices).
	MaxPerUser = 12
)

// Sub is one listener's subscription.
type Sub struct {
	// C carries encoded events, ready to write after "data: ". It is
	// closed when the hub shuts down.
	C     chan []byte
	topic string
}

// Hub routes events to the listeners of a topic.
type Hub struct {
	mu     sync.Mutex
	topics map[string]map[*Sub]struct{}
	closed bool
}

// New returns an empty Hub.
func New() *Hub { return &Hub{topics: map[string]map[*Sub]struct{}{}} }

// UserTopic is the topic of one user's own events.
func UserTopic(id int64) string { return "user:" + strconv.FormatInt(id, 10) }

// QuizTopic is the topic of one live quiz.
func QuizTopic(uuid string) string { return "quiz:" + uuid }

// Subscribe adds a listener to a topic, with at most max listeners on it.
// It returns nil when the topic is full or the hub is closed.
func (h *Hub) Subscribe(topic string, max int) *Sub {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || len(h.topics[topic]) >= max {
		return nil
	}
	s := &Sub{C: make(chan []byte, buffer), topic: topic}
	if h.topics[topic] == nil {
		h.topics[topic] = map[*Sub]struct{}{}
	}
	h.topics[topic][s] = struct{}{}
	return s
}

// Unsubscribe removes a listener. It is safe to call more than once.
func (h *Hub) Unsubscribe(s *Sub) {
	if s == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.topics[s.topic], s)
	if len(h.topics[s.topic]) == 0 {
		delete(h.topics, s.topic)
	}
}

// Listeners returns how many listeners a topic has.
func (h *Hub) Listeners(topic string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.topics[topic])
}

// Send delivers an event to every listener of a topic and returns how many
// received it. It never blocks: a listener whose queue is full misses the
// event.
func (h *Hub) Send(topic, event string, data any) int {
	msg, err := json.Marshal(struct {
		Event string `json:"event"`
		Data  any    `json:"data"`
	}{event, data})
	if err != nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for s := range h.topics[topic] {
		select {
		case s.C <- msg:
			n++
		default:
		}
	}
	return n
}

// Publish sends an event to one user. It implements core.Notifier.
func (h *Hub) Publish(userID int64, event string, data any) {
	h.Send(UserTopic(userID), event, data)
}

// Close ends every stream and refuses new ones. Used at shutdown so open
// connections do not hold the server up.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	for _, subs := range h.topics {
		for s := range subs {
			close(s.C)
		}
	}
	h.topics = map[string]map[*Sub]struct{}{}
}
