package cmd

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/commands"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	waitTimeout = 10 * time.Second
	waitTick    = 20 * time.Millisecond
)

func execute(ctx context.Context, args ...string) error {
	uncorsCmd.SetArgs(args)

	return uncorsCmd.ExecuteContext(ctx)
}

func writeConfig(t *testing.T, path string, port int) {
	t.Helper()

	content := fmt.Sprintf("mappings:\n  - http://localhost:%d: http://localhost\n", port)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func waitForPort(t *testing.T, port int) {
	t.Helper()

	require.Eventually(t, func() bool {
		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			return false
		}

		return conn.Close() == nil
	}, waitTimeout, waitTick, "port %d is not listening", port)
}

func TestUncorsCommand(t *testing.T) {
	t.Run("serves, reloads a changed config, and stops with the context", func(t *testing.T) {
		configPath := filepath.Join(t.TempDir(), "config.yaml")
		port := testutils.GetFreePort(t)
		writeConfig(t, configPath, port)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		done := make(chan error, 1)

		go func() {
			done <- execute(ctx, "--config", configPath, "--interactive=false")
		}()

		waitForPort(t, port)

		reloadedPort := testutils.GetFreePort(t)
		writeConfig(t, configPath, reloadedPort)
		waitForPort(t, reloadedPort)

		cancel()

		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(waitTimeout):
			t.Fatal("uncors did not stop after context cancellation")
		}
	})

	t.Run("reports a port in use", func(t *testing.T) {
		configPath := filepath.Join(t.TempDir(), "config.yaml")
		port := testutils.GetFreePort(t)
		writeConfig(t, configPath, port)

		listener, err := (&net.ListenConfig{}).Listen(
			t.Context(), "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
		)
		require.NoError(t, err)

		defer listener.Close()

		err = execute(t.Context(), "--config", configPath, "--interactive=false")
		require.ErrorContains(t, err, "cannot listen on port "+strconv.Itoa(port))
	})
}

func TestGenerateCertsCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	require.ErrorIs(t, execute(t.Context(), "generate-certs", "--validity-days=0"), commands.ErrInvalidValidityDays)

	require.NoError(t, execute(t.Context(), "generate-certs", "--validity-days=7", "--force=false"))
	assert.FileExists(t, filepath.Join(home, ".config", "uncors", "ca.crt"))

	err := execute(t.Context(), "generate-certs", "--validity-days=7", "--force=false")
	require.ErrorIs(t, err, commands.ErrCAAlreadyExists)
	require.NoError(t, execute(t.Context(), "generate-certs", "--validity-days=7", "--force"))
}
