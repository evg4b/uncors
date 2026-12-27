package contracts

import "time"

type CachedHeader struct {
	Name  string
	Value []string
}

type CachedResponse struct {
	Code    int
	Body    []byte
	Headers []CachedHeader
	Vary    []string
	Stored  time.Time
}

//go:generate go tool minimock -g -i github.com/evg4b/uncors/internal/contracts.Cache -o ../../testing/mocks/cache_mock.go -n CacheMock -p mocks
type Cache interface {
	Get(key string) (CachedResponse, bool)
	Set(key string, value CachedResponse) bool
}
