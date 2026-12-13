//go:build integration

package script_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/testing/hosts"
	"github.com/evg4b/uncors/testing/integration"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const replaceURLScript = `
local url, err = request:ReplaceURL(request.query_params["url"])
if url == nil then
  response:WriteHeader(422)
  response:WriteString(err)
  return
end
response:WriteString(url)
`

func TestScriptReplaceURL(t *testing.T) {
	port := testutils.GetFreePort(t)
	script := config.Scripts{{
		Matcher: config.RequestMatcher{Path: "/replace"},
		Script:  config.InlineScript(replaceURLScript),
	}}

	backend := integration.NewBackend(t, nil)
	env := integration.New(t, backend, &config.UncorsConfig{
		Mappings: config.Mappings{
			{
				From:    hosts.Parse(fmt.Sprintf("https://one.local:%d", port)),
				To:      hosts.Parse("https://api.one.example.com"),
				Scripts: script,
			},
			{
				From:    hosts.Parse(fmt.Sprintf("https://{tenant}.two.local:%d", port)),
				To:      hosts.Parse("https://{tenant}.two.example.com"),
				Scripts: script,
			},
		},
	})

	replace := func(t *testing.T, host, rawURL string) *integration.Result {
		t.Helper()

		request := integration.NewRequest(t, http.MethodGet, env.URL(host, "/replace"))
		request.URL.RawQuery = "url=" + rawURL

		return env.Do(t, request)
	}

	t.Run("upstream url becomes the local url of the mapping", func(t *testing.T) {
		result := replace(t, "one.local", "https://api.one.example.com/users/1")

		require.Equal(t, http.StatusOK, result.Response.StatusCode, result.BodyString())
		assert.Equal(t, env.URL("one.local", "/users/1"), result.BodyString())
		assert.False(t, result.HasBackendRequest())
	})

	t.Run("placeholders are filled from the replaced url", func(t *testing.T) {
		result := replace(t, "acme.two.local", "https://globex.two.example.com/a")

		require.Equal(t, http.StatusOK, result.Response.StatusCode, result.BodyString())
		assert.Equal(t, env.URL("globex.two.local", "/a"), result.BodyString())
	})

	t.Run("the mapping of the current request is used", func(t *testing.T) {
		result := replace(t, "acme.two.local", "https://api.one.example.com/users/1")

		assert.Equal(t, http.StatusUnprocessableEntity, result.Response.StatusCode)
		assert.Contains(t, result.BodyString(), "is not matched")
	})
}
