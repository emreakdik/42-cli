package cli

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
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

	// Press Enter -> selects ft_printf
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(pickerModel)
	if m.chosen == nil || m.chosen.Value != "ft_printf" {
		t.Fatalf("expected chosen ft_printf, got %+v", m.chosen)
	}

	// Backspace back to full list and press Esc -> canceled
	m2 := newPickerModel("Select", items, 72)
	updated, _ = m2.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m2 = updated.(pickerModel)
	if !m2.canceled {
		t.Fatalf("expected canceled=true after Esc")
	}
}
