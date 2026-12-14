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

func TestUserCurrentRingAndCoordinates(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name       string
		quests     []api.QuestUser
		wantRing   int
		want42Next bool
	}{
		{name: "no validated ranks", quests: []api.QuestUser{{Quest: api.Quest{Slug: "common-core-rank-00"}}}, wantRing: 0},
		{name: "rank 00 validated + 42next", quests: []api.QuestUser{
			{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core-rank-00"}},
			{ValidatedAt: &now, Quest: api.Quest{Slug: "42next"}},
		}, wantRing: 1, want42Next: true},
		{name: "rank 02 validated", quests: []api.QuestUser{
			{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core-rank-00"}},
			{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core-rank-02"}},
		}, wantRing: 3},
		{name: "common core validated", quests: []api.QuestUser{
			{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core"}},
		}, wantRing: ringOuter},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotRing, gotNext := userCurrentRing(tc.quests)
			if gotRing != tc.wantRing || gotNext != tc.want42Next {
				t.Errorf("userCurrentRing() = (%d, %v), want (%d, %v)", gotRing, gotNext, tc.wantRing, tc.want42Next)
			}
		})
	}

	coordTests := []struct {
		name   string
		coords []float64
		want   int
	}{
		{name: "libft ring 0", coords: []float64{3001, 3000}, want: 0},
		{name: "gnl ring 1", coords: []float64{3001, 3165}, want: 1},
		{name: "minishell ring 3", coords: []float64{3407, 3284}, want: 3},
		{name: "cub3d ring 4", coords: []float64{2401, 2711}, want: 4},
		{name: "libasm outer", coords: []float64{3960, 2468}, want: ringOuter},
		{name: "zero coords unknown", coords: []float64{0, 0}, want: ringUnknown},
	}
	for _, tc := range coordTests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ringFromCoordinates(tc.coords); got != tc.want {
				t.Errorf("ringFromCoordinates(%v) = %d, want %d", tc.coords, got, tc.want)
			}
		})
	}
}

func TestClassifyCampusProjectsAndStrictCampusFilter(t *testing.T) {
	campus50 := 50
	campus99 := 99
	cursus21 := 21

	all := []api.Project{
		{ID: 1, Name: "Exam Rank 02", Exam: true},
		// Global-only session (campus_id: nil) -> MUST be excluded under strict campus 50!
		{ID: 10, Name: "GlobalOnly", Slug: "global-only", Difficulty: 500, ProjectSessions: []api.ProjectSession{
			{ID: 100, CampusID: nil, CursusID: nil, IsSubscriptable: true},
		}},
		// Other campus only -> excluded
		{ID: 11, Name: "ParisOnly", Slug: "paris-only", Difficulty: 500, ProjectSessions: []api.ProjectSession{
			{ID: 101, CampusID: &campus99, CursusID: &cursus21, IsSubscriptable: true},
		}},
		// Rank 01 Kocaeli project -> goes to CurrentRing
		{ID: 12, Name: "Born2beroot", Slug: "born2beroot", Difficulty: 577, ProjectSessions: []api.ProjectSession{
			{ID: 102, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 103, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		}},
		// Rank 03 Kocaeli project -> goes to OtherCampusProjects
		{ID: 13, Name: "minishell", Slug: "42cursus-minishell", Difficulty: 2814, ProjectSessions: []api.ProjectSession{
			{ID: 104, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 105, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		}},
		// Enrolled via 42next-push_swap -> 42cursus-push_swap sibling must be excluded!
		{ID: 1471, Name: "push_swap", Slug: "42cursus-push_swap", Difficulty: 1855, ProjectSessions: []api.ProjectSession{
			{ID: 106, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 107, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		}},
	}
	enrolled := []api.ProjectUser{
		{Project: api.ProjectRef{ID: 2687, Name: "push_swap", Slug: "42next-push_swap"}},
	}
	coords := map[int][]float64{
		100: {3001, 3165},
		102: {3001, 3165}, // Rank 01
		104: {3407, 3284}, // Rank 03
		106: {3000, 3330}, // Rank 02
	}

	inRing, other := classifyCampusProjects(all, enrolled, 50, 21, coords, 1, true, false)
	if len(inRing) != 1 || inRing[0].Project.Name != "Born2beroot" {
		t.Fatalf("expected only Born2beroot in Rank 01, got %+v", inRing)
	}
	if len(other) != 1 || other[0].Project.Name != "minishell" || other[0].Ring != 3 {
		t.Fatalf("expected only minishell (Ring 3) in other campus projects, got %+v", other)
	}
}

func TestRenderProjectNextGroupedResponsive(t *testing.T) {
	res := &nextProjectsResult{
		CurrentRing: 1,
		CampusName:  "Kocaeli",
		CurrentRingProjects: []rankedProject{
			{Project: api.Project{Name: "Born2beroot", Slug: "born2beroot", Difficulty: 577}, Ring: 1},
		},
		OtherCampusProjects: []rankedProject{
			{Project: api.Project{Name: "minishell", Slug: "42cursus-minishell", Difficulty: 2814}, Ring: 3},
			{Project: api.Project{Name: "libasm", Slug: "libasm", Difficulty: 966}, Ring: ringOuter},
		},
	}

	for _, w := range []int{46, 76} {
		t.Run(fmt.Sprintf("width_%d", w), func(t *testing.T) {
			out := renderProjectNextGrouped(res, false, w)
			for i, line := range strings.Split(out, "\n") {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
			if !strings.Contains(out, "YOUR RING · RANK 01 (1)") || !strings.Contains(out, "OTHER KOCAELI PROJECTS (2)") {
				t.Errorf("missing expected grouped headers:\n%s", out)
			}
		})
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
