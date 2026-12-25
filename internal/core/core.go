// Package core implements a validated key parser and concurrent-safe TTL store.
package core

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

const maxKeyLength = 128

var (
	// ErrInvalidKey indicates that a raw key does not match <namespace>:<name>.
	ErrInvalidKey = errors.New("invalid key format")
	// ErrEmptySegment indicates that the namespace or name segment is empty.
	ErrEmptySegment = errors.New("empty key segment")
	// ErrInvalidTTL indicates that a non-positive TTL duration was supplied.
	ErrInvalidTTL = errors.New("ttl must be positive")
)

// Key identifies a namespaced record in Store.
type Key struct {
	Namespace string
	Name      string
}

// String formats Key into its canonical <namespace>:<name> form.
func (k Key) String() string {
	return k.Namespace + ":" + k.Name
}

// ParseKey validates and parses a <namespace>:<name> key string.
func ParseKey(raw string) (Key, error) {
	if raw == "" || len(raw) > maxKeyLength {
		return Key{}, ErrInvalidKey
	}

	namespace, name, ok := strings.Cut(raw, ":")
	if !ok || strings.Contains(name, ":") {
		return Key{}, ErrInvalidKey
	}

	if namespace == "" || name == "" {
		return Key{}, ErrEmptySegment
	}

	if !isValidSegment(namespace) || !isValidSegment(name) {
		return Key{}, ErrInvalidKey
	}

	return Key{
		Namespace: namespace,
		Name:      name,
	}, nil
}

func isValidSegment(segment string) bool {
	for i := range len(segment) {
		ch := segment[i]
		isLower := ch >= 'a' && ch <= 'z'
		isDigit := ch >= '0' && ch <= '9'
		isPunct := ch == '-' || ch == '_'
		if !isLower && !isDigit && !isPunct {
			return false
		}
	}
	return true
}

type entry struct {
	value     string
	expiresAt time.Time
}

// Store is a concurrent-safe in-memory key-value store with entry expiration.
type Store struct {
	mu      sync.RWMutex
	entries map[Key]entry
}

// NewStore returns an initialized empty Store.
func NewStore() *Store {
	return &Store{
		entries: make(map[Key]entry),
	}
}

// Set stores a value under key with a positive expiration duration.
func (s *Store) Set(key Key, value string, ttl time.Duration) error {
	if ttl <= 0 {
		return ErrInvalidTTL
	}

	s.mu.Lock()
	s.entries[key] = entry{
		value:     value,
		expiresAt: time.Now().Add(ttl),
	}
	s.mu.Unlock()
	return nil
}

// Get retrieves the non-expired value associated with key.
func (s *Store) Get(key Key) (string, bool) {
	now := time.Now()

	s.mu.RLock()
	item, ok := s.entries[key]
	s.mu.RUnlock()
	if !ok || !now.Before(item.expiresAt) {
		return "", false
	}

	return item.value, true
}

// Delete removes key from the store if present.
func (s *Store) Delete(key Key) {
	s.mu.Lock()
	delete(s.entries, key)
	s.mu.Unlock()
}

// Len returns the number of currently stored non-expired entries.
func (s *Store) Len() int {
	now := time.Now()
	count := 0

	s.mu.RLock()
	for _, item := range s.entries {
		if now.Before(item.expiresAt) {
			count++
		}
	}
	s.mu.RUnlock()
	return count
}

// PurgeExpired removes all expired entries from the store.
func (s *Store) PurgeExpired() {
	now := time.Now()

	s.mu.Lock()
	for key, item := range s.entries {
		if !now.Before(item.expiresAt) {
			delete(s.entries, key)
		}
	}
	s.mu.Unlock()
}

// StartJanitor periodically removes expired entries until ctx is canceled.
// The returned channel closes once the janitor goroutine exits.
func (s *Store) StartJanitor(ctx context.Context, interval time.Duration) <-chan struct{} {
	if interval <= 0 {
		interval = time.Second
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.PurgeExpired()
			}
		}
	}()
	return done
}
