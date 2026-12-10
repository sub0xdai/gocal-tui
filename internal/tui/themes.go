package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

type Theme struct {
	ID      string
	Name    string
	palette palette
}

var builtinThemes = []Theme{
	{
		ID:   "brutalist",
		Name: "Brutalist Monochrome",
		palette: palette{
			fg:     lipgloss.Color("#e8e8e8"),
			bright: lipgloss.Color("#ffffff"),
			muted:  lipgloss.Color("#7a7a7a"),
			border: lipgloss.Color("#3a3a3a"),
			accent: lipgloss.Color("#00e5a0"),
			danger: lipgloss.Color("#ff5f5f"),
			bgSel:  lipgloss.Color("#242424"),
			bgBar:  lipgloss.Color("#141414"),
			black:  lipgloss.Color("#000000"),
		},
	},
	{
		ID:   "catppuccin",
		Name: "Catppuccin Mocha",
		palette: palette{
			fg:     lipgloss.Color("#cdd6f4"),
			bright: lipgloss.Color("#f5e0dc"),
			muted:  lipgloss.Color("#6c7086"),
			border: lipgloss.Color("#45475a"),
			accent: lipgloss.Color("#a6e3a1"),
			danger: lipgloss.Color("#f38ba8"),
			bgSel:  lipgloss.Color("#313244"),
			bgBar:  lipgloss.Color("#1e1e2e"),
			black:  lipgloss.Color("#11111b"),
		},
	},
	{
		ID:   "gruvbox",
		Name: "Gruvbox Dark",
		palette: palette{
			fg:     lipgloss.Color("#ebdbb2"),
			bright: lipgloss.Color("#fbf1c7"),
			muted:  lipgloss.Color("#928374"),
			border: lipgloss.Color("#504945"),
			accent: lipgloss.Color("#fabd2f"),
			danger: lipgloss.Color("#fb4934"),
			bgSel:  lipgloss.Color("#3c3836"),
			bgBar:  lipgloss.Color("#282828"),
			black:  lipgloss.Color("#1d2021"),
		},
	},
	{
		ID:   "tokyo-night",
		Name: "Tokyo Night",
		palette: palette{
			fg:     lipgloss.Color("#c0caf5"),
			bright: lipgloss.Color("#e0e7ff"),
			muted:  lipgloss.Color("#565f89"),
			border: lipgloss.Color("#3b4261"),
			accent: lipgloss.Color("#7aa2f7"),
			danger: lipgloss.Color("#f7768e"),
			bgSel:  lipgloss.Color("#292e42"),
			bgBar:  lipgloss.Color("#1a1b26"),
			black:  lipgloss.Color("#15161e"),
		},
	},
	{
		ID:   "nord",
		Name: "Nord",
		palette: palette{
			fg:     lipgloss.Color("#eceff4"),
			bright: lipgloss.Color("#ffffff"),
			muted:  lipgloss.Color("#7b88a1"),
			border: lipgloss.Color("#4c566a"),
			accent: lipgloss.Color("#88c0d0"),
			danger: lipgloss.Color("#bf616a"),
			bgSel:  lipgloss.Color("#3b4252"),
			bgBar:  lipgloss.Color("#2e3440"),
			black:  lipgloss.Color("#242933"),
		},
	},
	{
		ID:   "rose-pine",
		Name: "Rose Pine",
		palette: palette{
			fg:     lipgloss.Color("#e0def4"),
			bright: lipgloss.Color("#f6f4ff"),
			muted:  lipgloss.Color("#6e6a86"),
			border: lipgloss.Color("#403d52"),
			accent: lipgloss.Color("#ebbcba"),
			danger: lipgloss.Color("#eb6f92"),
			bgSel:  lipgloss.Color("#26233a"),
			bgBar:  lipgloss.Color("#191724"),
			black:  lipgloss.Color("#191724"),
		},
	},
	{
		ID:   "solarized-light",
		Name: "Solarized Light",
		palette: palette{
			fg:     lipgloss.Color("#586e75"),
			bright: lipgloss.Color("#073642"),
			muted:  lipgloss.Color("#93a1a1"),
			border: lipgloss.Color("#93a1a1"),
			accent: lipgloss.Color("#268bd2"),
			danger: lipgloss.Color("#dc322f"),
			bgSel:  lipgloss.Color("#eee8d5"),
			bgBar:  lipgloss.Color("#fdf6e3"),
			black:  lipgloss.Color("#fdf6e3"),
		},
	},
}

func Themes() []Theme {
	out := make([]Theme, len(builtinThemes))
	copy(out, builtinThemes)
	return out
}

func DefaultTheme() Theme {
	return builtinThemes[0]
}

func ThemeByID(id string) (Theme, bool) {
	needle := strings.ToLower(strings.TrimSpace(id))
	for _, t := range builtinThemes {
		if t.ID == needle {
			return t, true
		}
	}
	return Theme{}, false
}

func themeIndexByID(id string) int {
	needle := strings.ToLower(strings.TrimSpace(id))
	for i, t := range builtinThemes {
		if t.ID == needle {
			return i
		}
	}
	return 0
}
