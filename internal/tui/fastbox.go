package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

func fastVisibleWidth(s string) int {
	w := 0
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
				i++
			}
			continue
		}
		if b >= 0x80 {
			return lipgloss.Width(s)
		}
		if b >= 0x20 && b != 0x7f {
			w++
		}
	}
	return w
}

func renderBox(
	borderSt lipgloss.Style,
	rounded bool,
	padX int,
	lines []string,
	width, height int,
) string {
	if width < 2 {
		width = 2
	}
	if height < 2 {
		height = 2
	}
	innerW := width - 2
	innerH := height - 2
	tl, tr, bl, br := "┌", "┐", "└", "┘"
	if rounded {
		tl, tr, bl, br = "╭", "╮", "╰", "╯"
	}
	top := borderSt.Render(tl + strings.Repeat("─", innerW) + tr)
	bot := borderSt.Render(bl + strings.Repeat("─", innerW) + br)
	vbar := borderSt.Render("│")
	padStr := strings.Repeat(" ", padX)
	contentW := maxInt(innerW-padX*2, 0)

	var b strings.Builder
	b.Grow((width + 24) * height)
	b.WriteString(top)
	for i := 0; i < innerH; i++ {
		b.WriteByte('\n')
		b.WriteString(vbar)
		if i < len(lines) {
			row := lines[i]
			rw := fastVisibleWidth(row)
			if rw > contentW {
				row = ansiSliceCols(row, 0, contentW)
				rw = contentW
			}
			b.WriteString(padStr)
			b.WriteString(row)
			rem := innerW - padX - rw
			if rem > 0 {
				b.WriteString(strings.Repeat(" ", rem))
			}
		} else {
			b.WriteString(strings.Repeat(" ", innerW))
		}
		b.WriteString(vbar)
	}
	b.WriteByte('\n')
	b.WriteString(bot)
	return b.String()
}

func joinH(blocks ...string) string {
	if len(blocks) == 0 {
		return ""
	}
	if len(blocks) == 1 {
		return blocks[0]
	}
	split := make([][]string, len(blocks))
	maxH := 0
	for i, blk := range blocks {
		ls := strings.Split(blk, "\n")
		split[i] = ls
		if len(ls) > maxH {
			maxH = len(ls)
		}
	}
	var b strings.Builder
	totalLen := 0
	for _, blk := range blocks {
		totalLen += len(blk)
	}
	b.Grow(totalLen + maxH)
	for r := 0; r < maxH; r++ {
		if r > 0 {
			b.WriteByte('\n')
		}
		for _, ls := range split {
			if r < len(ls) {
				b.WriteString(ls[r])
			} else if len(ls) > 0 {
				b.WriteString(strings.Repeat(" ", fastVisibleWidth(ls[0])))
			}
		}
	}
	return b.String()
}

func overlayCenter(bg, fg string, width, height int) string {
	bgLines := strings.Split(bg, "\n")
	fgLines := strings.Split(fg, "\n")
	if len(fgLines) == 0 {
		return bg
	}
	fgW := fastVisibleWidth(fgLines[0])
	fgH := len(fgLines)
	x := maxInt((width-fgW)/2, 0)
	y := maxInt((height-fgH)/2, 0)
	for i, fl := range fgLines {
		rowIdx := y + i
		if rowIdx < 0 || rowIdx >= len(bgLines) {
			continue
		}
		line := bgLines[rowIdx]
		left := ansiSliceCols(line, 0, x)
		lw := fastVisibleWidth(left)
		if lw < x {
			left += strings.Repeat(" ", x-lw)
		}
		right := ansiSliceFrom(line, x+fgW)
		bgLines[rowIdx] = left + "\x1b[0m" + fl + "\x1b[0m" + right
	}
	return strings.Join(bgLines, "\n")
}

func ansiSliceCols(s string, startCol, maxCols int) string {
	if maxCols <= 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	col := 0
	i := 0
	for i < len(s) && col < startCol+maxCols {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) {
				j++
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		if s[i] < 0x80 {
			if col >= startCol {
				b.WriteByte(s[i])
			}
			col++
			i++
			continue
		}
		r, size := decodeRuneAt(s, i)
		rw := fastRuneWidth(r)
		if col+rw > startCol+maxCols {
			break
		}
		if col >= startCol {
			b.WriteString(s[i : i+size])
		}
		col += rw
		i += size
	}
	return b.String()
}

func ansiSliceFrom(s string, startCol int) string {
	var b strings.Builder
	col := 0
	i := 0
	for i < len(s) {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) {
				j++
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		if col >= startCol {
			b.WriteString(s[i:])
			break
		}
		if s[i] < 0x80 {
			col++
			i++
			continue
		}
		r, size := decodeRuneAt(s, i)
		col += fastRuneWidth(r)
		i += size
	}
	return b.String()
}

func decodeRuneAt(s string, i int) (rune, int) {
	for _, r := range s[i:] {
		return r, len(string(r))
	}
	return 0, 1
}

func fastRuneWidth(r rune) int {
	if r < 0x80 {
		return 1
	}
	return lipgloss.Width(string(r))
}
