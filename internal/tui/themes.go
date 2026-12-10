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
		ID:   "terminal",
		Name: "Terminal Native",
		palette: palette{
			fg:     nil,
			bright: lipgloss.Color("15"),
			muted:  lipgloss.Color("8"),
			border: lipgloss.Color("8"),
			accent: lipgloss.Color("4"),
			tag:    lipgloss.Color("6"),
			warn:   lipgloss.Color("3"),
			loc:    lipgloss.Color("5"),
			danger: lipgloss.Color("1"),
			link:   lipgloss.Color("6"),
			bgSel:  nil,
			bgBar:  nil,
			onAcc:  lipgloss.Color("0"),
		},
	},
	{
		ID:   "brutalist",
		Name: "Monochrome",
		palette: palette{
			fg:     lipgloss.Color("#d4d4d4"),
			bright: lipgloss.Color("#ffffff"),
			muted:  lipgloss.Color("#737373"),
			border: lipgloss.Color("#3a3a3a"),
			accent: lipgloss.Color("#ffffff"),
			tag:    lipgloss.Color("#d4d4d4"),
			warn:   lipgloss.Color("#b8b8b8"),
			loc:    lipgloss.Color("#a3a3a3"),
			danger: lipgloss.Color("#ffffff"),
			link:   lipgloss.Color("#d4d4d4"),
			bgSel:  lipgloss.Color("#262626"),
			bgBar:  lipgloss.Color("#121212"),
			onAcc:  lipgloss.Color("#0a0a0a"),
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
			accent: lipgloss.Color("#cba6f7"),
			tag:    lipgloss.Color("#94e2d5"),
			warn:   lipgloss.Color("#f9e2af"),
			loc:    lipgloss.Color("#fab387"),
			danger: lipgloss.Color("#f38ba8"),
			link:   lipgloss.Color("#89b4fa"),
			bgSel:  lipgloss.Color("#313244"),
			bgBar:  lipgloss.Color("#181825"),
			onAcc:  lipgloss.Color("#11111b"),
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
			tag:    lipgloss.Color("#8ec07c"),
			warn:   lipgloss.Color("#fe8019"),
			loc:    lipgloss.Color("#d3869b"),
			danger: lipgloss.Color("#fb4934"),
			link:   lipgloss.Color("#83a598"),
			bgSel:  lipgloss.Color("#3c3836"),
			bgBar:  lipgloss.Color("#1d2021"),
			onAcc:  lipgloss.Color("#1d2021"),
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
			tag:    lipgloss.Color("#bb9af7"),
			warn:   lipgloss.Color("#e0af68"),
			loc:    lipgloss.Color("#ff9e64"),
			danger: lipgloss.Color("#f7768e"),
			link:   lipgloss.Color("#7dcfff"),
			bgSel:  lipgloss.Color("#292e42"),
			bgBar:  lipgloss.Color("#16161e"),
			onAcc:  lipgloss.Color("#15161e"),
		},
	},
	{
		ID:   "nord",
		Name: "Nord",
		palette: palette{
			fg:     lipgloss.Color("#d8dee9"),
			bright: lipgloss.Color("#eceff4"),
			muted:  lipgloss.Color("#616e88"),
			border: lipgloss.Color("#4c566a"),
			accent: lipgloss.Color("#88c0d0"),
			tag:    lipgloss.Color("#81a1c1"),
			warn:   lipgloss.Color("#ebcb8b"),
			loc:    lipgloss.Color("#d08770"),
			danger: lipgloss.Color("#bf616a"),
			link:   lipgloss.Color("#8fbcbb"),
			bgSel:  lipgloss.Color("#3b4252"),
			bgBar:  lipgloss.Color("#2e3440"),
			onAcc:  lipgloss.Color("#2e3440"),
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
			tag:    lipgloss.Color("#c4a7e7"),
			warn:   lipgloss.Color("#f6c177"),
			loc:    lipgloss.Color("#31748f"),
			danger: lipgloss.Color("#eb6f92"),
			link:   lipgloss.Color("#9ccfd8"),
			bgSel:  lipgloss.Color("#26233a"),
			bgBar:  lipgloss.Color("#1f1d2e"),
			onAcc:  lipgloss.Color("#191724"),
		},
	},
	{
		ID:   "solarized-light",
		Name: "Solarized Light",
		palette: palette{
			fg:     lipgloss.Color("#657b83"),
			bright: lipgloss.Color("#073642"),
			muted:  lipgloss.Color("#93a1a1"),
			border: lipgloss.Color("#93a1a1"),
			accent: lipgloss.Color("#268bd2"),
			tag:    lipgloss.Color("#2aa198"),
			warn:   lipgloss.Color("#b58900"),
			loc:    lipgloss.Color("#cb4b16"),
			danger: lipgloss.Color("#dc322f"),
			link:   lipgloss.Color("#6c71c4"),
			bgSel:  lipgloss.Color("#eee8d5"),
			bgBar:  lipgloss.Color("#eee8d5"),
			onAcc:  lipgloss.Color("#fdf6e3"),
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
	if needle == "monochrome" {
		needle = "brutalist"
	}
	for _, t := range builtinThemes {
		if t.ID == needle {
			return t, true
		}
	}
	return Theme{}, false
}

func themeIndexByID(id string) int {
	needle := strings.ToLower(strings.TrimSpace(id))
	if needle == "monochrome" {
		needle = "brutalist"
	}
	for i, t := range builtinThemes {
		if t.ID == needle {
			return i
		}
	}
	return 0
}
