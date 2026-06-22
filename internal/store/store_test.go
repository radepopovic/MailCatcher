package store

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

func msg(id, to string) *Message {
	return &Message{ID: id, To: []Address{{Address: to}}, Subject: "s", Created: time.Now()}
}

func TestAddGetQueryDelete(t *testing.T) {
	s := New(0)
	s.Add(msg("a", "x@e.test"))
	s.Add(msg("b", "y@e.test"))
	s.Add(msg("c", "x@e.test"))

	if s.Count() != 3 {
		t.Fatalf("count = %d, want 3", s.Count())
	}
	if _, ok := s.Get("b"); !ok {
		t.Fatal("Get(b) missing")
	}

	res, total := s.Query(func(m *Message) bool { return m.To[0].Address == "x@e.test" }, 0)
	if total != 2 || len(res) != 2 {
		t.Fatalf("query x: total=%d len=%d, want 2/2", total, len(res))
	}
	// newest first
	if res[0].ID != "c" || res[1].ID != "a" {
		t.Fatalf("query order = %s,%s, want c,a", res[0].ID, res[1].ID)
	}

	if n := s.DeleteMatching(func(m *Message) bool { return m.To[0].Address == "x@e.test" }); n != 2 {
		t.Fatalf("deleted = %d, want 2", n)
	}
	if s.Count() != 1 {
		t.Fatalf("count after delete = %d, want 1", s.Count())
	}
}

func TestMaxMessagesEviction(t *testing.T) {
	s := New(2)
	s.Add(msg("a", "x@e.test"))
	s.Add(msg("b", "x@e.test"))
	s.Add(msg("c", "x@e.test"))
	if s.Count() != 2 {
		t.Fatalf("count = %d, want 2 (capped)", s.Count())
	}
	if _, ok := s.Get("a"); ok {
		t.Fatal("oldest (a) should have been evicted")
	}
	if _, ok := s.Get("c"); !ok {
		t.Fatal("newest (c) should be present")
	}
}

func TestDeleteIDsAndAll(t *testing.T) {
	s := New(0)
	for i := 0; i < 5; i++ {
		s.Add(msg(strconv.Itoa(i), "x@e.test"))
	}
	if n := s.DeleteIDs([]string{"1", "3", "nope"}); n != 2 {
		t.Fatalf("DeleteIDs = %d, want 2", n)
	}
	if n := s.DeleteAll(); n != 3 {
		t.Fatalf("DeleteAll = %d, want 3", n)
	}
	if s.Count() != 0 {
		t.Fatalf("count = %d, want 0", s.Count())
	}
}

// TestConcurrentAccess is the core guarantee: concurrent add + query + delete must not race or
// deadlock. Run with `go test -race`.
func TestConcurrentAccess(t *testing.T) {
	s := New(500)
	var wg sync.WaitGroup
	const workers = 16
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				id := strconv.Itoa(w) + "-" + strconv.Itoa(i)
				s.Add(msg(id, "w"+strconv.Itoa(w)+"@e.test"))
				s.Query(func(m *Message) bool { return m.Subject == "s" }, 10)
				s.Get(id)
				if i%7 == 0 {
					s.DeleteMatching(func(m *Message) bool { return m.ID == id })
				}
			}
		}(w)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("concurrent access deadlocked (timed out)")
	}
}
