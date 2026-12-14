package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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
		{name: "past time", from: "10:00", dur: "1h", want: "past"},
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
