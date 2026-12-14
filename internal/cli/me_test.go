package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/api"
)

func TestRenderProgressBar(t *testing.T) {
	tests := []struct {
		name  string
		level float64
		width int
		want  string
	}{
		{name: "zero percent", level: 4.0, width: 10, want: "[░░░░░░░░░░] 0%"},
		{name: "fifty percent", level: 4.5, width: 10, want: "[█████░░░░░] 50%"},
		{name: "ninety percent", level: 7.9, width: 10, want: "[█████████░] 90%"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := renderProgressBar(tc.level, tc.width); got != tc.want {
				t.Errorf("renderProgressBar() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseAndSumLogtime(t *testing.T) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	stats := map[string]string{
		"2026-10-01": "10:00:00.000000", // older than 30 days -> excluded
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

func TestRenderProfileCard(t *testing.T) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	host := "c1r2s3"
	grade := "Member"
	user := &api.User{
		ID:              101,
		Login:           "eakdik",
		DisplayName:     "Emre Akdik",
		Location:        &host,
		Wallet:          240,
		CorrectionPoint: 6,
		PoolMonth:       "july",
		PoolYear:        "2024",
		Campus:          []api.Campus{{ID: 1, Name: "Kocaeli"}},
		CursusUsers: []api.CursusUser{
			{
				CursusID: 21,
				Grade:    &grade,
				Level:    6.42,
				Cursus:   api.Cursus{ID: 21, Name: "42cursus", Slug: "42cursus"},
				Skills:   []api.Skill{{Name: "Unix", Level: 8.5}},
			},
		},
		ProjectsUsers: []api.ProjectUser{
			{Status: "in_progress", Project: api.ProjectRef{Name: "minishell", Slug: "minishell"}},
			{Status: "finished", Project: api.ProjectRef{Name: "libft", Slug: "libft"}},
		},
	}
	coals := []api.Coalition{{ID: 1, Name: "Federation", Color: "#4180DB"}}
	stats := map[string]string{"2026-12-14": "02:10:00.000000"}

	out := renderProfileCard(user, coals, stats, now)
	for _, expect := range []string{"Emre Akdik (@eakdik)", "Federation", "Kocaeli", "c1r2s3", "6.42", "minishell", "2h 10m"} {
		if !strings.Contains(out, expect) {
			t.Errorf("expected profile card to contain %q, got:\n%s", expect, out)
		}
	}
	if strings.Contains(out, "libft") {
		t.Errorf("expected finished project libft not to appear under Active Projects:\n%s", out)
	}
}
