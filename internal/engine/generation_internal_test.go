package engine

import (
	"net/http"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/config"
	harlib "github.com/evg4b/uncors/pkg/har"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

func harWriter(t *testing.T, generation *Generation, file string) *harlib.Writer {
	t.Helper()

	entry, ok := generation.resources.harFiles.entries[file]
	require.True(t, ok, "no writer for %s", file)

	return entry.value
}

func TestGenerationSharesResourcesAcrossReload(t *testing.T) {
	fs := afero.NewMemMapFs()
	engine := New(WithFs(fs))

	previous, err := engine.BuildGeneration(recordingTo("/session.har"))
	require.NoError(t, err)

	writer := harWriter(t, previous, "/session.har")

	next, err := engine.BuildGeneration(recordingTo("/session.har"))
	require.NoError(t, err)

	assert.Same(t, previous.client, next.client)
	assert.Same(t, previous.cacheStore, next.cacheStore)
	assert.Same(t, writer, harWriter(t, next, "/session.har"))

	require.NoError(t, previous.Close())
	require.True(t, writer.AddEntry(harlib.Entry{Request: harlib.Request{Method: http.MethodGet}}))
	require.NoError(t, next.Close())

	exists, err := afero.Exists(fs, "/session.har")
	require.NoError(t, err)
	assert.True(t, exists, "the shared writer keeps recording after the previous generation closes")
	assert.Empty(t, engine.resources.harFiles.entries)
	assert.Empty(t, engine.resources.clients.entries)
	assert.Empty(t, engine.resources.caches.entries)
	assert.Empty(t, engine.resources.replacers.entries)
}

func TestGenerationBuildsChangedResources(t *testing.T) {
	engine := New(WithFs(afero.NewMemMapFs()))

	previous, err := engine.BuildGeneration(recordingTo("/one.har"))
	require.NoError(t, err)

	changed := recordingTo("/two.har")
	changed.Proxy = "http://proxy.local:8080"
	changed.Config.Cache.MaxSize = 200

	next, err := engine.BuildGeneration(changed)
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
			engine := New(WithFs(fs))

			var current *Generation

			if testCase.shared {
				var err error

				current, err = engine.BuildGeneration(recordingTo("/session.har"))
				require.NoError(t, err)
			}

			failed, err := engine.BuildGeneration(recordingTo("/session.har"))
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
