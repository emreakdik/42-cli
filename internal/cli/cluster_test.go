package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/emreakdik/42-cli/internal/api"
)

func TestParseHost(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		cluster    string
		rowPrefix  string
		row        int
		seatPrefix string
		seat       int
		structured bool
	}{
		{
			name: "standard c-r-s", raw: "c1r2s3",
			cluster: "c1", rowPrefix: "r", row: 2, seatPrefix: "s", seat: 3, structured: true,
		},
		{
			name: "kocaeli/istanbul k-m-s", raw: "k2m10s4",
			cluster: "k2", rowPrefix: "m", row: 10, seatPrefix: "s", seat: 4, structured: true,
		},
		{
			name: "e-r-p format", raw: "e1r4p12",
			cluster: "e1", rowPrefix: "r", row: 4, seatPrefix: "p", seat: 12, structured: true,
		},
		{
			name: "paris prefixed host", raw: "paul-f4Ar1s2",
			cluster: "paul-f4A", rowPrefix: "r", row: 1, seatPrefix: "s", seat: 2, structured: true,
		},
		{
			name: "fqdn stripped", raw: "k1m2s3.42istanbul.com.tr",
			cluster: "k1", rowPrefix: "m", row: 2, seatPrefix: "s", seat: 3, structured: true,
		},
		{
			name: "two-part host without row", raw: "c3s8",
			cluster: "c3", rowPrefix: "", row: 1, seatPrefix: "s", seat: 8, structured: true,
		},
		{
			name: "mulhouse underscore rowless host k0_p4", raw: "k0_p4",
			cluster: "k0", rowPrefix: "", row: 0, seatPrefix: "p", seat: 4, structured: true,
		},
		{
			name: "mulhouse row-zero host k1r0p1", raw: "k1r0p1",
			cluster: "k1", rowPrefix: "r", row: 0, seatPrefix: "p", seat: 1, structured: true,
		},
		{
			name: "mulhouse k0 standard host", raw: "k0r1p10",
			cluster: "k0", rowPrefix: "r", row: 1, seatPrefix: "p", seat: 10, structured: true,
		},
		{
			name: "unstructured hostname", raw: "ariel",
			cluster: fallbackClusterName, structured: false,
		},
		{
			name: "empty hostname", raw: "   ",
			cluster: fallbackClusterName, structured: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseHost(tc.raw)
			if got.Structured != tc.structured {
				t.Fatalf("parseHost(%q).Structured = %v, want %v", tc.raw, got.Structured, tc.structured)
			}
			if got.Cluster != tc.cluster {
				t.Errorf("Cluster = %q, want %q", got.Cluster, tc.cluster)
			}
			if tc.structured {
				if got.RowPrefix != tc.rowPrefix || got.Row != tc.row || got.SeatPrefix != tc.seatPrefix || got.Seat != tc.seat {
					t.Errorf("got (%q,%d,%q,%d), want (%q,%d,%q,%d)",
						got.RowPrefix, got.Row, got.SeatPrefix, got.Seat,
						tc.rowPrefix, tc.row, tc.seatPrefix, tc.seat,
					)
				}
			}
		})
	}
}

func TestBuildClusterGrids(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	locs := []api.Location{
		{ID: 1, Host: "k10m1s1", BeginAt: t0, User: api.LocationUser{ID: 1, Login: "ten"}},
		{ID: 2, Host: "k2m2s3", BeginAt: t0, User: api.LocationUser{ID: 2, Login: "alice"}},
		{ID: 3, Host: "k1m1s1", BeginAt: t0, User: api.LocationUser{ID: 3, Login: "olduser"}},
		{ID: 4, Host: "k1m1s1", BeginAt: t0.Add(time.Hour), User: api.LocationUser{ID: 4, Login: "emre"}},
		{ID: 5, Host: "k1m2s2", BeginAt: t0, User: api.LocationUser{ID: 5, Login: "bob"}},
		{ID: 6, Host: "ariel", BeginAt: t0, User: api.LocationUser{ID: 6, Login: "guest"}},
	}

	grids := buildClusterGrids(locs)
	if len(grids) != 4 {
		t.Fatalf("expected 4 cluster grids (k1, k2, k10, other), got %d", len(grids))
	}

	wantOrder := []string{"k1", "k2", "k10", fallbackClusterName}
	for i, want := range wantOrder {
		if grids[i].Name != want {
			t.Errorf("grids[%d].Name = %q, want %q", i, grids[i].Name, want)
		}
	}

	k1 := grids[0]
	if k1.MaxRow != 2 || k1.MaxSeat != 2 || k1.ActiveCount != 2 {
		t.Fatalf("unexpected k1 dims: maxRow=%d maxSeat=%d active=%d", k1.MaxRow, k1.MaxSeat, k1.ActiveCount)
	}
	if k1.Seats[0][0].Location == nil || k1.Seats[0][0].Location.User.Login != "emre" {
		t.Errorf("expected latest session 'emre' at k1m1s1, got %+v", k1.Seats[0][0].Location)
	}
	if k1.Seats[0][1].Host != "k1m1s2" || k1.Seats[0][1].Location != nil {
		t.Errorf("unexpected empty seat at [0][1]: %+v", k1.Seats[0][1])
	}

	ci, ri, si, found := findUserInGrids(grids, "ALICE")
	if !found || ci != 1 || ri != 1 || si != 2 {
		t.Errorf("findUserInGrids(ALICE) = (%d,%d,%d,%v), want (1,1,2,true)", ci, ri, si, found)
	}
}

func TestBuildClusterGridsMulhouseK0AndRowZero(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 22, 0, 0, 0, time.UTC)
	locs := []api.Location{
		{ID: 1, Host: "k0_p4", BeginAt: t0, User: api.LocationUser{ID: 1, Login: "u_k0p4"}},
		{ID: 2, Host: "k0r1p4", BeginAt: t0, User: api.LocationUser{ID: 2, Login: "u_k0r1p4"}},
		{ID: 3, Host: "k1r0p1", BeginAt: t0, User: api.LocationUser{ID: 3, Login: "u_k1r0p1"}},
		{ID: 4, Host: "k1r2p3", BeginAt: t0, User: api.LocationUser{ID: 4, Login: "u_k1r2p3"}},
	}

	grids := buildClusterGrids(locs)
	if len(grids) != 2 || grids[0].Name != "k0" || grids[1].Name != "k1" {
		t.Fatalf("expected [k0, k1] with no 'other' fallback, got %+v", grids)
	}

	k0 := grids[0]
	if k0.MinRow != 0 || k0.MaxRow != 2 || k0.ActiveCount != 2 {
		t.Fatalf("unexpected k0 dims: minRow=%d maxRow=%d active=%d", k0.MinRow, k0.MaxRow, k0.ActiveCount)
	}
	// k0_p4 on row 0 and k0r1p4 on row 1 must not collide.
	if k0.Seats[0][3].Location == nil || k0.Seats[0][3].Location.User.Login != "u_k0p4" {
		t.Errorf("expected u_k0p4 at row0 seat4, got %+v", k0.Seats[0][3])
	}
	if k0.Seats[1][3].Location == nil || k0.Seats[1][3].Location.User.Login != "u_k0r1p4" {
		t.Errorf("expected u_k0r1p4 at row1 seat4, got %+v", k0.Seats[1][3])
	}
	if k0.Seats[0][0].Host != "k0_p1" {
		t.Errorf("expected synthesized row0 host k0_p1, got %q", k0.Seats[0][0].Host)
	}

	k1 := grids[1]
	if k1.MinRow != 0 || k1.MaxRow != 3 || k1.ActiveCount != 2 {
		t.Fatalf("unexpected k1 dims: minRow=%d maxRow=%d active=%d", k1.MinRow, k1.MaxRow, k1.ActiveCount)
	}
	if k1.Seats[0][0].Location == nil || k1.Seats[0][0].Location.User.Login != "u_k1r0p1" {
		t.Errorf("expected u_k1r0p1 at row0 seat1, got %+v", k1.Seats[0][0])
	}
}

func TestBuildClusterGridsWithKnownHostsMulhouseK2(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 22, 0, 0, 0, time.UTC)
	active := []api.Location{
		{ID: 1, Host: "k2r1p2", BeginAt: t0, User: api.LocationUser{ID: 1, Login: "alice"}},
		{ID: 2, Host: "k2r3p4", BeginAt: t0, User: api.LocationUser{ID: 2, Login: "bob"}},
	}
	knownHosts := []string{
		"k2r0p1", "k2r0p6", "k2r4p1", "k2r4p6",
		"k0_p4", "k0r1p3",
		"k3r1p2",
		"ariel", // offline unstructured host must NOT create "other"
	}

	grids := buildClusterGridsWithHosts(active, knownHosts)
	if len(grids) != 3 || grids[0].Name != "k0" || grids[1].Name != "k2" || grids[2].Name != "k3" {
		t.Fatalf("expected [k0, k2, k3] without 'other', got %+v", grids)
	}

	k0 := grids[0]
	if k0.MinRow != 0 || k0.MaxRow != 2 || k0.ActiveCount != 0 {
		t.Fatalf("unexpected k0 dims: minRow=%d maxRow=%d active=%d", k0.MinRow, k0.MaxRow, k0.ActiveCount)
	}
	if k0.Seats[0][0].Host != "k0_p1" || k0.Seats[1][0].Host != "k0r1p1" {
		t.Errorf("unexpected k0 synthesized hosts: row0=%q row1=%q", k0.Seats[0][0].Host, k0.Seats[1][0].Host)
	}

	k2 := grids[1]
	if k2.MinRow != 0 || k2.MaxRow != 5 || k2.MaxSeat != 6 || k2.ActiveCount != 2 {
		t.Fatalf("unexpected k2 dims: minRow=%d maxRow=%d maxSeat=%d active=%d", k2.MinRow, k2.MaxRow, k2.MaxSeat, k2.ActiveCount)
	}
	if k2.Seats[0][0].Host != "k2r0p1" || k2.Seats[0][0].Location != nil {
		t.Errorf("expected empty seat k2r0p1 at [0][0], got %+v", k2.Seats[0][0])
	}
	if k2.Seats[4][5].Host != "k2r4p6" || k2.Seats[4][5].Location != nil {
		t.Errorf("expected empty seat k2r4p6 at [4][5], got %+v", k2.Seats[4][5])
	}
	if k2.Seats[1][1].Location == nil || k2.Seats[1][1].Location.User.Login != "alice" {
		t.Errorf("expected alice at k2r1p2 ([1][1]), got %+v", k2.Seats[1][1])
	}

	k3 := grids[2]
	if k3.ActiveCount != 0 {
		t.Errorf("expected k3 ActiveCount=0, got %d", k3.ActiveCount)
	}
}

func TestRenderStaticClusters(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	now := t0.Add(2*time.Hour + 15*time.Minute)
	grids := buildClusterGrids([]api.Location{
		{ID: 1, Host: "k1m1s1", BeginAt: t0, User: api.LocationUser{ID: 1, Login: "emre", DisplayName: "Emre Akdik"}},
		{ID: 2, Host: "k1m1s3", BeginAt: t0, User: api.LocationUser{ID: 2, Login: "ahmet", DisplayName: "Ahmet Yilmaz"}},
		{ID: 3, Host: "k2m1s1", BeginAt: t0, User: api.LocationUser{ID: 3, Login: "zeynep", DisplayName: "Zeynep Kaya"}},
	})

	out := renderStaticClusters(grids, "Istanbul", "emre", "ahmet", "", 100, now)
	for _, want := range []string{"ISTANBUL CLUSTERS", "k1m1s1", "k1m1s2", "k1m1s3", "emre", "Emre Akdik", "2h15", "ahmet", "zeynep", "★", "◆"} {
		if !strings.Contains(out, want) {
			t.Errorf("static render missing %q\noutput:\n%s", want, out)
		}
	}

	filtered := renderStaticClusters(grids, "Istanbul", "emre", "", "k1", 100, now)
	if strings.Contains(filtered, "zeynep") {
		t.Errorf("expected cluster filter k1 to exclude k2 user zeynep")
	}

	empty := renderStaticClusters(nil, "Istanbul", "emre", "", "", 100, now)
	if !strings.Contains(empty, "No active students") {
		t.Errorf("expected empty message, got: %s", empty)
	}
}

func TestComputeGridLayoutAutoFit(t *testing.T) {
	tests := []struct {
		name        string
		termWidth   int
		availHeight int
		maxRow      int
		maxSeat     int
		mode        seatDensity
		wantDensity seatDensity
	}{
		{
			name: "small cluster fits normal", termWidth: 100, availHeight: 25,
			maxRow: 4, maxSeat: 4, mode: densityAuto, wantDensity: densityNormal,
		},
		{
			name: "wider cluster steps down to compact", termWidth: 100, availHeight: 24,
			maxRow: 5, maxSeat: 8, mode: densityAuto, wantDensity: densityCompact,
		},
		{
			name: "taller cluster steps down to mini", termWidth: 100, availHeight: 24,
			maxRow: 10, maxSeat: 8, mode: densityAuto, wantDensity: densityMini,
		},
		{
			name: "dense cluster steps down to micro", termWidth: 100, availHeight: 20,
			maxRow: 15, maxSeat: 12, mode: densityAuto, wantDensity: densityMicro,
		},
		{
			name: "oversized cluster falls back to scrollable mini", termWidth: 80, availHeight: 16,
			maxRow: 25, maxSeat: 20, mode: densityAuto, wantDensity: densityMini,
		},
		{
			name: "explicit normal override", termWidth: 80, availHeight: 16,
			maxRow: 15, maxSeat: 12, mode: densityNormal, wantDensity: densityNormal,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := computeGridLayout(tc.termWidth, tc.availHeight, tc.maxRow, tc.maxSeat, tc.mode)
			if got.Density != tc.wantDensity {
				t.Errorf("computeGridLayout(%dx%d, grid %dx%d, mode=%s) = %s, want %s",
					tc.termWidth, tc.availHeight, tc.maxRow, tc.maxSeat, tc.mode.Label(), got.Density.Label(), tc.wantDensity.Label())
			}
		})
	}
}

type fakeClusterFetcher struct {
	locs          []api.Location
	invalidatedID int
	userCalls     int
	user          *api.User
	coalitions    []api.Coalition
	locStats      map[string]string
}

func (f *fakeClusterFetcher) GetCampusActiveLocations(_ context.Context, _ int) ([]api.Location, error) {
	return f.locs, nil
}

func (f *fakeClusterFetcher) GetCampusKnownHosts(_ context.Context, _ int) ([]string, error) {
	return nil, nil
}

func (f *fakeClusterFetcher) InvalidateCampusLocationsCache(campusID int) {
	f.invalidatedID = campusID
}

func (f *fakeClusterFetcher) GetUser(_ context.Context, _ string) (*api.User, error) {
	f.userCalls++
	return f.user, nil
}

func (f *fakeClusterFetcher) GetUserCoalitions(_ context.Context, _ int) ([]api.Coalition, error) {
	return f.coalitions, nil
}

func (f *fakeClusterFetcher) CachedUserCoalitions(int) []api.Coalition { return nil }

func (f *fakeClusterFetcher) GetUserLocationStats(_ context.Context, _ int) (map[string]string, error) {
	return f.locStats, nil
}

func TestClusterTUIModelNavigationDetailAndRefresh(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	initialLocs := []api.Location{
		{ID: 1, Host: "k1m1s1", BeginAt: t0, User: api.LocationUser{ID: 1, Login: "emre", DisplayName: "Emre Akdik"}},
		{ID: 2, Host: "k1m1s3", BeginAt: t0, User: api.LocationUser{ID: 2, Login: "ahmet", DisplayName: "Ahmet Yilmaz"}},
		{ID: 3, Host: "k2m1s1", BeginAt: t0, User: api.LocationUser{ID: 3, Login: "zeynep", DisplayName: "Zeynep Kaya"}},
	}
	fetcher := &fakeClusterFetcher{
		locs: []api.Location{
			{ID: 1, Host: "k1m1s1", BeginAt: t0, User: api.LocationUser{ID: 1, Login: "emre"}},
			{ID: 4, Host: "k1m2s2", BeginAt: t0, User: api.LocationUser{ID: 4, Login: "mehmet"}},
		},
		user: &api.User{
			ID:          2,
			Login:       "ahmet",
			DisplayName: "Ahmet Yilmaz",
			Wallet:      150,
		},
		coalitions: []api.Coalition{{ID: 1, Name: "The Order", Color: "#00BABC"}},
		locStats:   map[string]string{"2026-12-16": "03:30:00"},
	}

	m := newClusterTUIModel(
		context.Background(),
		fetcher,
		50,
		"Istanbul",
		"emre",
		"ahmet",
		"",
		buildClusterGrids(initialLocs),
		100,
		24,
		t0,
	)
	var openedURLs []string
	m.openURL = func(u string) error {
		openedURLs = append(openedURLs, u)
		return nil
	}

	// Should auto-focus findLogin ("ahmet") at k1m1s3 -> (cluster=0, row=0, seat=2).
	if m.clusterIdx != 0 || m.rowCursor != 0 || m.seatCursor != 2 {
		t.Fatalf("expected initial focus on ahmet (0,0,2), got (%d,%d,%d)", m.clusterIdx, m.rowCursor, m.seatCursor)
	}

	// Press 'o' opens ahmet's Intra profile in browser.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o")})
	m = next.(clusterTUIModel)
	if len(openedURLs) != 1 || openedURLs[0] != "https://profile.intra.42.fr/users/ahmet" {
		t.Fatalf("unexpected opened URLs: %v", openedURLs)
	}

	// Enter opens detail card for ahmet.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(clusterTUIModel)
	if !m.detailOpen || !m.detailLoading || cmd == nil {
		t.Fatalf("expected detail card loading state, got open=%v loading=%v cmd=%v", m.detailOpen, m.detailLoading, cmd)
	}

	// Deliver fetched detail message.
	next, _ = m.Update(cmd())
	m = next.(clusterTUIModel)
	if m.detailLoading || m.detailData == nil || m.detailData.User.Login != "ahmet" {
		t.Fatalf("expected loaded detail data for ahmet, got loading=%v data=%+v", m.detailLoading, m.detailData)
	}
	if view := m.View(); !strings.Contains(view, "Ahmet Yilmaz") || !strings.Contains(view, "k1m1s3") {
		t.Errorf("detail view missing expected info:\n%s", view)
	}

	// Esc closes detail card; re-opening uses in-memory cache without another API call.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(clusterTUIModel)
	if m.detailOpen {
		t.Fatal("expected Esc to close detail card")
	}
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(clusterTUIModel)
	if !m.detailOpen || m.detailLoading || cmd != nil || fetcher.userCalls != 1 {
		t.Fatalf("expected cached detail hit without extra fetch, calls=%d loading=%v", fetcher.userCalls, m.detailLoading)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(clusterTUIModel)

	// Move left to empty seat k1m1s2 and verify Enter does not open detail card.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	m = next.(clusterTUIModel)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(clusterTUIModel)
	if m.detailOpen || !strings.Contains(m.statusNote, "empty") {
		t.Fatalf("expected empty desk note, got detailOpen=%v note=%q", m.detailOpen, m.statusNote)
	}

	// Tab switches to k2.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(clusterTUIModel)
	if m.clusterIdx != 1 || m.grids[m.clusterIdx].Name != "k2" {
		t.Fatalf("expected Tab to switch to k2, got idx=%d", m.clusterIdx)
	}

	// Press 'z' cycles zoom density.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("z")})
	m = next.(clusterTUIModel)
	if m.densityMode != densityNormal {
		t.Fatalf("expected first 'z' to cycle auto -> normal, got %s", m.densityMode.Label())
	}

	// Press 'r' to refresh live locations.
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = next.(clusterTUIModel)
	if !m.refreshing || cmd == nil {
		t.Fatalf("expected refresh command, got refreshing=%v cmd=%v", m.refreshing, cmd)
	}
	next, _ = m.Update(cmd())
	m = next.(clusterTUIModel)
	if m.refreshing || fetcher.invalidatedID != 50 {
		t.Fatalf("expected cache invalidation for campus 50, got refreshing=%v id=%d", m.refreshing, fetcher.invalidatedID)
	}
	if len(m.grids) != 1 || m.grids[0].MaxRow != 2 || m.grids[0].MaxSeat != 2 {
		t.Fatalf("expected refreshed 1 cluster (2x2), got %+v", m.grids)
	}
}

func TestClusterTUIFillsEmptyDesksWhenHostsArrive(t *testing.T) {
	locs := []api.Location{{ID: 1, Host: "k1r2s2", User: api.LocationUser{Login: "emre"}}}
	m := newClusterTUIModel(context.Background(), &fakeClusterFetcher{}, 50, "Kocaeli", "emre", "", "k3", buildClusterGrids(locs), 100, 24, time.Now())
	m.locations = locs
	if m.Init() != nil {
		t.Fatal("fresh hosts must not trigger a background request")
	}
	m.fetchHosts = true
	if m.Init() == nil {
		t.Fatal("expected a background host request")
	}

	// The requested empty cluster appears and gets focus.
	next, _ := m.Update(clusterHostsMsg{hosts: []string{"k1r0s1", "k1r5s6", "k3r1s1"}})
	got := next.(clusterTUIModel)
	if len(got.grids) != 2 || got.grids[got.clusterIdx].Name != "k3" || got.statusNote != "" {
		t.Fatalf("expected focus on k3, got idx=%d grids=%d note=%q", got.clusterIdx, len(got.grids), got.statusNote)
	}

	// After the user navigates, the cursor stays on the same desk even though row 0 was added above.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("m")})
	next, _ = next.(clusterTUIModel).Update(clusterHostsMsg{hosts: []string{"k1r0s1", "k1r5s6", "k3r1s1"}})
	got = next.(clusterTUIModel)
	if seat, ok := got.selectedSeat(); !ok || seat.Location == nil || seat.Location.User.Login != "emre" {
		t.Fatalf("cursor moved off the user's desk: %+v", seat)
	}
	if g := got.grids[0]; g.MaxRow != 6 || g.MaxSeat != 6 {
		t.Errorf("expected empty desks to be filled in, got %dx%d", g.MaxRow, g.MaxSeat)
	}

	// A failed host request leaves the map as it is.
	next, _ = got.Update(clusterHostsMsg{})
	if len(next.(clusterTUIModel).grids) != 2 {
		t.Error("empty host list must not clear the map")
	}
}
