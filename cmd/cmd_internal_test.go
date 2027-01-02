package cmd

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/testing/testutils"
	"github.com/spf13/afero"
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
	setup := func(t *testing.T) (string, string, string) {
		t.Helper()

		home := t.TempDir()
		t.Setenv("HOME", home)

		caDir := filepath.Join(home, ".config", "uncors")

		return caDir, filepath.Join(caDir, "ca.crt"), filepath.Join(caDir, "ca.key")
	}

	t.Run("generates a CA with the requested validity", func(t *testing.T) {
		_, certPath, keyPath := setup(t)

		require.NoError(t, execute(t.Context(), "generate-certs", "--validity-days=730", "--force=false"))

		cert, key, err := certs.Load(afero.NewOsFs(), certPath, keyPath)
		require.NoError(t, err)
		assert.NotNil(t, key)
		assert.InDelta(t, 730, cert.NotAfter.Sub(cert.NotBefore).Hours()/24, 1)
	})

	t.Run("overwrites the CA only with the force flag", func(t *testing.T) {
		_, certPath, keyPath := setup(t)
		fs := afero.NewOsFs()

		require.NoError(t, execute(t.Context(), "generate-certs", "--validity-days=7", "--force=false"))

		original, _, err := certs.Load(fs, certPath, keyPath)
		require.NoError(t, err)

		err = execute(t.Context(), "generate-certs", "--validity-days=7", "--force=false")
		require.ErrorIs(t, err, errCAAlreadyExists)

		kept, _, err := certs.Load(fs, certPath, keyPath)
		require.NoError(t, err)
		assert.Equal(t, original.SerialNumber, kept.SerialNumber)

		require.NoError(t, os.Chmod(keyPath, 0o644))
		require.NoError(t, execute(t.Context(), "generate-certs", "--validity-days=7", "--force"))

		replaced, _, err := certs.Load(fs, certPath, keyPath)
		require.NoError(t, err)
		assert.NotEqual(t, original.SerialNumber, replaced.SerialNumber)

		keyInfo, err := os.Stat(keyPath)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), keyInfo.Mode().Perm())
	})

	for _, testCase := range []struct {
		filename string
		message  string
		wantErr  error
	}{
		{"ca.crt", "CA certificate already exists at ", errCAAlreadyExists},
		{"ca.key", "CA private key already exists at ", errCAKeyAlreadyExists},
	} {
		t.Run("suggests the force flag when only "+testCase.filename+" exists", func(t *testing.T) {
			caDir, _, _ := setup(t)
			path := filepath.Join(caDir, testCase.filename)

			require.NoError(t, os.MkdirAll(caDir, 0o755))
			require.NoError(t, os.WriteFile(path, []byte("existing"), 0o600))

			var output bytes.Buffer

			generateCertsCmd.SetOut(&output)
			t.Cleanup(func() { generateCertsCmd.SetOut(nil) })

			err := execute(t.Context(), "generate-certs", "--validity-days=7", "--force=false")
			require.ErrorIs(t, err, testCase.wantErr)
			assert.Contains(t, output.String(), testCase.message+path)
			assert.Contains(t, output.String(), "Use --force to overwrite")
			assert.NotContains(t, output.String(), "%!")
		})
	}

	for _, days := range []string{"0", "-1"} {
		t.Run("rejects validity days "+days, func(t *testing.T) {
			caDir, _, _ := setup(t)

			err := execute(t.Context(), "generate-certs", "--validity-days="+days, "--force=false")
			require.ErrorIs(t, err, errInvalidValidityDays)
			assert.NoDirExists(t, caDir)
		})
	}
}
