package cli

import (
	"io"

	"github.com/spf13/afero"
)

type Env struct {
	Fs      afero.Fs
	Stdout  io.Writer
	Args    []string
	Version string
}
