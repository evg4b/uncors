package engine

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errCreate = errors.New("create failed")

func TestShared(t *testing.T) {
	var closed []string

	pool := newShared(func(value string, discard bool) error {
		if discard {
			value += " discarded"
		}

		closed = append(closed, value)

		return nil
	})

	create := func(value string) func() (string, error) {
		return func() (string, error) { return value, nil }
	}

	first, err := pool.acquire("key", create("first"))
	require.NoError(t, err)

	second, err := pool.acquire("key", create("second"))
	require.NoError(t, err)
	assert.Equal(t, "first", second, "a held key returns the existing value")
	assert.Equal(t, "first", first)

	require.NoError(t, pool.release("key", false))
	assert.Empty(t, closed, "the value stays open while a holder is left")

	require.NoError(t, pool.release("key", true))
	assert.Equal(t, []string{"first discarded"}, closed)

	_, err = pool.acquire("broken", func() (string, error) { return "", errCreate })
	require.ErrorIs(t, err, errCreate)
	assert.Empty(t, pool.entries)
}
