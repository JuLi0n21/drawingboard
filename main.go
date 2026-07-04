package main

import (
	"fmt"
	"image/color"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type pos struct {
	x, y int
}
type cell struct {
	char  rune
	color color.Color
}

type model struct {
	w, h   int
	cursor tea.Cursor
	pixels map[pos]cell
}

func initialModel() model {
	return model{
		cursor: *tea.NewCursor(0, 0),
		pixels: make(map[pos]cell),
	}
}

func (m model) Init() tea.Cmd {
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		}

	case tea.MouseMsg:

		switch msg.Mouse().Button {
		case tea.MouseLeft, tea.MouseRight:
			m.pixels[pos{x: msg.Mouse().X, y: msg.Mouse().Y}] = cell{char: '*', color: lipgloss.Red}
		}

	case tea.WindowSizeMsg:
		m.w = msg.Width
		m.h = msg.Height
	}

	return m, nil
}

func (m model) View() tea.View {
	var s strings.Builder

	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			if c, ok := m.pixels[pos{x, y}]; ok {
				s.WriteString(renderCell(c.char, c.color))
			} else {
				s.WriteByte(' ')
			}
		}
		s.WriteByte('\n')
	}

	v := tea.NewView(s.String())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	return v
}

var styleCache = make(map[string]string)

func renderCell(ch rune, c color.Color) string {
	key := fmt.Sprintf("%v%c", c, ch)
	if val, ok := styleCache[key]; ok {
		return val
	}
	val := lipgloss.NewStyle().Foreground(c).Render(string(ch))
	styleCache[key] = val
	return val
}

func main() {
	p := tea.NewProgram(initialModel())
	if _, err := p.Run(); err != nil {
		fmt.Printf("Alas, there's been an error: %v", err)
		os.Exit(1)

	}
}
