package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

type styles struct {
	header           lipgloss.Style
	headerActive     lipgloss.Style
	headerMuted      lipgloss.Style
	pane             lipgloss.Style
	paneFocused      lipgloss.Style
	dateHeader       lipgloss.Style
	dateToday        lipgloss.Style
	item             lipgloss.Style
	itemSelected     lipgloss.Style
	itemNext         lipgloss.Style
	itemTime         lipgloss.Style
	itemMuted        lipgloss.Style
	detailTitle      lipgloss.Style
	detailLabel      lipgloss.Style
	detailValue      lipgloss.Style
	detailLink       lipgloss.Style
	weekCol          lipgloss.Style
	weekColToday     lipgloss.Style
	weekHeader       lipgloss.Style
	weekHeaderToday  lipgloss.Style
	modalBox         lipgloss.Style
	modalTitle       lipgloss.Style
	modalLabel       lipgloss.Style
	modalLabelActive lipgloss.Style
	modalError       lipgloss.Style
	modalHint        lipgloss.Style
	statusBar        lipgloss.Style
	statusKey        lipgloss.Style
	statusError      lipgloss.Style
	statusSync       lipgloss.Style
}

type palette struct {
	fg     color.Color
	bright color.Color
	muted  color.Color
	border color.Color
	accent color.Color
	danger color.Color
	bgSel  color.Color
	bgBar  color.Color
	black  color.Color
}

func defaultPalette() palette {
	return palette{
		fg:     lipgloss.Color("#e8e8e8"),
		bright: lipgloss.Color("#ffffff"),
		muted:  lipgloss.Color("#7a7a7a"),
		border: lipgloss.Color("#3a3a3a"),
		accent: lipgloss.Color("#00e5a0"),
		danger: lipgloss.Color("#ff5f5f"),
		bgSel:  lipgloss.Color("#242424"),
		bgBar:  lipgloss.Color("#141414"),
		black:  lipgloss.Color("#000000"),
	}
}

func newStyles() styles {
	p := defaultPalette()
	s := styles{
		header:       lipgloss.NewStyle().Foreground(p.fg).Background(p.bgBar).Padding(0, 1),
		headerActive: lipgloss.NewStyle().
			Foreground(p.black).Background(p.accent).Bold(true).Padding(0, 1),
		headerMuted: lipgloss.NewStyle().
			Foreground(p.muted).Background(p.bgBar).Padding(0, 1),
		pane: lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).BorderForeground(p.border).Padding(0, 1),
		paneFocused: lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).BorderForeground(p.fg).Padding(0, 1),
		dateHeader:   lipgloss.NewStyle().Foreground(p.bright).Bold(true),
		dateToday:    lipgloss.NewStyle().Foreground(p.accent).Bold(true),
		item:         lipgloss.NewStyle().Foreground(p.fg),
		itemSelected: lipgloss.NewStyle().Foreground(p.bright).Background(p.bgSel).Bold(true),
		itemNext:     lipgloss.NewStyle().Foreground(p.accent),
		itemTime:     lipgloss.NewStyle().Foreground(p.muted),
		itemMuted:    lipgloss.NewStyle().Foreground(p.muted),
		detailTitle:  lipgloss.NewStyle().Foreground(p.bright).Bold(true),
		detailLabel:  lipgloss.NewStyle().Foreground(p.muted).Bold(true),
		detailValue:  lipgloss.NewStyle().Foreground(p.fg),
		detailLink:   lipgloss.NewStyle().Foreground(p.accent).Underline(true),
	}
	applyOverlayStyles(&s, p)
	return s
}

func applyOverlayStyles(s *styles, p palette) {
	s.weekCol = lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(p.border)
	s.weekColToday = lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).BorderForeground(p.accent)
	s.weekHeader = lipgloss.NewStyle().Foreground(p.bright).Bold(true)
	s.weekHeaderToday = lipgloss.NewStyle().Foreground(p.accent).Bold(true)
	s.modalBox = lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).BorderForeground(p.bright).Padding(1, 2)
	s.modalTitle = lipgloss.NewStyle().Foreground(p.accent).Bold(true)
	s.modalLabel = lipgloss.NewStyle().Foreground(p.muted)
	s.modalLabelActive = lipgloss.NewStyle().Foreground(p.bright).Bold(true)
	s.modalError = lipgloss.NewStyle().Foreground(p.danger).Bold(true)
	s.modalHint = lipgloss.NewStyle().Foreground(p.muted)
	s.statusBar = lipgloss.NewStyle().Foreground(p.fg).Background(p.bgBar).Padding(0, 1)
	s.statusKey = lipgloss.NewStyle().Foreground(p.bright).Bold(true)
	s.statusError = lipgloss.NewStyle().Foreground(p.danger).Bold(true)
	s.statusSync = lipgloss.NewStyle().Foreground(p.accent)
}
