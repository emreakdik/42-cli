package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
)

func TestFilterCampusEventsAndMatchEvent(t *testing.T) {
	events := []api.Event{
		{ID: 10, Name: "42cursus Kickoff", CursusIDs: []int{21}},
		{ID: 11, Name: "Piscine Info", CursusIDs: []int{9}},
		{ID: 12, Name: "Open Hackathon", CursusIDs: nil},
	}
	regMap := map[int]api.EventUser{
		12: {ID: 900, EventID: 12},
	}

	allFor21 := filterCampusEvents(events, 21, regMap, false)
	if len(allFor21) != 2 || allFor21[0].ID != 10 || allFor21[1].ID != 12 {
		t.Fatalf("unexpected cursus 21 filtered events: %+v", allFor21)
	}

	mineOnly := filterCampusEvents(events, 21, regMap, true)
	if len(mineOnly) != 1 || mineOnly[0].ID != 12 {
		t.Fatalf("unexpected mineOnly events: %+v", mineOnly)
	}

	byID, err := matchEvent(allFor21, "10")
	if err != nil || byID.ID != 10 {
		t.Fatalf("matchEvent by ID failed: %+v err=%v", byID, err)
	}
	byName, err := matchEvent(allFor21, "hackathon")
	if err != nil || byName.ID != 12 {
		t.Fatalf("matchEvent by substring failed: %+v err=%v", byName, err)
	}

	_, err = matchEvent(allFor21, "missing")
	var ue *UserError
	if !errors.As(err, &ue) {
		t.Fatalf("expected *UserError for unmatched event, got %T: %v", err, err)
	}
}

func TestRenderEventListAndInfoResponsive(t *testing.T) {
	base := time.Date(2026, 12, 16, 15, 0, 0, 0, time.Local)
	max30 := 30
	max20 := 20
	events := []api.Event{
		{
			ID:             701,
			Name:           "Go & CLI Workshop at Kocaeli",
			Description:    "Hands-on session building terminal tools and testing OAuth integrations across campuses.",
			Location:       "Auditorium B1",
			Kind:           "workshop",
			MaxPeople:      &max30,
			NbrSubscribers: 14,
			BeginAt:        base,
			EndAt:          base.Add(2 * time.Hour),
		},
		{
			ID:             702,
			Name:           "Winter Hackathon",
			Location:       "Cluster 2",
			Kind:           "hackathon",
			MaxPeople:      &max20,
			NbrSubscribers: 20,
			BeginAt:        base.Add(24 * time.Hour),
			EndAt:          base.Add(48 * time.Hour),
		},
	}
	regMap := map[int]api.EventUser{
		701: {ID: 901, EventID: 701},
	}

	for _, w := range []int{46, 78} {
		t.Run(fmt.Sprintf("list_%d", w), func(t *testing.T) {
			out := renderEventList(events, regMap, "Kocaeli", false, false, w)
			for i, line := range strings.Split(out, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
			for _, expect := range []string{"EVENTS · KOCAELI (2)", "Go & CLI", "Winter Hackathon", "full"} {
				if !strings.Contains(out, expect) {
					t.Errorf("missing %q in:\n%s", expect, out)
				}
			}
		})

		t.Run(fmt.Sprintf("info_%d", w), func(t *testing.T) {
			out := renderEventInfo(&events[0], true, w)
			for i, line := range strings.Split(out, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
			for _, expect := range []string{"701", "Auditorium B1", "14/30", "✓ registered", "DESCRIPTION", "Hands-on"} {
				if !strings.Contains(out, expect) {
					t.Errorf("missing %q in:\n%s", expect, out)
				}
			}
		})
	}
}
