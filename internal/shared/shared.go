package shared

import (
	"sync"
)

// Shared counts the generations that hold each value and closes a value when
// the last one lets it go. Discarding passes on to that close, so a value only
// a failed generation held is thrown away rather than finished.
type Shared[T any] struct {
	mu      sync.Mutex
	entries map[string]*sharedEntry[T]
	close   func(value T, discard bool) error
}

type sharedEntry[T any] struct {
	value T
	refs  int
}

func New[T any](closeValue func(value T, discard bool) error) *Shared[T] {
	return &Shared[T]{
		entries: map[string]*sharedEntry[T]{},
		close:   closeValue,
	}
}

func (s *Shared[T]) Acquire(key string, create func() (T, error)) (T, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if entry, ok := s.entries[key]; ok {
		entry.refs++

		return entry.value, nil
	}

	value, err := create()
	if err != nil {
		return value, err
	}

	s.entries[key] = &sharedEntry[T]{
		value: value,
		refs:  1,
	}

	return value, nil
}

func (s *Shared[T]) Release(key string, discard bool) error {
	s.mu.Lock()

	entry := s.entries[key]

	entry.refs--
	if entry.refs > 0 {
		s.mu.Unlock()

		return nil
	}

	delete(s.entries, key)
	s.mu.Unlock()

	return s.close(entry.value, discard)
}
