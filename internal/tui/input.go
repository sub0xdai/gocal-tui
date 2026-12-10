package tui

import (
	"unicode"

	tea "charm.land/bubbletea/v2"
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
	case "alt+left", "alt+b":
		t.pos = prevWordPos(t.value, t.pos)
	case "alt+right", "alt+f":
		t.pos = nextWordPos(t.value, t.pos)
	case "home", "ctrl+a":
		t.pos = 0
	case "end", "ctrl+e":
		t.pos = len(t.value)
	case "ctrl+u":
		t.value = t.value[t.pos:]
		t.pos = 0
	case "ctrl+k":
		t.value = t.value[:t.pos]
	case "ctrl+w", "alt+backspace":
		cut := prevWordPos(t.value, t.pos)
		t.value = append(t.value[:cut], t.value[t.pos:]...)
		t.pos = cut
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

func (t textInput) View(st styles) string {
	muted := st.inputMuted
	cur := st.inputCursor
	valSt := st.inputValue

	if len(t.value) == 0 && !t.focused {
		return t.Prompt + muted.Render(truncateRunes(t.Placeholder, t.width))
	}
	if len(t.value) == 0 && t.focused {
		return t.Prompt + cur.Render(" ") + muted.Render(truncateRunes(t.Placeholder, t.width-1))
	}
	if !t.focused {
		return t.Prompt + valSt.Render(truncateRunes(string(t.value), t.width))
	}

	visW := maxInt(t.width, 4)
	start := 0
	if t.pos >= visW {
		start = t.pos - visW + 1
	}
	end := minInt(start+visW, len(t.value))
	if end-start < visW && start > 0 {
		start = maxInt(end-visW, 0)
	}

	relPos := t.pos - start
	slice := t.value[start:end]

	left := string(slice[:minInt(relPos, len(slice))])
	cursorChar := " "
	right := ""
	if relPos < len(slice) {
		cursorChar = string(slice[relPos])
		right = string(slice[relPos+1:])
	} else if len(slice) >= visW && len(left) > 0 {
		left = string(slice[1:])
	}
	return t.Prompt + valSt.Render(left) + cur.Render(cursorChar) + valSt.Render(right)
}

func prevWordPos(r []rune, pos int) int {
	i := pos
	for i > 0 && unicode.IsSpace(r[i-1]) {
		i--
	}
	for i > 0 && !unicode.IsSpace(r[i-1]) {
		i--
	}
	return i
}

func nextWordPos(r []rune, pos int) int {
	i := pos
	for i < len(r) && !unicode.IsSpace(r[i]) {
		i++
	}
	for i < len(r) && unicode.IsSpace(r[i]) {
		i++
	}
	return i
}
