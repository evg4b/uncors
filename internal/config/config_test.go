package config_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const acceptEncoding = "Accept-Encoding"

const (
	corruptedConfigPath = "/corrupted-config.yaml"
	corruptedConfig     = `mappings&
  - http://demo: https://demo.com
`
)

const (
	fullConfigPath = "/full-config.yaml"
	fullConfig     = `
mappings:
  - http://localhost:8080: https://github.com
  - from: http://localhost2:8080
    to: https://stackoverflow.com
    allowed-origins:
      - http://localhost:*
    mocks:
      - path: /demo
        method: POST
        queries:
          foo: bar
        headers:
          Accept-Encoding: deflate
        response:
          code: 201
          headers:
            Accept-Encoding: deflate
          raw: demo
proxy: http://localhost:8080
config:
  cache:
    expiration-time: 1h
    max-size: 52428800
    methods:
      - GET
      - POST
`
)

const (
	incorrectConfigPath = "/incorrect-config.yaml"
	incorrectConfig     = `mappings:
  - http://localhost: 123
`
)

const (
	minimalConfigPath = "/minimal-config.yaml"
	minimalConfig     = `
mappings:
  - http://localhost:8080: https://github.com
`
)

func makeTestFs(t *testing.T) afero.Fs {
	t.Helper()

	return testutils.FsFromMap(t, map[string]string{
		corruptedConfigPath: corruptedConfig,
		fullConfigPath:      fullConfig,
		incorrectConfigPath: incorrectConfig,
		minimalConfigPath:   minimalConfig,
	})
}

func fullConfigExpected(proxy string) *config.UncorsConfig {
	return &config.UncorsConfig{
		Mappings: config.Mappings{
			{
				From: hosts.Localhost.HTTPPort(8080),
				To:   hosts.Github.HTTPS(),
			},
			{
				From:           hosts.Localhost2.HTTPPort(8080),
				To:             hosts.Stackoverflow.HTTPS(),
				AllowedOrigins: config.AllowedOrigins{"http://localhost:*"},
				Mocks: config.Mocks{
					{
						Matcher: config.RequestMatcher{
							Path:    "/demo",
							Method:  "POST",
							Queries: map[string]string{"foo": "bar"},
							Headers: map[string]string{acceptEncoding: "deflate"},
						},
						Response: config.Response{
							Code:    201,
							Headers: map[string]string{acceptEncoding: "deflate"},
							Raw:     "demo",
						},
					},
				},
			},
		},
		Proxy: proxy,
		Config: config.AppConfig{
			Cache: config.CacheConfig{
				ExpirationTime: time.Hour,
				MaxSize:        52428800,
				Methods:        []string{http.MethodGet, http.MethodPost},
			},
		},
	}
}

func TestManagerLoad(t *testing.T) {
	fs := makeTestFs(t)
	defaultAppConfig := config.AppConfig{
		Cache: config.CacheConfig{
			ExpirationTime: config.DefaultExpirationTime,
			MaxSize:        config.DefaultMaxSize,
			Methods:        []string{http.MethodGet},
		},
	}
	minimalMapping := config.Mapping{
		From: hosts.Localhost.HTTPPort(8080),
		To:   hosts.Github.HTTPS(),
	}
	minimalExpected := &config.UncorsConfig{
		Mappings: config.Mappings{minimalMapping},
		Config:   defaultAppConfig,
	}

	t.Run("correctly parse config", func(t *testing.T) {
		tests := []struct {
			name     string
			options  []config.ManagerOption
			expected *config.UncorsConfig
		}{
			{
				name:     "minimal config is set",
				options:  []config.ManagerOption{config.WithConfigPath(minimalConfigPath), config.WithRequiredConfig(true)},
				expected: minimalExpected,
			},
			{
				name:     "read all fields from config file config is set",
				options:  []config.ManagerOption{config.WithConfigPath(fullConfigPath), config.WithRequiredConfig(true)},
				expected: fullConfigExpected("http://localhost:8080"),
			},
			{
				name: "mappings without a config file",
				options: []config.ManagerOption{config.WithMappings(config.Mappings{
					{
						From: hosts.Localhost1.HTTP(),
						To:   hosts.Github.Host(),
					},
					{
						From: hosts.Localhost2.HTTPPort(9090),
						To:   hosts.Stackoverflow.Host(),
					},
				})},
				expected: &config.UncorsConfig{
					Mappings: config.Mappings{
						{
							From: hosts.Localhost1.HTTP(),
							To:   hosts.Github.Host(),
						},
						{
							From: hosts.Localhost2.HTTPPort(9090),
							To:   hosts.Stackoverflow.Host(),
						},
					},
					Config: defaultAppConfig,
				},
			},
			{
				name: "proxy overrides config file value",
				options: []config.ManagerOption{
					config.WithConfigPath(fullConfigPath),
					config.WithRequiredConfig(true),
					config.WithProxy("http://newproxy:9999"),
				},
				expected: fullConfigExpected("http://newproxy:9999"),
			},
			{
				name: "mapping without scheme updates existing mapping from config file",
				options: []config.ManagerOption{
					config.WithConfigPath(minimalConfigPath),
					config.WithRequiredConfig(true),
					config.WithMappings(config.Mappings{{
						From: hosts.Parse("LOCALHOST:8080"),
						To:   hosts.Stackoverflow.HTTPS(),
					}}),
				},
				expected: &config.UncorsConfig{
					Mappings: config.Mappings{{
						From: hosts.Localhost.HTTPPort(8080),
						To:   hosts.Stackoverflow.HTTPS(),
					}},
					Config: defaultAppConfig,
				},
			},
			{
				name: "mapping updates existing mapping from config file",
				options: []config.ManagerOption{
					config.WithConfigPath(minimalConfigPath),
					config.WithRequiredConfig(true),
					config.WithMappings(config.Mappings{{
						From: hosts.Localhost.HTTPPort(8080),
						To:   hosts.Stackoverflow.HTTPS(),
					}}),
				},
				expected: &config.UncorsConfig{
					Mappings: config.Mappings{{
						From: hosts.Localhost.HTTPPort(8080),
						To:   hosts.Stackoverflow.HTTPS(),
					}},
					Config: defaultAppConfig,
				},
			},
		}

		for _, testCase := range tests {
			t.Run(testCase.name, func(t *testing.T) {
				actual, err := new(config.NewManager(append(testCase.options, config.WithFs(fs))...)).Load()
				require.NoError(t, err)

				assert.Equal(t, testCase.expected, actual)
			})
		}
	})

	t.Run("default config file", func(t *testing.T) {
		for _, name := range []string{".uncors.yaml", ".uncors.yml"} {
			t.Run("loads "+name+" when no config is required", func(t *testing.T) {
				memFs := testutils.FsFromMap(t, map[string]string{name: minimalConfig})

				actual, err := new(config.NewManager(
					config.WithFs(memFs),
					config.WithConfigPath(".uncors.yaml"),
					config.WithRequiredConfig(false),
				)).Load()
				require.NoError(t, err)

				assert.Equal(t, minimalExpected, actual)
			})
		}

		t.Run("prefers .uncors.yaml over .uncors.yml", func(t *testing.T) {
			memFs := testutils.FsFromMap(t, map[string]string{
				".uncors.yaml": minimalConfig,
				".uncors.yml":  incorrectConfig,
			})

			actual, err := new(config.NewManager(config.WithFs(memFs))).Load()
			require.NoError(t, err)

			assert.Equal(t, minimalExpected, actual)
		})

		t.Run("ignores a directory named .uncors.yaml", func(t *testing.T) {
			memFs := testutils.FsFromMap(t, map[string]string{".uncors.yml": minimalConfig})
			require.NoError(t, memFs.Mkdir(".uncors.yaml", os.ModePerm))

			actual, err := new(config.NewManager(config.WithFs(memFs))).Load()
			require.NoError(t, err)

			assert.Equal(t, minimalExpected, actual)
		})

		t.Run("required config takes precedence", func(t *testing.T) {
			memFs := testutils.FsFromMap(t, map[string]string{
				".uncors.yaml":    incorrectConfig,
				minimalConfigPath: minimalConfig,
			})

			actual, err := new(config.NewManager(
				config.WithFs(memFs),
				config.WithConfigPath(minimalConfigPath),
				config.WithRequiredConfig(true),
			)).Load()
			require.NoError(t, err)

			assert.Equal(t, minimalExpected, actual)
		})

		t.Run("mappings are merged into the default config", func(t *testing.T) {
			memFs := testutils.FsFromMap(t, map[string]string{".uncors.yaml": minimalConfig})
			added := config.Mapping{
				From: hosts.Localhost1.HTTP(),
				To:   hosts.Github.Host(),
			}

			actual, err := new(config.NewManager(
				config.WithFs(memFs),
				config.WithMappings(config.Mappings{added}),
			)).Load()
			require.NoError(t, err)

			assert.Equal(t, config.Mappings{minimalMapping, added}, actual.Mappings)
		})

		t.Run("reports errors from the default config", func(t *testing.T) {
			memFs := testutils.FsFromMap(t, map[string]string{".uncors.yaml": corruptedConfig})

			_, err := new(config.NewManager(config.WithFs(memFs))).Load()
			require.ErrorContains(t, err, "failed to parse config file '.uncors.yaml'")
		})
	})

	t.Run("parse config with error", func(t *testing.T) {
		tests := []struct {
			name        string
			options     []config.ManagerOption
			expectedErr string
		}{
			{
				name:        "no config and no mappings",
				expectedErr: "mappings must not be empty",
			},
			{
				name:    "config file doesn't exist",
				options: []config.ManagerOption{config.WithConfigPath("/not-exist-config.yaml"), config.WithRequiredConfig(true)},
				expectedErr: "failed to read config file '/not-exist-config.yaml': " +
					"open /not-exist-config.yaml: file does not exist",
			},
			{
				name:    "config file is corrupted",
				options: []config.ManagerOption{config.WithConfigPath(corruptedConfigPath), config.WithRequiredConfig(true)},
				expectedErr: "failed to parse config file '/corrupted-config.yaml': " +
					"yaml: line 2: mapping values are not allowed in this context",
			},
			{
				name:    "incorrect type in config file",
				options: []config.ManagerOption{config.WithConfigPath(incorrectConfigPath), config.WithRequiredConfig(true)},
				expectedErr: "failed to parse config file '/incorrect-config.yaml': " +
					"mapping shorthand value must be a string URL",
			},
		}

		for _, testCase := range tests {
			t.Run(testCase.name, func(t *testing.T) {
				_, err := new(config.NewManager(append(testCase.options, config.WithFs(fs))...)).Load()
				assert.EqualError(t, err, testCase.expectedErr)
			})
		}
	})
}

func TestManagerWatchWithoutConfigFile(t *testing.T) {
	manager := new(config.NewManager(config.WithFs(afero.NewMemMapFs())))

	require.NoError(t, manager.Watch(t.Context(), func() {}, func(error) {}))
	require.NoError(t, manager.Close())
}

func TestUncorsConfigValidator(t *testing.T) {
	mapFs := testutils.FsFromMap(t, map[string]string{})

	t.Run("should not register errors for", func(t *testing.T) {
		tests := []struct {
			name  string
			value *config.UncorsConfig
		}{
			{
				name: "different HAR files",
				value: &config.UncorsConfig{
					Mappings: []config.Mapping{
						{
							From: hosts.Localhost.Port(8080),
							To:   hosts.Github.HTTPS(),
							HAR:  config.HARConfig{File: "./recordings/api.har"},
						},
						{
							From: hosts.Localhost.Port(8081),
							To:   hosts.Github.HTTPS(),
							HAR:  config.HARConfig{File: "./recordings/auth.har"},
						},
						{
							From: hosts.Localhost.Port(8082),
							To:   hosts.Github.HTTPS(),
						},
						{
							From: hosts.Localhost.Port(8083),
							To:   hosts.Github.HTTPS(),
						},
					},
					Config: config.AppConfig{
						Cache: config.CacheConfig{
							MaxSize:        100 * 1024 * 1024,
							ExpirationTime: 10 * time.Minute,
							Methods:        []string{http.MethodGet},
						},
					},
				},
			},
			{
				name: "minimal config",
				value: &config.UncorsConfig{
					Mappings: []config.Mapping{
						{
							From: hosts.Localhost.Port(8080),
							To:   hosts.Localhost.HTTPSPort(8443),
						},
					},
					Config: config.AppConfig{
						Cache: config.CacheConfig{
							MaxSize:        100 * 1024 * 1024,
							ExpirationTime: 10 * time.Minute,
							Methods:        []string{http.MethodGet},
						},
					},
				},
			},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				errors := test.value.Validate(mapFs)

				require.NoError(t, errors)
			})
		}
	})

	t.Run("should register errors for invalid config", func(t *testing.T) {
		tests := []struct {
			name  string
			value *config.UncorsConfig
			error string
		}{
			{
				name: "invalid mapping",
				value: &config.UncorsConfig{
					Mappings: []config.Mapping{},
					Config: config.AppConfig{
						Cache: config.CacheConfig{
							MaxSize:        100 * 1024 * 1024,
							ExpirationTime: 10 * time.Minute,
							Methods:        []string{http.MethodGet},
						},
					},
				},
				error: "mappings must not be empty",
			},
			{
				name: "same HAR file in several mappings",
				value: &config.UncorsConfig{
					Mappings: []config.Mapping{
						{
							From: hosts.Localhost.Port(8080),
							To:   hosts.Github.HTTPS(),
							HAR:  config.HARConfig{File: "./recordings/api.har"},
						},
						{
							From: hosts.Localhost.Port(8081),
							To:   hosts.Github.HTTPS(),
							HAR:  config.HARConfig{File: "./other.har"},
						},
						{
							From: hosts.Localhost.Port(8082),
							To:   hosts.Github.HTTPS(),
							HAR:  config.HARConfig{File: "recordings/../recordings/./api.har"},
						},
						{
							From: hosts.Localhost.Port(8083),
							To:   hosts.Github.HTTPS(),
							HAR:  config.HARConfig{File: harAbsPath(t, "other.har")},
						},
					},
					Config: config.AppConfig{
						Cache: config.CacheConfig{
							MaxSize:        100 * 1024 * 1024,
							ExpirationTime: 10 * time.Minute,
							Methods:        []string{http.MethodGet},
						},
					},
				},
				error: "mappings[2].har: HAR file \"recordings/../recordings/./api.har\" is already used by mappings[0].har\n" +
					"mappings[3].har: HAR file \"" + harAbsPath(t, "other.har") + "\" is already used by mappings[1].har",
			},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				errors := test.value.Validate(mapFs)

				require.EqualError(t, errors, test.error)
			})
		}
	})
}

func harAbsPath(t *testing.T, name string) string {
	t.Helper()

	abs, err := filepath.Abs(name)
	require.NoError(t, err)

	return abs
}

func TestProxyValidatorIsValid(t *testing.T) {
	t.Run("valid url", func(t *testing.T) {
		assert.NoError(t, config.ValidateProxy("testField", "http://valid-url.com"))
	})

	t.Run("invalid url", func(t *testing.T) {
		require.EqualError(t, config.ValidateProxy("testField", "invalid:::url"), "testField is not a valid URL")
	})

	t.Run("empty url", func(t *testing.T) {
		assert.NoError(t, config.ValidateProxy("testField", ""))
	})
}

func TestUncorsConfigValidateListeners(t *testing.T) {
	fakeHome := filepath.Join(t.TempDir(), "home")
	require.NoError(t, os.MkdirAll(fakeHome, 0o755))
	t.Setenv("HOME", fakeHome)

	fs := afero.NewOsFs()
	_, _, err := certs.Generate(fs, filepath.Join(fakeHome, ".config", "uncors"), 365)
	require.NoError(t, err)

	makeConfig := func(from ...string) *config.UncorsConfig {
		mappings := make(config.Mappings, 0, len(from))
		for _, host := range from {
			mappings = append(mappings, config.Mapping{
				From: hosts.Parse(host),
				To:   hosts.Github.HTTPS(),
			})
		}

		return &config.UncorsConfig{
			Mappings: config.NormalizeMappings(mappings),
			Config: config.AppConfig{
				Cache: config.CacheConfig{
					MaxSize:        100 * 1024 * 1024,
					ExpirationTime: 10 * time.Minute,
					Methods:        []string{http.MethodGet},
				},
			},
		}
	}

	t.Run("should not register errors for", func(t *testing.T) {
		tests := []struct {
			name string
			from []string
		}{
			{
				name: "different hosts on one http port",
				from: []string{"http://localhost:3000", "http://api.local:3000"},
			},
			{
				name: "different hosts on one https port",
				from: []string{"https://localhost:3443", "https://api.local:3443"},
			},
			{
				name: "same host on different ports",
				from: []string{"http://localhost:3000", "http://localhost:3001", "https://localhost:3443"},
			},
			{
				name: "http and https on default ports",
				from: []string{"http://localhost", "https://localhost"},
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				require.NoError(t, makeConfig(test.from...).Validate(fs))
			})
		}
	})

	t.Run("should register errors for", func(t *testing.T) {
		tests := []struct {
			name  string
			from  []string
			error string
		}{
			{
				name:  "http and https on one port",
				from:  []string{"http://localhost:38940", "https://localhost:38940"},
				error: "mappings[1].from: port 38940 is already used for http by mappings[0].from",
			},
			{
				name:  "https on the default http port",
				from:  []string{"http://localhost", "https://api.local:80"},
				error: "mappings[1].from: port 80 is already used for http by mappings[0].from",
			},
			{
				name:  "http on the default https port",
				from:  []string{"https://localhost", "http://api.local:443"},
				error: "mappings[1].from: port 443 is already used for https by mappings[0].from",
			},
			{
				name:  "same from",
				from:  []string{"http://localhost:3000", "http://localhost:3000"},
				error: "mappings[1].from: http://localhost:3000 is already mapped by mappings[0].from",
			},
			{
				name: "same from after normalization",
				from: []string{
					"http://localhost", "localhost:80", "http://LOCALHOST", "https://localhost:443", "https://localhost",
				},
				error: "mappings[1].from: http://localhost is already mapped by mappings[0].from\n" +
					"mappings[2].from: http://LOCALHOST is already mapped by mappings[0].from\n" +
					"mappings[4].from: https://localhost is already mapped by mappings[3].from",
			},
		}

		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				require.EqualError(t, makeConfig(test.from...).Validate(fs), test.error)
			})
		}
	})
}

func TestUncorsConfigValidateListenAddress(t *testing.T) {
	makeConfig := func(from string) *config.UncorsConfig {
		return &config.UncorsConfig{
			Mappings: config.Mappings{{
				From: hosts.Parse(from),
				To:   hosts.Github.HTTPS(),
			}},
			Config: config.AppConfig{
				Cache: config.CacheConfig{
					MaxSize:        100 * 1024 * 1024,
					ExpirationTime: 10 * time.Minute,
					Methods:        []string{http.MethodGet},
				},
			},
		}
	}

	t.Run("defaults to loopback", func(t *testing.T) {
		assert.Equal(t, "127.0.0.1", config.ListenAddress())
	})

	t.Run("accepts any address when listening on all interfaces", func(t *testing.T) {
		t.Setenv(config.ListenAddressEnvVar, "0.0.0.0")

		assert.Equal(t, "0.0.0.0", config.ListenAddress())
		require.NoError(t, makeConfig("http://192.168.1.10:3000").Validate(afero.NewMemMapFs()))
	})

	t.Run("rejects other addresses when listening on one", func(t *testing.T) {
		t.Setenv(config.ListenAddressEnvVar, "10.0.0.5")

		err := makeConfig("http://192.168.1.10:3000").Validate(afero.NewMemMapFs())

		require.EqualError(t, err, "mappings[0].from: UNCORS listens on 10.0.0.5 only, "+
			"so 192.168.1.10 is never reached; use 10.0.0.5 or a host name")
	})

	t.Run("rejects a value that is not an IP address", func(t *testing.T) {
		t.Setenv(config.ListenAddressEnvVar, "localhost")

		err := makeConfig("http://localhost:3000").Validate(afero.NewMemMapFs())

		require.EqualError(t, err, `UNCORS_LISTEN_ADDRESS must be an IP address, got "localhost"`)
	})
}
