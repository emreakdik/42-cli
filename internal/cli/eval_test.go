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

func TestFormatRelativeEvalTime(t *testing.T) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	tests := []struct {
		offset time.Duration
		want   string
	}{
		{offset: 20 * time.Second, want: "now"},
		{offset: 25 * time.Minute, want: "in 25m"},
		{offset: 2*time.Hour + 15*time.Minute, want: "in 2h 15m"},
		{offset: 3 * time.Hour, want: "in 3h"},
		{offset: 48 * time.Hour, want: "in 2d"},
		{offset: -45 * time.Minute, want: "45m ago"},
		{offset: -72 * time.Hour, want: "3d ago"},
	}
	for _, tc := range tests {
		if got := formatRelativeEvalTime(now.Add(tc.offset), now); got != tc.want {
			t.Errorf("formatRelativeEvalTime(%v) = %q, want %q", tc.offset, got, tc.want)
		}
	}
}

func TestMatchEvaluation(t *testing.T) {
	evals := []api.ScaleTeam{
		{
			ID:         101,
			Corrector:  json.RawMessage(`{"login":"yuakdik"}`),
			Correcteds: json.RawMessage(`[{"login":"peer1"}]`),
			Scale:      &api.ScaleSummary{Name: "push_swap"},
			Team:       &api.ScaleTeamTeam{Name: "team-push"},
		},
		{
			ID:         102,
			Corrector:  json.RawMessage(`"invisible"`),
			Correcteds: json.RawMessage(`[{"login":"yuakdik"}]`),
			Scale:      &api.ScaleSummary{Name: "ft_printf"},
		},
	}

	gotID, err := matchEvaluation(evals, "102")
	if err != nil || gotID.ID != 102 {
		t.Fatalf("match by ID failed: got=%+v err=%v", gotID, err)
	}

	gotTitle, err := matchEvaluation(evals, "push-swap")
	if err != nil || gotTitle.ID != 101 {
		t.Fatalf("match by project title failed: got=%+v err=%v", gotTitle, err)
	}

	gotPeer, err := matchEvaluation(evals, "peer1")
	if err != nil || gotPeer.ID != 101 {
		t.Fatalf("match by peer login failed: got=%+v err=%v", gotPeer, err)
	}

	_, err = matchEvaluation(evals, "nonexistent")
	var ue *UserError
	if !errors.As(err, &ue) {
		t.Fatalf("expected *UserError for unmatched query, got %T: %v", err, err)
	}
}

func TestRenderEvalListResponsive(t *testing.T) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	mark100 := 100
	mark42 := 42
	comment := "Clean implementation, zero leaks, handled all edge cases nicely during peer defense."

	upcoming := []api.ScaleTeam{
		{
			ID:         501,
			BeginAt:    now.Add(90 * time.Minute),
			Corrector:  json.RawMessage(`{"login":"yuakdik"}`),
			Correcteds: json.RawMessage(`[{"login":"peer1"}]`),
			Scale:      &api.ScaleSummary{Name: "push_swap"},
			Team:       &api.ScaleTeamTeam{Name: "ps-team", RepoURL: "git@vogsphere.42.fr:vogsphere/ps"},
		},
		{
			ID:         502,
			BeginAt:    now.Add(5 * time.Hour),
			Corrector:  json.RawMessage(`"invisible"`),
			Correcteds: json.RawMessage(`[{"login":"yuakdik"}]`),
			Scale:      &api.ScaleSummary{Name: "ft_printf"},
		},
	}

	history := []api.ScaleTeam{
		{
			ID:         401,
			BeginAt:    now.Add(-48 * time.Hour),
			FinalMark:  &mark100,
			Comment:    &comment,
			Flag:       &api.ScaleFlag{Name: "Ok", Positive: true},
			Corrector:  json.RawMessage(`{"login":"reviewer"}`),
			Correcteds: json.RawMessage(`[{"login":"yuakdik"}]`),
			Scale:      &api.ScaleSummary{Name: "libft"},
		},
		{
			ID:         402,
			BeginAt:    now.Add(-96 * time.Hour),
			FinalMark:  &mark42,
			Flag:       &api.ScaleFlag{Name: "Norme", Positive: false},
			Corrector:  json.RawMessage(`{"login":"yuakdik"}`),
			Correcteds: json.RawMessage(`[{"login":"student2"}]`),
			Scale:      &api.ScaleSummary{Name: "get_next_line"},
		},
	}

	for _, w := range []int{46, 78} {
		t.Run(fmt.Sprintf("upcoming_%d", w), func(t *testing.T) {
			out := renderEvalList(upcoming, "yuakdik", false, w, now)
			for i, line := range strings.Split(out, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
			for _, expect := range []string{"UPCOMING EVALUATIONS (2)", "push_swap", "ft_printf", "hidden", "repo ready"} {
				if !strings.Contains(out, expect) {
					t.Errorf("missing %q in:\n%s", expect, out)
				}
			}
		})

		t.Run(fmt.Sprintf("history_%d", w), func(t *testing.T) {
			out := renderEvalList(history, "yuakdik", true, w, now)
			for i, line := range strings.Split(out, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
			for _, expect := range []string{"EVALUATION HISTORY (2)", "libft", "100/100", "42/100", "Clean implementation"} {
				if !strings.Contains(out, expect) {
					t.Errorf("missing %q in:\n%s", expect, out)
				}
			}
		})
	}
}
