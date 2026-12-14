package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
)

func TestMergeSlots(t *testing.T) {
	base := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	slots := []api.Slot{
		// Unsorted contiguous free slots 14:15-14:30 and 14:00-14:15
		{ID: 2, BeginAt: base.Add(15 * time.Minute), EndAt: base.Add(30 * time.Minute), ScaleTeam: json.RawMessage(`null`)},
		{ID: 1, BeginAt: base, EndAt: base.Add(15 * time.Minute), ScaleTeam: json.RawMessage(`null`)},
		// Contiguous booked slot 14:30-14:45 splits block due to booked=true
		{ID: 3, BeginAt: base.Add(30 * time.Minute), EndAt: base.Add(45 * time.Minute), ScaleTeam: json.RawMessage(`"invisible"`)},
		// Gap before 16:00-16:15 free slot
		{ID: 4, BeginAt: base.Add(2 * time.Hour), EndAt: base.Add(2*time.Hour + 15*time.Minute), ScaleTeam: json.RawMessage(`null`)},
	}

	blocks := mergeSlots(slots)
	if len(blocks) != 3 {
		t.Fatalf("expected 3 merged blocks, got %d (%+v)", len(blocks), blocks)
	}
	if len(blocks[0].SlotIDs) != 2 || blocks[0].Booked || blocks[0].Duration() != 30*time.Minute {
		t.Errorf("unexpected first block: %+v", blocks[0])
	}
	if !blocks[1].Booked || len(blocks[1].SlotIDs) != 1 {
		t.Errorf("unexpected second (booked) block: %+v", blocks[1])
	}
	if blocks[2].Booked || !blocks[2].BeginAt.Equal(base.Add(2*time.Hour)) {
		t.Errorf("unexpected third block: %+v", blocks[2])
	}
}

func TestParseSlotTimeRange(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, loc)

	// 1. Default 1h duration with HH:MM
	b1, e1, err := parseSlotTimeRange("14:00", "", "", now)
	if err != nil {
		t.Fatalf("valid HH:MM failed: %v", err)
	}
	if e1.Sub(b1) != time.Hour || b1.Hour() != 14 || b1.Day() != 14 {
		t.Errorf("unexpected default range: %v -> %v", b1, e1)
	}

	// 2. tomorrow + --to inheriting anchor date
	b2, e2, err := parseSlotTimeRange("tomorrow 15:30", "17:00", "", now)
	if err != nil {
		t.Fatalf("valid tomorrow + --to failed: %v", err)
	}
	if b2.Day() != 15 || e2.Day() != 15 || e2.Sub(b2) != 90*time.Minute {
		t.Errorf("unexpected tomorrow range: %v -> %v", b2, e2)
	}

	// 3. Explicit ISO date + duration
	b3, e3, err := parseSlotTimeRange("2026-12-18 10:15", "", "45m", now)
	if err != nil {
		t.Fatalf("valid ISO + duration failed: %v", err)
	}
	if b3.Day() != 18 || e3.Sub(b3) != 45*time.Minute {
		t.Errorf("unexpected ISO range: %v -> %v", b3, e3)
	}

	errCases := []struct {
		name string
		from string
		to   string
		dur  string
		want string
	}{
		{name: "empty from", from: "", want: "required"},
		{name: "both to and duration", from: "14:00", to: "15:00", dur: "1h", want: "not both"},
		{name: "15m boundary violation", from: "14:07", dur: "1h", want: "15-minute"},
		{name: "explicit past time", from: "today 10:00", dur: "1h", want: "past"},
		{name: "end before start", from: "16:00", to: "15:00", want: "after start"},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := parseSlotTimeRange(tc.from, tc.to, tc.dur, now)
			var ue *UserError
			if !errors.As(err, &ue) {
				t.Fatalf("expected *UserError, got %T: %v", err, err)
			}
			if !strings.Contains(strings.ToLower(ue.Message), strings.ToLower(tc.want)) {
				t.Errorf("expected %q in message %q", tc.want, ue.Message)
			}
		})
	}
}

func TestRenderSlotBlocksResponsive(t *testing.T) {
	base := time.Date(2026, 12, 15, 14, 0, 0, 0, time.Local)
	blocks := []slotBlock{
		{BeginAt: base, EndAt: base.Add(2 * time.Hour), Booked: false, SlotIDs: []int{1, 2, 3, 4, 5, 6, 7, 8}},
		{BeginAt: base.Add(3 * time.Hour), EndAt: base.Add(3*time.Hour + 30*time.Minute), Booked: true, SlotIDs: []int{9, 10}},
	}

	for _, w := range []int{46, 78} {
		t.Run(fmt.Sprintf("width_%d", w), func(t *testing.T) {
			out := renderSlotBlocks("YOUR EVALUATION SLOTS", blocks, true, w)
			for i, line := range strings.Split(out, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
			for _, expect := range []string{"YOUR EVALUATION SLOTS (2)", "14:00 - 16:00", "2h", "free", "booked"} {
				if !strings.Contains(out, expect) {
					t.Errorf("missing %q in:\n%s", expect, out)
				}
			}
		})
	}
}

func TestParseSlotArgs(t *testing.T) {
	loc := time.FixedZone("TRT", 3*3600)
	nowNoon := time.Date(2026, 12, 14, 12, 0, 0, 0, loc)
	nowLate := time.Date(2026, 12, 14, 23, 30, 0, 0, loc)
	nowOdd := time.Date(2026, 12, 14, 12, 7, 0, 0, loc)

	t.Run("range_token_same_day", func(t *testing.T) {
		b, e, err := parseSlotArgs([]string{"14:00-16:00"}, "", "", "", nowNoon)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if b.Day() != 14 || b.Hour() != 14 || e.Day() != 14 || e.Hour() != 16 {
			t.Errorf("got %v -> %v", b, e)
		}
	})

	t.Run("range_token_smart_rollover_to_tomorrow", func(t *testing.T) {
		b, e, err := parseSlotArgs([]string{"14:00-16:00"}, "", "", "", nowLate)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if b.Day() != 15 || b.Hour() != 14 || e.Day() != 15 || e.Hour() != 16 {
			t.Errorf("expected smart rollover to Dec 15, got %v -> %v", b, e)
		}
	})

	t.Run("two_args_duration_and_end_time", func(t *testing.T) {
		b, e, err := parseSlotArgs([]string{"14:00", "2h"}, "", "", "", nowNoon)
		if err != nil || e.Sub(b) != 2*time.Hour {
			t.Fatalf("14:00 2h failed: b=%v e=%v err=%v", b, e, err)
		}
		b2, e2, err := parseSlotArgs([]string{"14:00", "16:00"}, "", "", "", nowNoon)
		if err != nil || e2.Sub(b2) != 2*time.Hour {
			t.Fatalf("14:00 16:00 failed: b=%v e=%v err=%v", b2, e2, err)
		}
	})

	t.Run("relative_plus_1h_ceil_alignment", func(t *testing.T) {
		// 12:07 + 1h = 13:07 -> ceils to 13:15
		b, e, err := parseSlotArgs([]string{"+1h", "2h"}, "", "", "", nowOdd)
		if err != nil {
			t.Fatalf("+1h 2h failed: %v", err)
		}
		if b.Hour() != 13 || b.Minute() != 15 || e.Sub(b) != 2*time.Hour {
			t.Errorf("expected 13:15 -> 15:15, got %v -> %v", b, e)
		}
	})

	t.Run("now_keyword_1h", func(t *testing.T) {
		b, e, err := parseSlotArgs([]string{"now", "1h"}, "", "", "", nowOdd)
		if err != nil {
			t.Fatalf("now 1h failed: %v", err)
		}
		if b.Hour() != 13 || b.Minute() != 15 || e.Sub(b) != time.Hour {
			t.Errorf("expected 13:15 -> 14:15, got %v -> %v", b, e)
		}
	})

	t.Run("tom_and_tomorrow_variants", func(t *testing.T) {
		b, e, err := parseSlotArgs([]string{"tom", "15:00-17:00"}, "", "", "", nowNoon)
		if err != nil || b.Day() != 15 || e.Day() != 15 || e.Sub(b) != 2*time.Hour {
			t.Fatalf("tom 15:00-17:00 failed: b=%v e=%v err=%v", b, e, err)
		}
		b2, e2, err := parseSlotArgs([]string{"tomorrow", "15:00", "90m"}, "", "", "", nowNoon)
		if err != nil || b2.Day() != 15 || e2.Sub(b2) != 90*time.Minute {
			t.Fatalf("tomorrow 15:00 90m failed: b=%v e=%v err=%v", b2, e2, err)
		}
	})

	t.Run("explicit_iso_date_3_args", func(t *testing.T) {
		b, e, err := parseSlotArgs([]string{"2026-12-20", "10:00", "1h"}, "", "", "", nowNoon)
		if err != nil || b.Day() != 20 || b.Hour() != 10 || e.Sub(b) != time.Hour {
			t.Fatalf("2026-12-20 10:00 1h failed: b=%v e=%v err=%v", b, e, err)
		}
	})

	t.Run("explicit_today_past_rejected", func(t *testing.T) {
		_, _, err := parseSlotArgs([]string{"today", "10:00"}, "", "", "", nowNoon)
		var ue *UserError
		if !errors.As(err, &ue) || !strings.Contains(strings.ToLower(ue.Message), "past") {
			t.Fatalf("expected past *UserError, got %v", err)
		}
	})

	t.Run("mixing_flags_and_args_rejected", func(t *testing.T) {
		_, _, err := parseSlotArgs([]string{"14:00"}, "14:00", "", "", nowNoon)
		var ue *UserError
		if !errors.As(err, &ue) {
			t.Fatalf("expected *UserError when mixing args and flags, got %v", err)
		}
	})
}

func TestComputeSlotDiff(t *testing.T) {
	base := time.Date(2026, 12, 16, 14, 0, 0, 0, time.Local)
	existing := []api.Slot{
		// Free slot at 14:00-14:15 (will be kept)
		{ID: 10, BeginAt: base, EndAt: base.Add(15 * time.Minute), ScaleTeam: json.RawMessage(`null`)},
		// Free slot at 14:15-14:30 (will be deleted)
		{ID: 11, BeginAt: base.Add(15 * time.Minute), EndAt: base.Add(30 * time.Minute), ScaleTeam: json.RawMessage(`null`)},
		// Booked slot at 14:30-14:45 (must never be deleted even if desired doesn't include it)
		{ID: 12, BeginAt: base.Add(30 * time.Minute), EndAt: base.Add(45 * time.Minute), ScaleTeam: json.RawMessage(`"invisible"`)},
	}

	desired := map[int64]bool{
		slotTimestampKey(base): true, // keep ID 10
		// omit base+15m -> ID 11 should be deleted
		// add contiguous block: 15:00..16:00 (4 slots -> 1 window)
		slotTimestampKey(base.Add(60 * time.Minute)):  true,
		slotTimestampKey(base.Add(75 * time.Minute)):  true,
		slotTimestampKey(base.Add(90 * time.Minute)):  true,
		slotTimestampKey(base.Add(105 * time.Minute)): true,
		// add disjoint slot: 17:00..17:15 (2nd window)
		slotTimestampKey(base.Add(180 * time.Minute)): true,
	}

	toCreate, toDelete := computeSlotDiff(existing, desired)
	if len(toDelete) != 1 || toDelete[0] != 11 {
		t.Fatalf("expected toDelete=[11], got %v", toDelete)
	}
	if len(toCreate) != 2 {
		t.Fatalf("expected 2 merged windows, got %d (%+v)", len(toCreate), toCreate)
	}
	if !toCreate[0].Begin.Equal(base.Add(60*time.Minute)) || !toCreate[0].End.Equal(base.Add(120*time.Minute)) {
		t.Errorf("unexpected first create window: %+v", toCreate[0])
	}
	if !toCreate[1].Begin.Equal(base.Add(180*time.Minute)) || !toCreate[1].End.Equal(base.Add(195*time.Minute)) {
		t.Errorf("unexpected second create window: %+v", toCreate[1])
	}
}

func TestSlotSchedulerModel(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 5, 0, 0, time.Local)
	// Existing free slot tomorrow 10:00, booked slot today 15:00
	tom10 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.Local)
	tod15 := time.Date(2026, 12, 14, 15, 0, 0, 0, time.Local)
	existing := []api.Slot{
		{ID: 1, BeginAt: tod15, EndAt: tod15.Add(15 * time.Minute), ScaleTeam: json.RawMessage(`"invisible"`)},
		{ID: 2, BeginAt: tom10, EndAt: tom10.Add(15 * time.Minute), ScaleTeam: json.RawMessage(`null`)},
	}

	m := newSlotSchedulerModel(existing, now, false, 78, 22)
	// Initial cursor on Today at ceil(13:05) = 13:15 -> slot index 13*4 + 1 = 53
	if m.dayIdx != 0 || m.cursor != 53 {
		t.Fatalf("expected initial cursor day=0 slot=53 (13:15), got day=%d slot=%d", m.dayIdx, m.cursor)
	}

	// Space toggles single 15m slot on
	nextModel, _ := m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m = nextModel.(slotSchedulerModel)
	toOpen, toClose := m.pendingCounts()
	if toOpen != 1 || toClose != 0 {
		t.Fatalf("after Space expected +1 open, got +%d -%d", toOpen, toClose)
	}

	// Switch to tomorrow (Right arrow) and press '1' to toggle 1h (4 slots); tom10 already has 1 open -> turns remaining 3 on too (total 4 on tomorrow -> +3 open)
	nextModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m = nextModel.(slotSchedulerModel)
	if m.dayIdx != 1 {
		t.Fatalf("expected dayIdx=1, got %d", m.dayIdx)
	}
	m.cursor = 10 * 4 // 10:00 tomorrow
	nextModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	m = nextModel.(slotSchedulerModel)
	toOpen, _ = m.pendingCounts()
	if toOpen != 4 {
		t.Fatalf("after '1' at tomorrow 10:00 expected total +4 open (1 today + 3 tomorrow), got +%d", toOpen)
	}

	// Press '1' again -> all 4 are now on, so smart toggle turns all 4 off (including closing tom10!)
	nextModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	m = nextModel.(slotSchedulerModel)
	toOpen, toClose = m.pendingCounts()
	if toOpen != 1 || toClose != 1 {
		t.Fatalf("after second '1' expected +1 open, -1 close, got +%d -%d", toOpen, toClose)
	}

	// Press '2' at 14:00 tomorrow -> opens 8 slots (2h)
	m.cursor = 14 * 4
	nextModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	m = nextModel.(slotSchedulerModel)
	toOpen, _ = m.pendingCounts()
	if toOpen != 9 {
		t.Fatalf("after '2' expected +9 open, got +%d", toOpen)
	}

	// Check View() width bounds at 50 and 84
	for _, w := range []int{50, 84} {
		m.width = w
		view := m.View()
		if view == "" {
			t.Fatalf("expected non-empty View() before quit")
		}
		for i, line := range strings.Split(view, "\n") {
			if lw := lipgloss.Width(line); lw > w {
				t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
			}
		}
	}

	// Confirm with Enter -> confirmed=true, View()=""
	nextModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = nextModel.(slotSchedulerModel)
	if !m.confirmed || m.View() != "" {
		t.Errorf("expected confirmed=true and empty final View()")
	}

	// Esc sets canceled=true and empty View()
	m2 := newSlotSchedulerModel(existing, now, true, 78, 22)
	if m2.dayIdx != 1 || m2.cursor != 10*4 {
		t.Errorf("expected preferExisting=true to jump to tomorrow 10:00 (day=1 slot=40), got day=%d slot=%d", m2.dayIdx, m2.cursor)
	}
	escModel, _ := m2.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m2 = escModel.(slotSchedulerModel)
	if !m2.canceled || m2.View() != "" {
		t.Errorf("expected canceled=true and empty final View()")
	}
}
