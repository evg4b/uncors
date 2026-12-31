package urlreplacer_test

import (
	"strings"
	"testing"

	"github.com/evg4b/uncors/internal/urlreplacer"
	"github.com/stretchr/testify/require"
)

func BenchmarkReplace(b *testing.B) {
	benchmarks := []struct {
		name   string
		source string
		target string
		url    string
	}{
		{
			name:   "plain",
			source: "http://local.dev:3000",
			target: "https://api.com",
			url:    "http://local.dev:3000/api/v1/users?page=2",
		},
		{
			name:   "one placeholder",
			source: "http://{tenant}.local.dev:3000",
			target: "https://{tenant}.api.com",
			url:    "http://acme.local.dev:3000/api/v1/users?page=2",
		},
		{
			name:   "three placeholders",
			source: "http://{app}.{region}.{tenant}.local.dev",
			target: "https://{tenant}.{region}.{app}.api.com",
			url:    "http://shop.eu.acme.local.dev/api/v1/users?page=2",
		},
		{
			name:   "without scheme",
			source: "https://{tenant}.api.com",
			target: "http://{tenant}.local.dev",
			url:    ".acme.api.com",
		},
		{
			name:   "long query",
			source: "http://{tenant}.local.dev",
			target: "https://{tenant}.api.com",
			url:    "http://acme.local.dev/search?q=" + strings.Repeat("a", 2000),
		},
	}

	for _, benchmark := range benchmarks {
		b.Run(benchmark.name, func(b *testing.B) {
			replacer, err := urlreplacer.NewReplacer(benchmark.source, benchmark.target)
			require.NoError(b, err)

			_, err = replacer.Replace(benchmark.url)
			require.NoError(b, err)

			b.ReportAllocs()

			for b.Loop() {
				_, _ = replacer.Replace(benchmark.url)
			}
		})
	}
}

func BenchmarkReplaceNotMatched(b *testing.B) {
	replacer, err := urlreplacer.NewReplacer("http://{tenant}.local.dev", "https://{tenant}.api.com")
	require.NoError(b, err)

	b.ReportAllocs()

	for b.Loop() {
		replacer.ReplaceSoft("http://other.host/api/v1/users?page=2")
	}
}

func BenchmarkNewReplacer(b *testing.B) {
	b.ReportAllocs()

	for b.Loop() {
		_, _ = urlreplacer.NewReplacer("http://{tenant}.local.dev:3000", "https://{tenant}.api.com")
	}
}
