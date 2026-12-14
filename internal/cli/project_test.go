package cli

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
)

func TestMatchProjectUserPrefersPrimaryCursusAndPrefixes(t *testing.T) {
	list := []api.ProjectUser{
		{ID: 1, CursusIDs: []int{9}, Project: api.ProjectRef{ID: 10, Name: "C Piscine Libft", Slug: "c-piscine-libft"}},
		{ID: 2, CursusIDs: []int{21}, Project: api.ProjectRef{ID: 1314, Name: "Libft", Slug: "42cursus-libft"}},
		{ID: 3, CursusIDs: []int{21}, Project: api.ProjectRef{ID: 2687, Name: "push_swap", Slug: "42next-push_swap"}},
		{ID: 4, CursusIDs: []int{21}, Project: api.ProjectRef{ID: 1316, Name: "ft_printf", Slug: "42cursus-ft_printf"}},
	}

	tests := []struct {
		query  string
		wantID int
	}{
		{query: "libft", wantID: 1314},
		{query: "42cursus-libft", wantID: 1314},
		{query: "push_swap", wantID: 2687},
		{query: "push-swap", wantID: 2687},
		{query: "42next-push_swap", wantID: 2687},
		{query: "ft_printf", wantID: 1316},
		{query: "ft-printf", wantID: 1316},
	}

	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			got := matchProjectUser(list, tc.query, 21)
			if got == nil {
				t.Fatalf("expected match for %q, got nil", tc.query)
			}
			if got.Project.ID != tc.wantID {
				t.Errorf("matchProjectUser(%q) got ID %d, want %d", tc.query, got.Project.ID, tc.wantID)
			}
		})
	}
}

func TestSelectBestTeam(t *testing.T) {
	currentID := 20
	pu := &api.ProjectUser{CurrentTeamID: &currentID}
	teams := []api.Team{
		{ID: 10, RepoURL: "git@vogsphere.42.fr:vogsphere/old"},
		{ID: 20, RepoURL: "git@vogsphere.42.fr:vogsphere/current"},
		{ID: 30, RepoURL: ""},
	}

	got := selectBestTeam(teams, pu)
	if got == nil || got.ID != 20 {
		t.Fatalf("expected current team ID 20, got %+v", got)
	}

	gotNoPU := selectBestTeam(teams, nil)
	if gotNoPU == nil || gotNoPU.ID != 20 {
		t.Fatalf("expected latest team with non-empty repo_url (20), got %+v", gotNoPU)
	}
}

func TestValidateRepoURLAndCloneDir(t *testing.T) {
	validURLs := []string{
		"git@vogsphere.42kocaeli.com.tr:vogsphere/intra-uuid-123",
		"ssh://git@vogsphere.42.fr/repo",
		"https://git.42.fr/user/repo.git",
	}
	for _, u := range validURLs {
		if err := validateRepoURL(u); err != nil {
			t.Errorf("expected valid repo URL %q, got %v", u, err)
		}
	}

	invalidURLs := []string{
		"",
		"--upload-pack=evil",
		"-oProxyCommand=evil",
		"file:///etc/passwd",
	}
	for _, u := range invalidURLs {
		if err := validateRepoURL(u); err == nil {
			t.Errorf("expected error for invalid repo URL %q", u)
		}
	}

	if err := validateCloneDir("-evil"); err == nil {
		t.Error("expected error for directory starting with '-'")
	}
	if err := validateCloneDir("my-libft"); err != nil {
		t.Errorf("expected valid dir, got %v", err)
	}
}

func TestSelectProjectSession(t *testing.T) {
	campus50 := 50
	campus1 := 1
	cursus21 := 21
	cursus9 := 9

	sessions := []api.ProjectSession{
		{ID: 1, CampusID: &campus1, CursusID: &cursus9},
		{ID: 2, CampusID: nil, CursusID: &cursus21},
		{ID: 3, CampusID: &campus50, CursusID: &cursus21},
	}

	if got := selectProjectSession(sessions, 50, 21); got == nil || got.ID != 3 {
		t.Errorf("expected exact campus+cursus session 3, got %+v", got)
	}
	if got := selectProjectSession(sessions, 99, 21); got == nil || got.ID != 2 {
		t.Errorf("expected global cursus session 2, got %+v", got)
	}
}

func TestFilterUnstartedCursusProjectsSorting(t *testing.T) {
	all := []api.Project{
		{ID: 1, Name: "Exam Rank 02", Exam: true, Difficulty: 0},
		{ID: 2, Name: "Libft", Difficulty: 462},
		{ID: 3, Name: "Born2beroot", Difficulty: 577},
		{ID: 4, Name: "ZeroXP", Difficulty: 0},
		{ID: 5, Name: "get_next_line", Difficulty: 882},
		{ID: 6, Name: "AnotherZero", Difficulty: 0},
	}
	enrolled := []api.ProjectUser{
		{Project: api.ProjectRef{ID: 2, Name: "Libft"}},
	}

	got := filterUnstartedCursusProjects(all, enrolled)
	if len(got) != 4 {
		t.Fatalf("expected 4 unstarted non-exam projects, got %d", len(got))
	}
	wantOrder := []string{"Born2beroot", "get_next_line", "AnotherZero", "ZeroXP"}
	for i, want := range wantOrder {
		if got[i].Name != want {
			t.Errorf("index %d: got %q, want %q", i, got[i].Name, want)
		}
	}
}

func TestFilterSubscriptableProjects(t *testing.T) {
	campus50 := 50
	campus99 := 99
	cursus21 := 21
	all := []api.Project{
		{ID: 1, Name: "Exam Rank 02", Exam: true, Difficulty: 0},
		{ID: 2, Name: "Libft", Difficulty: 462, ProjectSessions: []api.ProjectSession{{CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true}}},
		{
			ID: 3, Name: "AlCu", Difficulty: 0,
			Parent:          &api.ProjectRef{ID: 999, Name: "Rushes"}, // unmet parent -> excluded
			ProjectSessions: []api.ProjectSession{{CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true}},
		},
		{
			ID: 4, Name: "OtherCampusOnly", Difficulty: 500,
			ProjectSessions: []api.ProjectSession{{CampusID: &campus99, CursusID: &cursus21, IsSubscriptable: true}},
		},
		{
			ID: 5, Name: "Unsubscriptable", Difficulty: 600,
			ProjectSessions: []api.ProjectSession{{CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: false}},
		},
		{
			ID: 6, Name: "get_next_line", Difficulty: 882,
			ProjectSessions: []api.ProjectSession{{CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true}},
		},
		{
			ID: 7, Name: "minishell", Difficulty: 2814,
			ProjectSessions: []api.ProjectSession{{CampusID: nil, CursusID: &cursus21, IsSubscriptable: true}},
		},
	}
	enrolled := []api.ProjectUser{
		{Project: api.ProjectRef{ID: 2, Name: "Libft"}},
	}

	got := filterSubscriptableProjects(all, enrolled, 50, 21, false)
	if len(got) != 2 {
		t.Fatalf("expected 2 subscriptable projects, got %d (%+v)", len(got), got)
	}
	if got[0].Name != "get_next_line" || got[1].Name != "minishell" {
		t.Errorf("unexpected filtered projects: %+v", got)
	}
}

func TestRenderProjectListAndInfoResponsive(t *testing.T) {
	mark := 100
	val := true
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	items := []api.ProjectUser{
		{Status: "in_progress", Occurrence: 0, Project: api.ProjectRef{Name: "push_swap", Slug: "42next-push_swap"}},
		{Status: "finished", Occurrence: 0, FinalMark: &mark, Validated: &val, MarkedAt: &now, Project: api.ProjectRef{Name: "Libft", Slug: "42cursus-libft"}},
	}

	proj := &api.Project{
		ID:         1316,
		Name:       "ft_printf",
		Slug:       "42cursus-ft_printf",
		Difficulty: 882,
		Parent:     &api.ProjectRef{Name: "Libft", Slug: "42cursus-libft"},
	}
	sess := &api.ProjectSession{
		Solo:         true,
		EstimateTime: "55 hours",
		Description:  "This project is pretty straightforward, you have to recode printf and learn variadic functions.",
		Objectives:   []string{"Unix logic"},
	}
	team := &api.Team{RepoURL: "git@vogsphere.42kocaeli.com.tr:vogsphere/intra-uuid-abc"}

	for _, w := range []int{46, 76} {
		t.Run(fmt.Sprintf("width_%d", w), func(t *testing.T) {
			listOut := renderProjectList(items, "all", false, w)
			for i, line := range strings.Split(listOut, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("project list width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}

			infoOut := renderProjectInfo(proj, sess, &items[0], team, w)
			for i, line := range strings.Split(infoOut, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("project info width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
		})
	}
}
