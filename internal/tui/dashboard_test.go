package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
)

type fakeProfileReader struct {
	user       *api.User
	coalitions []api.Coalition
	locStats   map[string]string
}

func (f *fakeProfileReader) GetMe(context.Context) (*api.User, error) { return f.user, nil }
func (f *fakeProfileReader) GetUserCoalitions(context.Context, int) ([]api.Coalition, error) {
	return f.coalitions, nil
}
func (f *fakeProfileReader) GetUserLocationStats(context.Context, int) (map[string]string, error) {
	return f.locStats, nil
}

type fakeEvalSlotReader struct {
	upcoming []api.ScaleTeam
	past     []api.ScaleTeam
	slots    []api.Slot
}

func (f *fakeEvalSlotReader) GetMyUpcomingEvaluations(context.Context) ([]api.ScaleTeam, error) {
	return f.upcoming, nil
}
func (f *fakeEvalSlotReader) GetMyPastEvaluations(context.Context, int) ([]api.ScaleTeam, error) {
	return f.past, nil
}
func (f *fakeEvalSlotReader) GetMySlots(context.Context) ([]api.Slot, error) {
	return f.slots, nil
}

type fakeEventManager struct {
	events       []api.Event
	regUsers     []api.EventUser
	regCalls     int
	unregCalls   int
	lastEventID  int
	lastUnregID  int
	lastCampusID int
}

func (f *fakeEventManager) GetCampusEvents(context.Context, int, bool) ([]api.Event, error) {
	return f.events, nil
}
func (f *fakeEventManager) GetUserEventsUsers(context.Context, int) ([]api.EventUser, error) {
	return f.regUsers, nil
}
func (f *fakeEventManager) RegisterEvent(_ context.Context, eventID, userID, campusID int) (*api.EventUser, error) {
	f.regCalls++
	f.lastEventID = eventID
	f.lastCampusID = campusID
	eu := api.EventUser{ID: 999, EventID: eventID, UserID: userID}
	f.regUsers = append(f.regUsers, eu)
	return &eu, nil
}
func (f *fakeEventManager) UnregisterEvent(_ context.Context, eventUserID, _ int, campusID int) error {
	f.unregCalls++
	f.lastUnregID = eventUserID
	f.lastCampusID = campusID
	return nil
}

type fakeClusterReader struct {
	locs          []api.Location
	knownHosts    []string
	invalidatedID int
}

func (f *fakeClusterReader) GetCampusActiveLocations(_ context.Context, _ int) ([]api.Location, error) {
	return f.locs, nil
}

func (f *fakeClusterReader) GetCampusKnownHosts(_ context.Context, _ int) ([]string, error) {
	return f.knownHosts, nil
}

func (f *fakeClusterReader) CachedCampusKnownHosts(int) ([]string, bool) { return nil, false }

func (f *fakeClusterReader) InvalidateCampusLocationsCache(campusID int) {
	f.invalidatedID = campusID
}

func sampleDashboardFixture() (DataSource, time.Time) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.Local)
	host := "c1r2s3"
	grade := "Cadet"
	mark100 := 100
	mark42 := 42
	valTrue := true
	valFalse := false
	markedAt := now.Add(-48 * time.Hour)
	max20 := 20
	max30 := 30

	user := &api.User{
		ID:              274129,
		Login:           "yuakdik",
		DisplayName:     "Yunus Emre Akdik",
		Location:        &host,
		Wallet:          62,
		CorrectionPoint: 5,
		Campus:          []api.Campus{{ID: 50, Name: "Kocaeli"}},
		CursusUsers: []api.CursusUser{
			{
				CursusID: 21,
				Grade:    &grade,
				Level:    2.35,
				Cursus:   api.Cursus{ID: 21, Name: "42cursus", Slug: "42cursus"},
				Skills: []api.Skill{
					{Name: "Algorithms & AI", Level: 2.10},
					{Name: "Rigor", Level: 1.75},
					{Name: "Unix", Level: 1.20},
				},
			},
		},
		ProjectsUsers: []api.ProjectUser{
			{Status: "in_progress", CursusIDs: []int{21}, Project: api.ProjectRef{ID: 2687, Name: "push_swap", Slug: "42next-push_swap"}},
			{Status: "finished", CursusIDs: []int{21}, FinalMark: &mark100, Validated: &valTrue, MarkedAt: &markedAt, Project: api.ProjectRef{ID: 1314, Name: "Libft", Slug: "42cursus-libft"}},
			{Status: "finished", CursusIDs: []int{21}, FinalMark: &mark42, Validated: &valFalse, MarkedAt: &markedAt, Project: api.ProjectRef{ID: 1327, Name: "get_next_line", Slug: "42cursus-get_next_line"}},
		},
	}

	locStats := map[string]string{
		now.Format("2006-01-02"):                    "09:15:00.000000", // >= 8h -> █
		now.AddDate(0, 0, -1).Format("2006-01-02"):  "06:00:00.000000", // 5..8h -> ▓
		now.AddDate(0, 0, -2).Format("2006-01-02"):  "03:10:00.000000", // 2..5h -> ▒
		now.AddDate(0, 0, -4).Format("2006-01-02"):  "01:00:00.000000", // <2h   -> ░
		now.AddDate(0, 0, -40).Format("2006-01-02"): "04:00:00.000000",
	}

	upcoming := []api.ScaleTeam{
		{
			ID:         501,
			BeginAt:    now.Add(2 * time.Hour),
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
	past := []api.ScaleTeam{
		{
			ID:         401,
			BeginAt:    now.Add(-72 * time.Hour),
			FinalMark:  &mark100,
			Flag:       &api.ScaleFlag{Name: "Ok", Positive: true},
			Corrector:  json.RawMessage(`{"login":"reviewer"}`),
			Correcteds: json.RawMessage(`[{"login":"yuakdik"}]`),
			Scale:      &api.ScaleSummary{Name: "Libft"},
		},
	}
	slotBase := now.Add(24 * time.Hour).Truncate(time.Hour)
	slots := []api.Slot{
		{ID: 1, BeginAt: slotBase, EndAt: slotBase.Add(15 * time.Minute), ScaleTeam: json.RawMessage(`null`)},
		{ID: 2, BeginAt: slotBase.Add(15 * time.Minute), EndAt: slotBase.Add(30 * time.Minute), ScaleTeam: json.RawMessage(`null`)},
		{ID: 3, BeginAt: slotBase.Add(time.Hour), EndAt: slotBase.Add(75 * time.Minute), ScaleTeam: json.RawMessage(`"invisible"`)},
	}
	events := []api.Event{
		{
			ID:             701,
			Name:           "Go CLI Workshop",
			Description:    "Build fast terminal dashboards in Go with Bubble Tea.",
			Location:       "Auditorium",
			Kind:           "workshop",
			MaxPeople:      &max30,
			NbrSubscribers: 12,
			BeginAt:        now.Add(48 * time.Hour),
			EndAt:          now.Add(50 * time.Hour),
			CursusIDs:      []int{21},
		},
		{
			ID:             702,
			Name:           "Full Hackathon",
			Location:       "Cluster 1",
			Kind:           "hackathon",
			MaxPeople:      &max20,
			NbrSubscribers: 20,
			BeginAt:        now.Add(72 * time.Hour),
			EndAt:          now.Add(96 * time.Hour),
		},
	}

	ds := DataSource{
		Profile: &fakeProfileReader{
			user:       user,
			coalitions: []api.Coalition{{Name: "Ignatus", Color: "#E05A2B"}},
			locStats:   locStats,
		},
		Cluster: &fakeClusterReader{
			locs: []api.Location{
				{ID: 1, Host: "k1m1s1", BeginAt: now.Add(-2 * time.Hour), User: api.LocationUser{ID: 274129, Login: "yuakdik", DisplayName: "Yunus Emre Akdik"}},
				{ID: 2, Host: "k1m1s3", BeginAt: now.Add(-time.Hour), User: api.LocationUser{ID: 2, Login: "peer1", DisplayName: "Peer One"}},
				{ID: 3, Host: "k2m2s2", BeginAt: now.Add(-30 * time.Minute), User: api.LocationUser{ID: 3, Login: "peer2", DisplayName: "Peer Two"}},
			},
		},
		EvalSlots: &fakeEvalSlotReader{
			upcoming: upcoming,
			past:     past,
			slots:    slots,
		},
		Events: &fakeEventManager{
			events: events,
		},
		Unregister: &fakeEventManager{
			events: events,
		},
	}
	return ds, now
}

func TestRenderLogtimeHeatmapAndMetrics(t *testing.T) {
	_, now := sampleDashboardFixture()
	stats := map[string]string{
		now.Format("2006-01-02"):                    "09:15:00.123456",
		now.AddDate(0, 0, -1).Format("2006-01-02"):  "06:00:00.000000",
		now.AddDate(0, 0, -2).Format("2006-01-02"):  "03:10:00.000000",
		now.AddDate(0, 0, -4).Format("2006-01-02"):  "01:00:00.000000",
		now.AddDate(0, 0, -40).Format("2006-01-02"): "04:00:00.000000",
	}

	if d, ok := ParseIntraDuration("03:10:45.999"); !ok || d != 3*time.Hour+10*time.Minute+45*time.Second {
		t.Fatalf("unexpected ParseIntraDuration result: d=%v ok=%v", d, ok)
	}
	if _, ok := ParseIntraDuration("invalid"); ok {
		t.Fatal("expected invalid duration to fail")
	}

	m := ComputeLogtimeMetrics(stats, now)
	if m.CurrentStreakDays != 3 {
		t.Errorf("expected streak 3 days, got %d", m.CurrentStreakDays)
	}
	if m.ActiveDays != 5 {
		t.Errorf("expected 5 active days, got %d", m.ActiveDays)
	}
	if m.Last7Days != 19*time.Hour+25*time.Minute {
		t.Errorf("unexpected Last7Days: %v", m.Last7Days)
	}
	if m.Last30Days != 19*time.Hour+25*time.Minute {
		t.Errorf("unexpected Last30Days: %v", m.Last30Days)
	}

	for _, w := range []int{46, 84} {
		t.Run(fmt.Sprintf("width_%d", w), func(t *testing.T) {
			lines := RenderLogtimeHeatmap(stats, now, w)
			if len(lines) < 9 {
				t.Fatalf("expected at least 9 heatmap lines, got %d", len(lines))
			}
			joined := strings.Join(lines, "\n")
			for _, glyph := range []string{"·", "░", "▒", "▓", "█"} {
				if !strings.Contains(joined, glyph) {
					t.Errorf("expected heatmap to contain glyph %q:\n%s", glyph, joined)
				}
			}
			for i, line := range lines {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("width=%d line %d exceeds width (%d > %d): %q", w, i+1, lw, w, line)
				}
			}
		})
	}
}

func TestDashboardInteractions(t *testing.T) {
	ds, now := sampleDashboardFixture()
	evMgr := ds.Events.(*fakeEventManager)
	m := NewDashboardModel(context.Background(), ds)
	m.now = func() time.Time { return now }

	var openedURLs []string
	m.openURL = func(u string) error {
		openedURLs = append(openedURLs, u)
		return nil
	}

	// WindowSize + initial profileLoadedMsg
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(DashboardModel)

	profMsg := m.Init()()
	next, _ = m.Update(profMsg)
	m = next.(DashboardModel)
	if !m.profileLoaded || m.me == nil || m.me.Login != "yuakdik" {
		t.Fatalf("expected profile loaded, got me=%+v", m.me)
	}

	// Press '2' -> Projects tab; cycle filter with 'f'; search with '/' + 'libft' + Esc
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})
	m = next.(DashboardModel)
	if m.activeTab != tabProjects {
		t.Fatalf("expected tabProjects, got %d", m.activeTab)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	m = next.(DashboardModel)
	if len(m.filteredProjects()) != 1 {
		t.Errorf("expected 1 active project after filter, got %d", len(m.filteredProjects()))
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	next, _ = next.(DashboardModel).Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}) // back to All
	m = next.(DashboardModel)
	if len(m.filteredProjects()) != 3 {
		t.Errorf("expected 3 total projects on All filter, got %d", len(m.filteredProjects()))
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = next.(DashboardModel)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("libft")})
	m = next.(DashboardModel)
	if len(m.filteredProjects()) != 1 || m.filteredProjects()[0].Project.Name != "Libft" {
		t.Errorf("unexpected search filtered projects: %+v", m.filteredProjects())
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}}) // 'o' in search mode appends 'o', wait -> test Esc clears search
	m = next.(DashboardModel)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(DashboardModel)
	if m.searching || m.searchQuery != "" {
		t.Errorf("expected Esc to clear search")
	}
	// Press 'o' in normal mode on push_swap (sorted first because active)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	m = next.(DashboardModel)
	if len(openedURLs) != 1 || !strings.Contains(openedURLs[0], "42next-push_swap") {
		t.Errorf("expected browser URL for push_swap, got %v", openedURLs)
	}

	// Tab to Evals & Slots ('3'), run lazy load cmd, toggle history 'h'
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})
	m = next.(DashboardModel)
	if cmd == nil {
		t.Fatalf("expected lazy load command when entering Evals & Slots tab")
	}
	next, _ = m.Update(cmd())
	m = next.(DashboardModel)
	if !m.evalsSlotsLoaded || len(m.slots) != 3 {
		t.Fatalf("expected evals/slots loaded, got loaded=%v slots=%d", m.evalsSlotsLoaded, len(m.slots))
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = next.(DashboardModel)
	if !m.evalHistory {
		t.Errorf("expected evalHistory=true after pressing 'h'")
	}

	// Switch to Events ('4'), run lazy load cmd, register via Enter
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(DashboardModel)
	if m.activeTab != tabEvents || cmd == nil {
		t.Fatalf("expected tabEvents and lazy load cmd, got tab=%d", m.activeTab)
	}
	next, _ = m.Update(cmd())
	m = next.(DashboardModel)
	if !m.eventsLoaded || len(m.events) != 2 {
		t.Fatalf("expected events loaded, got %d", len(m.events))
	}

	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(DashboardModel)
	if cmd == nil {
		t.Fatalf("expected register command on Enter")
	}
	next, reloadCmd := m.Update(cmd())
	m = next.(DashboardModel)
	if evMgr.regCalls != 1 || evMgr.lastEventID != 701 {
		t.Errorf("expected RegisterEvent(701), got calls=%d id=%d", evMgr.regCalls, evMgr.lastEventID)
	}
	if reloadCmd != nil {
		next, _ = m.Update(reloadCmd())
		m = next.(DashboardModel)
	}

	// Toggle help overlay '?' and quit 'q'
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = next.(DashboardModel)
	if !m.showHelp || !strings.Contains(m.View(), "KEYBOARD SHORTCUTS") {
		t.Errorf("expected help overlay after '?'")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	m = next.(DashboardModel)
	if !m.quitting || m.View() != "" {
		t.Errorf("expected quitting=true and empty View()")
	}
}

func TestDashboardResponsiveBounds(t *testing.T) {
	ds, now := sampleDashboardFixture()
	m := NewDashboardModel(context.Background(), ds)
	m.now = func() time.Time { return now }

	next, _ := m.Update(m.loadProfileCmd(false)())
	m = next.(DashboardModel)
	next, _ = m.Update(m.loadEvalsSlotsCmd(false)())
	m = next.(DashboardModel)
	next, _ = m.Update(m.loadEventsCmd(false)())
	m = next.(DashboardModel)
	next, _ = m.Update(m.loadClusterCmd(false, false)())
	m = next.(DashboardModel)

	sizes := [][2]int{{60, 20}, {88, 28}, {120, 36}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		next, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m = next.(DashboardModel)

		for tab := 0; tab < tabCount; tab++ {
			m.showHelp = false
			m.activeTab = tab
			view := m.View()
			lines := strings.Split(view, "\n")
			if len(lines) > h {
				t.Errorf("size=%dx%d tab=%d exceeded height (%d > %d)", w, h, tab, len(lines), h)
			}
			for i, line := range lines {
				if lw := lipgloss.Width(line); lw > w {
					t.Errorf("size=%dx%d tab=%d line %d exceeded width (%d > %d): %q", w, h, tab, i+1, lw, w, line)
				}
			}
		}

		m.showHelp = true
		helpView := m.View()
		helpLines := strings.Split(helpView, "\n")
		if len(helpLines) > h {
			t.Errorf("size=%dx%d help exceeded height (%d > %d)", w, h, len(helpLines), h)
		}
		for i, line := range helpLines {
			if lw := lipgloss.Width(line); lw > w {
				t.Errorf("size=%dx%d help line %d exceeded width (%d > %d): %q", w, h, i+1, lw, w, line)
			}
		}
	}
}

func TestDashboardClusterTab(t *testing.T) {
	ds, now := sampleDashboardFixture()
	cr := ds.Cluster.(*fakeClusterReader)
	m := NewDashboardModel(context.Background(), ds)
	m.now = func() time.Time { return now }

	var opened []string
	m.openURL = func(u string) error {
		opened = append(opened, u)
		return nil
	}

	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(DashboardModel)
	next, _ = m.Update(m.loadProfileCmd(false)())
	m = next.(DashboardModel)

	// Press '5' -> Cluster tab lazy-loads locations.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'5'}})
	m = next.(DashboardModel)
	if m.activeTab != tabCluster || cmd == nil {
		t.Fatalf("expected tabCluster and lazy load cmd, got tab=%d cmd=%v", m.activeTab, cmd)
	}
	next, _ = m.Update(cmd())
	m = next.(DashboardModel)
	if !m.clusterLoaded || len(m.clusterGrids) != 2 {
		t.Fatalf("expected 2 cluster grids loaded, got loaded=%v len=%d", m.clusterLoaded, len(m.clusterGrids))
	}

	// Should auto-focus own seat yuakdik at k1m1s1 -> (0, 0, 0).
	if m.clusterIdx != 0 || m.clusterRowCursor != 0 || m.clusterSeatCursor != 0 {
		t.Fatalf("expected focus on yuakdik (0,0,0), got (%d,%d,%d)", m.clusterIdx, m.clusterRowCursor, m.clusterSeatCursor)
	}

	// Move right twice to peer1 at k1m1s3, then open profile with 'o'.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	next, _ = next.(DashboardModel).Update(tea.KeyMsg{Type: tea.KeyRight})
	m = next.(DashboardModel)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	m = next.(DashboardModel)
	if len(opened) != 1 || opened[0] != "https://profile.intra.42.fr/users/peer1" {
		t.Fatalf("unexpected opened URLs: %v", opened)
	}

	// Switch sub-cluster with ']' -> k2, then jump back to me with 'm' -> k1.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{']'}})
	m = next.(DashboardModel)
	if m.clusterIdx != 1 {
		t.Fatalf("expected sub-cluster k2 (idx=1), got %d", m.clusterIdx)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = next.(DashboardModel)
	if m.clusterIdx != 0 {
		t.Fatalf("expected 'm' to jump back to yuakdik in k1 (idx=0), got %d", m.clusterIdx)
	}

	// Press 'z' cycles zoom density and 'r' refreshes with cache invalidation.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	m = next.(DashboardModel)
	if m.clusterDensity != tuiDensityNormal {
		t.Fatalf("expected 'z' to cycle auto -> normal, got %v", m.clusterDensity)
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = next.(DashboardModel)
	if cmd == nil {
		t.Fatal("expected refresh cmd on 'r'")
	}
	next, _ = m.Update(cmd())
	m = next.(DashboardModel)
	if cr.invalidatedID != 50 {
		t.Fatalf("expected campus 50 cache invalidation on refresh, got %d", cr.invalidatedID)
	}
}

func TestBuildTUIClusterGridsWithKnownHosts(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 22, 0, 0, 0, time.UTC)
	locs := []api.Location{
		{ID: 1, Host: "k2r2p3", BeginAt: t0, User: api.LocationUser{ID: 1, Login: "alice"}},
	}
	knownHosts := []string{"k2r0p1", "k2r4p6", "ariel"}

	grids := buildTUIClusterGridsWithHosts(locs, knownHosts)
	if len(grids) != 1 || grids[0].Name != "k2" {
		t.Fatalf("expected only [k2] without 'other', got %+v", grids)
	}
	k2 := grids[0]
	if k2.MaxRow != 5 || k2.MaxSeat != 6 || k2.ActiveCount != 1 {
		t.Fatalf("unexpected k2 dims: maxRow=%d maxSeat=%d active=%d", k2.MaxRow, k2.MaxSeat, k2.ActiveCount)
	}
	if k2.Seats[0][0].Row != 0 || k2.Seats[0][0].Location != nil {
		t.Errorf("expected empty row 0 at [0][0], got %+v", k2.Seats[0][0])
	}
	if k2.Seats[4][0].Row != 4 || k2.Seats[4][0].Location != nil {
		t.Errorf("expected empty row 4 at [4][0], got %+v", k2.Seats[4][0])
	}
}

func TestDashboardClusterDrawsBeforeHostsArrive(t *testing.T) {
	ds, now := sampleDashboardFixture()
	ds.Cluster.(*fakeClusterReader).knownHosts = []string{"k1m0s1", "k1m6s8", "k4m1s1"}
	m := NewDashboardModel(context.Background(), ds)
	m.now = func() time.Time { return now }
	next, _ := m.Update(m.loadProfileCmd(false)())
	m = next.(DashboardModel)

	next, hostsCmd := m.Update(m.loadClusterCmd(false, false)())
	m = next.(DashboardModel)
	if !m.clusterLoaded || len(m.clusterGrids) != 2 || hostsCmd == nil {
		t.Fatalf("map should be drawn first, then hosts requested: loaded=%v grids=%d", m.clusterLoaded, len(m.clusterGrids))
	}
	next, _ = m.Update(hostsCmd())
	m = next.(DashboardModel)
	if len(m.clusterGrids) != 3 || m.clusterGrids[0].MaxRow != 7 {
		t.Fatalf("expected empty desks from known hosts, got %+v", len(m.clusterGrids))
	}
	if loc := m.clusterGrids[m.clusterIdx].Seats[m.clusterRowCursor][m.clusterSeatCursor].Location; loc == nil || loc.User.Login != "yuakdik" {
		t.Errorf("cursor should stay on the user's desk, got %+v", loc)
	}
}

// drain runs a command and everything it triggers, in order, and returns the messages seen.
func drain(m *DashboardModel, cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var seen []tea.Msg
		for _, c := range batch {
			seen = append(seen, drain(m, c)...)
		}
		return seen
	}
	next, follow := m.Update(msg)
	*m = next.(DashboardModel)
	return append([]tea.Msg{msg}, drain(m, follow)...)
}

func TestDashboardShowsProfileBeforeSlowParts(t *testing.T) {
	ds, now := sampleDashboardFixture()
	m := NewDashboardModel(context.Background(), ds)
	m.now = func() time.Time { return now }

	next, cmd := m.Update(m.Init()())
	m = next.(DashboardModel)
	view := m.View()
	if !strings.Contains(view, "yuakdik") || strings.Contains(view, "No upcoming evaluations.") {
		t.Fatalf("expected the profile with pending parts marked as loading:\n%s", view)
	}

	seen := drain(&m, cmd)
	if m.locStats == nil || len(m.coalitions) == 0 || len(m.upcomingEvals) == 0 {
		t.Error("profile parts were not filled in")
	}
	if !m.evalsSlotsLoaded || !m.eventsLoaded || !m.clusterLoaded {
		t.Error("the other tabs should be loaded in the background")
	}
	counts := map[string]int{}
	for _, msg := range seen {
		counts[fmt.Sprintf("%T", msg)]++
	}
	for name, n := range counts {
		if n != 1 {
			t.Errorf("%s was loaded %d times", name, n)
		}
	}
	if m.activeTabLoading() || m.loadingEvents || m.loadingCluster || m.loadingEvalsSlots {
		t.Error("nothing should be loading any more")
	}
}

type failingEvents struct{ *fakeEventManager }

func (failingEvents) GetCampusEvents(context.Context, int, bool) ([]api.Event, error) {
	return nil, fmt.Errorf("events are down")
}

func TestDashboardPrefetchErrorsStayQuiet(t *testing.T) {
	ds, now := sampleDashboardFixture()
	ds.Events = failingEvents{ds.Events.(*fakeEventManager)}
	m := NewDashboardModel(context.Background(), ds)
	m.now = func() time.Time { return now }
	drain(&m, m.Init())
	if m.statusErr || m.statusMsg != "" {
		t.Fatalf("a background error reached the profile tab: %q", m.statusMsg)
	}
	if !m.clusterLoaded || !m.evalsSlotsLoaded {
		t.Error("one failing tab must not stop the others")
	}

	// Opening the tab retries and shows the error there.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}})
	m = next.(DashboardModel)
	if cmd == nil {
		t.Fatal("expected a retry when the tab is opened")
	}
	drain(&m, cmd)
	if !m.statusErr || !strings.Contains(m.statusMsg, "events are down") {
		t.Errorf("expected the error on the events tab, got %q", m.statusMsg)
	}
}

func TestDashboardActiveTabGoesBeforePrefetch(t *testing.T) {
	ds, now := sampleDashboardFixture()
	m := NewDashboardModel(context.Background(), ds)
	m.now = func() time.Time { return now }
	profile := m.Init()()

	// The user opens Events while the profile is still loading.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'4'}})
	m = next.(DashboardModel)
	next, _ = m.Update(profile)
	m = next.(DashboardModel)
	if !m.loadingEvents || m.loadingStats || m.loadingCluster {
		t.Fatal("only the open tab should load once the profile is known")
	}
	next, cmd := m.Update(m.loadEventsCmd(false)())
	m = next.(DashboardModel)
	if !m.loadingStats || m.loadingCluster {
		t.Error("the profile parts come next, before other tabs")
	}
	drain(&m, cmd)
	if m.locStats == nil || len(m.coalitions) == 0 || !m.clusterLoaded || !m.evalsSlotsLoaded {
		t.Error("everything else should load afterwards")
	}
}
