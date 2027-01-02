package main

import (
	"os"

	"github.com/evg4b/uncors/cmd"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/tui/render"
	"github.com/evg4b/uncors/internal/version"
)

var Version string

var osExit = os.Exit

func main() {
	defer helpers.PanicInterceptor(handleError)

	version.InitializeVersion(Version)

	handleError(cmd.Execute())
}

func handleError(err any) {
	if err != nil {
		render.NewCliOutput(os.Stdout).
			Error(err)
		osExit(1)
	}
}
