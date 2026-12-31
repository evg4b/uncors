package main

import (
	"context"
	"os"

	"github.com/evg4b/uncors/cmd"
	"github.com/evg4b/uncors/internal/cli"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/tui/render"
	"github.com/evg4b/uncors/internal/version"
	"github.com/spf13/afero"
)

var Version string

func main() {
	cmd.Execute(version.ReadBuild(Version))
	os.Exit(0)

	defer helpers.PanicInterceptor(func(value any) {
		report(value)
		osExit(1)
	})

	handleError(run(context.Background(), version.ReadBuild(Version)))
}

func run(ctx context.Context, build version.Build) error {
	env := cli.Env{
		Fs:      afero.NewOsFs(),
		Stdout:  os.Stdout,
		Args:    os.Args[1:],
		Version: build.Version(),
	}

	if len(os.Args) >= 2 && os.Args[1] == cli.GenerateCertsCmd {
		env.Args = os.Args[2:]

		return cli.GenerateCerts(env)
	}

	return cli.RunUncors(ctx, env, true)
}

var osExit = os.Exit

func handleError(err error) {
	if err != nil {
		report(err)
		osExit(1)
	}
}

func report(value any) {
	render.NewCliOutput(os.Stdout).
		Error(value)
}
