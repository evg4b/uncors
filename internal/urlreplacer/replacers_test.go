package urlreplacer_test

import (
	"testing"

	"github.com/evg4b/uncors/internal/urlreplacer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewReplacers(t *testing.T) {
	t.Run("converts both ways", func(t *testing.T) {
		replacers, err := urlreplacer.NewReplacers("http://{tenant}.local.dev:3000", "https://{tenant}.api.com")
		require.NoError(t, err)

		target, err := replacers.Target.Replace("http://acme.local.dev:3000/a?b=1")
		require.NoError(t, err)
		assert.Equal(t, "https://acme.api.com/a?b=1", target)

		source, err := replacers.Source.Replace("https://acme.api.com/a?b=1")
		require.NoError(t, err)
		assert.Equal(t, "http://acme.local.dev:3000/a?b=1", source)
	})

	t.Run("rejects an invalid url", func(t *testing.T) {
		_, err := urlreplacer.NewReplacers("http://local.dev", string(rune(0x7f)))
		require.Error(t, err)
	})
}

func TestReplacersContext(t *testing.T) {
	t.Run("returns the stored replacers", func(t *testing.T) {
		replacers, err := urlreplacer.NewReplacers("http://local.dev", "https://api.com")
		require.NoError(t, err)

		actual, err := urlreplacer.FromContext(urlreplacer.WithReplacers(t.Context(), replacers))
		require.NoError(t, err)
		assert.Same(t, replacers, actual)
	})

	t.Run("fails without replacers", func(t *testing.T) {
		_, err := urlreplacer.FromContext(t.Context())
		require.ErrorIs(t, err, urlreplacer.ErrNoReplacers)
	})
}
