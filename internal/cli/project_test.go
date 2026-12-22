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
		{name: "rank 05 validated enters rank 06", quests: []api.QuestUser{
			{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core-rank-05"}},
		}, wantRing: 6},
		{name: "rank 06 validated without common-core enters outer circle", quests: []api.QuestUser{
			{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core-rank-06"}},
		}, wantRing: ringOuter},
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
		{name: "ft_resume ring 6", coords: []float64{3190, 2028}, want: 6},
		{name: "ft_transcendence ring 6", coords: []float64{3766, 3639}, want: 6},
		{name: "unity outer circle", coords: []float64{4039, 3000}, want: ringOuter},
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

func TestClassifyCampusProjectsDualTracks(t *testing.T) {
	campus50 := 50
	campus99 := 99
	cursus21 := 21

	all := []api.Project{
		{ID: 1, Name: "Exam Rank 02", Exam: true},
		// Global-only session (campus_id: nil) -> MUST be excluded under strict campus 50.
		{ID: 10, Name: "GlobalOnly", Slug: "global-only", Difficulty: 500, ProjectSessions: []api.ProjectSession{
			{ID: 100, CampusID: nil, CursusID: nil, IsSubscriptable: true},
		}},
		// Other campus only -> excluded.
		{ID: 11, Name: "ParisOnly", Slug: "paris-only", Difficulty: 500, ProjectSessions: []api.ProjectSession{
			{ID: 101, CampusID: &campus99, CursusID: &cursus21, IsSubscriptable: true},
		}},
		// Classic Born2beroot (Rank 01 in classic) + 42next-born2beroot (Rank 02 in 42next).
		{ID: 1994, Name: "Born2beroot", Slug: "born2beroot", Difficulty: 577, ProjectSessions: []api.ProjectSession{
			{ID: 102, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 103, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		}},
		{ID: 2686, Name: "Born2beroot", Slug: "42next-born2beroot", Difficulty: 577, ProjectSessions: []api.ProjectSession{
			{ID: 104, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 105, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		}},
		// Legacy classic-only Rank 03 project -> excluded in 42next, kept in classic!
		{ID: 1331, Name: "minishell", Slug: "42cursus-minishell", Difficulty: 2814, ProjectSessions: []api.ProjectSession{
			{ID: 106, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 107, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		}},
		// 42next-only Rank 03 project (both bare and 42cursus-* variant) -> 42next prefers bare slug; classic excludes!
		{ID: 2689, Name: "Call Me Maybe", Slug: "call-me-maybe", Difficulty: 1764, ProjectSessions: []api.ProjectSession{
			{ID: 108, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 109, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		}},
		{ID: 2745, Name: "Call Me Maybe", Slug: "42cursus-call-me-maybe", Difficulty: 1764, ProjectSessions: []api.ProjectSession{
			{ID: 110, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 111, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		}},
		// Enrolled via 42next-push_swap -> 42cursus-push_swap sibling must be excluded!
		{ID: 1471, Name: "push_swap", Slug: "42cursus-push_swap", Difficulty: 1855, ProjectSessions: []api.ProjectSession{
			{ID: 112, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 113, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		}},
	}
	enrolled := []api.ProjectUser{
		{Project: api.ProjectRef{ID: 2687, Name: "push_swap", Slug: "42next-push_swap"}},
	}
	coords := map[int][]float64{
		100: {3001, 3165},
		102: {3001, 3165}, // Classic Born2beroot Rank 01
		104: {0, 0},       // 42next-born2beroot has [0,0] in 42 API
		106: {3407, 3284}, // Classic minishell Rank 03
		108: {0, 0},
		110: {0, 0},
		112: {3000, 3330},
	}

	// 1. 42next track (student in Rank 01): Rank 01 should be EMPTY, Born2beroot is in Rank 02, minishell is excluded, call-me-maybe prefers bare slug in Rank 03.
	inRingNext, otherNext := classifyCampusProjects(all, enrolled, 50, 21, coords, 1, true, false)
	if len(inRingNext) != 0 {
		t.Fatalf("42next Rank 01 expected empty (all enrolled), got %+v", inRingNext)
	}
	if len(otherNext) != 2 {
		t.Fatalf("42next expected 2 other projects (Born2beroot R2, Call Me Maybe R3), got %d (%+v)", len(otherNext), otherNext)
	}
	if otherNext[0].Project.Slug != "42next-born2beroot" || otherNext[0].Ring != 2 {
		t.Errorf("expected 42next-born2beroot in Rank 02, got %+v", otherNext[0])
	}
	if otherNext[1].Project.Slug != "call-me-maybe" || otherNext[1].Ring != 3 {
		t.Errorf("expected call-me-maybe in Rank 03, got %+v", otherNext[1])
	}

	// 2. Classic 42cursus track (student in Rank 01): Born2beroot is in Rank 01, minishell in Rank 03, call-me-maybe excluded!
	inRingClassic, otherClassic := classifyCampusProjects(all, enrolled, 50, 21, coords, 1, false, false)
	if len(inRingClassic) != 1 || inRingClassic[0].Project.Slug != "born2beroot" {
		t.Fatalf("classic Rank 01 expected born2beroot, got %+v", inRingClassic)
	}
	if len(otherClassic) != 1 || otherClassic[0].Project.Slug != "42cursus-minishell" || otherClassic[0].Ring != 3 {
		t.Fatalf("classic other expected 42cursus-minishell in Rank 03, got %+v", otherClassic)
	}
}

func TestRenderProjectNextGroupedResponsive(t *testing.T) {
	res := &nextProjectsResult{
		CurrentRing: 6,
		CampusName:  "Kocaeli",
		CurrentRingProjects: []rankedProject{
			{Project: api.Project{Name: "Exam Rank 06", Slug: "exam-rank-06", Exam: true, Difficulty: 0}, Ring: 6},
			{Project: api.Project{Name: "Born2beroot", Slug: "born2beroot", Difficulty: 577}, Ring: 6},
		},
		OtherCampusProjects: []rankedProject{
			{Project: api.Project{Name: "Exam Rank 05", Slug: "exam-rank-05", Exam: true, Difficulty: 0}, Ring: 5},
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
			if !strings.Contains(out, "YOUR RING · RANK 06 (2)") || !strings.Contains(out, "OTHER KOCAELI PROJECTS (3)") {
				t.Errorf("missing expected grouped headers:\n%s", out)
			}
			if !strings.Contains(out, "EXAM") {
				t.Errorf("expected EXAM badge in rendered output:\n%s", out)
			}
		})
	}
}

func TestClassifyCampusProjectsRank6AndExams(t *testing.T) {
	campus50 := 50
	campus31 := 31
	campus66 := 66
	campus75 := 75
	cursus21 := 21

	exam6Classic := api.Project{
		ID: 1324, Name: "Exam Rank 06", Slug: "exam-rank-06", Exam: true,
		ProjectSessions: []api.ProjectSession{
			{ID: 3310, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 9133, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			{ID: 9134, CampusID: &campus31, CursusID: &cursus21, IsSubscriptable: true},
			{ID: 10821, CampusID: &campus66, CursusID: &cursus21, IsSubscriptable: false},
		},
	}
	exam6Next := api.Project{
		ID: 2712, Name: "Exam Rank 06", Slug: "42next-exam-rank-06", Exam: true,
		ProjectSessions: []api.ProjectSession{
			{ID: 15271, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 17307, CampusID: &campus31, CursusID: &cursus21, IsSubscriptable: true},
		},
	}
	transcendence := api.Project{
		ID: 1337, Name: "ft_transcendence", Slug: "ft_transcendence", Difficulty: 10000,
		ProjectSessions: []api.ProjectSession{
			{ID: 3323, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 3324, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		},
	}
	unity := api.Project{
		ID: 2288, Name: "Unity", Slug: "unity", Difficulty: 5000,
		ProjectSessions: []api.ProjectSession{
			{ID: 4000, CampusID: nil, CursusID: nil, IsSubscriptable: true},
			{ID: 4001, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
		},
	}

	all := []api.Project{exam6Classic, exam6Next, transcendence, unity}
	coords := map[int][]float64{
		3323: {3766, 3639}, // ft_transcendence -> dist 997.5 -> Rank 06
		4000: {4039, 3000}, // Unity -> dist 1039 -> Outer Circle
	}
	enrolledTrans := []api.ProjectUser{
		{Project: api.ProjectRef{ID: 1337, Name: "ft_transcendence", Slug: "ft_transcendence"}},
	}

	// 1. Classic Rank 6 student with ft_transcendence enrolled sees exam-rank-06 in Rank 06; Unity stays Outer Circle.
	inRing, other := classifyCampusProjects(all, enrolledTrans, campus50, cursus21, coords, 6, false, false)
	if len(inRing) != 1 || inRing[0].Project.Slug != "exam-rank-06" || inRing[0].Ring != 6 {
		t.Fatalf("classic Rank 06 expected [exam-rank-06], got %+v", inRing)
	}
	if len(other) != 1 || other[0].Project.Slug != "unity" || other[0].Ring != ringOuter {
		t.Fatalf("classic other expected [unity Outer], got %+v", other)
	}

	// 2. Campus without explicit exam-rank-06 session inherits global subscriptable session.
	inRingGlobal, _ := classifyCampusProjects([]api.Project{exam6Classic, exam6Next}, nil, campus75, cursus21, coords, 6, false, false)
	if len(inRingGlobal) != 1 || inRingGlobal[0].Project.Slug != "exam-rank-06" {
		t.Fatalf("campus 75 global fallback expected [exam-rank-06], got %+v", inRingGlobal)
	}

	// 3. Campus with explicit is_subscriptable: false override excludes exam-rank-06.
	inRingDisabled, _ := classifyCampusProjects([]api.Project{exam6Classic}, nil, campus66, cursus21, coords, 6, false, false)
	if len(inRingDisabled) != 0 {
		t.Fatalf("campus 66 explicit disable expected empty, got %+v", inRingDisabled)
	}

	// 4. 42next student on campus 50 prefers exam-rank-06 (explicit campus) over 42next-exam-rank-06 (global fallback).
	inRingNext50, _ := classifyCampusProjects([]api.Project{exam6Classic, exam6Next}, nil, campus50, cursus21, coords, 6, true, false)
	if len(inRingNext50) != 1 || inRingNext50[0].Project.Slug != "exam-rank-06" {
		t.Fatalf("42next campus 50 expected explicit exam-rank-06, got %+v", inRingNext50)
	}

	// 5. 42next student on campus 31 (both explicit) prefers 42next-exam-rank-06.
	inRingNext31, _ := classifyCampusProjects([]api.Project{exam6Classic, exam6Next}, nil, campus31, cursus21, coords, 6, true, false)
	if len(inRingNext31) != 1 || inRingNext31[0].Project.Slug != "42next-exam-rank-06" {
		t.Fatalf("42next campus 31 expected 42next-exam-rank-06, got %+v", inRingNext31)
	}

	// 6. Already-enrolled exam-rank-06 is excluded from next.
	enrolledExam := []api.ProjectUser{
		{Project: api.ProjectRef{ID: 1324, Name: "Exam Rank 06", Slug: "exam-rank-06"}},
	}
	inRingEnrolled, _ := classifyCampusProjects([]api.Project{exam6Classic, exam6Next}, enrolledExam, campus50, cursus21, coords, 6, false, false)
	if len(inRingEnrolled) != 0 {
		t.Fatalf("enrolled exam-rank-06 should be excluded, got %+v", inRingEnrolled)
	}
}

func TestMatchCampusProjectExamShorthands(t *testing.T) {
	campus50 := 50
	campus31 := 31
	cursus21 := 21

	projs := []api.Project{
		{
			ID: 2712, Name: "Exam Rank 06", Slug: "42next-exam-rank-06", Exam: true,
			ProjectSessions: []api.ProjectSession{
				{ID: 15271, CampusID: nil, CursusID: nil, IsSubscriptable: true},
				{ID: 17307, CampusID: &campus31, CursusID: &cursus21, IsSubscriptable: true},
			},
		},
		{
			ID: 1324, Name: "Exam Rank 06", Slug: "exam-rank-06", Exam: true,
			ProjectSessions: []api.ProjectSession{
				{ID: 3310, CampusID: nil, CursusID: nil, IsSubscriptable: true},
				{ID: 9133, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
				{ID: 9134, CampusID: &campus31, CursusID: &cursus21, IsSubscriptable: true},
			},
		},
	}

	for _, q := range []string{"exam 6", "exam6", "exam-06", "Exam Rank 06"} {
		t.Run("classic_c50_"+q, func(t *testing.T) {
			got := matchCampusProject(projs, q, campus50, cursus21, false)
			if got == nil || got.Slug != "exam-rank-06" {
				t.Fatalf("query %q on classic campus 50 got %+v, want exam-rank-06", q, got)
			}
		})
		t.Run("next_c50_"+q, func(t *testing.T) {
			got := matchCampusProject(projs, q, campus50, cursus21, true)
			if got == nil || got.Slug != "exam-rank-06" {
				t.Fatalf("query %q on 42next campus 50 got %+v, want exam-rank-06 (explicit campus)", q, got)
			}
		})
		t.Run("next_c31_"+q, func(t *testing.T) {
			got := matchCampusProject(projs, q, campus31, cursus21, true)
			if got == nil || got.Slug != "42next-exam-rank-06" {
				t.Fatalf("query %q on 42next campus 31 got %+v, want 42next-exam-rank-06", q, got)
			}
		})
	}
	t.Run("exact_slug_wins_over_track_tiebreak", func(t *testing.T) {
		if got := matchCampusProject(projs, "exam-rank-06", campus31, cursus21, true); got == nil || got.Slug != "exam-rank-06" {
			t.Fatalf("exact slug exam-rank-06 got %+v, want exam-rank-06", got)
		}
		if got := matchCampusProject(projs, "42next-exam-rank-06", campus50, cursus21, false); got == nil || got.Slug != "42next-exam-rank-06" {
			t.Fatalf("exact slug 42next-exam-rank-06 got %+v, want 42next-exam-rank-06", got)
		}
	})
}

func TestSelectRegisterPickerCandidates(t *testing.T) {
	ring1 := []rankedProject{{Project: api.Project{ID: 1, Name: "get_next_line"}, Ring: 1}}
	others := []rankedProject{{Project: api.Project{ID: 2, Name: "Born2beroot"}, Ring: 2}}

	// 1. Current ring has items -> only current ring returned.
	got1, title1 := selectRegisterPickerCandidates(&nextProjectsResult{
		CurrentRing:         1,
		CurrentRingProjects: ring1,
		OtherCampusProjects: others,
	}, false)
	if len(got1) != 1 || got1[0].Project.Name != "get_next_line" || !strings.Contains(title1, "RANK 01") {
		t.Errorf("unexpected current-ring selection: got=%+v title=%q", got1, title1)
	}

	// 2. Current ring empty -> stays empty (no fallback to locked other rings).
	got2, _ := selectRegisterPickerCandidates(&nextProjectsResult{
		CurrentRing:         1,
		CurrentRingProjects: nil,
		OtherCampusProjects: others,
	}, false)
	if len(got2) != 0 {
		t.Errorf("expected empty selection when current ring is empty and includeAll is false, got=%+v", got2)
	}

	// 3. includeAll == true -> returns combined list.
	got3, title3 := selectRegisterPickerCandidates(&nextProjectsResult{
		CurrentRing:         1,
		CurrentRingProjects: ring1,
		OtherCampusProjects: others,
	}, true)
	if len(got3) != 2 || !strings.Contains(title3, "all campus rings") {
		t.Errorf("unexpected includeAll selection: got=%+v title=%q", got3, title3)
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
