package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
)

func TestBuildPeerCandidatesFilteringAndSorting(t *testing.T) {
	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	activeTrue := true
	activeFalse := false
	valTrue := true
	teamOpenID := 100
	teamLockedID := 101
	teamFullID := 102

	entries := []api.ProjectUserEntry{
		// Self: must be excluded.
		{ID: 1, Status: "searching_a_group", UpdatedAt: now, User: api.ProjectUserRef{ID: 1, Login: "emre", Active: &activeTrue}},
		// Inactive user: must be excluded.
		{ID: 2, Status: "searching_a_group", UpdatedAt: now, User: api.ProjectUserRef{ID: 2, Login: "inactive", Active: &activeFalse}},
		// Already validated: must be excluded.
		{ID: 3, Status: "searching_a_group", Validated: &valTrue, UpdatedAt: now, User: api.ProjectUserRef{ID: 3, Login: "done"}},
		// Locked team: must be excluded.
		{
			ID: 4, Status: "creating_group", CurrentTeamID: &teamLockedID, UpdatedAt: now,
			User:  api.ProjectUserRef{ID: 4, Login: "locked_user"},
			Teams: []api.Team{{ID: teamLockedID, Locked: true, Users: []api.TeamUser{{Login: "locked_user"}}}},
		},
		// Full team (2/2): must be excluded.
		{
			ID: 5, Status: "creating_group", CurrentTeamID: &teamFullID, UpdatedAt: now,
			User:  api.ProjectUserRef{ID: 5, Login: "full_user"},
			Teams: []api.Team{{ID: teamFullID, Locked: false, Users: []api.TeamUser{{Login: "full_user"}, {Login: "other"}}}},
		},
		// Offline searching (older).
		{ID: 6, Status: "searching_a_group", UpdatedAt: now.Add(-24 * time.Hour), User: api.ProjectUserRef{ID: 6, Login: "offline_old", DisplayName: "Offline Old"}},
		// Offline searching (newer).
		{ID: 7, Status: "searching_a_group", UpdatedAt: now.Add(-2 * time.Hour), User: api.ProjectUserRef{ID: 7, Login: "offline_new", DisplayName: "Offline New"}},
		// Online open team (1/2).
		{
			ID: 8, Status: "creating_group", CurrentTeamID: &teamOpenID, UpdatedAt: now.Add(-1 * time.Hour),
			User:  api.ProjectUserRef{ID: 8, Login: "online_team", DisplayName: "Online Team"},
			Teams: []api.Team{{ID: teamOpenID, Name: "mini-team", Locked: false, Users: []api.TeamUser{{Login: "online_team"}}}},
		},
		// Online searching (solo).
		{ID: 9, Status: "searching_a_group", UpdatedAt: now.Add(-3 * time.Hour), User: api.ProjectUserRef{ID: 9, Login: "online_solo", DisplayName: "Online Solo"}},
	}

	activeHosts := map[string]string{
		"online_solo": "k1m1s2",
		"online_team": "k2m3s4",
	}

	got := buildPeerCandidates(entries, activeHosts, "emre", 2, false, false)
	wantOrder := []string{"online_solo", "online_team", "offline_new", "offline_old"}
	if len(got) != len(wantOrder) {
		t.Fatalf("got %d candidates (%+v), want %d", len(got), got, len(wantOrder))
	}
	for i, want := range wantOrder {
		if got[i].Login != want {
			t.Errorf("candidates[%d].Login = %q, want %q", i, got[i].Login, want)
		}
	}
	if got[0].Host != "k1m1s2" || got[1].TeamMembers != 1 || got[1].MaxPeople != 2 {
		t.Errorf("unexpected candidate metadata: %+v %+v", got[0], got[1])
	}

	// --online filter keeps only seated candidates.
	onlineOnly := buildPeerCandidates(entries, activeHosts, "emre", 2, false, true)
	if len(onlineOnly) != 2 {
		t.Fatalf("expected 2 online candidates, got %d", len(onlineOnly))
	}

	// --solo-only filter excludes creating_group teams.
	soloOnly := buildPeerCandidates(entries, activeHosts, "emre", 2, true, false)
	if len(soloOnly) != 3 {
		t.Fatalf("expected 3 solo-only candidates, got %d", len(soloOnly))
	}
	for _, c := range soloOnly {
		if c.Status != "searching_a_group" {
			t.Errorf("expected searching_a_group only, got %q", c.Status)
		}
	}
}

func TestMatchUserProjectAndTeamLimits(t *testing.T) {
	projects := []api.ProjectUser{
		{Project: api.ProjectRef{ID: 1314, Name: "Libft", Slug: "42cursus-libft"}, Status: "finished"},
		{Project: api.ProjectRef{ID: 1331, Name: "minishell", Slug: "42cursus-minishell"}, Status: "searching_a_group"},
	}

	if got := matchUserProject(projects, "minishell"); got == nil || got.Project.ID != 1331 {
		t.Fatalf("expected minishell match, got %+v", got)
	}
	if got := matchUserProject(projects, "1331"); got == nil || got.Project.ID != 1331 {
		t.Fatalf("expected numeric ID match, got %+v", got)
	}
	if got := matchUserProject(projects, "nonexistent"); got != nil {
		t.Fatalf("expected nil for unknown project, got %+v", got)
	}

	campus50 := 50
	cursus21 := 21
	max2 := 2
	max3 := 3
	proj := &api.Project{
		ProjectSessions: []api.ProjectSession{
			{Solo: false, MaxPeople: &max3},
			{CampusID: &campus50, CursusID: &cursus21, Solo: false, MaxPeople: &max2},
		},
	}
	solo, maxP := projectTeamLimits(proj, 50, 21)
	if solo || maxP != 2 {
		t.Errorf("projectTeamLimits = (%v, %d), want (false, 2)", solo, maxP)
	}
}

func TestRenderPeerList(t *testing.T) {
	prev := i18n.Current()
	defer i18n.Set(prev)
	i18n.Set("tr")

	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	cands := []peerCandidate{
		{Login: "ahmet", DisplayName: "Ahmet Yilmaz", Status: "searching_a_group", Host: "k1m2s3", UpdatedAt: now.Add(-2 * time.Hour)},
		{Login: "zeynep", DisplayName: "Zeynep Kaya", Status: "creating_group", TeamMembers: 1, MaxPeople: 2, UpdatedAt: now.Add(-24 * time.Hour)},
	}

	out := renderPeerList(cands, "minishell", "Kocaeli", 2, false, false, false, 80, now)
	for _, want := range []string{"PEER FINDER", "minishell", "Kocaeli", "k1m2s3", "@ahmet", "@zeynep", "takım arıyor", "açık takım (1/2)"} {
		if !strings.Contains(out, want) {
			t.Errorf("renderPeerList missing %q\noutput:\n%s", want, out)
		}
	}

	empty := renderPeerList(nil, "minishell", "Kocaeli", 2, true, false, false, 80, now)
	if !strings.Contains(empty, "solo") {
		t.Errorf("expected solo warning in output:\n%s", empty)
	}

	if !isSoloProject(true, 0) || !isSoloProject(false, 1) || isSoloProject(false, 2) {
		t.Error("unexpected isSoloProject results")
	}
}

type fakePeerDetailFetcher struct {
	calls int
	user  *api.User
}

func (f *fakePeerDetailFetcher) GetUser(_ context.Context, _ string) (*api.User, error) {
	f.calls++
	return f.user, nil
}

func (f *fakePeerDetailFetcher) GetUserCoalitions(_ context.Context, _ int) ([]api.Coalition, error) {
	return []api.Coalition{{ID: 1, Name: "Ignatus", Color: "#00BABC"}}, nil
}

func (f *fakePeerDetailFetcher) CachedUserCoalitions(int) []api.Coalition { return nil }

func (f *fakePeerDetailFetcher) GetUserLocationStats(_ context.Context, _ int) (map[string]string, error) {
	return map[string]string{"2026-12-16": "04:00:00"}, nil
}

func TestPeersTUIModelNavigationProfileAndBrowser(t *testing.T) {
	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	cands := []peerCandidate{
		{Login: "ahmet", DisplayName: "Ahmet Yilmaz", Status: "searching_a_group", Host: "k1m2s3", UpdatedAt: now.Add(-time.Hour)},
		{Login: "zeynep", DisplayName: "Zeynep Kaya", Status: "creating_group", TeamMembers: 1, MaxPeople: 2, UpdatedAt: now.Add(-2 * time.Hour)},
	}
	fetcher := &fakePeerDetailFetcher{
		user: &api.User{ID: 2, Login: "zeynep", DisplayName: "Zeynep Kaya", Wallet: 120},
	}

	m := newPeersTUIModel(context.Background(), fetcher, "minishell", "Kocaeli", 2, cands, 90, 24, now)
	var opened []string
	m.openURL = func(u string) error {
		opened = append(opened, u)
		return nil
	}

	// Move down to zeynep, press Enter to load profile card.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(peersTUIModel)
	if m.cursor != 1 {
		t.Fatalf("expected cursor=1, got %d", m.cursor)
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(peersTUIModel)
	if !m.detailOpen || !m.detailLoading || cmd == nil {
		t.Fatalf("expected detail loading state, got open=%v loading=%v cmd=%v", m.detailOpen, m.detailLoading, cmd)
	}
	next, _ = m.Update(cmd())
	m = next.(peersTUIModel)
	if m.detailLoading || m.detailData == nil || !strings.Contains(m.View(), "Zeynep Kaya") {
		t.Fatalf("expected loaded profile card for zeynep, got loading=%v", m.detailLoading)
	}

	// Press 'o' inside detail view opens zeynep's Intra profile.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o")})
	m = next.(peersTUIModel)
	if len(opened) != 1 || opened[0] != "https://profile.intra.42.fr/users/zeynep" {
		t.Fatalf("unexpected opened URLs: %v", opened)
	}

	// Esc returns to list; re-opening uses in-memory cache (no extra API call).
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(peersTUIModel)
	if m.detailOpen {
		t.Fatal("expected Esc to close detail view")
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(peersTUIModel)
	if cmd != nil || fetcher.calls != 1 {
		t.Fatalf("expected cached profile hit, calls=%d cmd=%v", fetcher.calls, cmd)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(peersTUIModel)

	// Press 'f' cycles filter to Online only -> 1 candidate (ahmet).
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	m = next.(peersTUIModel)
	if len(m.filtered()) != 1 || m.filtered()[0].Login != "ahmet" {
		t.Fatalf("expected only online candidate ahmet, got %+v", m.filtered())
	}
}
