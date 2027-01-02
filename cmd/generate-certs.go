package cmd

import (
	"os"

	"github.com/evg4b/uncors/internal/commands"
	"github.com/evg4b/uncors/internal/tui/render"
	"github.com/spf13/afero"
	"github.com/spf13/cobra"
)

const (
	forceFlag        = "force"
	validityDaysFlag = "validity-days"
)

// generateCertsCmd represents the generateCerts command.
var generateCertsCmd = &cobra.Command{
	Use:   "generate-certs",
	Short: "Generate a local CA certificate for HTTPS mappings",
	RunE: func(cmd *cobra.Command, _ []string) error {
		flags := cmd.Flags()

		gen := new(commands.NewGenerateCertsCommand(
			commands.WithOutput(render.NewCliOutput(os.Stdout)),
			commands.WithFs(afero.NewOsFs()),
			commands.WithForce(getBool(flags, forceFlag)),
			commands.WithValidity(getInt(flags, validityDaysFlag)),
		))

		return gen.Execute()
	},
}

const defaultValidityDays = 365

func init() {
	uncorsCmd.AddCommand(generateCertsCmd)

	flags := generateCertsCmd.Flags()
	flags.Int(validityDaysFlag, defaultValidityDays, "Certificate validity period in days")
	flags.Bool(forceFlag, false, "Force overwrite existing CA certificates")
}
