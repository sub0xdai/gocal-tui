package tui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type textInput struct {
	Prompt      string
	Placeholder string
	value       []rune
	pos         int
	width       int
	focused     bool
}

func newInput(placeholder, value string, width int) textInput {
	runes := []rune(value)
	return textInput{
		Prompt:      "> ",
		Placeholder: placeholder,
		value:       runes,
		pos:         len(runes),
		width:       maxInt(width, 16),
	}
}

func (t *textInput) Focus() tea.Cmd {
	t.focused = true
	return nil
}

func (t *textInput) Blur() {
	t.focused = false
}

func (t textInput) Value() string {
	return string(t.value)
}

func (t *textInput) SetValue(s string) {
	t.value = []rune(s)
	t.pos = len(t.value)
}

func (t *textInput) SetWidth(w int) {
	t.width = maxInt(w, 16)
}

func (t textInput) Update(msg tea.Msg) (textInput, tea.Cmd) {
	if !t.focused {
		return t, nil
	}
	km, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return t, nil
	}
	switch km.String() {
	case "backspace", "ctrl+h":
		if t.pos > 0 {
			t.value = append(t.value[:t.pos-1], t.value[t.pos:]...)
			t.pos--
		}
	case "delete":
		if t.pos < len(t.value) {
			t.value = append(t.value[:t.pos], t.value[t.pos+1:]...)
		}
	case "left", "ctrl+b":
		if t.pos > 0 {
			t.pos--
		}
	case "right", "ctrl+f":
		if t.pos < len(t.value) {
			t.pos++
		}
	case "home", "ctrl+a":
		t.pos = 0
	case "end", "ctrl+e":
		t.pos = len(t.value)
	case "ctrl+u":
		t.value = t.value[t.pos:]
		t.pos = 0
	default:
		key := km.Key()
		if key.Text != "" {
			ins := []rune(key.Text)
			next := make([]rune, 0, len(t.value)+len(ins))
			next = append(next, t.value[:t.pos]...)
			next = append(next, ins...)
			next = append(next, t.value[t.pos:]...)
			t.value = next
			t.pos += len(ins)
		}
	}
	return t, nil
}

func (t textInput) View() string {
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("#7a7a7a"))
	cur := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#000000")).
		Background(lipgloss.Color("#00e5a0"))
	valSt := lipgloss.NewStyle().Foreground(lipgloss.Color("#ffffff"))

	if len(t.value) == 0 && !t.focused {
		return t.Prompt + muted.Render(truncateRunes(t.Placeholder, t.width))
	}
	if len(t.value) == 0 && t.focused {
		return t.Prompt + cur.Render(" ") + muted.Render(truncateRunes(t.Placeholder, t.width-1))
	}
	if !t.focused {
		return t.Prompt + valSt.Render(truncateRunes(string(t.value), t.width))
	}

	left := string(t.value[:t.pos])
	cursorChar := " "
	right := ""
	if t.pos < len(t.value) {
		cursorChar = string(t.value[t.pos])
		right = string(t.value[t.pos+1:])
	}
	body := valSt.Render(left) + cur.Render(cursorChar) + valSt.Render(right)
	return t.Prompt + body
}
