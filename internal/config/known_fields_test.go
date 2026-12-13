package config_test

import (
	"os"
	"testing"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/evg4b/uncors/testing/testutils/params"
	"github.com/spf13/afero"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const configFile = "/config.yaml"

func loadConfigFile(t *testing.T, fs afero.Fs, content string) (*config.UncorsConfig, error) {
	t.Helper()

	require.NoError(t, afero.WriteFile(fs, configFile, []byte(content), os.ModePerm))

	cfg, _, err := config.LoadConfiguration(t.Context(), fs, nil, []string{params.Config, configFile})

	return cfg, err
}

func TestLoadConfigurationUnknownFields(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		expected string
	}{
		{
			name: "root",
			content: `
mapings:
  - http://localhost:3000: https://github.com
`,
			expected: "mapings: unknown field (line 2)",
		},
		{
			name: "config.cache",
			content: `
mappings:
  - http://localhost:3000: https://github.com
config:
  cache:
    methds: [GET]
`,
			expected: "config.cache.methds: unknown field (line 6)",
		},
		{
			name: "mapping typo in from",
			content: `
mappings:
  - frm: http://localhost:3000
`,
			expected: "mappings[0].frm: unknown field (line 3)",
		},
		{
			name: "mapping typo in single-field mapping",
			content: `
mappings:
  - form: localhost:3000
`,
			expected: "mappings[0].form: unknown field (line 3)",
		},
		{
			name: "mapping",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    mock: []
`,
			expected: "mappings[0].mock: unknown field (line 5)",
		},
		{
			name: "mock",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    mocks:
      - pth: /api
        response:
          code: 200
          raw: ok
`,
			expected: "mappings[0].mocks[0].pth: unknown field (line 6)",
		},
		{
			name: "mock response",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    mocks:
      - path: /api
        response:
          cod: 200
          raw: ok
`,
			expected: "mappings[0].mocks[0].response.cod: unknown field (line 8)",
		},
		{
			name: "script",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    scripts:
      - path: /api
        scrpt: print(1)
`,
			expected: "mappings[0].scripts[0].scrpt: unknown field (line 7)",
		},
		{
			name: "script limit outside config",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    scripts:
      - path: /api
        script: print(1)
        timeout: 1m
`,
			expected: "mappings[0].scripts[0].timeout: unknown field (line 8)",
		},
		{
			name: "script config",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    scripts:
      - path: /api
        file: ./api.lua
        config:
          timout: 1m
`,
			expected: "mappings[0].scripts[0].config.timout: unknown field (line 9)",
		},
		{
			name: "script and file together",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    scripts:
      - path: /api
        script: print(1)
        file: ./api.lua
`,
			expected: "only one of 'script' or 'file' can be provided (line 6)",
		},
		{
			name: "rewrite",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    rewrites:
      - form: /a
        to: /b
`,
			expected: "mappings[0].rewrites[0].form: unknown field (line 6)",
		},
		{
			name: "options-handling",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    options-handling:
      disable: true
`,
			expected: "mappings[0].options-handling.disable: unknown field (line 6)",
		},
		{
			name: "har",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    har:
      fil: ./api.har
`,
			expected: "mappings[0].har.fil: unknown field (line 6)",
		},
		{
			name: "statics list",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    statics:
      - path: /static
        dri: ./public
`,
			expected: "mappings[0].statics[0].dri: unknown field (line 7)",
		},
		{
			name: "statics map",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    statics:
      /static:
        dri: ./public
`,
			expected: "mappings[0].statics./static.dri: unknown field (line 7)",
		},
		{
			name: "merge key",
			content: `
base: &base
  to: https://github.com
  mock: []
mappings:
  - <<: *base
    from: http://localhost:3000
`,
			expected: "base: unknown field (line 2)\nmappings[0].mock: unknown field (line 4)",
		},
		{
			name: "several fields",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    mock: []
  - frm: http://localhost:4000
proxi: http://localhost:8888
`,
			expected: "mappings[0].mock: unknown field (line 5)\n" +
				"mappings[1].frm: unknown field (line 6)\n" +
				"proxi: unknown field (line 7)",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := loadConfigFile(t, afero.NewMemMapFs(), testCase.content)

			require.EqualError(t, err,
				"failed to parse config file '"+configFile+"': "+testCase.expected)
		})
	}
}

func TestLoadConfigurationValueTypes(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		expected string
	}{
		{
			name: "duration with a space",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    mocks:
      - path: /slow
        response:
          code: 200
          raw: slow
          delay: 1m 30s
`,
			expected: `mappings[0].mocks[0].response.delay must be a duration without spaces, ` +
				`such as 500ms or 1m30s, got "1m 30s" (line 10)`,
		},
		{
			name: "global duration",
			content: `
mappings:
  - http://localhost:3000: https://github.com
config:
  cache:
    expiration-time: soon
`,
			expected: `config.cache.expiration-time must be a duration without spaces, ` +
				`such as 500ms or 1m30s, got "soon" (line 6)`,
		},
		{
			name: "number",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    options-handling:
      code: ok
`,
			expected: `mappings[0].options-handling.code must be a whole number, got "ok" (line 6)`,
		},
		{
			name: "boolean",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    options-handling:
      disabled: maybe
`,
			expected: `mappings[0].options-handling.disabled must be true or false, got "maybe" (line 6)`,
		},
		{
			name: "list",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    cache: /api/**
`,
			expected: `mappings[0].cache must be a list, got "/api/**" (line 5)`,
		},
		{
			name: "map",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    mocks:
      - path: /a
        headers: [a, b]
        response: {code: 200, raw: a}
`,
			expected: `mappings[0].mocks[0].headers must be a map of keys to values, got a list (line 7)`,
		},
		{
			name: "map instead of a value",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    mocks:
      - path: /a
        response:
          code: 200
          raw: a
          delay: {seconds: 1}
`,
			expected: `mappings[0].mocks[0].response.delay must be a duration without spaces, ` +
				`such as 500ms or 1m30s, got a map (line 10)`,
		},
		{
			name: "single value",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    scripts:
      - path: [/a]
        script: a
`,
			expected: `mappings[0].scripts[0].path must be a single value, got a list (line 6)`,
		},
		{
			name: "host",
			content: `
mappings:
  - from: http://localhost:abc
    to: https://github.com
`,
			expected: `mappings[0].from: invalid port ":abc" after host (line 3)`,
		},
		{
			name: "every problem at once",
			content: `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    cache: 5
config:
  cache:
    max-size: big
`,
			expected: "mappings[0].cache must be a list, got \"5\" (line 5)\n" +
				"config.cache.max-size must be a whole number, got \"big\" (line 8)",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := loadConfigFile(t, afero.NewMemMapFs(), testCase.content)

			require.EqualError(t, err, "failed to parse config file '"+configFile+"': "+testCase.expected)
		})
	}
}

func TestLoadConfigurationEmptyValues(t *testing.T) {
	_, err := loadConfigFile(t, afero.NewMemMapFs(), `
mappings:
  - from: http://localhost:3000
    to: https://github.com
    cache:
    mocks:
      - path: /a
        headers:
        response:
          code: 200
          raw: a
          delay:
`)

	require.NoError(t, err)
}

func TestLoadConfigurationEmptyFile(t *testing.T) {
	for name, content := range map[string]string{
		"empty":         "",
		"comments only": "# nothing yet\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadConfigFile(t, afero.NewMemMapFs(), content)

			require.EqualError(t, err, "mappings must not be empty")
		})
	}
}

func TestLoadConfigurationShorthand(t *testing.T) {
	t.Run("docs examples", func(t *testing.T) {
		tests := []struct {
			name     string
			content  string
			expected config.Mappings
		}{
			{
				name: "simplified syntax",
				content: `
mappings:
  - http://localhost:8080: https://github.com
`,
				expected: config.Mappings{
					{
						From: hosts.Localhost.HTTPPort(8080),
						To:   hosts.Github.HTTPS(),
					},
				},
			},
			{
				name: "mixed forms",
				content: `
mappings:
  - http://localhost:8080: https://github.com
  - http://host1:3000: https://gitlab.com
  - http://{repo}.local:8080: https://{repo}.example.io
  - from: http://host2:9090
    to: https://gitea.com
    mocks:
      - path: /api/ping
        response:
          code: 200
          raw: pong
`,
				expected: config.Mappings{
					{
						From: hosts.Localhost.HTTPPort(8080),
						To:   hosts.Github.HTTPS(),
					},
					{
						From: hosts.Parse("http://host1:3000"),
						To:   hosts.Parse("https://gitlab.com"),
					},
					{
						From: hosts.Parse("http://{repo}.local:8080"),
						To:   hosts.Parse("https://{repo}.example.io"),
					},
					{
						From: hosts.Parse("http://host2:9090"),
						To:   hosts.Parse("https://gitea.com"),
						Mocks: config.Mocks{
							{
								Matcher: config.RequestMatcher{Path: "/api/ping"},
								Response: config.Response{
									Code: 200,
									Raw:  "pong",
								},
							},
						},
					},
				},
			},
			{
				name: "host without scheme",
				content: `
mappings:
  - localhost: https://github.com
  - api.local: https://github.com
  - localhost:3000: https://github.com
`,
				expected: config.Mappings{
					{
						From: hosts.Parse("http://localhost"),
						To:   hosts.Github.HTTPS(),
					},
					{
						From: hosts.Parse("http://api.local"),
						To:   hosts.Github.HTTPS(),
					},
					{
						From: hosts.Localhost.HTTPPort(3000),
						To:   hosts.Github.HTTPS(),
					},
				},
			},
		}

		for _, testCase := range tests {
			t.Run(testCase.name, func(t *testing.T) {
				cfg, err := loadConfigFile(t, afero.NewMemMapFs(), testCase.content)
				require.NoError(t, err)

				assert.Equal(t, testCase.expected, cfg.Mappings)
			})
		}
	})

	t.Run("full docs example", func(t *testing.T) {
		fs := testutils.FsFromMap(t, map[string]string{
			"public/index.html":   "",
			"build/docs/index.md": "",
			"mocks/world.json":    "{}",
		})

		cfg, err := loadConfigFile(t, fs, `
proxy: http://localhost:8888

config:
  cache:
    expiration-time: 10m
    max-size: 52428800
    methods: [GET]

mappings:
  - http://localhost:8080: https://github.com
  - from: http://other.local:3000
    to: https://example.com
    statics:
      /static: ./public
      /docs: ./build/docs
    mocks:
      - path: /hello
        response:
          code: 200
          delay: 1m30s
          raw: Hello world
      - path: /world
        method: POST
        response:
          code: 203
          delay: 5s
          file: ./mocks/world.json
    scripts:
      - path: /api/custom
        method: POST
        script: |
          response:WriteHeader(200)
    cache:
      - /api/**
    har: ./recordings/other.har
`)
		require.NoError(t, err)

		assert.Len(t, cfg.Mappings, 2)
	})
}
