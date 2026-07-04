package main

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"charm.land/wish/v2"
	bm "charm.land/wish/v2/bubbletea"
	lm "charm.land/wish/v2/logging"
	"github.com/charmbracelet/ssh"
)

type pos struct {
	x, y int
}
type cell struct {
	char  rune
	color color.Color
}

type stateMsg struct{}

type shardState struct {
	mu      sync.Mutex
	pixels  map[pos]cell
	clients map[chan stateMsg]struct{}
}

func newSharedState() *shardState {
	return &shardState{
		pixels:  make(map[pos]cell),
		clients: make(map[chan stateMsg]struct{}),
	}
}

func (s *shardState) broadcast() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- stateMsg{}:
		default:
		}
	}
}

func (s *shardState) setPixel(p pos, c cell) {
	s.mu.Lock()
	s.pixels[p] = c
	s.mu.Unlock()
	s.broadcast()
}

type model struct {
	w, h         int
	state        *shardState
	updates      chan stateMsg
	showPicker   bool
	pickerX      int
	pickerY      int
	currentColor color.Color
	currentChar  rune
}

var paletteColors = []color.Color{
	color.RGBA{255, 0, 0, 255},
	color.RGBA{0, 255, 0, 255},
	color.RGBA{255, 255, 0, 255},
	color.RGBA{0, 0, 255, 255},
	color.RGBA{255, 0, 255, 255},
	color.RGBA{0, 255, 255, 255},
	color.RGBA{255, 255, 255, 255},
}

var paletteChars = []rune{'*', '#', '@', '+', '=', '█', '▒'}

func (m model) Init() tea.Cmd {
	return m.listen()
}

func (m model) listen() tea.Cmd {
	return func() tea.Msg {
		return <-m.updates
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			m.state.mu.Lock()
			delete(m.state.clients, m.updates)
			m.state.mu.Unlock()
			return m, tea.Quit
		}

	case tea.MouseClickMsg:
		if m.showPicker && msg.Button == tea.MouseLeft {
			if msg.X >= m.pickerX && msg.X < m.pickerX+7 && msg.Y >= m.pickerY && msg.Y <= m.pickerY+1 {
				px := msg.X - m.pickerX
				py := msg.Y - m.pickerY
				if py == 0 {
					m.currentColor = paletteColors[px]
				} else {
					m.currentChar = paletteChars[px]
				}
				m.showPicker = false
				return m, nil
			}
			m.showPicker = false
		}

		if msg.Button == tea.MouseRight {
			m.showPicker = !m.showPicker
			if m.showPicker {
				m.pickerX = msg.X
				m.pickerY = msg.Y
				if m.pickerX+7 > m.w {
					m.pickerX = m.w - 7
				}
				if m.pickerY+2 > m.w {
					m.pickerY = m.w - 2
				}
			}
			return m, nil
		}

		if !m.showPicker && msg.Button == tea.MouseLeft {
			m.state.setPixel(pos{x: msg.X, y: msg.Y}, cell{char: m.currentChar, color: m.currentColor})
		}

	case tea.MouseMotionMsg:
		if msg.Button == tea.MouseLeft || msg.Button == tea.MouseRight {
			m.state.setPixel(pos{x: msg.X, y: msg.Y}, cell{char: m.currentChar, color: m.currentColor})
		}

	case tea.WindowSizeMsg:
		m.w = msg.Width
		m.h = msg.Height

	case stateMsg:
		return m, m.listen()
	}

	return m, nil
}

func renderPickerCell(c color.Color, selected bool) string {
	s := " "
	if selected {
		s = "X"
	}
	return lipgloss.NewStyle().Background(c).Foreground(color.RGBA{0, 0, 0, 255}).Render(s)
}

func renderPickerChar(ch rune, selected bool) string {
	style := lipgloss.NewStyle().Foreground(color.RGBA{255, 255, 255, 255})
	if selected {
		style = style.Background(color.RGBA{85, 85, 85, 255})
	}
	return style.Render(string(ch))
}

func (m model) View() tea.View {
	var s strings.Builder

	m.state.mu.Lock()
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			if m.showPicker && x >= m.pickerX && x < m.pickerX+7 && y >= m.pickerY && y <= m.pickerY+1 {
				px := x - m.pickerX
				py := y - m.pickerY
				if py == 0 {
					c := paletteColors[px]
					s.WriteString(renderPickerCell(c, m.currentColor == c))
				} else {
					ch := paletteChars[px]
					s.WriteString(renderPickerChar(ch, m.currentChar == ch))
				}
				continue
			}

			if c, ok := m.state.pixels[pos{x, y}]; ok {
				s.WriteString(renderCell(c.char, c.color))
			} else {
				s.WriteByte(' ')
			}
		}
		s.WriteByte('\n')
	}
	m.state.mu.Unlock()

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

func teaHandler(globalState *shardState) func(ssh.Session) (tea.Model, []tea.ProgramOption) {
	return func(s ssh.Session) (tea.Model, []tea.ProgramOption) {
		updates := make(chan stateMsg, 100)

		globalState.mu.Lock()
		globalState.clients[updates] = struct{}{}
		globalState.mu.Unlock()

		pty, _, _ := s.Pty()

		m := model{
			state:        globalState,
			updates:      updates,
			w:            pty.Window.Width,
			h:            pty.Window.Height,
			currentColor: paletteColors[0],
			currentChar:  paletteChars[0],
		}

		return m, []tea.ProgramOption{}
	}
}

func main() {
	globalState := newSharedState()

	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}

	s, err := wish.NewServer(
		wish.WithAddress("0.0.0.0:28347"),
		wish.WithHostKeyPath(filepath.Join(home, ".ssh/id_ed25519")),
		wish.WithMiddleware(
			bm.Middleware(teaHandler(globalState)),
			lm.Middleware(),
		),
	)
	if err != nil {
		log.Fatal(err)
	}

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err = s.ListenAndServe(); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-done
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
		log.Fatal(err)
	}
}
