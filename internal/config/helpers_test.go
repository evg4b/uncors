package config_test

import (
	"testing"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeMappings(t *testing.T) {
	t.Run("port extraction and normalization", func(t *testing.T) {
		testsCases := []struct {
			name     string
			mappings config.Mappings
			expected config.Mappings
		}{
			{
				name: "custom HTTP port",
				mappings: config.Mappings{
					{
						From: hosts.Localhost.HTTPPort(3000),
						To:   hosts.Github.Host(),
					},
				},
				expected: config.Mappings{
					{
						From: hosts.Localhost.HTTPPort(3000),
						To:   hosts.Github.Host(),
					},
				},
			},
			{
				name: "custom HTTPS port",
				mappings: config.Mappings{
					{
						From: hosts.Localhost.HTTPSPort(3443),
						To:   hosts.Github.HTTPS(),
					},
				},
				expected: config.Mappings{
					{
						From: hosts.Localhost.HTTPSPort(3443),
						To:   hosts.Github.HTTPS(),
					},
				},
			},
			{
				name: "default HTTP port - should hide port in normalized URL",
				mappings: config.Mappings{
					{
						From: hosts.Localhost.HTTPPort(80),
						To:   hosts.Github.HTTPS(),
					},
				},
				expected: config.Mappings{
					{
						From: hosts.Localhost.HTTP(),
						To:   hosts.Github.HTTPS(),
					},
				},
			},
			{
				name: "default HTTPS port - should hide port in normalized URL",
				mappings: config.Mappings{
					{
						From: hosts.Localhost.HTTPSPort(443),
						To:   hosts.Github.HTTPS(),
					},
				},
				expected: config.Mappings{
					{
						From: hosts.Localhost.HTTPS(),
						To:   hosts.Github.HTTPS(),
					},
				},
			},
			{
				name: "HTTP without port - should use default 80 and hide it",
				mappings: config.Mappings{
					{
						From: hosts.Localhost.HTTP(),
						To:   hosts.Github.HTTPS(),
					},
				},
				expected: config.Mappings{
					{
						From: hosts.Localhost.HTTP(),
						To:   hosts.Github.HTTPS(),
					},
				},
			},
			{
				name: "HTTPS without port - should use default 443 and hide it",
				mappings: config.Mappings{
					{
						From: hosts.Localhost.HTTPS(),
						To:   hosts.Github.HTTPS(),
					},
				},
				expected: config.Mappings{
					{
						From: hosts.Localhost.HTTPS(),
						To:   hosts.Github.HTTPS(),
					},
				},
			},
			{
				name: "host only (no scheme, no port) - should default to HTTP with port 80",
				mappings: config.Mappings{
					{
						From: hosts.Localhost.Host(),
						To:   hosts.Github.HTTPS(),
					},
				},
				expected: config.Mappings{
					{
						From: hosts.Localhost.HTTP(),
						To:   hosts.Github.HTTPS(),
					},
				},
			},
			{
				name: "mixed ports in different mappings",
				mappings: config.Mappings{
					{
						From: hosts.Localhost1.HTTPPort(8080),
						To:   hosts.Github.HTTPS(),
					},
					{
						From: hosts.Localhost2.HTTPSPort(8443),
						To:   hosts.Github.HTTP(),
					},
					{
						From: hosts.Localhost3.HTTP(),
						To:   hosts.APIGithub.HTTP(),
					},
					{
						From: hosts.Localhost4.HTTPS(),
						To:   hosts.APIGithub.HTTPS(),
					},
				},
				expected: config.Mappings{
					{
						From: hosts.Localhost1.HTTPPort(8080),
						To:   hosts.Github.HTTPS(),
					},
					{
						From: hosts.Localhost2.HTTPSPort(8443),
						To:   hosts.Github.HTTP(),
					},
					{
						From: hosts.Localhost3.HTTP(),
						To:   hosts.APIGithub.HTTP(),
					},
					{
						From: hosts.Localhost4.HTTPS(),
						To:   hosts.APIGithub.HTTPS(),
					},
				},
			},
		}
		for _, testCase := range testsCases {
			t.Run(testCase.name, func(t *testing.T) {
				actual := config.NormalizeMappings(testCase.mappings)

				assert.Equal(t, testCase.expected, actual)
			})
		}
	})
}

func TestToMappings(t *testing.T) {
	first := hosts.Localhost1.HTTP().String()
	second := hosts.Localhost2.HTTPPort(9090).String()
	github := hosts.Github.Host().String()
	stackoverflow := hosts.Stackoverflow.Host().String()

	t.Run("pairs every from with its to", func(t *testing.T) {
		actual, err := config.ToMappings([]string{first, second}, []string{github, stackoverflow})
		require.NoError(t, err)

		assert.Equal(t, config.Mappings{
			{
				From: hosts.Localhost1.HTTP(),
				To:   hosts.Github.Host(),
			},
			{
				From: hosts.Localhost2.HTTPPort(9090),
				To:   hosts.Stackoverflow.Host(),
			},
		}, actual)
	})

	t.Run("rejects more from than to", func(t *testing.T) {
		_, err := config.ToMappings([]string{first, second}, []string{github})
		require.ErrorIs(t, err, config.ErrNoToPair)
	})

	t.Run("rejects more to than from", func(t *testing.T) {
		_, err := config.ToMappings([]string{first}, []string{github, stackoverflow})
		require.ErrorIs(t, err, config.ErrNoFromPair)
	})

	t.Run("rejects invalid hosts", func(t *testing.T) {
		_, err := config.ToMappings([]string{first}, []string{"http://loca^host"})
		require.ErrorContains(t, err, "invalid `to` value")

		_, err = config.ToMappings([]string{"http://loca^host"}, []string{github})
		require.ErrorContains(t, err, "invalid `from` value")
	})
}
