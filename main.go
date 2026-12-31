package main

import (
	"os"

	"github.com/evg4b/uncors/cmd"
	"github.com/evg4b/uncors/internal/helpers"
	"github.com/evg4b/uncors/internal/tui/render"
	"github.com/evg4b/uncors/internal/version"
)

var Version string

func main() {
	defer helpers.PanicInterceptor(func(value any) {
		handleError(value)
	})

	handleError(cmd.Execute(version.ReadBuild(Version)))
}

var osExit = os.Exit

func handleError(err any) {
	if err != nil {
		report(err)
		osExit(1)
	}
}

func report(value any) {
	render.NewCliOutput(os.Stdout).
		Error(value)
}
