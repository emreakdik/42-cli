package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"
)

// ErrPickerCanceled indicates the user dismissed an interactive picker.
var ErrPickerCanceled = errors.New("selection canceled")

// PickerItem represents one selectable row in the interactive CLI picker.
type PickerItem struct {
	Title    string
	Subtitle string
	Badge    string
	Value    string
}

type pickerModel struct {
	title    string
	all      []PickerItem
	filtered []PickerItem
	query    string
	cursor   int
	offset   int
	maxRows  int
	chosen   *PickerItem
	canceled bool
	width    int
}

func newPickerModel(title string, items []PickerItem, width int) pickerModel {
	m := pickerModel{
		title:    title,
		all:      items,
		filtered: append([]PickerItem(nil), items...),
		maxRows:  10,
		width:    clampInt(width, minProfileWidth, maxProfileWidth),
	}
	return m
}

func (m pickerModel) Init() tea.Cmd {
	return nil
}

func (m pickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = clampInt(msg.Width-2, minProfileWidth, maxProfileWidth)
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC, tea.KeyEsc:
			m.canceled = true
			return m, tea.Quit

		case tea.KeyEnter:
			if len(m.filtered) > 0 && m.cursor >= 0 && m.cursor < len(m.filtered) {
				picked := m.filtered[m.cursor]
				m.chosen = &picked
				return m, tea.Quit
			}
			return m, nil

		case tea.KeyUp, tea.KeyCtrlP:
			if len(m.filtered) > 0 {
				m.cursor--
				if m.cursor < 0 {
					m.cursor = len(m.filtered) - 1
				}
				m.ensureVisible()
			}
			return m, nil

		case tea.KeyDown, tea.KeyCtrlN:
			if len(m.filtered) > 0 {
				m.cursor++
				if m.cursor >= len(m.filtered) {
					m.cursor = 0
				}
				m.ensureVisible()
			}
			return m, nil

		case tea.KeyBackspace, tea.KeyCtrlH:
			if len(m.query) > 0 {
				runes := []rune(m.query)
				m.query = string(runes[:len(runes)-1])
				m.applyFilter()
			}
			return m, nil

		case tea.KeyRunes, tea.KeySpace:
			m.query += string(msg.Runes)
			m.applyFilter()
			return m, nil
		}
	}
	return m, nil
}

func (m *pickerModel) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(m.query))
	if q == "" {
		m.filtered = append([]PickerItem(nil), m.all...)
	} else {
		var out []PickerItem
		for _, item := range m.all {
			haystack := strings.ToLower(item.Title + " " + item.Subtitle + " " + item.Value + " " + item.Badge)
			if strings.Contains(haystack, q) {
				out = append(out, item)
			}
		}
		m.filtered = out
	}
	m.cursor = 0
	m.offset = 0
}

func (m *pickerModel) ensureVisible() {
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+m.maxRows {
		m.offset = m.cursor - m.maxRows + 1
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m pickerModel) View() string {
	if m.canceled || m.chosen != nil {
		return ""
	}

	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	normalStyle := lipgloss.NewStyle()

	var b strings.Builder
	b.WriteString(boldStyle.Render(truncateRunes(m.title, m.width)))
	b.WriteByte('\n')
	b.WriteString(mutedStyle.Render(truncateRunes("↑/↓ move · type to filter · Enter select · Esc cancel", m.width)))
	b.WriteByte('\n')

	if m.query == "" {
		b.WriteString(mutedStyle.Render(truncateRunes("Filter: (type to search)", m.width)))
	} else {
		filterText := truncateRunes(m.query, maxInt(4, m.width-8))
		b.WriteString(accentStyle.Render("Filter: "))
		b.WriteString(boldStyle.Render(filterText))
	}
	b.WriteString("\n\n")

	if len(m.filtered) == 0 {
		b.WriteString(mutedStyle.Render("  No matching items."))
		b.WriteByte('\n')
		return b.String()
	}

	end := m.offset + m.maxRows
	if end > len(m.filtered) {
		end = len(m.filtered)
	}

	badgeW := clampInt(m.width/3, 10, 18)
	titleW := clampInt(m.width-badgeW-5, 14, 42)

	for i := m.offset; i < end; i++ {
		item := m.filtered[i]
		prefix := "  "
		titleStr := normalStyle.Render(truncatePad(item.Title, titleW))
		if i == m.cursor {
			prefix = accentStyle.Render("❯ ")
			titleStr = accentStyle.Render(truncatePad(item.Title, titleW))
		}
		badgeStr := ""
		if item.Badge != "" {
			badgeStr = "  " + mutedStyle.Render(truncateRunes(item.Badge, badgeW))
		}
		b.WriteString(prefix)
		b.WriteString(titleStr)
		b.WriteString(badgeStr)
		b.WriteByte('\n')
	}

	if len(m.filtered) > m.maxRows {
		footer := fmt.Sprintf("  showing %d–%d of %d", m.offset+1, end, len(m.filtered))
		b.WriteString(mutedStyle.Render(truncateRunes(footer, m.width)))
		b.WriteByte('\n')
	}
	return b.String()
}

func isInteractiveTTY() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func runPicker(title string, items []PickerItem) (PickerItem, error) {
	if len(items) == 0 {
		return PickerItem{}, errors.New("no items available to select")
	}
	w := detectTerminalWidth(os.Stdout)
	m := newPickerModel(title, items, w)
	p := tea.NewProgram(m)
	finalModel, err := p.Run()
	if err != nil {
		return PickerItem{}, fmt.Errorf("run interactive picker: %w", err)
	}
	res, ok := finalModel.(pickerModel)
	if !ok || res.canceled || res.chosen == nil {
		return PickerItem{}, ErrPickerCanceled
	}
	return *res.chosen, nil
}
