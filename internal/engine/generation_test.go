package engine_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/engine"
	"github.com/evg4b/uncors/pkg/urlt"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/samber/lo"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
)

func harConfiguration() *config.UncorsConfig {
	return &config.UncorsConfig{
		Config: config.AppConfig{
			Cache: config.CacheConfig{
				MaxSize:        100,
				ExpirationTime: time.Minute,
			},
		},
		Mappings: config.Mappings{
			{
				From:  hosts.Localhost.HTTP(),
				To:    hosts.Localhost.HTTPS(),
				Cache: config.CacheGlobs{"*.json"},
				HAR:   config.HARConfig{File: "/test.har"},
			},
		},
	}
}

func TestBuildGeneration(t *testing.T) {
	t.Run("builds a target per port group", func(t *testing.T) {
		proxy := engine.New(afero.NewMemMapFs())

		generation := lo.Must(proxy.BuildGeneration(harConfiguration()))

		defer testutils.Close(t, generation)

		require.Len(t, generation.Targets(), 1)
		assert.NotNil(t, generation.Targets()[0].Handler)
	})

	t.Run("cache middleware uses the current cache config", func(t *testing.T) {
		proxy := engine.New(afero.NewMemMapFs())

		generation := lo.Must(proxy.BuildGeneration(harConfiguration()))

		defer testutils.Close(t, generation)

		assert.Implements(t, (*contracts.Middleware)(nil), generation.CacheMiddleware(config.CacheGlobs{"*.json"}))

		store := generation.CacheStore()

		assert.Same(t, store, generation.CacheStore())
	})

	t.Run("a generation with the same cache settings keeps the store", func(t *testing.T) {
		proxy := engine.New(afero.NewMemMapFs())

		first := lo.Must(proxy.BuildGeneration(harConfiguration()))

		second := lo.Must(proxy.BuildGeneration(harConfiguration()))

		assert.Same(t, first.CacheStore(), second.CacheStore())

		require.NoError(t, first.Close())
		require.NoError(t, second.Close())
	})

	t.Run("close is idempotent", func(t *testing.T) {
		proxy := engine.New(afero.NewMemMapFs())

		instance := lo.Must(proxy.BuildGeneration(harConfiguration()))

		require.NoError(t, instance.Close())
		require.NoError(t, instance.Close())
	})

	t.Run("repeated reloads do not leak goroutines", func(t *testing.T) {
		const reloads = 50

		proxy := engine.New(afero.NewMemMapFs())

		warmUp := lo.Must(proxy.BuildGeneration(harConfiguration()))
		require.NoError(t, warmUp.Close())

		baseline := runtime.NumGoroutine()

		for range reloads {
			next := lo.Must(proxy.BuildGeneration(harConfiguration()))
			require.NoError(t, next.Close())
		}

		assert.LessOrEqual(t, runtime.NumGoroutine(), baseline+reloads/2,
			"config reloads must not accumulate goroutines")
	})
}

func TestGenerationBuildsEveryHandler(t *testing.T) {
	fs := afero.NewMemMapFs()
	require.NoError(t, fs.MkdirAll("/www", 0o755))

	spans := testutils.Telemetry(t).Spans
	proxy := engine.New(fs)

	generation := lo.Must(proxy.BuildGeneration(&config.UncorsConfig{
		Config: config.AppConfig{
			Cache: config.CacheConfig{
				MaxSize:        100,
				ExpirationTime: time.Minute,
			},
		},
		Mappings: config.Mappings{{
			From: hosts.Localhost.HTTP(),
			To:   hosts.Localhost.HTTPS(),
			Statics: config.Statics{{
				Path: "/assets",
				Dir:  "/www",
			}},
			Mocks: config.Mocks{{
				Matcher: config.RequestMatcher{Path: "/mock"},
				Response: config.Response{
					Code: 200,
					Raw:  "mock",
				},
			}},
			Scripts: config.Scripts{{
				Matcher: config.RequestMatcher{Path: "/script"},
				Script:  config.InlineScript(`response:WriteHeader(200)`),
			}},
			Rewrites: config.Rewrites{{
				From: "/old",
				To:   "/new",
			}},
		}},
	}))

	defer testutils.Close(t, generation)

	require.Len(t, generation.Targets(), 1)
	assert.Implements(t, (*contracts.Middleware)(nil),
		generation.StaticMiddleware("/assets", config.Static{
			Path: "/assets",
			Dir:  "/www",
		}))
	assert.Implements(t, (*contracts.Middleware)(nil),
		generation.RewriteMiddleware(&config.Rewrite{
			From: "/old",
			To:   "/new",
		}))
	assert.Implements(t, (*contracts.Handler)(nil),
		generation.MockHandler(&config.Response{
			Code: 200,
			Raw:  "mock",
		}))
	assert.Implements(t, (*contracts.Handler)(nil),
		generation.ScriptHandler(&config.Script{Script: config.InlineScript(`response:WriteHeader(200)`)}))

	ended := spans.Ended()
	require.Len(t, ended, 1)
	assert.Equal(t, "engine.build_generation", ended[0].Name())
	assert.Contains(t, ended[0].Attributes(), attribute.Int("uncors.mappings", 1))
}

func TestBuildGenerationReportsConstructorErrors(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*config.UncorsConfig)
		err    string
	}{
		{
			name:   "invalid proxy url",
			mutate: func(cfg *config.UncorsConfig) { cfg.Proxy = "http://loca^host:8000" },
			err:    "failed to create http client",
		},
		{
			name:   "cache without size",
			mutate: func(cfg *config.UncorsConfig) { cfg.Config.Cache.MaxSize = 0 },
			err:    "MaxCost can't be zero",
		},
		{
			name: "invalid port",
			mutate: func(cfg *config.UncorsConfig) {
				cfg.Mappings[0].From = urlt.Host{
					Scheme:   "http",
					Hostname: "localhost",
					Port:     "port",
				}
			},
			err: "invalid port number",
		},
		{
			name: "duplicate placeholder",
			mutate: func(cfg *config.UncorsConfig) {
				cfg.Mappings[0].From = hosts.Parse("http://{x}.{x}.local")
			},
			err: "duplicate placeholder key",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			cfg := harConfiguration()
			testCase.mutate(cfg)

			generation, err := engine.New(afero.NewMemMapFs()).BuildGeneration(cfg)

			require.ErrorContains(t, err, testCase.err)
			assert.Nil(t, generation)
		})
	}
}

func TestGenerationReplacers(t *testing.T) {
	generation := lo.Must(engine.New(afero.NewMemMapFs()).BuildGeneration(&config.UncorsConfig{}))

	t.Cleanup(func() { require.NoError(t, generation.Close()) })

	t.Run("builds replacers of the mapping", func(t *testing.T) {
		replacers, err := generation.Replacers(config.Mapping{
			From: hosts.Parse("http://two.local"),
			To:   hosts.Parse("https://two.com"),
		})
		require.NoError(t, err)

		actual, err := replacers.Target.Replace("http://two.local/a")
		require.NoError(t, err)
		assert.Equal(t, "https://two.com/a", actual)
	})

	t.Run("rejects an invalid mapping", func(t *testing.T) {
		_, err := generation.Replacers(config.Mapping{
			From: hosts.Localhost.Host(),
			To:   urlt.Host{Hostname: string(rune(0x7f))},
		})
		require.Error(t, err)
	})
}
