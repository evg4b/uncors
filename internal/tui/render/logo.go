package render

import (
	"fmt"

	"charm.land/lipgloss/v2"
	"github.com/evg4b/uncors/internal/tui/styles"
)

const unLetters = `██    ██ ███    ██
██    ██ ████   ██
██    ██ ██ ██  ██
██    ██ ██  ██ ██
 ██████  ██   ████ `

const corsLetters = ` ██████  ██████  ██████  ███████
██      ██    ██ ██   ██ ██
██      ██    ██ ██████  ███████
██      ██    ██ ██   ██      ██
 ██████  ██████  ██   ██ ███████`

func Logo(theme *styles.Theme, version string) string {
	return lipgloss.JoinVertical(
		lipgloss.Right,
		lipgloss.JoinHorizontal(lipgloss.Top, theme.LogoRed.Render(unLetters), theme.LogoYellow.Render(corsLetters)),
		fmt.Sprintf("version: %s", version),
	)
}
