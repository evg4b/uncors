package cmd

import (
	"io"
	"os"

	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/events"
	"github.com/evg4b/uncors/internal/frontends"
	"github.com/evg4b/uncors/internal/server"
	"github.com/evg4b/uncors/internal/supervisor"
	"github.com/evg4b/uncors/internal/tui/render"
	"github.com/evg4b/uncors/internal/tui/styles"
	"github.com/evg4b/uncors/internal/version"
	"github.com/spf13/afero"
	"github.com/spf13/cobra"
)

const (
	fromFlag        = "from"
	toFlag          = "to"
	interactiveFlag = "interactive"
	proxyFlag       = "proxy"
	configFlag      = "config"
)

// uncorsCmd represents the base command when called without any subcommands.
var uncorsCmd = &cobra.Command{
	Use:           "uncors",
	SilenceErrors: true,
	SilenceUsage:  true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		flags := cmd.Flags()

		interactive, err := flags.GetBool(interactiveFlag)
		if err != nil {
			return err
		}

		from, err := flags.GetStringSlice(fromFlag)
		if err != nil {
			return err
		}

		to, err := flags.GetStringSlice(toFlag)
		if err != nil {
			return err
		}

		mappings, err := config.ToMappings(from, to)
		if err != nil {
			return err
		}

		proxy, err := flags.GetString(proxyFlag)
		if err != nil {
			return err
		}

		fs := afero.NewOsFs()

		configPath, err := flags.GetString(configFlag)
		if err != nil {
			return err
		}

		configManager := new(config.NewManager(
			config.WithConfigPath(configPath),
			config.WithRequiredConfig(flags.Changed(configFlag)),
			config.WithMappings(mappings),
			config.WithFs(fs),
			config.WithProxy(proxy),
		))

		defer configManager.Close()

		bus := events.NewBus()
		defer bus.Close()

		supercsr := supervisor.NewSupervisor(
			supervisor.WithFs(fs),
			supervisor.WithConfigManager(configManager),
			supervisor.WithInteractive(interactive),
			supervisor.WithBus(bus),
			supervisor.WithServer(server.New(certs.NewManager(fs, bus), bus)),
			supervisor.WithFrontend(getFrontend(os.Stdout, interactive)),
		)

		return supercsr.Supervise(cmd.Context())
	},
}

func Execute() error {
	updateCommandMetadata()

	return uncorsCmd.Execute()
}

func init() {
	flags := uncorsCmd.Flags()
	flags.StringSliceP(toFlag, "t", []string{}, "Target host with protocol for the resource to be proxied")
	flags.StringSliceP(fromFlag, "f", []string{},
		"Local host with protocol for the resource from which proxying will take place")
	flags.String(proxyFlag, "", "HTTP/HTTPS proxy for requests to the real server (uses system proxy by default)")
	flags.StringP(configFlag, "c", ".uncors.yaml",
		"Path to the configuration file (defaults to .uncors.yaml or .uncors.yml)")
	flags.Bool(interactiveFlag, true, "Run application in interactive TUI mode")
}

func updateCommandMetadata() {
	uncorsCmd.Version = version.Version
	uncorsCmd.SetVersionTemplate(version.VersionDetailed)
	uncorsCmd.Long = render.Logo(styles.Default, version.Version)
}

func getFrontend(stdout io.Writer, interactive bool) frontends.Frontend {
	if interactive {
		return frontends.Interactive()
	}

	return frontends.Headless(stdout)
}
