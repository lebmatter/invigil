package realtime

import (
	"encoding/json"
	"sync"
	"testing"
)

func recv(t *testing.T, s *Sub) (event string, data map[string]any) {
	t.Helper()
	select {
	case raw := <-s.C:
		var msg struct {
			Event string         `json:"event"`
			Data  map[string]any `json:"data"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			t.Fatalf("event is not JSON: %s", raw)
		}
		return msg.Event, msg.Data
	default:
		t.Fatal("no event waiting")
		return "", nil
	}
}

func empty(s *Sub) bool {
	select {
	case <-s.C:
		return false
	default:
		return true
	}
}

func TestHubRouting(t *testing.T) {
	h := New()
	a1 := h.Subscribe(UserTopic(1), MaxPerUser)
	a2 := h.Subscribe(UserTopic(1), MaxPerUser) // a second tab
	b := h.Subscribe(UserTopic(2), MaxPerUser)
	quiz := h.Subscribe(QuizTopic("ab12cd34"), MaxPerTopic)
	if h.Listeners(UserTopic(1)) != 2 || h.Listeners(UserTopic(3)) != 0 {
		t.Fatal("listener counts are wrong")
	}

	// A user's event reaches all of that user's streams and nobody else's.
	h.Publish(1, "exam_message", map[string]string{"exam_submission": "s1"})
	for _, s := range []*Sub{a1, a2} {
		ev, data := recv(t, s)
		if ev != "exam_message" || data["exam_submission"] != "s1" {
			t.Fatalf("got %s %v", ev, data)
		}
	}
	if !empty(b) || !empty(quiz) {
		t.Fatal("event leaked to another topic")
	}

	if n := h.Send(QuizTopic("ab12cd34"), "quiz_question", map[string]int{"n": 2}); n != 1 {
		t.Fatalf("delivered to %d listeners", n)
	}
	if ev, data := recv(t, quiz); ev != "quiz_question" || data["n"] != float64(2) {
		t.Fatalf("got %s %v", ev, data)
	}
	// Nobody listening, or data that cannot be encoded: nothing happens.
	if h.Send(UserTopic(99), "x", nil) != 0 || h.Send(UserTopic(1), "x", make(chan int)) != 0 {
		t.Fatal("delivery reported for an event nobody could get")
	}

	// After unsubscribing a stream gets nothing; empty topics are dropped.
	h.Unsubscribe(a1)
	h.Unsubscribe(a1)
	h.Unsubscribe(nil)
	h.Publish(1, "again", nil)
	if !empty(a1) || empty(a2) {
		t.Fatal("unsubscribe did not take effect")
	}
	h.Unsubscribe(a2)
	if len(h.topics) != 2 {
		t.Fatalf("empty topic kept: %d topics", len(h.topics))
	}
}

func TestHubLimitsAndSlowListeners(t *testing.T) {
	h := New()
	var subs []*Sub
	for i := 0; i < MaxPerUser; i++ {
		s := h.Subscribe(UserTopic(1), MaxPerUser)
		if s == nil {
			t.Fatalf("subscription %d refused", i)
		}
		subs = append(subs, s)
	}
	if h.Subscribe(UserTopic(1), MaxPerUser) != nil {
		t.Fatal("subscription beyond the limit accepted")
	}
	// Another user is not affected, and a slot frees up on unsubscribe.
	if h.Subscribe(UserTopic(2), MaxPerUser) == nil {
		t.Fatal("another user's subscription refused")
	}
	h.Unsubscribe(subs[0])
	if h.Subscribe(UserTopic(1), MaxPerUser) == nil {
		t.Fatal("slot not freed")
	}

	// A listener that stops reading misses events; the sender never blocks.
	slow := h.Subscribe(UserTopic(7), MaxPerUser)
	for i := 0; i < buffer+10; i++ {
		h.Publish(7, "tick", i)
	}
	if len(slow.C) != buffer {
		t.Fatalf("queued %d events, want %d", len(slow.C), buffer)
	}
}

func TestHubCloseAndConcurrency(t *testing.T) {
	h := New()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				s := h.Subscribe(UserTopic(id%3), MaxPerTopic)
				h.Publish(id%3, "e", j)
				h.Listeners(UserTopic(id % 3))
				h.Unsubscribe(s)
			}
		}(int64(i))
	}
	wg.Wait()

	s := h.Subscribe(UserTopic(1), MaxPerUser)
	h.Close()
	h.Close()
	if _, open := <-s.C; open {
		t.Fatal("stream left open after Close")
	}
	if h.Subscribe(UserTopic(1), MaxPerUser) != nil {
		t.Fatal("subscription accepted after Close")
	}
	// Late publishers and unsubscribers are harmless.
	h.Publish(1, "late", nil)
	h.Unsubscribe(s)
}
