package tui

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/auth"
	"github.com/emreakdik/42-cli/internal/chat"
)

const (
	tabProfile = iota
	tabProjects
	tabEvalsSlots
	tabEvents
	tabCluster
	tabChat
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
	InvalidateCampusLocationsCache(campusID int)
}

// DataSource groups the small backend interfaces needed by the TUI dashboard.
type DataSource struct {
	Profile    ProfileReader
	EvalSlots  EvalSlotReader
	Events     EventManager
	Unregister EventUnregistrar
	Cluster    ClusterReader
	Chat       ChatService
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
	user          *api.User
	coalitions    []api.Coalition
	locStats      map[string]string
	upcomingEvals []api.ScaleTeam
	err           error
}

type evalsSlotsLoadedMsg struct {
	upcoming []api.ScaleTeam
	past     []api.ScaleTeam
	slots    []api.Slot
	err      error
}

type eventsLoadedMsg struct {
	events   []api.Event
	regUsers []api.EventUser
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
	knownHosts []string
	err        error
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
	clusterIdx        int
	clusterRowCursor  int
	clusterSeatCursor int
	clusterRowOffset  int
	clusterSeatOffset int
	clusterDensity    tuiClusterDensity

	chat    chatState
	initCmd tea.Cmd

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
	return tea.Batch(m.loadProfileCmd(), m.initCmd)
}

func (m DashboardModel) loadProfileCmd() tea.Cmd {
	return func() tea.Msg {
		if m.ds.Profile == nil {
			return profileLoadedMsg{err: fmt.Errorf("profile source not configured")}
		}
		reqCtx, cancel := context.WithTimeout(m.ctx, 25*time.Second)
		defer cancel()

		me, err := m.ds.Profile.GetMe(reqCtx)
		if err != nil {
			return profileLoadedMsg{err: err}
		}
		coals, _ := m.ds.Profile.GetUserCoalitions(reqCtx, me.ID)
		stats, _ := m.ds.Profile.GetUserLocationStats(reqCtx, me.ID)
		var evals []api.ScaleTeam
		if m.ds.EvalSlots != nil {
			evals, _ = m.ds.EvalSlots.GetMyUpcomingEvaluations(reqCtx)
		}
		return profileLoadedMsg{
			user:          me,
			coalitions:    coals,
			locStats:      stats,
			upcomingEvals: evals,
		}
	}
}

func (m DashboardModel) loadEvalsSlotsCmd() tea.Cmd {
	return func() tea.Msg {
		if m.ds.EvalSlots == nil {
			return evalsSlotsLoadedMsg{err: fmt.Errorf("evaluations source not configured")}
		}
		reqCtx, cancel := context.WithTimeout(m.ctx, 25*time.Second)
		defer cancel()

		upcoming, err := m.ds.EvalSlots.GetMyUpcomingEvaluations(reqCtx)
		if err != nil {
			return evalsSlotsLoadedMsg{err: err}
		}
		slots, sErr := m.ds.EvalSlots.GetMySlots(reqCtx)
		if sErr != nil {
			return evalsSlotsLoadedMsg{upcoming: upcoming, err: sErr}
		}
		past, _ := m.ds.EvalSlots.GetMyPastEvaluations(reqCtx, 10)
		return evalsSlotsLoadedMsg{
			upcoming: upcoming,
			past:     past,
			slots:    slots,
		}
	}
}

func (m DashboardModel) loadEventsCmd() tea.Cmd {
	me := m.me
	return func() tea.Msg {
		if m.ds.Events == nil || me == nil || len(me.Campus) == 0 {
			return eventsLoadedMsg{}
		}
		reqCtx, cancel := context.WithTimeout(m.ctx, 25*time.Second)
		defer cancel()

		campusID := me.Campus[0].ID
		events, err := m.ds.Events.GetCampusEvents(reqCtx, campusID, true)
		if err != nil {
			return eventsLoadedMsg{err: err}
		}
		regs, _ := m.ds.Events.GetUserEventsUsers(reqCtx, me.ID)
		return eventsLoadedMsg{
			events:   events,
			regUsers: regs,
		}
	}
}

func (m DashboardModel) loadClusterCmd(invalidate bool) tea.Cmd {
	me := m.me
	return func() tea.Msg {
		if m.ds.Cluster == nil || me == nil || len(me.Campus) == 0 {
			return clusterLoadedMsg{}
		}
		reqCtx, cancel := context.WithTimeout(m.ctx, 25*time.Second)
		defer cancel()

		campusID := me.Campus[0].ID
		if invalidate {
			m.ds.Cluster.InvalidateCampusLocationsCache(campusID)
		}
		locs, err := m.ds.Cluster.GetCampusActiveLocations(reqCtx, campusID)
		if err != nil {
			return clusterLoadedMsg{err: err}
		}
		knownHosts, _ := m.ds.Cluster.GetCampusKnownHosts(reqCtx, campusID)
		return clusterLoadedMsg{locations: locs, knownHosts: knownHosts}
	}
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
		if msg.err != nil {
			m.statusMsg = msg.err.Error()
			m.statusErr = true
			return m, nil
		}
		m.profileLoaded = true
		m.me = msg.user
		m.coalitions = msg.coalitions
		m.locStats = msg.locStats
		m.upcomingEvals = msg.upcomingEvals
		m.statusMsg = ""
		m.statusErr = false
		if m.activeTab == tabCluster && !m.clusterLoaded && !m.loadingCluster && m.ds.Cluster != nil {
			m.loadingCluster = true
			return m, m.loadClusterCmd(false)
		}
		return m, nil

	case evalsSlotsLoadedMsg:
		m.loadingEvalsSlots = false
		if msg.err != nil {
			m.statusMsg = msg.err.Error()
			m.statusErr = true
			return m, nil
		}
		m.evalsSlotsLoaded = true
		m.upcomingEvals = msg.upcoming
		m.pastEvals = msg.past
		m.slots = msg.slots
		m.statusMsg = ""
		m.statusErr = false
		return m, nil

	case eventsLoadedMsg:
		m.loadingEvents = false
		if msg.err != nil {
			m.statusMsg = msg.err.Error()
			m.statusErr = true
			return m, nil
		}
		m.eventsLoaded = true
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
		m.statusMsg = ""
		m.statusErr = false
		return m, nil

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
		return m, m.loadEventsCmd()

	case clusterLoadedMsg:
		m.loadingCluster = false
		if msg.err != nil {
			m.statusMsg = msg.err.Error()
			m.statusErr = true
			return m, nil
		}
		prevName := ""
		if m.clusterIdx >= 0 && m.clusterIdx < len(m.clusterGrids) {
			prevName = m.clusterGrids[m.clusterIdx].Name
		}
		wasLoaded := m.clusterLoaded
		m.clusterLoaded = true
		m.clusterGrids = buildTUIClusterGridsWithHosts(msg.locations, msg.knownHosts)
		if !wasLoaded {
			m.focusClusterDefault()
		} else {
			if prevName != "" {
				for i, g := range m.clusterGrids {
					if strings.EqualFold(g.Name, prevName) {
						m.clusterIdx = i
						break
					}
				}
			}
			if len(m.clusterGrids) > 0 {
				m.clusterIdx = clampInt(m.clusterIdx, 0, len(m.clusterGrids)-1)
				g := m.clusterGrids[m.clusterIdx]
				m.clusterRowCursor = clampInt(m.clusterRowCursor, 0, maxInt(g.MaxRow-1, 0))
				m.clusterSeatCursor = clampInt(m.clusterSeatCursor, 0, maxInt(g.MaxSeat-1, 0))
				m.ensureClusterVisible()
			}
		}
		m.statusMsg = ""
		m.statusErr = false
		return m, nil

	case chatConnectedMsg, chatEventMsg, chatRetryMsg, chatSendFailedMsg, chatLeftMsg:
		return m.handleChatMsg(msg)

	case tea.KeyMsg:
		if m.searching {
			return m.handleSearchKey(msg)
		}
		if m.activeTab == tabChat && !m.showHelp {
			if next, cmd, handled := m.handleChatKey(msg); handled {
				return next, cmd
			}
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
		case "6":
			return m.switchTab(tabChat)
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
		case "c":
			if m.activeTab == tabCluster && !m.showHelp {
				if cell, ok := m.selectedClusterSeat(); ok && cell.Location != nil && cell.Location.User.Login != "" {
					login := cell.Location.User.Login
					if m.me != nil && strings.EqualFold(login, m.me.Login) {
						m.setStatus(chatErrorText("self", login), true)
						return m, nil
					}
					return m.openChatWith(login)
				}
			}
			if m.activeTab == tabProjects && !m.showHelp {
				if list := m.filteredProjects(); m.projCursor >= 0 && m.projCursor < len(list) {
					return m.openChatWith(roomView(chat.RoomSlug(list[m.projCursor].Project.Slug)))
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

	switch idx {
	case tabEvalsSlots:
		if !m.evalsSlotsLoaded && !m.loadingEvalsSlots && m.ds.EvalSlots != nil {
			m.loadingEvalsSlots = true
			return m, m.loadEvalsSlotsCmd()
		}
	case tabEvents:
		if !m.eventsLoaded && !m.loadingEvents && m.me != nil && m.ds.Events != nil {
			m.loadingEvents = true
			return m, m.loadEventsCmd()
		}
	case tabCluster:
		if !m.clusterLoaded && !m.loadingCluster && m.me != nil && m.ds.Cluster != nil {
			m.loadingCluster = true
			return m, m.loadClusterCmd(false)
		}
	case tabChat:
		return m.openChatTab()
	}
	return m, nil
}

func (m DashboardModel) refreshActiveTab() (DashboardModel, tea.Cmd) {
	m.statusMsg = "Refreshing..."
	m.statusErr = false
	switch m.activeTab {
	case tabProfile, tabProjects:
		m.loadingProfile = true
		return m, m.loadProfileCmd()
	case tabEvalsSlots:
		m.loadingEvalsSlots = true
		return m, m.loadEvalsSlotsCmd()
	case tabEvents:
		if m.me == nil {
			m.loadingProfile = true
			return m, m.loadProfileCmd()
		}
		m.loadingEvents = true
		return m, m.loadEventsCmd()
	case tabCluster:
		if m.me == nil {
			m.loadingProfile = true
			return m, m.loadProfileCmd()
		}
		m.loadingCluster = true
		return m, m.loadClusterCmd(true)
	case tabChat:
		m.statusMsg = ""
		if m.ds.Chat != nil && m.chat.joined {
			m.chat.retries = 0
			return m.connectChat()
		}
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
	case tabChat:
		target = "https://profile.intra.42.fr"
		if sel, ok := m.selectedChatMessage(); ok {
			target += "/users/" + url.PathEscape(sel.Login)
		} else if m.chat.view != "" && viewRoom(m.chat.view) == "" {
			target += "/users/" + url.PathEscape(m.chat.view)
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
		case tabChat:
			bodyLines = m.renderChatTab(w, bodyHeight)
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

// ChatStart selects whether the dashboard opens on the Chat tab, and with which conversation.
type ChatStart struct {
	Open    bool
	Login   string // direct conversation, if set
	Project string // project slug whose room to open, if set
}

// RunDashboard launches the interactive full-screen TUI dashboard, optionally on the Chat tab.
func RunDashboard(ctx context.Context, client *api.Client, chatService ChatService, start ChatStart) error {
	ds := NewDataSource(client)
	ds.Chat = chatService
	model := NewDashboardModel(ctx, ds)
	switch {
	case start.Open:
		model, model.initCmd = model.openChatWith(eventView(chat.RoomSlug(start.Project), start.Login))
	case chatService != nil && chatService.Joined():
		// Members connect right away, so waiting direct messages show up on the tab badge.
		model.chat.joined = true
		model, model.initCmd = model.connectChat()
	}
	final, err := tea.NewProgram(model, tea.WithAltScreen()).Run()
	if dm, ok := final.(DashboardModel); ok && dm.chat.session != nil {
		dm.chat.session.Close()
	}
	return err
}
