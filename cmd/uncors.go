/*
Copyright © 2026 NAME HERE <EMAIL ADDRESS>
*/
package cmd

import (
	"io"
	"os"

	"github.com/evg4b/uncors/internal/cli"
	"github.com/evg4b/uncors/internal/config"
	"github.com/evg4b/uncors/internal/frontends"
	"github.com/evg4b/uncors/internal/version"
	"github.com/spf13/afero"
	"github.com/spf13/cobra"
)

// uncorsCmd represents the base command when called without any subcommands.
var uncorsCmd = &cobra.Command{
	Use:   "uncors",
	Short: "A brief description of your application",
	Long: `A longer description that spans multiple lines and likely contains
examples and usage of using your application. For example:

Cobra is a CLI library for Go that empowers applications.
This application is a tool to generate the needed files
to quickly create a Cobra application.`,

	// Uncomment the following line if your bare application
	// has an action associated with it:
	RunE: func(cmd *cobra.Command, args []string) error {
		flags := cmd.Flags()
		interactive, err := flags.GetBool("interactive")
		if err != nil {
			return err
		}

		fs := afero.NewOsFs()

		configPath, err := flags.GetString("config")
		if err != nil {
			return err
		}

		loader := config.NewLoader(
			config.WithConigPath(configPath, flags.Changed("config")),
			config.WithFs(fs),
			config.WithMappings(config.Mappings{}),
			config.WithProxy(""),
		)

		defer loader.Close()

		frontend := getFrontend(os.Stdout, interactive)

		return cli.Supervise(cmd.Context(), fs, os.Stdout, loader, frontend, interactive)
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() error {
	updateCommandMetadata()

	return uncorsCmd.Execute()
}

func init() {
	flags := uncorsCmd.Flags()
	flags.StringSliceP("to", "t", []string{}, "Target host with protocol for the resource to be proxied")
	flags.StringSliceP("from", "f", []string{}, "Local host with protocol for the resource from which proxying will take place")
	flags.String("proxy", "", "HTTP/HTTPS proxy for requests to the real server (uses system proxy by default)")
	flags.StringP("config", "c", ".uncors.yaml", "Path to the configuration file (defaults to .uncors.yaml or .uncors.yml)")
	flags.Bool("interactive", true, "Run application in interactive TUI mode")
}

func updateCommandMetadata() {
	uncorsCmd.Version = version.Version
}

func getFrontend(stdout io.Writer, interactive bool) frontends.Frontend {
	if interactive {
		return frontends.Interactive()
	}

	return frontends.Headless(stdout)
}
