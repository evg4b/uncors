package cmd

import (
	"errors"
	"fmt"

	"github.com/evg4b/uncors/internal/certs"
	"github.com/evg4b/uncors/internal/tui/render"
	"github.com/spf13/afero"
	"github.com/spf13/cobra"
)

const (
	forceFlag        = "force"
	validityDaysFlag = "validity-days"
)

var (
	errCAAlreadyExists     = errors.New("CA certificate already exists")
	errCAKeyAlreadyExists  = errors.New("CA private key already exists")
	errInvalidValidityDays = errors.New("--validity-days must be a positive number of days")
)

var generateCertsCmd = &cobra.Command{
	Use:   "generate-certs",
	Short: "Generate a local CA certificate for HTTPS mappings",
	RunE: func(cmd *cobra.Command, _ []string) error {
		flags := cmd.Flags()

		validityDays := getInt(flags, validityDaysFlag)

		fs := afero.NewOsFs()
		output := render.NewCliOutput(cmd.OutOrStdout())

		if validityDays <= 0 {
			return fmt.Errorf("%w: got %d", errInvalidValidityDays, validityDays)
		}

		outputDir, err := certs.Dir()
		if err != nil {
			return err
		}

		certPath, keyPath := certs.Paths(outputDir)

		if !getBool(flags, forceFlag) {
			_, err = fs.Stat(certPath)
			if err == nil {
				output.Warnf("CA certificate already exists at %s\nUse --force to overwrite", certPath)

				return errCAAlreadyExists
			}

			_, err = fs.Stat(keyPath)
			if err == nil {
				output.Warnf("CA private key already exists at %s\nUse --force to overwrite", keyPath)

				return errCAKeyAlreadyExists
			}
		}

		output.Info("Generating CA certificate...")

		certPath, keyPath, err = certs.Generate(fs, outputDir, validityDays)
		if err != nil {
			return fmt.Errorf("failed to generate CA certificate: %w", err)
		}

		output.InfoBox(
			"CA certificate generated successfully!",
			fmt.Sprintf("  Certificate: %s", certPath),
			fmt.Sprintf("  Private key: %s", keyPath),
			fmt.Sprintf("  Validity: %d days", validityDays),
			"",
			"To use auto-generated certificates:",
			"  1. Add the CA certificate to your system's trusted certificates",
			"  2. Configure HTTPS mappings (from: https://...) in your uncors config",
			"  3. UNCORS will automatically generate and sign certificates on-the-fly",
		)

		return nil
	},
}

const defaultValidityDays = 365

func init() {
	uncorsCmd.AddCommand(generateCertsCmd)

	flags := generateCertsCmd.Flags()
	flags.Int(validityDaysFlag, defaultValidityDays, "Certificate validity period in days")
	flags.Bool(forceFlag, false, "Force overwrite existing CA certificates")
}
