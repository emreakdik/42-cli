package cli

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestPickerFilterNavigateSelectAndCancel(t *testing.T) {
	items := []PickerItem{
		{Title: "push_swap", Badge: "in progress", Value: "push_swap"},
		{Title: "ft_printf", Badge: "in progress", Value: "ft_printf"},
		{Title: "get_next_line", Badge: "882 XP", Value: "get_next_line"},
	}

	m := newPickerModel("Select a project", items, 72)

	// Move cursor down once -> ft_printf
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(pickerModel)
	if m.cursor != 1 {
		t.Fatalf("expected cursor at 1, got %d", m.cursor)
	}

	// Move cursor up twice (wraps to last item) -> get_next_line
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = updated.(pickerModel)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = updated.(pickerModel)
	if m.cursor != 2 {
		t.Fatalf("expected wrapped cursor at 2, got %d", m.cursor)
	}

	// Type filter "print" -> narrows to ft_printf
	for _, r := range "print" {
		updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = updated.(pickerModel)
	}
	if len(m.filtered) != 1 || m.filtered[0].Value != "ft_printf" {
		t.Fatalf("expected filtered ft_printf, got %+v", m.filtered)
	}

	// Verify view renders filtered item and prompt hints.
	view := m.View()
	if !strings.Contains(view, "ft_printf") || !strings.Contains(view, "Filter: ") {
		t.Errorf("unexpected picker view:\n%s", view)
	}

	// Press Enter -> selects ft_printf and clears View().
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(pickerModel)
	if m.chosen == nil || m.chosen.Value != "ft_printf" {
		t.Fatalf("expected chosen ft_printf, got %+v", m.chosen)
	}
	if m.View() != "" {
		t.Errorf("expected empty View after Enter selection, got %q", m.View())
	}

	// Press Esc -> canceled and View() is empty.
	m2 := newPickerModel("Select", items, 72)
	updated, _ = m2.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m2 = updated.(pickerModel)
	if !m2.canceled {
		t.Fatalf("expected canceled=true after Esc")
	}
	if m2.View() != "" {
		t.Errorf("expected empty View after Esc, got %q", m2.View())
	}
}

func TestPickerViewNeverWraps(t *testing.T) {
	items := []PickerItem{
		{Title: "A Very Long Project Name That Should Truncate Cleanly", Badge: "waiting for correction", Value: "1"},
		{Title: "ft_linear_regression", Badge: "4200 XP", Value: "2"},
	}

	for _, w := range []int{44, 72} {
		t.Run(fmt.Sprintf("width_%d", w), func(t *testing.T) {
			m := newPickerModel("Select a very long picker title to verify zero line wrapping", items, w)
			for i, line := range strings.Split(m.View(), "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
		})
	}
}
