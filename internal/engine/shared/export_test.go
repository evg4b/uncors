package shared

type TestSharedEntry[T any] struct {
	value T
	refs  int
}

func (s *Shared[T]) Entries() map[string]TestSharedEntry[T] {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries := make(map[string]TestSharedEntry[T], len(s.entries))
	for key, entry := range s.entries {
		entries[key] = TestSharedEntry[T]{
			value: entry.value,
			refs:  entry.refs,
		}
	}

	return entries
}
