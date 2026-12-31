/*
Copyright © 2026 NAME HERE <EMAIL ADDRESS>
*/
package cmd

import (
	"os"

	"github.com/evg4b/uncors/internal/commands"
	"github.com/evg4b/uncors/internal/tui/render"
	"github.com/spf13/afero"
	"github.com/spf13/cobra"
)

// generateCertsCmd represents the generateCerts command.
var generateCertsCmd = &cobra.Command{
	Use:   "generate-certs",
	Short: "A brief description of your command",
	Long: `A longer description that spans multiple lines and likely contains examples
and usage of using your command. For example:

Cobra is a CLI library for Go that empowers applications.
This application is a tool to generate the needed files
to quickly create a Cobra application.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		force, err := cmd.Flags().GetBool("force")
		if err != nil {
			return err
		}

		validity, err := cmd.Flags().GetInt("validity-days")
		if err != nil {
			return err
		}

		gen := commands.NewGenerateCertsCommand(
			commands.WithOutput(render.NewCliOutput(os.Stdout)),
			commands.WithFs(afero.NewOsFs()),
			commands.WithForce(force),
			commands.WithValidity(validity),
		)

		return gen.Execute()
	},
}

const defaultValidityDays = 365

func init() {
	uncorsCmd.AddCommand(generateCertsCmd)

	flags := generateCertsCmd.Flags()
	flags.Int("validity-days", defaultValidityDays, "Certificate validity period in days")
	flags.Bool("force", false, "Force overwrite existing CA certificates")
}
