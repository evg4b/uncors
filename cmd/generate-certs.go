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
	Short: "Generate a local CA certificate for HTTPS mappings",
	RunE: func(cmd *cobra.Command, _ []string) error {
		force, err := cmd.Flags().GetBool("force")
		if err != nil {
			return err
		}

		validity, err := cmd.Flags().GetInt("validity-days")
		if err != nil {
			return err
		}

		gen := new(commands.NewGenerateCertsCommand(
			commands.WithOutput(render.NewCliOutput(os.Stdout)),
			commands.WithFs(afero.NewOsFs()),
			commands.WithForce(force),
			commands.WithValidity(validity),
		))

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
