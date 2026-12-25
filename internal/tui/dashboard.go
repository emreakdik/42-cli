package tui

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/auth"
)

const (
	tabProfile = iota
	tabProjects
	tabEvalsSlots
	tabEvents
	tabCluster
	tabCount
)

const (
	projFilterAll = iota
	projFilterActive
	projFilterFinished
)

// ProfileReader fetches profile, coalition, and campus attendance stats.
type ProfileReader interface {
	GetMe(ctx context.Context) (*api.User, error)
	GetUserCoalitions(ctx context.Context, userID int) ([]api.Coalition, error)
	GetUserLocationStats(ctx context.Context, userID int) (map[string]string, error)
}

// EvalSlotReader fetches evaluations and evaluation availability slots.
type EvalSlotReader interface {
	GetMyUpcomingEvaluations(ctx context.Context) ([]api.ScaleTeam, error)
	GetMyPastEvaluations(ctx context.Context, limit int) ([]api.ScaleTeam, error)
	GetMySlots(ctx context.Context) ([]api.Slot, error)
}

// EventManager fetches campus events and manages event registrations.
type EventManager interface {
	GetCampusEvents(ctx context.Context, campusID int, futureOnly bool) ([]api.Event, error)
	GetUserEventsUsers(ctx context.Context, userID int) ([]api.EventUser, error)
	RegisterEvent(ctx context.Context, eventID, userID, campusID int) (*api.EventUser, error)
}

// EventUnregistrar cancels a user's event registration.
type EventUnregistrar interface {
	UnregisterEvent(ctx context.Context, eventUserID, userID, campusID int) error
}

// ClusterReader fetches active campus workstation sessions for the Cluster tab.
type ClusterReader interface {
	GetCampusActiveLocations(ctx context.Context, campusID int) ([]api.Location, error)
	GetCampusKnownHosts(ctx context.Context, campusID int) ([]string, error)
	CachedCampusKnownHosts(campusID int) (hosts []string, fresh bool)
	InvalidateCampusLocationsCache(campusID int)
}

// DataSource groups the small backend interfaces needed by the TUI dashboard.
type DataSource struct {
	Profile    ProfileReader
	EvalSlots  EvalSlotReader
	Events     EventManager
	Unregister EventUnregistrar
	Cluster    ClusterReader
}

// NewDataSource wraps an *api.Client as a TUI DataSource.
func NewDataSource(client *api.Client) DataSource {
	return DataSource{
		Profile:    client,
		EvalSlots:  client,
		Events:     client,
		Unregister: client,
		Cluster:    client,
	}
}

type profileLoadedMsg struct {
	user  *api.User
	fresh bool // loaded without expired cache entries, so the other parts must be too
	stale bool // an expired cache entry; load it again
	err   error
}

// The remaining profile parts arrive on their own, so a slow one never hides the rest.
type coalitionsLoadedMsg struct {
	coalitions []api.Coalition
	stale      bool
	err        error
}

type locStatsLoadedMsg struct {
	stats map[string]string
	stale bool
	err   error
}

type upcomingEvalsLoadedMsg struct {
	evals []api.ScaleTeam
	stale bool
	err   error
}

type evalsSlotsLoadedMsg struct {
	upcoming []api.ScaleTeam
	past     []api.ScaleTeam
	slots    []api.Slot
	stale    bool
	err      error
}

type eventsLoadedMsg struct {
	events   []api.Event
	regUsers []api.EventUser
	stale    bool
	err      error
}

type eventActionMsg struct {
	eventName  string
	registered bool
	eventUser  *api.EventUser
	eventID    int
	err        error
}

type clusterLoadedMsg struct {
	locations  []api.Location
	knownHosts []string // cached hosts, possibly outdated or empty
	hostsFresh bool
	stale      bool
	err        error
}

// clusterHostsMsg delivers the recent host list that fills in empty desks.
type clusterHostsMsg struct {
	hosts []string
}

// DashboardModel is the Bubble Tea state machine for the 42 Intra TUI dashboard.
type DashboardModel struct {
	ctx     context.Context
	ds      DataSource
	openURL func(string) error
	now     func() time.Time

	width     int
	height    int
	activeTab int
	showHelp  bool
	quitting  bool

	// Loaded state
	loadingProfile bool
	profileLoaded  bool
	me             *api.User
	coalitions     []api.Coalition
	locStats       map[string]string
	upcomingEvals  []api.ScaleTeam
	loadingStats   bool
	loadingEvals   bool
	partsPending   bool           // profile parts wait for the open tab to load first
	coalsPending   bool           // coalitions wait for the other profile parts
	partsFresh     bool           // load the profile parts without expired cache entries
	prefetched     [tabCount]bool // tabs already loaded once in the background
	stale          [tabCount]bool // tabs showing expired data that still has to be replaced

	loadingEvalsSlots bool
	evalsSlotsLoaded  bool
	pastEvals         []api.ScaleTeam
	slots             []api.Slot
	evalHistory       bool
	evalScroll        int

	loadingEvents bool
	eventsLoaded  bool
	events        []api.Event
	regMap        map[int]api.EventUser
	eventBusy     bool

	loadingCluster    bool
	clusterLoaded     bool
	clusterGrids      []tuiClusterGrid
	clusterLocs       []api.Location
	clusterHosts      []string
	clusterIdx        int
	clusterRowCursor  int
	clusterSeatCursor int
	clusterRowOffset  int
	clusterSeatOffset int
	clusterDensity    tuiClusterDensity

	// Navigation & search state
	projFilter  int
	projCursor  int
	projOffset  int
	eventCursor int
	eventOffset int
	searching   bool
	searchQuery string

	statusMsg string
	statusErr bool
}

// NewDashboardModel constructs a DashboardModel with the given DataSource.
func NewDashboardModel(ctx context.Context, ds DataSource) DashboardModel {
	if ctx == nil {
		ctx = context.Background()
	}
	return DashboardModel{
		ctx:            ctx,
		ds:             ds,
		openURL:        auth.OpenBrowser,
		now:            time.Now,
		width:          88,
		height:         28,
		loadingProfile: true,
		regMap:         make(map[int]api.EventUser),
	}
}

// Init kicks off the initial async profile fetch.
func (m DashboardModel) Init() tea.Cmd {
	return m.loadProfileCmd(false)
}

// startLoad returns the context for one load. Unless fresh is set, recently expired data is good
// enough to show at once; the returned Staleness tells whether that happened.
func startLoad(ctx context.Context, fresh bool) (context.Context, *api.Staleness, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	if fresh {
		return ctx, nil, cancel
	}
	ctx, staleness := api.AllowStale(ctx)
	return ctx, staleness, cancel
}

func (m DashboardModel) loadProfileCmd(fresh bool) tea.Cmd {
	return func() tea.Msg {
		if m.ds.Profile == nil {
			return profileLoadedMsg{err: fmt.Errorf("profile source not configured")}
		}
		reqCtx, staleness, cancel := startLoad(m.ctx, fresh)
		defer cancel()

		me, err := m.ds.Profile.GetMe(reqCtx)
		if err != nil {
			return profileLoadedMsg{err: err}
		}
		return profileLoadedMsg{user: me, fresh: fresh, stale: staleness.Oldest() > 0}
	}
}

// loadProfileParts requests what the profile tab shows besides /v2/me. Coalitions follow
// afterwards because they are the slowest and the least important.
func (m *DashboardModel) loadProfileParts() tea.Cmd {
	userID, fresh := m.me.ID, m.partsFresh
	ctx, profile, evalSlots := m.ctx, m.ds.Profile, m.ds.EvalSlots

	m.loadingStats = true
	cmds := []tea.Cmd{func() tea.Msg {
		reqCtx, staleness, cancel := startLoad(ctx, fresh)
		defer cancel()
		stats, err := profile.GetUserLocationStats(reqCtx, userID)
		return locStatsLoadedMsg{stats: stats, stale: staleness.Oldest() > 0, err: err}
	}}
	if evalSlots != nil {
		m.loadingEvals = true
		cmds = append(cmds, func() tea.Msg {
			reqCtx, staleness, cancel := startLoad(ctx, fresh)
			defer cancel()
			evals, err := evalSlots.GetMyUpcomingEvaluations(reqCtx)
			return upcomingEvalsLoadedMsg{evals: evals, stale: staleness.Oldest() > 0, err: err}
		})
	}
	m.partsPending = false
	m.coalsPending = true
	return tea.Batch(cmds...)
}

func (m DashboardModel) loadCoalitionsCmd() tea.Cmd {
	userID, fresh := m.me.ID, m.partsFresh
	return func() tea.Msg {
		reqCtx, staleness, cancel := startLoad(m.ctx, fresh)
		defer cancel()
		coals, err := m.ds.Profile.GetUserCoalitions(reqCtx, userID)
		return coalitionsLoadedMsg{coalitions: coals, stale: staleness.Oldest() > 0, err: err}
	}
}

// startTabLoad marks a tab as loading and returns its request, or nil if it is already loaded,
// loading, or cannot be loaded yet.
func (m *DashboardModel) startTabLoad(tab int) tea.Cmd {
	switch tab {
	case tabEvalsSlots:
		if !m.evalsSlotsLoaded && !m.loadingEvalsSlots && m.ds.EvalSlots != nil {
			m.loadingEvalsSlots = true
			return m.loadEvalsSlotsCmd(false)
		}
	case tabEvents:
		if !m.eventsLoaded && !m.loadingEvents && m.me != nil && m.ds.Events != nil {
			m.loadingEvents = true
			return m.loadEventsCmd(false)
		}
	case tabCluster:
		if !m.clusterLoaded && !m.loadingCluster && m.me != nil && m.ds.Cluster != nil {
			m.loadingCluster = true
			return m.loadClusterCmd(false, false)
		}
	}
	return nil
}

// loadNext starts the next background load: remaining profile parts first, then one not yet
// visited tab at a time. It waits until nothing the user is looking at is loading, because all
// requests share 42's limit of two per second.
func (m *DashboardModel) loadNext() tea.Cmd {
	if m.me == nil || m.loadingProfile || m.loadingStats || m.loadingEvals ||
		m.loadingEvalsSlots || m.loadingEvents || m.loadingCluster || m.eventBusy {
		return nil
	}
	if m.partsPending {
		return m.loadProfileParts()
	}
	if m.coalsPending {
		m.coalsPending = false
		return tea.Batch(m.loadCoalitionsCmd(), m.loadNext())
	}
	if cmd := m.replaceStale(m.dataTab()); cmd != nil {
		return cmd
	}
	for _, tab := range []int{tabCluster, tabEvalsSlots, tabEvents} {
		if m.prefetched[tab] {
			continue
		}
		m.prefetched[tab] = true // a failed prefetch is retried only when the tab is opened
		if cmd := m.startTabLoad(tab); cmd != nil {
			return cmd
		}
	}
	for tab := range m.stale {
		if cmd := m.replaceStale(tab); cmd != nil {
			return cmd
		}
	}
	return nil
}

// dataTab is the tab whose data is on screen. The projects tab shows the profile's data.
func (m *DashboardModel) dataTab() int {
	if m.activeTab == tabProjects {
		return tabProfile
	}
	return m.activeTab
}

// replaceStale loads current data for a tab that shows expired data. It tries only once; after a
// failure the old data stays and the user can refresh the tab.
func (m *DashboardModel) replaceStale(tab int) tea.Cmd {
	if !m.stale[tab] {
		return nil
	}
	m.stale[tab] = false
	switch tab {
	case tabProfile:
		m.loadingProfile = true
		return m.loadProfileCmd(true)
	case tabEvalsSlots:
		m.loadingEvalsSlots = true
		return m.loadEvalsSlotsCmd(true)
	case tabEvents:
		m.loadingEvents = true
		return m.loadEventsCmd(true)
	case tabCluster:
		m.loadingCluster = true
		return m.loadClusterCmd(false, true)
	}
	return nil
}

// finishTabLoad reports a tab's load result. Background results never touch the status line of
// the tab the user is looking at.
func (m *DashboardModel) finishTabLoad(tab int, err error) {
	if m.activeTab != tab {
		return
	}
	m.statusMsg, m.statusErr = "", false
	if err != nil {
		m.statusMsg, m.statusErr = err.Error(), true
	}
}

// inParallel runs independent requests at the same time and waits for all of them.
func inParallel(fns ...func()) {
	var wg sync.WaitGroup
	for _, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}
	wg.Wait()
}

func (m DashboardModel) loadEvalsSlotsCmd(fresh bool) tea.Cmd {
	return func() tea.Msg {
		if m.ds.EvalSlots == nil {
			return evalsSlotsLoadedMsg{err: fmt.Errorf("evaluations source not configured")}
		}
		reqCtx, staleness, cancel := startLoad(m.ctx, fresh)
		defer cancel()

		var upcoming, past []api.ScaleTeam
		var slots []api.Slot
		var err, sErr error
		inParallel(
			func() { upcoming, err = m.ds.EvalSlots.GetMyUpcomingEvaluations(reqCtx) },
			func() { slots, sErr = m.ds.EvalSlots.GetMySlots(reqCtx) },
			func() { past, _ = m.ds.EvalSlots.GetMyPastEvaluations(reqCtx, 10) },
		)
		if err != nil {
			return evalsSlotsLoadedMsg{err: err}
		}
		if sErr != nil {
			return evalsSlotsLoadedMsg{upcoming: upcoming, err: sErr}
		}
		return evalsSlotsLoadedMsg{
			upcoming: upcoming,
			past:     past,
			slots:    slots,
			stale:    staleness.Oldest() > 0,
		}
	}
}

func (m DashboardModel) loadEventsCmd(fresh bool) tea.Cmd {
	me := m.me
	return func() tea.Msg {
		if m.ds.Events == nil || me == nil || len(me.Campus) == 0 {
			return eventsLoadedMsg{}
		}
		reqCtx, staleness, cancel := startLoad(m.ctx, fresh)
		defer cancel()

		campusID := me.Campus[0].ID
		var events []api.Event
		var regs []api.EventUser
		var err error
		inParallel(
			func() { events, err = m.ds.Events.GetCampusEvents(reqCtx, campusID, true) },
			func() { regs, _ = m.ds.Events.GetUserEventsUsers(reqCtx, me.ID) },
		)
		if err != nil {
			return eventsLoadedMsg{err: err}
		}
		return eventsLoadedMsg{
			events:   events,
			regUsers: regs,
			stale:    staleness.Oldest() > 0,
		}
	}
}

func (m DashboardModel) loadClusterCmd(invalidate, fresh bool) tea.Cmd {
	me := m.me
	return func() tea.Msg {
		if m.ds.Cluster == nil || me == nil || len(me.Campus) == 0 {
			return clusterLoadedMsg{}
		}
		reqCtx, staleness, cancel := startLoad(m.ctx, fresh)
		defer cancel()

		campusID := me.Campus[0].ID
		if invalidate {
			m.ds.Cluster.InvalidateCampusLocationsCache(campusID)
		}
		locs, err := m.ds.Cluster.GetCampusActiveLocations(reqCtx, campusID)
		if err != nil {
			return clusterLoadedMsg{err: err}
		}
		hosts, hostsFresh := m.ds.Cluster.CachedCampusKnownHosts(campusID)
		return clusterLoadedMsg{locations: locs, knownHosts: hosts, hostsFresh: hostsFresh, stale: staleness.Oldest() > 0}
	}
}

// loadClusterHostsCmd fetches the recent host list after the map is already on screen.
func (m DashboardModel) loadClusterHostsCmd() tea.Cmd {
	me := m.me
	return func() tea.Msg {
		if m.ds.Cluster == nil || me == nil || len(me.Campus) == 0 {
			return clusterHostsMsg{}
		}
		reqCtx, cancel := context.WithTimeout(m.ctx, 25*time.Second)
		defer cancel()
		hosts, _ := m.ds.Cluster.GetCampusKnownHosts(reqCtx, me.Campus[0].ID)
		return clusterHostsMsg{hosts: hosts}
	}
}

// rebuildClusterGrids redraws the cluster grids, keeping the cursor on the same desk even when
// rows are added before it.
func (m *DashboardModel) rebuildClusterGrids() {
	name, row := "", 0
	if m.clusterIdx >= 0 && m.clusterIdx < len(m.clusterGrids) {
		g := m.clusterGrids[m.clusterIdx]
		name = g.Name
		if m.clusterRowCursor < len(g.Seats) && len(g.Seats[m.clusterRowCursor]) > 0 {
			row = g.Seats[m.clusterRowCursor][0].Row
		}
	}

	m.clusterGrids = buildTUIClusterGridsWithHosts(m.clusterLocs, m.clusterHosts)
	if len(m.clusterGrids) == 0 {
		m.clusterIdx, m.clusterRowCursor, m.clusterSeatCursor = 0, 0, 0
		m.clusterRowOffset, m.clusterSeatOffset = 0, 0
		return
	}
	for i, g := range m.clusterGrids {
		if name == "" || !strings.EqualFold(g.Name, name) {
			continue
		}
		m.clusterIdx = i
		if row > 0 && len(g.Seats) > 0 && len(g.Seats[0]) > 0 {
			m.clusterRowCursor = row - g.Seats[0][0].Row
		}
		break
	}
	m.clusterIdx = clampInt(m.clusterIdx, 0, len(m.clusterGrids)-1)
	g := m.clusterGrids[m.clusterIdx]
	m.clusterRowCursor = clampInt(m.clusterRowCursor, 0, maxInt(g.MaxRow-1, 0))
	m.clusterSeatCursor = clampInt(m.clusterSeatCursor, 0, maxInt(g.MaxSeat-1, 0))
	m.ensureClusterVisible()
}

func (m DashboardModel) toggleEventCmd(ev api.Event, existingEU *api.EventUser) tea.Cmd {
	me := m.me
	return func() tea.Msg {
		if me == nil {
			return eventActionMsg{eventName: ev.Name, err: fmt.Errorf("profile not loaded yet")}
		}
		campusID := 0
		if len(me.Campus) > 0 {
			campusID = me.Campus[0].ID
		}
		reqCtx, cancel := context.WithTimeout(m.ctx, 20*time.Second)
		defer cancel()

		if existingEU != nil {
			if m.ds.Unregister == nil {
				return eventActionMsg{eventName: ev.Name, err: fmt.Errorf("event unregister not configured")}
			}
			err := m.ds.Unregister.UnregisterEvent(reqCtx, existingEU.ID, me.ID, campusID)
			return eventActionMsg{
				eventName:  ev.Name,
				registered: false,
				eventID:    ev.ID,
				err:        err,
			}
		}

		if m.ds.Events == nil {
			return eventActionMsg{eventName: ev.Name, err: fmt.Errorf("event manager not configured")}
		}
		eu, err := m.ds.Events.RegisterEvent(reqCtx, ev.ID, me.ID, campusID)
		return eventActionMsg{
			eventName:  ev.Name,
			registered: true,
			eventUser:  eu,
			eventID:    ev.ID,
			err:        err,
		}
	}
}

// Update handles Bubble Tea window, keyboard, and async data messages.
func (m DashboardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		if m.activeTab == tabCluster {
			m.ensureClusterVisible()
		}
		return m, nil

	case profileLoadedMsg:
		m.loadingProfile = false
		if m.me == nil || m.dataTab() == tabProfile {
			m.statusMsg, m.statusErr = "", false
			if msg.err != nil {
				m.statusMsg, m.statusErr = msg.err.Error(), true
			}
		}
		if msg.err != nil {
			return m, m.loadNext()
		}
		m.profileLoaded = true
		m.me = msg.user
		m.stale[tabProfile] = msg.stale
		m.partsPending, m.partsFresh = true, msg.fresh
		if cmd := m.startTabLoad(m.activeTab); cmd != nil {
			return m, cmd // opened before the profile arrived
		}
		return m, m.loadNext()

	case locStatsLoadedMsg:
		m.loadingStats = false
		if msg.err == nil {
			m.locStats = msg.stats
			m.stale[tabProfile] = m.stale[tabProfile] || msg.stale
		}
		return m, m.loadNext()

	case upcomingEvalsLoadedMsg:
		m.loadingEvals = false
		if msg.err == nil {
			m.upcomingEvals = msg.evals
			m.stale[tabProfile] = m.stale[tabProfile] || msg.stale
		}
		return m, m.loadNext()

	case coalitionsLoadedMsg:
		if msg.err == nil {
			m.coalitions = msg.coalitions
			m.stale[tabProfile] = m.stale[tabProfile] || msg.stale
		}
		return m, m.loadNext()

	case evalsSlotsLoadedMsg:
		m.loadingEvalsSlots = false
		m.finishTabLoad(tabEvalsSlots, msg.err)
		if msg.err != nil {
			return m, m.loadNext()
		}
		m.evalsSlotsLoaded = true
		m.stale[tabEvalsSlots] = msg.stale
		m.upcomingEvals = msg.upcoming
		m.pastEvals = msg.past
		m.slots = msg.slots
		return m, m.loadNext()

	case eventsLoadedMsg:
		m.loadingEvents = false
		m.finishTabLoad(tabEvents, msg.err)
		if msg.err != nil {
			return m, m.loadNext()
		}
		m.eventsLoaded = true
		m.stale[tabEvents] = msg.stale
		m.events = msg.events
		m.regMap = make(map[int]api.EventUser, len(msg.regUsers))
		for _, eu := range msg.regUsers {
			eid := eu.EventID
			if eid == 0 {
				eid = eu.Event.ID
			}
			if eid > 0 {
				m.regMap[eid] = eu
			}
		}
		m.clampEventCursor()
		return m, m.loadNext()

	case eventActionMsg:
		m.eventBusy = false
		if msg.err != nil {
			m.statusMsg = fmt.Sprintf("Event update failed for %s: %v", msg.eventName, msg.err)
			m.statusErr = true
			return m, nil
		}
		if msg.registered {
			if msg.eventUser != nil {
				m.regMap[msg.eventID] = *msg.eventUser
			} else {
				m.regMap[msg.eventID] = api.EventUser{EventID: msg.eventID}
			}
			m.statusMsg = fmt.Sprintf("Registered for %s.", msg.eventName)
		} else {
			delete(m.regMap, msg.eventID)
			m.statusMsg = fmt.Sprintf("Unregistered from %s.", msg.eventName)
		}
		m.statusErr = false
		return m, m.loadEventsCmd(true)

	case clusterLoadedMsg:
		m.loadingCluster = false
		m.finishTabLoad(tabCluster, msg.err)
		if msg.err != nil {
			return m, m.loadNext()
		}
		m.clusterLocs = msg.locations
		m.stale[tabCluster] = msg.stale
		if len(msg.knownHosts) > 0 {
			m.clusterHosts = msg.knownHosts
		}
		m.rebuildClusterGrids()
		if !m.clusterLoaded {
			m.clusterLoaded = true
			m.focusClusterDefault()
		}
		next := m.loadNext()
		if !msg.hostsFresh && !msg.stale { // current seats are on their way and bring the hosts
			return m, tea.Batch(next, m.loadClusterHostsCmd())
		}
		return m, next

	case clusterHostsMsg:
		if len(msg.hosts) > 0 {
			m.clusterHosts = msg.hosts
			m.rebuildClusterGrids()
		}
		return m, nil

	case tea.KeyMsg:
		if m.searching {
			return m.handleSearchKey(msg)
		}
		return m.handleNormalKey(msg)
	}

	return m, nil
}

func (m DashboardModel) handleSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC:
		m.quitting = true
		return m, tea.Quit
	case tea.KeyEsc:
		m.searching = false
		m.searchQuery = ""
		m.resetTabCursors()
		return m, nil
	case tea.KeyEnter:
		m.searching = false
		return m, nil
	case tea.KeyBackspace, tea.KeyCtrlH:
		if len(m.searchQuery) > 0 {
			runes := []rune(m.searchQuery)
			m.searchQuery = string(runes[:len(runes)-1])
			m.resetTabCursors()
		}
		return m, nil
	case tea.KeySpace:
		m.searchQuery += " "
		m.resetTabCursors()
		return m, nil
	case tea.KeyRunes:
		m.searchQuery += string(msg.Runes)
		m.resetTabCursors()
		return m, nil
	}
	return m, nil
}

func (m DashboardModel) handleNormalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC:
		m.quitting = true
		return m, tea.Quit

	case tea.KeyEsc:
		if m.showHelp {
			m.showHelp = false
			return m, nil
		}
		if m.searchQuery != "" {
			m.searchQuery = ""
			m.resetTabCursors()
			return m, nil
		}
		return m, nil

	case tea.KeyTab:
		return m.switchTab((m.activeTab + 1) % tabCount)

	case tea.KeyShiftTab:
		return m.switchTab((m.activeTab + tabCount - 1) % tabCount)

	case tea.KeyRight:
		if m.activeTab == tabCluster && !m.showHelp {
			m.moveClusterCursor(0, 1)
		}
		return m, nil

	case tea.KeyLeft:
		if m.activeTab == tabCluster && !m.showHelp {
			m.moveClusterCursor(0, -1)
		}
		return m, nil

	case tea.KeyUp, tea.KeyCtrlP:
		m.moveActiveCursor(-1)
		return m, nil

	case tea.KeyDown, tea.KeyCtrlN:
		m.moveActiveCursor(1)
		return m, nil

	case tea.KeyPgUp:
		if m.activeTab == tabCluster && !m.showHelp {
			m.switchSubCluster(-1)
			return m, nil
		}
		m.moveActiveCursor(-5)
		return m, nil

	case tea.KeyPgDown:
		if m.activeTab == tabCluster && !m.showHelp {
			m.switchSubCluster(1)
			return m, nil
		}
		m.moveActiveCursor(5)
		return m, nil

	case tea.KeyHome:
		if m.activeTab == tabCluster && !m.showHelp {
			if m.me == nil || !m.jumpClusterToLogin(m.me.Login) {
				m.statusMsg = "You are not currently seated at a cluster desk."
				m.statusErr = true
			}
		}
		return m, nil

	case tea.KeyEnter, tea.KeySpace:
		if m.activeTab == tabEvents && !m.showHelp && !m.eventBusy {
			return m.triggerSelectedEventToggle()
		}
		return m, nil
	}

	if msg.Type == tea.KeyRunes {
		switch string(msg.Runes) {
		case "q":
			m.quitting = true
			return m, tea.Quit
		case "?":
			m.showHelp = !m.showHelp
			return m, nil
		case "1":
			return m.switchTab(tabProfile)
		case "2":
			return m.switchTab(tabProjects)
		case "3":
			return m.switchTab(tabEvalsSlots)
		case "4":
			return m.switchTab(tabEvents)
		case "5":
			return m.switchTab(tabCluster)
		case "j":
			m.moveActiveCursor(1)
			return m, nil
		case "k":
			m.moveActiveCursor(-1)
			return m, nil
		case "h":
			if m.activeTab == tabCluster && !m.showHelp {
				m.moveClusterCursor(0, -1)
				return m, nil
			}
			if m.activeTab == tabEvalsSlots && !m.showHelp {
				m.evalHistory = !m.evalHistory
				m.evalScroll = 0
			}
			return m, nil
		case "l":
			if m.activeTab == tabCluster && !m.showHelp {
				m.moveClusterCursor(0, 1)
			}
			return m, nil
		case "[":
			if m.activeTab == tabCluster && !m.showHelp {
				m.switchSubCluster(-1)
			}
			return m, nil
		case "]":
			if m.activeTab == tabCluster && !m.showHelp {
				m.switchSubCluster(1)
			}
			return m, nil
		case "z", "+", "-":
			if m.activeTab == tabCluster && !m.showHelp {
				if string(msg.Runes) == "-" {
					m.clusterDensity = (m.clusterDensity + 4) % 5
				} else {
					m.clusterDensity = m.clusterDensity.Next()
				}
				m.ensureClusterVisible()
				m.statusMsg = "Zoom: " + m.clusterDensity.Label()
				m.statusErr = false
			}
			return m, nil
		case "m":
			if m.activeTab == tabCluster && !m.showHelp {
				if m.me == nil || !m.jumpClusterToLogin(m.me.Login) {
					m.statusMsg = "You are not currently seated at a cluster desk."
					m.statusErr = true
				}
			}
			return m, nil
		case "/":
			if m.activeTab == tabProjects || m.activeTab == tabEvents {
				m.showHelp = false
				m.searching = true
				m.searchQuery = ""
				m.resetTabCursors()
			}
			return m, nil
		case "f":
			if m.activeTab == tabProjects && !m.showHelp {
				m.projFilter = (m.projFilter + 1) % 3
				m.projCursor = 0
				m.projOffset = 0
			}
			return m, nil
		case "r":
			return m.refreshActiveTab()
		case "o":
			m.openActiveItemInBrowser()
			return m, nil
		}
	}

	return m, nil
}

func (m DashboardModel) switchTab(idx int) (DashboardModel, tea.Cmd) {
	m.showHelp = false
	m.searching = false
	if idx != m.activeTab {
		m.searchQuery = ""
	}
	m.activeTab = idx
	m.statusMsg = ""
	m.statusErr = false

	cmd := m.startTabLoad(idx)
	return m, cmd
}

func (m DashboardModel) refreshActiveTab() (DashboardModel, tea.Cmd) {
	m.statusMsg = "Refreshing..."
	m.statusErr = false
	switch m.activeTab {
	case tabProfile, tabProjects:
		m.loadingProfile = true
		return m, m.loadProfileCmd(true)
	case tabEvalsSlots:
		m.loadingEvalsSlots = true
		return m, m.loadEvalsSlotsCmd(true)
	case tabEvents:
		if m.me == nil {
			m.loadingProfile = true
			return m, m.loadProfileCmd(true)
		}
		m.loadingEvents = true
		return m, m.loadEventsCmd(true)
	case tabCluster:
		if m.me == nil {
			m.loadingProfile = true
			return m, m.loadProfileCmd(true)
		}
		m.loadingCluster = true
		return m, m.loadClusterCmd(true, true)
	}
	return m, nil
}

func (m *DashboardModel) resetTabCursors() {
	m.projCursor = 0
	m.projOffset = 0
	m.eventCursor = 0
	m.eventOffset = 0
}

func (m *DashboardModel) moveActiveCursor(delta int) {
	if m.showHelp {
		return
	}
	switch m.activeTab {
	case tabProjects:
		list := m.filteredProjects()
		if len(list) == 0 {
			return
		}
		m.projCursor = clampInt(m.projCursor+delta, 0, len(list)-1)
	case tabEvalsSlots:
		m.evalScroll = maxInt(0, m.evalScroll+delta)
	case tabEvents:
		list := m.filteredEvents()
		if len(list) == 0 {
			return
		}
		m.eventCursor = clampInt(m.eventCursor+delta, 0, len(list)-1)
	case tabCluster:
		m.moveClusterCursor(delta, 0)
	}
}

func (m *DashboardModel) clampEventCursor() {
	list := m.filteredEvents()
	if len(list) == 0 {
		m.eventCursor = 0
		m.eventOffset = 0
		return
	}
	m.eventCursor = clampInt(m.eventCursor, 0, len(list)-1)
}

func (m DashboardModel) triggerSelectedEventToggle() (DashboardModel, tea.Cmd) {
	list := m.filteredEvents()
	if len(list) == 0 || m.eventCursor < 0 || m.eventCursor >= len(list) {
		return m, nil
	}
	ev := list[m.eventCursor]
	if existing, ok := m.regMap[ev.ID]; ok {
		m.eventBusy = true
		m.statusMsg = fmt.Sprintf("Unregistering from %s...", ev.Name)
		m.statusErr = false
		return m, m.toggleEventCmd(ev, &existing)
	}
	if ev.IsFull() {
		m.statusMsg = fmt.Sprintf("%s is already full.", ev.Name)
		m.statusErr = true
		return m, nil
	}
	m.eventBusy = true
	m.statusMsg = fmt.Sprintf("Registering for %s...", ev.Name)
	m.statusErr = false
	return m, m.toggleEventCmd(ev, nil)
}

func (m *DashboardModel) openActiveItemInBrowser() {
	if m.openURL == nil {
		return
	}
	var target string
	switch m.activeTab {
	case tabProjects:
		list := m.filteredProjects()
		if m.projCursor >= 0 && m.projCursor < len(list) {
			slug := list[m.projCursor].Project.Slug
			if slug == "" {
				slug = strconv.Itoa(list[m.projCursor].Project.ID)
			}
			target = "https://projects.intra.42.fr/projects/" + slug
		} else {
			target = "https://projects.intra.42.fr"
		}
	case tabEvents:
		list := m.filteredEvents()
		if m.eventCursor >= 0 && m.eventCursor < len(list) {
			target = fmt.Sprintf("https://profile.intra.42.fr/events/%d", list[m.eventCursor].ID)
		} else {
			target = "https://profile.intra.42.fr/events"
		}
	case tabCluster:
		if cell, ok := m.selectedClusterSeat(); ok && cell.Location != nil && cell.Location.User.Login != "" {
			target = "https://profile.intra.42.fr/users/" + url.PathEscape(cell.Location.User.Login)
		} else {
			target = "https://meta.intra.42.fr/clusters"
		}
	default:
		target = "https://profile.intra.42.fr"
	}

	if err := m.openURL(target); err != nil {
		m.statusMsg = fmt.Sprintf("Could not open browser: %v", err)
		m.statusErr = true
		return
	}
	m.statusMsg = "Opened " + target
	m.statusErr = false
}

// View renders the complete full-screen TUI frame strictly bounded by m.width and m.height.
func (m DashboardModel) View() string {
	if m.quitting {
		return ""
	}

	w := m.width
	if w < 42 {
		w = 42
	}
	h := m.height
	if h < 14 {
		h = 14
	}

	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})

	header := m.renderTabBar(w)
	divider := mutedStyle.Render(strings.Repeat("─", w))

	// Reserve 2 lines for top (header + divider) and 3 lines for bottom (divider + status + help).
	bodyHeight := h - 5
	if bodyHeight < 4 {
		bodyHeight = 4
	}

	var bodyLines []string
	if m.showHelp {
		bodyLines = m.renderHelpOverlay(w, bodyHeight)
	} else {
		switch m.activeTab {
		case tabProfile:
			bodyLines = m.renderProfileTab(w, bodyHeight)
		case tabProjects:
			bodyLines = m.renderProjectsTab(w, bodyHeight)
		case tabEvalsSlots:
			bodyLines = m.renderEvalsSlotsTab(w, bodyHeight)
		case tabEvents:
			bodyLines = m.renderEventsTab(w, bodyHeight)
		case tabCluster:
			bodyLines = m.renderClusterTab(w, bodyHeight)
		}
	}

	if len(bodyLines) > bodyHeight {
		bodyLines = bodyLines[:bodyHeight]
	}
	for len(bodyLines) < bodyHeight {
		bodyLines = append(bodyLines, "")
	}

	for i := range bodyLines {
		bodyLines[i] = truncateStyledLine(bodyLines[i], w)
	}

	statusLine := ""
	if m.statusMsg != "" {
		st := okStyle
		if m.statusErr {
			st = errStyle
		}
		statusLine = truncateStyledLine(st.Render(m.statusMsg), w)
	}

	keyBar := m.renderFooterKeyBar(w)

	var all []string
	all = append(all, header, divider)
	all = append(all, bodyLines...)
	all = append(all, divider, statusLine, keyBar)

	if len(all) > h {
		all = all[:h]
	}
	return strings.Join(all, "\n")
}

// RunDashboard launches the interactive full-screen TUI dashboard.
func RunDashboard(ctx context.Context, client *api.Client) error {
	model := NewDashboardModel(ctx, NewDataSource(client))
	_, err := tea.NewProgram(model, tea.WithAltScreen()).Run()
	return err
}
