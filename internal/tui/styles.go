package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

type styles struct {
	rounded          bool
	header           lipgloss.Style
	headerActive     lipgloss.Style
	headerMuted      lipgloss.Style
	pane             lipgloss.Style
	paneFocused      lipgloss.Style
	divider          lipgloss.Style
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
	weekColFocused   lipgloss.Style
	weekHeader       lipgloss.Style
	weekHeaderToday  lipgloss.Style
	modeBadge        lipgloss.Style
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
	inputMuted       lipgloss.Style
	inputCursor      lipgloss.Style
	inputValue       lipgloss.Style
	dockBorder       lipgloss.Style
	borderToday      lipgloss.Style
	hintDate         lipgloss.Style
	hintLoc          lipgloss.Style
	hintNote         lipgloss.Style
	prioHigh         lipgloss.Style
	prioMed          lipgloss.Style
	prioLow          lipgloss.Style
	tagBadge         lipgloss.Style
}

type palette struct {
	rounded     bool
	fg          color.Color
	bright      color.Color
	muted       color.Color
	border      color.Color
	borderFocus color.Color
	headerFg    color.Color
	label       color.Color
	time        color.Color
	accent      color.Color
	tag         color.Color
	warn        color.Color
	loc         color.Color
	danger      color.Color
	link        color.Color
	bgSel       color.Color
	bgBar       color.Color
	onAcc       color.Color
}

func withFG(st lipgloss.Style, c color.Color) lipgloss.Style {
	if c == nil {
		return st
	}
	return st.Foreground(c)
}

func withBG(st lipgloss.Style, c color.Color) lipgloss.Style {
	if c == nil {
		return st
	}
	return st.Background(c)
}

func borderFor(rounded bool) lipgloss.Border {
	if rounded {
		return lipgloss.RoundedBorder()
	}
	return lipgloss.NormalBorder()
}

func newStyles(p palette) styles {
	bdr := borderFor(p.rounded)
	barBase := withBG(withFG(lipgloss.NewStyle(), p.fg), p.bgBar).Padding(0, 1)
	selBase := withBG(withFG(lipgloss.NewStyle(), p.bright), p.bgSel).Bold(true)
	if p.bgSel == nil {
		selBase = lipgloss.NewStyle().Reverse(true).Bold(true)
	}
	s := styles{
		rounded: p.rounded,
		header:  barBase,
		headerActive: withBG(withFG(lipgloss.NewStyle(), p.onAcc), p.accent).
			Bold(true).Padding(0, 1),
		headerMuted: withBG(withFG(lipgloss.NewStyle(), p.muted), p.bgBar).Padding(0, 1),
		pane:        lipgloss.NewStyle().Border(bdr).BorderForeground(p.border).Padding(0, 1),
		paneFocused: lipgloss.NewStyle().Border(bdr).BorderForeground(p.borderFocus).Padding(0, 1),
		divider:     withFG(lipgloss.NewStyle(), p.border),
		dateHeader:  withFG(lipgloss.NewStyle(), p.headerFg).Bold(true),
		dateToday:   withFG(lipgloss.NewStyle(), p.accent).Bold(true),
		item:        withFG(lipgloss.NewStyle(), p.fg),
		itemSelected: selBase,
		itemNext:    withFG(lipgloss.NewStyle(), p.accent),
		itemTime:    withFG(lipgloss.NewStyle(), p.time),
		itemMuted:   withFG(lipgloss.NewStyle(), p.muted),
		detailTitle: withFG(lipgloss.NewStyle(), p.bright).Bold(true),
		detailLabel: withFG(lipgloss.NewStyle(), p.label).Bold(true),
		detailValue: withFG(lipgloss.NewStyle(), p.fg),
		detailLink:  withFG(lipgloss.NewStyle(), p.link).Underline(true),
	}
	applyOverlayStyles(&s, p, bdr)
	return s
}

func applyOverlayStyles(s *styles, p palette, bdr lipgloss.Border) {
	s.weekCol = lipgloss.NewStyle().Border(bdr).BorderForeground(p.border)
	s.weekColToday = lipgloss.NewStyle().Border(bdr).BorderForeground(p.accent)
	s.weekColFocused = lipgloss.NewStyle().Border(bdr).BorderForeground(p.borderFocus)
	s.weekHeader = withFG(lipgloss.NewStyle(), p.headerFg).Bold(true)
	s.weekHeaderToday = withFG(lipgloss.NewStyle(), p.accent).Bold(true)
	s.modeBadge = withBG(withFG(lipgloss.NewStyle(), p.onAcc), p.accent).Bold(true).Padding(0, 1)
	s.modalBox = lipgloss.NewStyle().Border(bdr).BorderForeground(p.borderFocus).Padding(1, 2)
	s.modalTitle = withFG(lipgloss.NewStyle(), p.accent).Bold(true)
	s.modalLabel = withFG(lipgloss.NewStyle(), p.muted)
	s.modalLabelActive = withFG(lipgloss.NewStyle(), p.bright).Bold(true)
	s.modalError = withFG(lipgloss.NewStyle(), p.danger).Bold(true)
	s.modalHint = withFG(lipgloss.NewStyle(), p.muted)
	s.statusBar = withBG(withFG(lipgloss.NewStyle(), p.fg), p.bgBar).Padding(0, 1)
	s.statusKey = withFG(lipgloss.NewStyle(), p.accent).Bold(true)
	s.statusError = withFG(lipgloss.NewStyle(), p.danger).Bold(true)
	s.statusSync = withFG(lipgloss.NewStyle(), p.accent)
	s.inputMuted = withFG(lipgloss.NewStyle(), p.muted)
	s.inputCursor = withBG(withFG(lipgloss.NewStyle(), p.onAcc), p.accent)
	s.inputValue = withFG(lipgloss.NewStyle(), p.bright)
	s.dockBorder = withFG(lipgloss.NewStyle(), p.borderFocus)
	s.borderToday = withFG(lipgloss.NewStyle(), p.accent)
	s.hintDate = withFG(lipgloss.NewStyle(), p.link)
	s.hintLoc = withFG(lipgloss.NewStyle(), p.loc)
	s.hintNote = withFG(lipgloss.NewStyle(), p.muted)
	s.prioHigh = withFG(lipgloss.NewStyle(), p.danger).Bold(true)
	s.prioMed = withFG(lipgloss.NewStyle(), p.warn).Bold(true)
	s.prioLow = withFG(lipgloss.NewStyle(), p.muted).Bold(true)
	s.tagBadge = withFG(lipgloss.NewStyle(), p.tag)
}
