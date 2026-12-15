package engine

import (
	"net/http"
	"sync"

	"github.com/evg4b/uncors/internal/handler/cache"
	"github.com/evg4b/uncors/internal/urlreplacer"
	harlib "github.com/evg4b/uncors/pkg/har"
)

// resources outlive a single generation: a reload takes over the ones whose
// key did not change instead of building them again.
type resources struct {
	clients   *shared[*http.Client]
	caches    *shared[*cache.RistrettoCache]
	harFiles  *shared[*harlib.Writer]
	replacers *shared[*urlreplacer.Replacers]
}

func newResources() *resources {
	return &resources{
		clients: newShared(func(client *http.Client, _ bool) error {
			client.CloseIdleConnections()

			return nil
		}),
		caches: newShared(func(store *cache.RistrettoCache, _ bool) error {
			return store.Close()
		}),
		harFiles: newShared(func(writer *harlib.Writer, discard bool) error {
			if discard {
				return writer.Discard()
			}

			return writer.Close()
		}),
		replacers: newShared(func(*urlreplacer.Replacers, bool) error {
			return nil
		}),
	}
}

// shared counts the generations that hold each value and closes a value when
// the last one lets it go. Discarding passes on to that close, so a value only
// a failed generation held is thrown away rather than finished.
type shared[T any] struct {
	mu      sync.Mutex
	entries map[string]*sharedEntry[T]
	close   func(value T, discard bool) error
}

type sharedEntry[T any] struct {
	value T
	refs  int
}

func newShared[T any](closeValue func(value T, discard bool) error) *shared[T] {
	return &shared[T]{
		entries: map[string]*sharedEntry[T]{},
		close:   closeValue,
	}
}

func (s *shared[T]) acquire(key string, create func() (T, error)) (T, error) {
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

func (s *shared[T]) release(key string, discard bool) error {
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
