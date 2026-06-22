// Package store is the in-memory message store backing MailCatcher.
//
// Concurrency is correct by construction: a single sync.RWMutex guards all state, no lock is held
// across I/O, and there is no nested locking — so the concurrent search+delete+ingest load that
// deadlocks Mailpit's SQLite store cannot deadlock here. Reads (search/get/count) take RLock;
// mutations (add/delete) take Lock.
package store

import (
	"sync"
	"time"
)

// Address is an email participant, mirroring Mailpit's {Name, Address} shape.
type Address struct {
	Name    string `json:"Name"`
	Address string `json:"Address"`
}

// Message is one captured email.
type Message struct {
	ID      string    `json:"ID"`
	From    Address   `json:"From"`
	To      []Address `json:"To"`
	Subject string    `json:"Subject"`
	HTML    string    `json:"HTML"`
	Text    string    `json:"Text"`
	Created time.Time `json:"Created"`
	Size    int       `json:"Size"`
}

// Store holds captured messages in memory, newest last in `order`.
type Store struct {
	mu    sync.RWMutex
	byID  map[string]*Message
	order []*Message // oldest..newest
	max   int        // 0 = unbounded
}

// New returns an empty store. max>0 bounds the store, evicting the oldest messages past the cap.
func New(max int) *Store {
	if max < 0 {
		max = 0
	}
	return &Store{byID: make(map[string]*Message), max: max}
}

// Add stores a message and enforces the size cap (evicting oldest first).
func (s *Store) Add(m *Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[m.ID] = m
	s.order = append(s.order, m)
	if s.max > 0 && len(s.order) > s.max {
		drop := len(s.order) - s.max
		for _, old := range s.order[:drop] {
			delete(s.byID, old.ID)
		}
		s.order = append(s.order[:0:0], s.order[drop:]...)
	}
}

// Get returns a message by ID.
func (s *Store) Get(id string) (*Message, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.byID[id]
	return m, ok
}

// Count returns the total number of stored messages.
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.order)
}

// Query returns messages matching `match` (nil = all), NEWEST FIRST, capped at limit (<=0 = no cap).
// total is the full match count regardless of limit (Mailpit's `messages_count`).
func (s *Store) Query(match func(*Message) bool, limit int) (result []*Message, total int) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := len(s.order) - 1; i >= 0; i-- {
		m := s.order[i]
		if match != nil && !match(m) {
			continue
		}
		total++
		if limit <= 0 || len(result) < limit {
			result = append(result, m)
		}
	}
	return result, total
}

// DeleteIDs removes the given message IDs and returns how many were deleted.
func (s *Store) DeleteIDs(ids []string) int {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	return s.deleteWhere(func(m *Message) bool {
		_, ok := set[m.ID]
		return ok
	})
}

// DeleteMatching removes every message matching `match` and returns how many were deleted.
func (s *Store) DeleteMatching(match func(*Message) bool) int {
	return s.deleteWhere(match)
}

// DeleteAll clears the store and returns how many were removed.
func (s *Store) DeleteAll() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.order)
	s.byID = make(map[string]*Message)
	s.order = nil
	return n
}

func (s *Store) deleteWhere(match func(*Message) bool) int {
	if match == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]*Message, 0, len(s.order))
	deleted := 0
	for _, m := range s.order {
		if match(m) {
			delete(s.byID, m.ID)
			deleted++
			continue
		}
		kept = append(kept, m)
	}
	s.order = kept
	return deleted
}
