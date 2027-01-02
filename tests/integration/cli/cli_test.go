package cli_test

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/evg4b/uncors/testing/integration"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVersion(t *testing.T) {
	expected := fmt.Sprintf("version: %s (%s)\n", integration.UncorsTestVersion, runtime.Version())

	t.Run("short", func(t *testing.T) {
		cmd := integration.UncorsCommand(t, []string{"-v"})
		bytes, err := cmd.CombinedOutput()
		require.NoError(t, err)

		assert.Equal(t, expected, string(bytes))
	})

	t.Run("full", func(t *testing.T) {
		cmd := integration.UncorsCommand(t, []string{"--version"})
		bytes, err := cmd.CombinedOutput()
		require.NoError(t, err)

		assert.Equal(t, expected, string(bytes))
	})
}
