package generation

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/engine/shared"
	harlib "github.com/evg4b/uncors/pkg/har"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errNotHeld = errors.New("not held")

func recordingTo(file string) *config.UncorsConfig {
	return &config.UncorsConfig{
		Config: config.AppConfig{
			Cache: config.CacheConfig{
				MaxSize:        100,
				ExpirationTime: time.Minute,
			},
		},
		Mappings: config.Mappings{{
			From:  hosts.Localhost.HTTP(),
			To:    hosts.Localhost.HTTPS(),
			HAR:   config.HARConfig{File: file},
			Cache: config.CacheGlobs{"/**"},
		}},
	}
}

func held[T any](t *testing.T, pool *shared.Shared[T], key string) (T, bool) {
	t.Helper()

	value, err := pool.Acquire(key, func() (T, error) {
		var empty T

		return empty, errNotHeld
	})
	if err != nil {
		require.ErrorIs(t, err, errNotHeld)

		return value, false
	}

	require.NoError(t, pool.Release(key, false))

	return value, true
}

func assertHeld(t *testing.T, resources *Resources, expected bool) {
	t.Helper()

	_, client := held(t, resources.clients, "")
	_, store := held(t, resources.caches, "100 1m0s")
	_, writer := held(t, resources.harFiles, "/session.har")
	_, replacers := held(t, resources.replacers, "http://localhost https://localhost")

	assert.Equal(t, expected, client, "client")
	assert.Equal(t, expected, store, "cache")
	assert.Equal(t, expected, writer, "har writer")
	assert.Equal(t, expected, replacers, "replacers")
}

func harWriter(t *testing.T, generation *Generation, file string) *harlib.Writer {
	t.Helper()

	writer, ok := held(t, generation.resources.harFiles, file)
	require.True(t, ok, "no writer for %s", file)

	return writer
}

func TestGenerationSharesResourcesAcrossReload(t *testing.T) {
	fs := afero.NewMemMapFs()
	resources := NewResources()

	previous, err := NewGeneration(WithFs(fs), WithResources(resources), WithUncorsConfig(recordingTo("/session.har")))
	require.NoError(t, err)

	writer := harWriter(t, previous, "/session.har")

	next, err := NewGeneration(WithFs(fs), WithResources(resources), WithUncorsConfig(recordingTo("/session.har")))
	require.NoError(t, err)

	assert.Same(t, previous.client, next.client)
	assert.Same(t, previous.cacheStore, next.cacheStore)
	assert.Same(t, writer, harWriter(t, next, "/session.har"))

	require.NoError(t, previous.Close())
	assertHeld(t, resources, true)
	require.True(t, writer.AddEntry(harlib.Entry{Request: harlib.Request{Method: http.MethodGet}}))
	require.NoError(t, next.Close())

	exists, err := afero.Exists(fs, "/session.har")
	require.NoError(t, err)
	assert.True(t, exists, "the shared writer keeps recording after the previous generation closes")
	assertHeld(t, resources, false)
}

func TestGenerationBuildsChangedResources(t *testing.T) {
	fs := afero.NewMemMapFs()
	resources := NewResources()

	previous, err := NewGeneration(WithFs(fs), WithResources(resources), WithUncorsConfig(recordingTo("/one.har")))
	require.NoError(t, err)

	changed := recordingTo("/two.har")
	changed.Proxy = "http://proxy.local:8080"
	changed.Config.Cache.MaxSize = 200

	next, err := NewGeneration(WithFs(fs), WithResources(resources), WithUncorsConfig(changed))
	require.NoError(t, err)

	assert.NotSame(t, previous.client, next.client)
	assert.NotSame(t, previous.cacheStore, next.cacheStore)

	require.NoError(t, previous.Close())
	require.NoError(t, next.Close())
}

func TestDiscardDropsAWriterNoOtherGenerationHolds(t *testing.T) {
	tests := []struct {
		name    string
		shared  bool
		written bool
	}{
		{
			name:    "the writer only the discarded generation held",
			written: false,
		},
		{
			name:    "a writer the current generation also holds",
			shared:  true,
			written: true,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			fs := afero.NewMemMapFs()
			resources := NewResources()

			var current *Generation

			if testCase.shared {
				var err error

				current, err = NewGeneration(WithFs(fs), WithResources(resources), WithUncorsConfig(recordingTo("/session.har")))
				require.NoError(t, err)
			}

			failed, err := NewGeneration(WithFs(fs), WithResources(resources), WithUncorsConfig(recordingTo("/session.har")))
			require.NoError(t, err)
			require.True(t, harWriter(t, failed, "/session.har").AddEntry(harlib.Entry{
				Request: harlib.Request{Method: http.MethodGet},
			}))
			require.NoError(t, failed.Discard())

			if current != nil {
				require.NoError(t, current.Close())
			}

			exists, err := afero.Exists(fs, "/session.har")
			require.NoError(t, err)
			assert.Equal(t, testCase.written, exists)
		})
	}
}
