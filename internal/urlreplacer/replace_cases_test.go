package urlreplacer_test

import (
	"testing"

	"github.com/evg4b/uncors/internal/urlreplacer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplacerReplaceCases(t *testing.T) {
	tests := []struct {
		name   string
		source string
		target string
		cases  map[string]string
	}{
		{
			name:   "plain host",
			source: "http://local.dev",
			target: "https://api.com",
			cases: map[string]string{
				"http://local.dev":                  "https://api.com",
				"http://local.dev/":                 "https://api.com/",
				"http://local.dev/users/1":          "https://api.com/users/1",
				"http://local.dev?page=2":           "https://api.com?page=2",
				"http://local.dev/users?page=2#top": "https://api.com/users?page=2#top",
				"http://local.dev//double//slash/":  "https://api.com//double//slash/",
			},
		},
		{
			name:   "same source and target",
			source: "http://local.dev",
			target: "http://local.dev",
			cases: map[string]string{
				"http://local.dev/users": "http://local.dev/users",
			},
		},
		{
			name:   "target scheme replaces any request scheme",
			source: "http://local.dev",
			target: "https://api.com",
			cases: map[string]string{
				"http://local.dev":  "https://api.com",
				"https://local.dev": "https://api.com",
				"//local.dev":       "https://api.com",
				"local.dev":         "api.com",
			},
		},
		{
			name:   "target without scheme keeps the request scheme",
			source: "local.dev",
			target: "api.com",
			cases: map[string]string{
				"http://local.dev":  "http://api.com",
				"https://local.dev": "https://api.com",
				"//local.dev":       "//api.com",
				"local.dev":         "api.com",
			},
		},
		{
			name:   "source port is dropped",
			source: "http://local.dev:3000",
			target: "https://api.com",
			cases: map[string]string{
				"http://local.dev:3000/users": "https://api.com/users",
				"http://local.dev:4000/users": "https://api.com/users",
				"http://local.dev/users":      "https://api.com/users",
			},
		},
		{
			name:   "target port is added",
			source: "http://local.dev",
			target: "https://api.com:8443",
			cases: map[string]string{
				"http://local.dev":             "https://api.com:8443",
				"http://local.dev:3000/users":  "https://api.com:8443/users",
				"http://local.dev:3000?page=2": "https://api.com:8443?page=2",
			},
		},
		{
			name:   "ip addresses",
			source: "http://127.0.0.1:3000",
			target: "http://[::1]:8080",
			cases: map[string]string{
				"http://127.0.0.1:3000/users": "http://[::1]:8080/users",
			},
		},
		{
			name:   "ipv6 source",
			source: "http://[::1]:3000",
			target: "https://api.com",
			cases: map[string]string{
				"http://[::1]:3000/users": "https://api.com/users",
				"http://[::1]/users":      "https://api.com/users",
			},
		},
		{
			name:   "placeholders in another order",
			source: "http://{region}.{tenant}.local.dev",
			target: "https://{tenant}.{region}.api.com",
			cases: map[string]string{
				"http://eu.acme.local.dev/users": "https://acme.eu.api.com/users",
				"http://same.same.local.dev":     "https://same.same.api.com",
			},
		},
		{
			name:   "placeholder used twice in the target",
			source: "http://{tenant}.local.dev",
			target: "https://{tenant}.{tenant}.api.com",
			cases: map[string]string{
				"http://acme.local.dev": "https://acme.acme.api.com",
			},
		},
		{
			name:   "placeholder unused in the target",
			source: "http://{tenant}.local.dev",
			target: "https://api.com",
			cases: map[string]string{
				"http://acme.local.dev/users": "https://api.com/users",
			},
		},
		{
			name:   "placeholder unknown to the source stays text",
			source: "http://local.dev",
			target: "https://{tenant}.api.com",
			cases: map[string]string{
				"http://local.dev/users": "https://${tenant}.api.com/users",
			},
		},
		{
			name:   "placeholder is the whole host",
			source: "http://{host}",
			target: "https://{host}",
			cases: map[string]string{
				"http://localhost:3000/users": "https://localhost/users",
			},
		},
		{
			name:   "placeholders inside one label",
			source: "http://{app}-{env}.local.dev",
			target: "https://{env}.{app}x.api.com",
			cases: map[string]string{
				"http://shop-dev.local.dev":    "https://dev.shopx.api.com",
				"http://my-shop-dev.local.dev": "https://dev.my-shopx.api.com",
			},
		},
		{
			name:   "placeholder names with similar prefixes",
			source: "http://{a}.{ab}.{a_1}.dev",
			target: "https://{a_1}.{ab}.{a}.com",
			cases: map[string]string{
				"http://one.two.three.dev": "https://three.two.one.com",
			},
		},
		{
			name:   "placeholder and host case",
			source: "http://{Tenant}.Local.dev",
			target: "https://{TENANT}.API.com",
			cases: map[string]string{
				"http://acme.local.dev/Users": "https://acme.api.com/Users",
				"http://ACME.local.dev":       "https://ACME.api.com",
			},
		},
		{
			name:   "dollar signs are text",
			source: "http://{tenant}.local.dev",
			target: "https://{tenant}.a$b.com",
			cases: map[string]string{
				"http://acme.local.dev":                           "https://acme.a$b.com",
				"http://a$1.local.dev":                            "https://a$1.a$b.com",
				"http://acme.local.dev/$1/$$/${tenant}?q=$tenant": "https://acme.a$b.com/$1/$$/${tenant}?q=$tenant",
				"http://acme.local.dev/${scheme}${_dot}${path}":   "https://acme.a$b.com/${scheme}${_dot}${path}",
			},
		},
		{
			name:   "path and query are copied as is",
			source: "http://local.dev",
			target: "https://api.com",
			cases: map[string]string{
				"http://local.dev/a%2Fb%20c?q=%7Bx%7D":           "https://api.com/a%2Fb%20c?q=%7Bx%7D",
				"http://local.dev/привет?q=мир":                  "https://api.com/привет?q=мир",
				"http://local.dev/r?to=http://local.dev/users":   "https://api.com/r?to=http://local.dev/users",
				"http://local.dev/{tenant}/a:b@c;d=1,2":          "https://api.com/{tenant}/a:b@c;d=1,2",
				"http://local.dev/local.dev?host=local.dev:3000": "https://api.com/local.dev?host=local.dev:3000",
			},
		},
		{
			name:   "placeholders named like url parts",
			source: "http://{path}.{scheme}.dev",
			target: "https://{scheme}.{path}.com",
			cases: map[string]string{
				"http://a.b.dev/users": "https://b.a.com/users",
				"a.b.dev/users":        "b.a.com/users",
			},
		},
		{
			name:   "cookie domain",
			source: "https://{tenant}.api.com",
			target: "http://{tenant}.local.dev:3000",
			cases: map[string]string{
				".acme.api.com": ".acme.local.dev:3000",
				"acme.api.com":  "acme.local.dev:3000",
			},
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			replacer, err := urlreplacer.NewReplacer(testCase.source, testCase.target)
			require.NoError(t, err)

			for source, expected := range testCase.cases {
				actual, err := replacer.Replace(source)

				require.NoError(t, err, source)
				assert.Equal(t, expected, actual, source)
				assert.Equal(t, expected, replacer.ReplaceSoft(source), source)
			}
		})
	}
}

func TestReplacerReplaceNotMatched(t *testing.T) {
	tests := []struct {
		name   string
		source string
		urls   []string
	}{
		{
			name:   "plain host",
			source: "http://local.dev",
			urls: []string{
				"",
				"/users",
				"http://",
				"http://other.dev",
				"http://localXdev",
				"http://LOCAL.dev",
				"HTTP://local.dev",
				"ws://local.dev",
				"ftp://local.dev",
				"http:local.dev",
				"http:///local.dev",
				"http://www.local.dev",
				"http://evil-local.dev",
				"http://local.dev.evil.com",
				"http://local.dev@evil.com",
				"http://user:pass@local.dev",
				"http://evil.com/local.dev",
				"http://evil.com?u=http://local.dev",
				"http://local.dev:",
				"http://local.dev:port",
				"http://local.dev#top",
				"http://local.dev/a\nb",
				" http://local.dev",
			},
		},
		{
			name:   "placeholder",
			source: "http://{tenant}.local.dev",
			urls: []string{
				"http://local.dev",
				"http://.local.dev",
				"http://a.b.local.dev",
				"http://a:b.local.dev",
				"http://a@b.local.dev",
				"http://a/b.local.dev",
			},
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			replacer, err := urlreplacer.NewReplacer(testCase.source, "https://api.com")
			require.NoError(t, err)

			for _, source := range testCase.urls {
				actual, err := replacer.Replace(source)

				require.ErrorIs(t, err, urlreplacer.ErrURLNotMatched, source)
				assert.Empty(t, actual, source)
				assert.Equal(t, source, replacer.ReplaceSoft(source))
			}
		})
	}
}

func TestReplacersRoundTrip(t *testing.T) {
	replacers, err := urlreplacer.NewReplacers(
		"http://{region}-{tenant}.local.dev:3000",
		"https://{tenant}.{region}.api.com:8443",
	)
	require.NoError(t, err)

	const (
		local    = "http://eu-acme.local.dev:3000/a%20b/${tenant}?q=$1"
		upstream = "https://acme.eu.api.com:8443/a%20b/${tenant}?q=$1"
	)

	actual, err := replacers.Target.Replace(local)
	require.NoError(t, err)
	assert.Equal(t, upstream, actual)

	actual, err = replacers.Source.Replace(upstream)
	require.NoError(t, err)
	assert.Equal(t, local, actual)
}

func TestNewReplacerInvalidHosts(t *testing.T) {
	const valid = "http://local.dev"

	for _, invalid := range []string{"*.local.dev", "http://local.dev/path", "http://local.dev?q=1", "http://local dev"} {
		_, err := urlreplacer.NewReplacer(invalid, valid)
		require.ErrorIs(t, err, urlreplacer.ErrInvalidSourceURL, invalid)

		_, err = urlreplacer.NewReplacer(valid, invalid)
		require.ErrorIs(t, err, urlreplacer.ErrInvalidTargetURL, invalid)
	}

	_, err := urlreplacer.NewReplacer("http://{Tenant}.{tenant}.dev", valid)
	require.ErrorIs(t, err, urlreplacer.ErrDuplicateSourceKey)

	_, err = urlreplacer.NewReplacer("http://local.dev:", valid)
	require.ErrorContains(t, err, "empty port")
}
