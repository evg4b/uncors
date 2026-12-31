package cli

import (
	"context"

	"github.com/evg4b/uncors/internal/config"
)

func RunUncors(ctx context.Context, env Env, isInteractive bool) error {
	uncorsConfig, cfgPath, err := config.LoadConfiguration(env.Fs, env.Args)
	if err != nil {
		return err
	}

	render := headless(env)
	if isInteractive {
		render = interactive(env)
	}

	return supervise(ctx, env, uncorsConfig, cfgPath, render, isInteractive)
}
