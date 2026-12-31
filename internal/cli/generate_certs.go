package cli

import (
	"errors"

	"github.com/evg4b/uncors/internal/commands"
	"github.com/evg4b/uncors/internal/tui/render"
	"github.com/spf13/pflag"
)

const GenerateCertsCmd = "generate-certs"

func GenerateCerts(env Env) error {
	cmd := commands.NewGenerateCertsCommand(
		commands.WithOutput(render.NewCliOutput(env.Stdout)),
		commands.WithFs(env.Fs),
	)

	flags := pflag.NewFlagSet(GenerateCertsCmd, pflag.ContinueOnError)
	cmd.DefineFlags(flags, env.Build.Version())

	err := flags.Parse(env.Args)
	if err != nil {
		if !errors.Is(err, pflag.ErrHelp) {
			return err
		}

		return nil
	}

	return cmd.Execute()
}
