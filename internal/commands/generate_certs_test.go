package commands_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/commands"
	"github.com/evg4b/uncors/internal/tui/render"
	"github.com/evg4b/uncors/testing/mocks"
	"github.com/spf13/afero"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	configDir  = ".config"
	caCertFile = "ca.crt"
	caKeyFile  = "ca.key"
	version    = "v0.0.0"
)

func TestNewGenerateCertsCommand(t *testing.T) {
	t.Run("should create new command", func(t *testing.T) {
		fs := afero.NewOsFs()
		cmd := commands.NewGenerateCertsCommand(
			commands.WithFs(fs),
			commands.WithOutput(mocks.NoopOutput()),
		)
		assert.NotNil(t, cmd)
	})
}

func TestGenerateCertsCommand_DefineFlags(t *testing.T) {
	cmd := commands.NewGenerateCertsCommand(
		commands.WithFs(afero.NewOsFs()),
		commands.WithOutput(mocks.NoopOutput()),
	)
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)

	cmd.DefineFlags(flags, version)

	for name, defValue := range map[string]string{
		"validity-days": "365",
		"force":         "false",
	} {
		flag := flags.Lookup(name)
		require.NotNil(t, flag, name)
		assert.Equal(t, defValue, flag.DefValue, name)
	}
}

func TestGenerateCertsCommand_Execute(t *testing.T) {
	t.Run("should generate CA certificate successfully", func(t *testing.T) {
		tmpDir := t.TempDir()

		fakeHome := filepath.Join(tmpDir, "home")
		t.Setenv("HOME", fakeHome)

		fs := afero.NewOsFs()

		require.NoError(t, os.MkdirAll(fakeHome, 0o755))

		cmd := commands.NewGenerateCertsCommand(
			commands.WithFs(fs),
			commands.WithOutput(mocks.NoopOutput()),
		)
		flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
		cmd.DefineFlags(flags, version)

		err := cmd.Execute()
		require.NoError(t, err)

		caDir := filepath.Join(fakeHome, configDir, "uncors")
		assert.FileExists(t, filepath.Join(caDir, caCertFile))
		assert.FileExists(t, filepath.Join(caDir, caKeyFile))

		cert, key, err := certs.Load(fs,
			filepath.Join(caDir, caCertFile),
			filepath.Join(caDir, caKeyFile),
		)
		require.NoError(t, err)
		assert.NotNil(t, cert)
		assert.NotNil(t, key)
	})

	t.Run("should respect custom validity days", func(t *testing.T) {
		tmpDir := t.TempDir()

		fakeHome := filepath.Join(tmpDir, "home")
		t.Setenv("HOME", fakeHome)

		fs := afero.NewOsFs()

		require.NoError(t, os.MkdirAll(fakeHome, 0o755))

		cmd := commands.NewGenerateCertsCommand(
			commands.WithFs(fs),
			commands.WithOutput(mocks.NoopOutput()),
		)
		flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
		cmd.DefineFlags(flags, version)

		err := flags.Set("validity-days", "730")
		require.NoError(t, err)

		err = cmd.Execute()
		require.NoError(t, err)

		caDir := filepath.Join(fakeHome, configDir, "uncors")
		cert, _, err := certs.Load(fs,
			filepath.Join(caDir, caCertFile),
			filepath.Join(caDir, caKeyFile),
		)
		require.NoError(t, err)

		duration := cert.NotAfter.Sub(cert.NotBefore)
		expectedDays := 730
		actualDays := int(duration.Hours() / 24)
		assert.InDelta(t, expectedDays, actualDays, 1.0)
	})

	t.Run("should fail when CA already exists without force flag", func(t *testing.T) {
		tmpDir := t.TempDir()

		fs := afero.NewOsFs()
		fakeHome := filepath.Join(tmpDir, "home")
		require.NoError(t, os.MkdirAll(fakeHome, 0o755))
		t.Setenv("HOME", fakeHome)

		cmd1 := commands.NewGenerateCertsCommand(
			commands.WithFs(fs),
			commands.WithOutput(mocks.NoopOutput()),
		)
		flags1 := pflag.NewFlagSet("test", pflag.ContinueOnError)
		cmd1.DefineFlags(flags1, version)
		err := cmd1.Execute()
		require.NoError(t, err)

		cmd2 := commands.NewGenerateCertsCommand(
			commands.WithFs(fs),
			commands.WithOutput(mocks.NoopOutput()),
		)
		flags2 := pflag.NewFlagSet("test", pflag.ContinueOnError)
		cmd2.DefineFlags(flags2, version)
		err = cmd2.Execute()
		require.Error(t, err)
	})

	t.Run("should overwrite CA with force flag", func(t *testing.T) {
		tmpDir := t.TempDir()

		fs := afero.NewOsFs()
		fakeHome := filepath.Join(tmpDir, "home")
		require.NoError(t, os.MkdirAll(fakeHome, 0o755))
		t.Setenv("HOME", fakeHome)

		cmd1 := commands.NewGenerateCertsCommand(
			commands.WithFs(fs),
			commands.WithOutput(mocks.NoopOutput()),
		)
		flags1 := pflag.NewFlagSet("test", pflag.ContinueOnError)
		cmd1.DefineFlags(flags1, version)
		err := cmd1.Execute()
		require.NoError(t, err)

		caDir := filepath.Join(fakeHome, configDir, "uncors")
		cert1, _, err := certs.Load(fs,
			filepath.Join(caDir, caCertFile),
			filepath.Join(caDir, caKeyFile),
		)
		require.NoError(t, err)

		cmd2 := commands.NewGenerateCertsCommand(
			commands.WithFs(fs),
			commands.WithOutput(mocks.NoopOutput()),
		)
		flags2 := pflag.NewFlagSet("test", pflag.ContinueOnError)
		cmd2.DefineFlags(flags2, version)
		err = flags2.Set("force", "true")
		require.NoError(t, err)

		err = cmd2.Execute()
		require.NoError(t, err)

		cert2, _, err := certs.Load(fs,
			filepath.Join(caDir, caCertFile),
			filepath.Join(caDir, caKeyFile),
		)
		require.NoError(t, err)
		assert.NotEqual(t, cert1.SerialNumber, cert2.SerialNumber)
	})

	t.Run("should create directory if not exists", func(t *testing.T) {
		tmpDir := t.TempDir()

		fakeHome := filepath.Join(tmpDir, "home")
		t.Setenv("HOME", fakeHome)

		fs := afero.NewOsFs()
		cmd := commands.NewGenerateCertsCommand(
			commands.WithFs(fs),
			commands.WithOutput(mocks.NoopOutput()),
		)
		flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
		cmd.DefineFlags(flags, version)

		err := cmd.Execute()
		require.NoError(t, err)

		caDir := filepath.Join(fakeHome, configDir, "uncors")
		assert.DirExists(t, caDir)
	})

	for _, testCase := range []struct {
		name     string
		filename string
		content  []byte
		wantErr  error
	}{
		{"only cert file", caCertFile, []byte("cert"), commands.ErrCAAlreadyExists},
		{"only key file", caKeyFile, []byte("key"), commands.ErrCAKeyAlreadyExists},
	} {
		t.Run("should fail when "+testCase.name+" exists without force flag", func(t *testing.T) {
			tmpDir := t.TempDir()

			fakeHome := filepath.Join(tmpDir, "home")
			require.NoError(t, os.MkdirAll(fakeHome, 0o755))
			t.Setenv("HOME", fakeHome)

			caDir := filepath.Join(fakeHome, configDir, "uncors")
			require.NoError(t, os.MkdirAll(caDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(caDir, testCase.filename), testCase.content, 0o600))

			fs := afero.NewOsFs()
			cmd := commands.NewGenerateCertsCommand(
				commands.WithFs(fs),
				commands.WithOutput(mocks.NoopOutput()),
			)
			flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
			cmd.DefineFlags(flags, version)

			err := cmd.Execute()
			require.Error(t, err)
			assert.Equal(t, testCase.wantErr, err)
		})
	}

	t.Run("should suggest the force flag when the certificate exists", func(t *testing.T) {
		fakeHome := filepath.Join(t.TempDir(), "home")
		t.Setenv("HOME", fakeHome)

		caDir := filepath.Join(fakeHome, configDir, "uncors")
		require.NoError(t, os.MkdirAll(caDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(caDir, caCertFile), []byte("cert"), 0o600))

		var output bytes.Buffer

		cmd := commands.NewGenerateCertsCommand(
			commands.WithFs(afero.NewOsFs()),
			commands.WithOutput(render.NewCliOutput(&output)),
		)
		cmd.DefineFlags(pflag.NewFlagSet("test", pflag.ContinueOnError), version)

		require.ErrorIs(t, cmd.Execute(), commands.ErrCAAlreadyExists)
		assert.Contains(t, output.String(), "CA certificate already exists at "+filepath.Join(caDir, caCertFile))
		assert.Contains(t, output.String(), "Use --force to overwrite")
		assert.NotContains(t, output.String(), "%!")
	})

	t.Run("should restrict the key permissions when overwriting with force flag", func(t *testing.T) {
		fakeHome := filepath.Join(t.TempDir(), "home")
		t.Setenv("HOME", fakeHome)

		caDir := filepath.Join(fakeHome, configDir, "uncors")
		require.NoError(t, os.MkdirAll(caDir, 0o755))

		keyPath := filepath.Join(caDir, caKeyFile)
		require.NoError(t, os.WriteFile(keyPath, []byte("key"), 0o600))
		require.NoError(t, os.Chmod(keyPath, 0o644))

		cmd := commands.NewGenerateCertsCommand(
			commands.WithFs(afero.NewOsFs()),
			commands.WithOutput(mocks.NoopOutput()),
		)
		flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
		cmd.DefineFlags(flags, version)
		require.NoError(t, flags.Set("force", "true"))

		require.NoError(t, cmd.Execute())

		keyInfo, err := os.Stat(keyPath)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), keyInfo.Mode().Perm())
	})

	for _, days := range []string{"0", "-1"} {
		t.Run("should reject validity days "+days, func(t *testing.T) {
			fakeHome := filepath.Join(t.TempDir(), "home")
			t.Setenv("HOME", fakeHome)

			fs := afero.NewMemMapFs()
			cmd := commands.NewGenerateCertsCommand(
				commands.WithFs(fs),
				commands.WithOutput(mocks.NoopOutput()),
			)
			flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
			cmd.DefineFlags(flags, version)
			require.NoError(t, flags.Set("validity-days", days))

			err := cmd.Execute()
			require.ErrorIs(t, err, commands.ErrInvalidValidityDays)

			exists, err := afero.DirExists(fs, filepath.Join(fakeHome, configDir, "uncors"))
			require.NoError(t, err)
			assert.False(t, exists)
		})
	}
}
