package cli

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
)

func TestRenderProgressBar(t *testing.T) {
	plain := lipgloss.NewStyle()
	tests := []struct {
		name    string
		level   float64
		width   int
		wantBar string
		wantPct int
	}{
		{name: "zero percent", level: 4.0, width: 10, wantBar: "──────────", wantPct: 0},
		{name: "fifty percent", level: 4.5, width: 10, wantBar: "━━━━━─────", wantPct: 50},
		{name: "ninety percent", level: 7.9, width: 10, wantBar: "━━━━━━━━━─", wantPct: 90},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotBar, gotPct := renderProgressBar(tc.level, tc.width, plain, plain)
			if gotBar != tc.wantBar || gotPct != tc.wantPct {
				t.Errorf("renderProgressBar() = (%q, %d), want (%q, %d)", gotBar, gotPct, tc.wantBar, tc.wantPct)
			}
		})
	}
}

func TestContrastingTextColor(t *testing.T) {
	tests := []struct {
		name string
		hex  string
		want lipgloss.Color
	}{
		{name: "dark blue coalition", hex: "#4180DB", want: lipgloss.Color("#FFFFFF")},
		{name: "bright yellow coalition", hex: "#F7DC6F", want: lipgloss.Color("#111111")},
		{name: "white", hex: "#FFFFFF", want: lipgloss.Color("#111111")},
		{name: "invalid fallback", hex: "bad", want: lipgloss.Color("#FFFFFF")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := contrastingTextColor(tc.hex); got != tc.want {
				t.Errorf("contrastingTextColor(%q) = %q, want %q", tc.hex, got, tc.want)
			}
		})
	}
}

func TestHumanStatus(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "in_progress", want: "in progress"},
		{in: "waiting_for_correction", want: "waiting for correction"},
		{in: "creating_group", want: "creating group"},
		{in: "searching_a_group", want: "searching a group"},
	}
	for _, tc := range tests {
		if got := humanStatus(tc.in); got != tc.want {
			t.Errorf("humanStatus(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRecentCompletedProjects(t *testing.T) {
	t1 := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	m100 := 100
	m125 := 125
	m80 := 80
	projects := []api.ProjectUser{
		{Status: "in_progress", Project: api.ProjectRef{Name: "push_swap"}},
		{Status: "finished", FinalMark: &m100, MarkedAt: &t1, Project: api.ProjectRef{Name: "libft"}},
		{Status: "finished", FinalMark: &m125, MarkedAt: &t3, Project: api.ProjectRef{Name: "get_next_line"}},
		{Status: "finished", FinalMark: &m80, MarkedAt: &t2, Project: api.ProjectRef{Name: "ft_printf"}},
	}
	got := recentCompletedProjects(projects, 2)
	if len(got) != 2 {
		t.Fatalf("expected 2 completed projects, got %d", len(got))
	}
	if got[0].Project.Name != "get_next_line" || got[1].Project.Name != "ft_printf" {
		t.Errorf("unexpected sort order: %+v", got)
	}
}

func TestParseAndSumLogtime(t *testing.T) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	stats := map[string]string{
		"2026-10-01": "10:00:00.000000",
		"2026-12-13": "03:30:00.123456",
		"2026-12-14": "04:45:30.000000",
	}

	got := sumRecentLogtime(stats, now, 30)
	want := 8*time.Hour + 15*time.Minute + 30*time.Second
	if got != want {
		t.Fatalf("sumRecentLogtime() = %v, want %v", got, want)
	}
	if formatted := formatDurationHM(got); formatted != "8h 15m" {
		t.Errorf("formatDurationHM() = %q, want %q", formatted, "8h 15m")
	}
}

func TestRenderProfileCardAndEvaluations(t *testing.T) {
	user, coals, stats, evals, now := sampleProfileFixture()

	out := renderProfileCard(user, coals, stats, evals, "", true, 72, now)
	for _, expect := range []string{
		"Yunus Emre Akdik", "@yuakdik", "Ignatus",
		"42cursus · Cadet · Kocaeli · Pool september 2026",
		"OVERVIEW", "c1r2s3", "62 ₳", "2h 10m",
		"LEVEL  1.45", "(Level 1 → 2)",
		"UPCOMING EVALUATIONS (2)", "push_swap", "evaluating · peer1", "ft_printf", "evaluated · hidden",
		"ACTIVE PROJECTS (1)", "in progress",
		"RECENT COMPLETED", "libft", "125/100", "2026-11-20",
		"TOP SKILLS", "Algorithms & AI", "Rigor",
	} {
		if !strings.Contains(out, expect) {
			t.Errorf("expected profile card to contain %q, got:\n%s", expect, out)
		}
	}

	// Empty evaluations state when showEvals is true.
	emptyOut := renderProfileCard(user, coals, stats, nil, "", true, 72, now)
	if !strings.Contains(emptyOut, "No upcoming evaluations") {
		t.Errorf("expected empty evaluations message, got:\n%s", emptyOut)
	}
}

func TestRenderProfileCardResponsiveWidths(t *testing.T) {
	user, coals, stats, evals, now := sampleProfileFixture()

	img := image.NewRGBA(image.Rect(0, 0, 28, 28))
	for y := 0; y < 28; y++ {
		for x := 0; x < 28; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 80, B: 200, A: 255})
		}
	}
	avatarStr := renderHalfBlockAvatar(img, avatarCols, avatarRows)

	widths := []int{44, 58, 72, 86}
	for _, w := range widths {
		t.Run(fmt.Sprintf("width_%d", w), func(t *testing.T) {
			out := renderProfileCard(user, coals, stats, evals, avatarStr, true, w, now)
			lines := strings.Split(out, "\n")
			for idx, line := range lines {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds target width (%d > %d): %q", w, idx+1, lw, w, line)
				}
			}

			if w == 44 && strings.Contains(out, "▀") {
				t.Errorf("expected avatar to hide automatically at narrow width 44")
			}
			if w >= 58 && !strings.Contains(out, "▀") {
				t.Errorf("expected avatar to appear at width %d", w)
			}

			// Verify LEVEL bar and suffix stay on a single line.
			foundLevelLine := false
			for i, line := range lines {
				if strings.HasPrefix(line, "LEVEL ") {
					if i+1 >= len(lines) {
						t.Fatalf("missing level bar line after header")
					}
					barLine := lines[i+1]
					if !strings.Contains(barLine, "%") || (!strings.Contains(barLine, "(Level ") && !strings.Contains(barLine, "(L")) {
						t.Errorf("width=%d expected LEVEL bar and suffix on single line, got: %q", w, barLine)
					}
					foundLevelLine = true
					break
				}
			}
			if !foundLevelLine {
				t.Errorf("width=%d missing LEVEL section", w)
			}
		})
	}
}

func sampleProfileFixture() (*api.User, []api.Coalition, map[string]string, []api.ScaleTeam, time.Time) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	host := "c1r2s3"
	grade := "Cadet"
	mark := 125
	markedAt := time.Date(2026, 11, 20, 14, 0, 0, 0, time.UTC)
	validated := true

	user := &api.User{
		ID:              101,
		Login:           "yuakdik",
		DisplayName:     "Yunus Emre Akdik",
		Location:        &host,
		Wallet:          62,
		CorrectionPoint: 5,
		PoolMonth:       "september",
		PoolYear:        "2026",
		Campus:          []api.Campus{{ID: 1, Name: "Kocaeli"}},
		CursusUsers: []api.CursusUser{
			{
				CursusID: 21,
				Grade:    &grade,
				Level:    1.45,
				Cursus:   api.Cursus{ID: 21, Name: "42cursus", Slug: "42cursus"},
				Skills: []api.Skill{
					{Name: "Algorithms & AI", Level: 1.10},
					{Name: "Rigor", Level: 0.89},
				},
			},
		},
		ProjectsUsers: []api.ProjectUser{
			{Status: "in_progress", Project: api.ProjectRef{Name: "push_swap", Slug: "push_swap"}},
			{Status: "finished", FinalMark: &mark, Validated: &validated, MarkedAt: &markedAt, Project: api.ProjectRef{Name: "libft", Slug: "libft"}},
		},
	}
	coals := []api.Coalition{{ID: 1, Name: "Ignatus", Color: "#E05A2B"}}
	stats := map[string]string{"2026-12-14": "02:10:00.000000"}
	evals := []api.ScaleTeam{
		{
			ID:         1001,
			BeginAt:    now.Add(3 * time.Hour),
			Corrector:  json.RawMessage(`{"id":101,"login":"yuakdik"}`),
			Correcteds: json.RawMessage(`[{"id":202,"login":"peer1"}]`),
			Scale:      &api.ScaleSummary{ID: 1, Name: "push_swap", Duration: 1800},
		},
		{
			ID:         1002,
			BeginAt:    now.Add(24 * time.Hour),
			Corrector:  json.RawMessage(`"invisible"`),
			Correcteds: json.RawMessage(`"invisible"`),
			Scale:      &api.ScaleSummary{ID: 2, Name: "ft_printf", Duration: 1800},
		},
	}
	return user, coals, stats, evals, now
}
