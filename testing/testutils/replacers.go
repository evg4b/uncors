package testutils

import (
	"testing"

	"github.com/evg4b/uncors/internal/contracts"
	"github.com/evg4b/uncors/internal/infra"
	"github.com/evg4b/uncors/internal/urlreplacer"
	"github.com/stretchr/testify/require"
)

// WithReplacers gives handler the URL replacers the router adds for a mapping
// from local to upstream.
func WithReplacers(tb testing.TB, local, upstream string, handler contracts.Handler) contracts.Handler {
	tb.Helper()

	replacers, err := urlreplacer.NewReplacers(local, upstream)
	require.NoError(tb, err)

	return infra.HandlerFunc(func(writer contracts.ResponseWriter, request *contracts.Request) error {
		return handler.ServeHTTP(writer, request.WithContext(urlreplacer.WithReplacers(request.Context(), replacers)))
	})
}
