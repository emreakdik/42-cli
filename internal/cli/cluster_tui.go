package cli

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/auth"
	"github.com/emreakdik/42-cli/internal/i18n"
)

const (
	clusterMinWidth     = 48
	clusterDefaultWidth = 100
	clusterChromeRows   = 6 // header + tabs + top divider + bottom divider + status + controls
	clusterRowLabelW    = 4 // e.g. "R10 "
)

// clusterDataFetcher abstracts the API calls needed by the interactive cluster TUI.
type clusterDataFetcher interface {
	GetCampusActiveLocations(ctx context.Context, campusID int) ([]api.Location, error)
	GetCampusKnownHosts(ctx context.Context, campusID int) ([]string, error)
	InvalidateCampusLocationsCache(campusID int)
	GetUser(ctx context.Context, loginOrID string) (*api.User, error)
	profileExtrasFetcher
}

type clusterDetailData struct {
	User       *api.User
	Coalitions []api.Coalition
	LocStats   map[string]string
	Host       string
	BeginAt    time.Time
}

type clusterRefreshMsg struct {
	locations []api.Location
	err       error
	at        time.Time
}

// clusterHostsMsg delivers the recent host list that fills in empty desks.
type clusterHostsMsg struct {
	hosts []string
}

type clusterDetailMsg struct {
	login string
	data  *clusterDetailData
	err   error
}

type clusterTUIModel struct {
	ctx        context.Context
	fetcher    clusterDataFetcher
	openURL    func(string) error
	campusID   int
	campusName string
	myLogin    string
	findLogin  string

	grids       []clusterGrid
	locations   []api.Location
	knownHosts  []string
	fetchHosts  bool   // load the recent host list in the background on start
	wantCluster string // requested cluster not found yet; retried once hosts arrive
	clusterIdx  int
	rowCursor   int
	seatCursor  int
	rowOffset   int
	seatOffset  int
	width       int
	height      int
	densityMode seatDensity
	lastUpdated time.Time

	refreshing bool
	statusNote string
	chatLogin  string // set when the user leaves this screen to message someone

	detailOpen    bool
	detailLoading bool
	detailLogin   string
	detailHost    string
	detailBeginAt time.Time
	detailErr     string
	detailData    *clusterDetailData
	detailCache   map[string]*clusterDetailData
}

func newClusterTUIModel(
	ctx context.Context,
	fetcher clusterDataFetcher,
	campusID int,
	campusName, myLogin, findLogin, clusterFilter string,
	grids []clusterGrid,
	width, height int,
	now time.Time,
) clusterTUIModel {
	if width < clusterMinWidth {
		width = clusterDefaultWidth
	}
	if height <= 0 {
		height = defaultViewHeight
	}

	m := clusterTUIModel{
		ctx:         ctx,
		fetcher:     fetcher,
		openURL:     auth.OpenBrowser,
		campusID:    campusID,
		campusName:  campusName,
		myLogin:     strings.TrimSpace(myLogin),
		findLogin:   strings.TrimSpace(findLogin),
		grids:       grids,
		width:       width,
		height:      height,
		densityMode: densityAuto,
		lastUpdated: now,
		detailCache: make(map[string]*clusterDetailData),
	}

	m.focusInitialSeat(clusterFilter)
	m.ensureVisible()
	return m
}

func (m *clusterTUIModel) focusInitialSeat(clusterFilter string) {
	if len(m.grids) == 0 {
		return
	}

	if m.findLogin != "" {
		if ci, ri, si, ok := findUserInGrids(m.grids, m.findLogin); ok {
			m.clusterIdx, m.rowCursor, m.seatCursor = ci, ri, si
			return
		}
		m.statusNote = fmt.Sprintf("Student %q is not currently seated in %s.", m.findLogin, m.campusName)
	}

	if clusterFilter != "" {
		found := false
		for ci, g := range m.grids {
			if strings.EqualFold(g.Name, clusterFilter) {
				m.clusterIdx = ci
				found = true
				break
			}
		}
		if !found {
			m.statusNote = fmt.Sprintf("Cluster %q not found.", clusterFilter)
			m.wantCluster = clusterFilter
		}
		m.focusFirstOccupiedInCurrent()
		return
	}

	if m.myLogin != "" {
		if ci, ri, si, ok := findUserInGrids(m.grids, m.myLogin); ok {
			m.clusterIdx, m.rowCursor, m.seatCursor = ci, ri, si
			return
		}
	}

	m.focusFirstOccupiedInCurrent()
}

func (m *clusterTUIModel) focusFirstOccupiedInCurrent() {
	if m.clusterIdx < 0 || m.clusterIdx >= len(m.grids) {
		m.rowCursor, m.seatCursor = 0, 0
		return
	}
	g := m.grids[m.clusterIdx]
	for ri, row := range g.Seats {
		for si, cell := range row {
			if cell.Location != nil {
				m.rowCursor, m.seatCursor = ri, si
				return
			}
		}
	}
	m.rowCursor, m.seatCursor = 0, 0
}

func (m clusterTUIModel) activeLayout() gridLayout {
	maxRow, maxSeat := 1, 1
	if m.clusterIdx >= 0 && m.clusterIdx < len(m.grids) {
		maxRow = m.grids[m.clusterIdx].MaxRow
		maxSeat = m.grids[m.clusterIdx].MaxSeat
	}
	availH := maxInt(m.height-clusterChromeRows, 1)
	return computeGridLayout(maxInt(m.width, clusterMinWidth), availH, maxRow, maxSeat, m.densityMode)
}

func (m clusterTUIModel) Init() tea.Cmd {
	if !m.fetchHosts || m.fetcher == nil {
		return nil
	}
	return m.hostsCmd()
}

func (m clusterTUIModel) hostsCmd() tea.Cmd {
	fetcher := m.fetcher
	campusID := m.campusID
	parentCtx := m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
		defer cancel()
		hosts, _ := fetcher.GetCampusKnownHosts(ctx, campusID)
		return clusterHostsMsg{hosts: hosts}
	}
}

// rebuildGrids redraws the grids from the current locations and hosts, keeping the cursor on
// the same desk even when rows are added before it.
func (m *clusterTUIModel) rebuildGrids() {
	name := ""
	if m.clusterIdx >= 0 && m.clusterIdx < len(m.grids) {
		name = m.grids[m.clusterIdx].Name
	}
	desk, hadDesk := m.selectedSeat()

	m.grids = buildClusterGridsWithHosts(m.locations, m.knownHosts)
	for i, g := range m.grids {
		if name == "" || !strings.EqualFold(g.Name, name) {
			continue
		}
		m.clusterIdx = i
		if hadDesk && desk.Row > 0 {
			m.rowCursor = desk.Row - g.MinRow
		}
		break
	}
	m.clampCursors()
	m.ensureVisible()
}

func (m clusterTUIModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		m.ensureVisible()
		return m, nil

	case clusterRefreshMsg:
		m.refreshing = false
		if msg.err != nil {
			m.statusNote = "Refresh failed: " + cleanAPIMessage(msg.err.Error())
			return m, nil
		}
		m.locations = msg.locations
		m.rebuildGrids()
		m.lastUpdated = msg.at
		m.statusNote = fmt.Sprintf("Refreshed at %s.", msg.at.Format("15:04:05"))

		if len(m.grids) == 0 {
			m.rowOffset, m.seatOffset = 0, 0
		}
		return m, nil

	case clusterHostsMsg:
		if len(msg.hosts) == 0 {
			return m, nil
		}
		m.knownHosts = msg.hosts
		m.rebuildGrids()
		if m.wantCluster != "" {
			for i, g := range m.grids {
				if strings.EqualFold(g.Name, m.wantCluster) {
					m.clusterIdx = i
					m.statusNote = ""
					m.focusFirstOccupiedInCurrent()
					m.ensureVisible()
					break
				}
			}
			m.wantCluster = ""
		}
		return m, nil

	case clusterDetailMsg:
		if !m.detailOpen || !strings.EqualFold(msg.login, m.detailLogin) {
			return m, nil
		}
		m.detailLoading = false
		if msg.err != nil {
			m.detailErr = cleanAPIMessage(msg.err.Error())
			return m, nil
		}
		m.detailData = msg.data
		m.detailCache[strings.ToLower(msg.login)] = msg.data
		return m, nil

	case tea.KeyMsg:
		if m.detailOpen {
			return m.handleDetailKey(msg)
		}
		return m.handleGridKey(msg)
	}
	return m, nil
}

func (m clusterTUIModel) handleDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC:
		return m, tea.Quit
	case tea.KeyEsc, tea.KeyBackspace, tea.KeyEnter:
		m.closeDetail()
		return m, nil
	case tea.KeyRunes:
		switch string(msg.Runes) {
		case "q":
			return m, tea.Quit
		case "b":
			m.closeDetail()
			return m, nil
		case "o":
			m.openStudentInBrowser(m.detailLogin)
			return m, nil
		case "c":
			return m.startChat(m.detailLogin)
		}
	}
	return m, nil
}

func (m *clusterTUIModel) closeDetail() {
	m.detailOpen = false
	m.detailLoading = false
	m.detailErr = ""
	m.detailData = nil
	m.detailLogin = ""
}

func (m *clusterTUIModel) openStudentInBrowser(login string) {
	login = strings.TrimSpace(login)
	if login == "" {
		m.statusNote = "Select an occupied desk to open their Intra profile."
		return
	}
	if m.openURL == nil {
		m.statusNote = "Browser launcher is not available."
		return
	}
	target := "https://profile.intra.42.fr/users/" + url.PathEscape(login)
	if err := m.openURL(target); err != nil {
		m.statusNote = "Could not open browser: " + err.Error()
		return
	}
	m.statusNote = fmt.Sprintf("Opened @%s in browser.", login)
}

// startChat leaves the map to open a direct conversation; messaging yourself is ignored.
func (m clusterTUIModel) startChat(login string) (tea.Model, tea.Cmd) {
	if login == "" || strings.EqualFold(login, m.myLogin) {
		return m, nil
	}
	m.chatLogin = login
	return m, tea.Quit
}

func (m clusterTUIModel) handleGridKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.statusNote = ""
	m.wantCluster = "" // the user is navigating; do not move the view later

	switch msg.Type {
	case tea.KeyCtrlC, tea.KeyEsc:
		return m, tea.Quit
	case tea.KeyUp:
		m.moveCursor(-1, 0)
		return m, nil
	case tea.KeyDown:
		m.moveCursor(1, 0)
		return m, nil
	case tea.KeyLeft:
		m.moveCursor(0, -1)
		return m, nil
	case tea.KeyRight:
		m.moveCursor(0, 1)
		return m, nil
	case tea.KeyTab, tea.KeyPgDown:
		m.switchCluster(1)
		return m, nil
	case tea.KeyShiftTab, tea.KeyPgUp:
		m.switchCluster(-1)
		return m, nil
	case tea.KeyHome:
		m.jumpToUser(m.myLogin, "You are not currently seated at a cluster desk.")
		return m, nil
	case tea.KeyEnter:
		return m.openSelectedDetail()
	case tea.KeyRunes:
		key := string(msg.Runes)
		switch key {
		case "q":
			return m, tea.Quit
		case "k":
			m.moveCursor(-1, 0)
		case "j":
			m.moveCursor(1, 0)
		case "h":
			m.moveCursor(0, -1)
		case "l":
			m.moveCursor(0, 1)
		case "[":
			m.switchCluster(-1)
		case "]":
			m.switchCluster(1)
		case "z", "+", "-":
			if key == "-" {
				m.densityMode = (m.densityMode + 4) % 5
			} else {
				m.densityMode = m.densityMode.Next()
			}
			m.ensureVisible()
			layout := m.activeLayout()
			if m.densityMode == densityAuto {
				m.statusNote = fmt.Sprintf("Zoom: auto (%s)", layout.Density.Label())
			} else {
				m.statusNote = fmt.Sprintf("Zoom: %s", m.densityMode.Label())
			}
		case "o":
			if cell, ok := m.selectedSeat(); ok && cell.Location != nil {
				m.openStudentInBrowser(cell.Location.User.Login)
			} else {
				m.statusNote = "Select an occupied desk to open their Intra profile."
			}
		case "c":
			if cell, ok := m.selectedSeat(); ok && cell.Location != nil {
				return m.startChat(cell.Location.User.Login)
			}
		case "m":
			m.jumpToUser(m.myLogin, "You are not currently seated at a cluster desk.")
		case "f":
			if m.findLogin == "" {
				m.statusNote = "Use 'intra cluster <login>' to highlight a student."
			} else {
				m.jumpToUser(m.findLogin, fmt.Sprintf("Student %q is not currently seated.", m.findLogin))
			}
		case "r":
			if m.fetcher == nil || m.refreshing {
				return m, nil
			}
			m.refreshing = true
			m.statusNote = "Refreshing active cluster sessions..."
			return m, m.refreshCmd()
		default:
			if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
				idx := int(key[0] - '1')
				if idx < len(m.grids) {
					m.clusterIdx = idx
					m.rowOffset, m.seatOffset = 0, 0
					m.focusFirstOccupiedInCurrent()
					m.ensureVisible()
				}
			}
		}
	}
	return m, nil
}

func (m *clusterTUIModel) jumpToUser(login, missingMsg string) {
	if login == "" {
		m.statusNote = missingMsg
		return
	}
	if ci, ri, si, ok := findUserInGrids(m.grids, login); ok {
		m.clusterIdx, m.rowCursor, m.seatCursor = ci, ri, si
		m.ensureVisible()
		return
	}
	m.statusNote = missingMsg
}

func (m *clusterTUIModel) switchCluster(delta int) {
	if len(m.grids) == 0 {
		return
	}
	m.clusterIdx = (m.clusterIdx + delta + len(m.grids)) % len(m.grids)
	m.rowOffset, m.seatOffset = 0, 0
	m.focusFirstOccupiedInCurrent()
	m.ensureVisible()
}

func (m *clusterTUIModel) moveCursor(dRow, dSeat int) {
	if m.clusterIdx < 0 || m.clusterIdx >= len(m.grids) {
		return
	}
	g := m.grids[m.clusterIdx]
	if g.MaxRow <= 0 || g.MaxSeat <= 0 {
		return
	}
	m.rowCursor = clampInt(m.rowCursor+dRow, 0, g.MaxRow-1)
	m.seatCursor = clampInt(m.seatCursor+dSeat, 0, g.MaxSeat-1)
	m.ensureVisible()
}

func (m *clusterTUIModel) clampCursors() {
	if len(m.grids) == 0 {
		m.clusterIdx, m.rowCursor, m.seatCursor = 0, 0, 0
		return
	}
	m.clusterIdx = clampInt(m.clusterIdx, 0, len(m.grids)-1)
	g := m.grids[m.clusterIdx]
	if g.MaxRow > 0 {
		m.rowCursor = clampInt(m.rowCursor, 0, g.MaxRow-1)
	} else {
		m.rowCursor = 0
	}
	if g.MaxSeat > 0 {
		m.seatCursor = clampInt(m.seatCursor, 0, g.MaxSeat-1)
	} else {
		m.seatCursor = 0
	}
}

func (m clusterTUIModel) visibleGridRows(layout gridLayout) int {
	avail := m.height - clusterChromeRows
	rows := avail / maxInt(layout.CellHeight, 1)
	if rows < 1 {
		rows = 1
	}
	return rows
}

func (m clusterTUIModel) visibleGridCols(layout gridLayout) int {
	avail := maxInt(m.width, clusterMinWidth) - layout.RowLabelW - 1
	cols := (avail + layout.Gap) / maxInt(layout.Pitch(), 1)
	if cols < 1 {
		cols = 1
	}
	return cols
}

func (m *clusterTUIModel) ensureVisible() {
	if m.clusterIdx < 0 || m.clusterIdx >= len(m.grids) {
		return
	}
	g := m.grids[m.clusterIdx]
	layout := m.activeLayout()

	visRows := m.visibleGridRows(layout)
	if m.rowCursor < m.rowOffset {
		m.rowOffset = m.rowCursor
	} else if m.rowCursor >= m.rowOffset+visRows {
		m.rowOffset = m.rowCursor - visRows + 1
	}
	maxRowOff := g.MaxRow - visRows
	if maxRowOff < 0 {
		maxRowOff = 0
	}
	m.rowOffset = clampInt(m.rowOffset, 0, maxRowOff)

	visCols := m.visibleGridCols(layout)
	if m.seatCursor < m.seatOffset {
		m.seatOffset = m.seatCursor
	} else if m.seatCursor >= m.seatOffset+visCols {
		m.seatOffset = m.seatCursor - visCols + 1
	}
	maxSeatOff := g.MaxSeat - visCols
	if maxSeatOff < 0 {
		maxSeatOff = 0
	}
	m.seatOffset = clampInt(m.seatOffset, 0, maxSeatOff)
}

func (m clusterTUIModel) selectedSeat() (clusterSeat, bool) {
	if m.clusterIdx < 0 || m.clusterIdx >= len(m.grids) {
		return clusterSeat{}, false
	}
	g := m.grids[m.clusterIdx]
	if m.rowCursor < 0 || m.rowCursor >= len(g.Seats) {
		return clusterSeat{}, false
	}
	row := g.Seats[m.rowCursor]
	if m.seatCursor < 0 || m.seatCursor >= len(row) {
		return clusterSeat{}, false
	}
	return row[m.seatCursor], true
}

func (m clusterTUIModel) openSelectedDetail() (tea.Model, tea.Cmd) {
	cell, ok := m.selectedSeat()
	if !ok || cell.Location == nil {
		m.statusNote = "Selected desk is empty."
		return m, nil
	}

	login := cell.Location.User.Login
	m.detailOpen = true
	m.detailLogin = login
	m.detailHost = cell.Host
	m.detailBeginAt = cell.Location.BeginAt
	m.detailErr = ""

	if cached, hit := m.detailCache[strings.ToLower(login)]; hit {
		m.detailLoading = false
		m.detailData = cached
		return m, nil
	}

	if m.fetcher == nil {
		m.detailLoading = false
		m.detailErr = "API client is not available."
		return m, nil
	}

	m.detailLoading = true
	m.detailData = nil
	return m, m.fetchDetailCmd(login, cell.Host, cell.Location.BeginAt)
}

func (m clusterTUIModel) refreshCmd() tea.Cmd {
	fetcher := m.fetcher
	campusID := m.campusID
	parentCtx := m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parentCtx, 25*time.Second)
		defer cancel()
		fetcher.InvalidateCampusLocationsCache(campusID)
		locs, err := fetcher.GetCampusActiveLocations(ctx, campusID)
		if err != nil {
			return clusterRefreshMsg{err: err}
		}
		return clusterRefreshMsg{
			locations: locs,
			at:        time.Now(),
		}
	}
}

func (m clusterTUIModel) fetchDetailCmd(login, host string, beginAt time.Time) tea.Cmd {
	fetcher := m.fetcher
	parentCtx := m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parentCtx, 20*time.Second)
		defer cancel()
		user, err := fetcher.GetUser(ctx, login)
		if err != nil {
			return clusterDetailMsg{login: login, err: err}
		}
		coalitions, locStats, _ := fetchProfileExtras(ctx, fetcher, user.ID, coalitionWait)
		return clusterDetailMsg{
			login: login,
			data: &clusterDetailData{
				User:       user,
				Coalitions: coalitions,
				LocStats:   locStats,
				Host:       host,
				BeginAt:    beginAt,
			},
		}
	}
}

func (m clusterTUIModel) View() string {
	if m.detailOpen {
		return m.renderDetailView()
	}
	return m.renderGridView()
}

func (m clusterTUIModel) renderDetailView() string {
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})

	var lines []string
	sessionInfo := fmt.Sprintf("Desk: %s", m.detailHost)
	if !m.detailBeginAt.IsZero() {
		sessionInfo += fmt.Sprintf(" · online %s (since %s)", formatSessionAge(time.Since(m.detailBeginAt)), m.detailBeginAt.Local().Format("15:04"))
	}
	lines = append(lines, accentStyle.Render("STUDENT DETAIL")+"  "+mutedStyle.Render(sessionInfo))
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", clampInt(m.width, clusterMinWidth, maxProfileWidth))))

	switch {
	case m.detailLoading:
		lines = append(lines, "", mutedStyle.Render(fmt.Sprintf("Loading profile and logtime for @%s...", m.detailLogin)))
	case m.detailErr != "":
		lines = append(lines, "", errStyle.Render("Could not load student details: "+m.detailErr))
	case m.detailData != nil && m.detailData.User != nil:
		cardWidth := clampInt(m.width-2, minProfileWidth, maxProfileWidth)
		lines = append(lines, renderProfileCard(m.detailData.User, m.detailData.Coalitions, m.detailData.LocStats, nil, false, cardWidth, time.Now()))
	}

	if m.statusNote != "" {
		lines = append(lines, "", mutedStyle.Render(m.statusNote))
	}
	lines = append(lines, "", renderCLIKeyBar([]cliKeyHint{
		{"c", i18n.T("chat.key.dm")},
		{"o", i18n.T("tui.key.open")},
		{"Esc", i18n.T("tui.key.back")},
		{"q", i18n.T("tui.key.quit")},
	}, maxInt(m.width, clusterMinWidth)))
	return strings.Join(lines, "\n")
}

func (m clusterTUIModel) renderGridView() string {
	width := maxInt(m.width, clusterMinWidth)

	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	activeTabStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	boldStyle := lipgloss.NewStyle().Bold(true)

	totalActive := 0
	for _, g := range m.grids {
		totalActive += g.ActiveCount
	}

	layout := m.activeLayout()
	zoomTag := layout.Density.Label()
	if m.densityMode == densityAuto {
		zoomTag = "auto:" + zoomTag
	}

	var lines []string

	// 1. Header line
	titleLeft := accentStyle.Render(strings.ToUpper(m.campusName)+" CLUSTERS") + " " +
		mutedStyle.Render(fmt.Sprintf("(%d active)", totalActive))
	rightMeta := mutedStyle.Render(fmt.Sprintf("%s · %s", zoomTag, m.lastUpdated.Format("15:04:05")))
	if m.refreshing {
		rightMeta = activeTabStyle.Render("refreshing...")
	}
	gap := maxInt(width-lipgloss.Width(titleLeft)-lipgloss.Width(rightMeta), 2)
	lines = append(lines, truncateStyledLine(titleLeft+strings.Repeat(" ", gap)+rightMeta, width))

	// 2. Cluster tabs
	if len(m.grids) == 0 {
		lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
		lines = append(lines, "", mutedStyle.Render("No active students found in your campus right now."))
		lines = append(lines, "", mutedStyle.Render("r: refresh   q: quit"))
		return strings.Join(lines, "\n")
	}

	var tabs []string
	for i, g := range m.grids {
		label := fmt.Sprintf("%s (%d)", strings.ToUpper(g.Name), g.ActiveCount)
		if i == m.clusterIdx {
			tabs = append(tabs, activeTabStyle.Render("["+label+"]"))
		} else {
			tabs = append(tabs, mutedStyle.Render(" "+label+" "))
		}
	}
	lines = append(lines, truncateStyledLine(strings.Join(tabs, " "), width))
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))

	// 3. Dynamic grid viewport
	g := m.grids[m.clusterIdx]
	visRows := m.visibleGridRows(layout)
	visCols := m.visibleGridCols(layout)

	rowEnd := min(m.rowOffset+visRows, g.MaxRow)
	seatEnd := min(m.seatOffset+visCols, g.MaxSeat)

	myLower := strings.ToLower(m.myLogin)
	targetLower := strings.ToLower(m.findLogin)
	now := time.Now()

	for ri := m.rowOffset; ri < rowEnd; ri++ {
		row := g.Seats[ri]
		rowPrefix := strings.ToUpper(g.RowPrefix)
		if rowPrefix == "" {
			rowPrefix = "R"
		}
		rowNum := ri + 1
		if len(row) > 0 {
			rowNum = row[0].Row
		}
		labelText := truncatePad(fmt.Sprintf("%s%d", rowPrefix, rowNum), layout.RowLabelW)
		if layout.CellHeight >= 4 {
			labelText = "\n" + labelText
		}
		rowLabel := mutedStyle.Render(labelText)

		parts := make([]string, 0, (seatEnd-m.seatOffset)*2+2)
		parts = append(parts, rowLabel, " ")

		for si := m.seatOffset; si < seatEnd; si++ {
			if si > m.seatOffset && layout.Gap > 0 {
				parts = append(parts, strings.Repeat(" ", layout.Gap))
			}
			cell := row[si]
			state := seatRenderState{
				Selected: ri == m.rowCursor && si == m.seatCursor,
				Now:      now,
			}
			if cell.Location != nil {
				loginLower := strings.ToLower(cell.Location.User.Login)
				state.IsMe = myLower != "" && loginLower == myLower
				state.IsTarget = targetLower != "" && loginLower == targetLower
			}
			parts = append(parts, renderSeatCell(cell, g.Name, state, layout))
		}
		joined := lipgloss.JoinHorizontal(lipgloss.Top, parts...)
		for _, subLine := range strings.Split(joined, "\n") {
			lines = append(lines, truncateStyledLine(subLine, width))
		}
	}

	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))

	// 4. Status bar
	if m.statusNote != "" {
		lines = append(lines, warnStyle.Render(truncateRunes(m.statusNote, width)))
	} else if cell, ok := m.selectedSeat(); ok {
		var status string
		if cell.Location != nil {
			age := ""
			if !cell.Location.BeginAt.IsZero() {
				age = " · online " + formatSessionAge(now.Sub(cell.Location.BeginAt))
			}
			name := ""
			if dn := strings.TrimSpace(cell.Location.User.DisplayName); dn != "" {
				name = " (" + dn + ")"
			}
			status = fmt.Sprintf("%s · %s%s%s", boldStyle.Render(cell.Host), boldStyle.Render("@"+cell.Location.User.Login), mutedStyle.Render(name), mutedStyle.Render(age))
		} else {
			status = fmt.Sprintf("%s · %s", boldStyle.Render(cell.Host), mutedStyle.Render("empty"))
		}
		scrollHint := fmt.Sprintf("rows %d-%d/%d · seats %d-%d/%d",
			m.rowOffset+1, rowEnd, g.MaxRow,
			m.seatOffset+1, seatEnd, g.MaxSeat,
		)
		sGap := maxInt(width-lipgloss.Width(status)-lipgloss.Width(scrollHint), 2)
		lines = append(lines, truncateStyledLine(status+strings.Repeat(" ", sGap)+mutedStyle.Render(scrollHint), width))
	}

	// 5. Minimal two-tone key guide
	lines = append(lines, renderCLIKeyBar([]cliKeyHint{
		{"↑↓←→", i18n.T("tui.key.move")},
		{"Tab", i18n.T("tui.key.cluster")},
		{"Enter", i18n.T("tui.key.details")},
		{"c", i18n.T("chat.key.dm")},
		{"o", i18n.T("tui.key.open")},
		{"z", i18n.T("tui.key.zoom")},
		{"m", i18n.T("tui.key.me")},
		{"r", i18n.T("tui.key.refresh")},
		{"q", i18n.T("tui.key.quit")},
	}, width))

	return strings.Join(lines, "\n")
}

type cliKeyHint struct {
	Key   string
	Label string
}

func renderCLIKeyBar(hints []cliKeyHint, width int) string {
	keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	labelStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#4B5563", Dark: "#9CA3AF"})
	sepStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9CA3AF", Dark: "#484F58"})
	sep := sepStyle.Render(" · ")
	sepW := lipgloss.Width(sep)

	formatItem := func(h cliKeyHint) string {
		return keyStyle.Render(h.Key) + " " + labelStyle.Render(h.Label)
	}
	if len(hints) == 0 {
		return ""
	}

	last := formatItem(hints[len(hints)-1])
	lastW := lipgloss.Width(last)

	var kept []string
	usedW := 0
	for i := 0; i < len(hints)-1; i++ {
		part := formatItem(hints[i])
		partW := lipgloss.Width(part)
		needed := partW
		if len(kept) > 0 {
			needed += sepW
		}
		if usedW+needed+sepW+lastW > width {
			break
		}
		kept = append(kept, part)
		usedW += needed
	}
	kept = append(kept, last)
	return truncateStyledLine(strings.Join(kept, sep), width)
}

func formatSessionAge(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	mins := int(d.Minutes())
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	hours := mins / 60
	remMins := mins % 60
	if remMins == 0 {
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dh %dm", hours, remMins)
}

func detectClusterTerminalWidth(out io.Writer) int {
	if f, ok := out.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		if w, _, err := term.GetSize(int(f.Fd())); err == nil && w > 0 {
			return maxInt(w, clusterMinWidth)
		}
	}
	if cols := strings.TrimSpace(os.Getenv("COLUMNS")); cols != "" {
		if w, err := strconv.Atoi(cols); err == nil && w > 0 {
			return maxInt(w, clusterMinWidth)
		}
	}
	return clusterDefaultWidth
}

func runClusterTUI(
	ctx context.Context,
	client *api.Client,
	campusID int,
	campusName, myLogin, findLogin, clusterFilter string,
	locations []api.Location,
	knownHosts []string,
	hostsFresh bool,
	out io.Writer,
) (chatLogin string, err error) {
	width := clusterDefaultWidth
	height := defaultViewHeight
	if f, ok := out.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		if w, h, err := term.GetSize(int(f.Fd())); err == nil && w > 0 && h > 0 {
			width, height = w, h
		}
	} else if term.IsTerminal(int(os.Stdout.Fd())) {
		if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 && h > 0 {
			width, height = w, h
		}
	}

	defer pauseGlobalSpinner()()
	grids := buildClusterGridsWithHosts(locations, knownHosts)
	model := newClusterTUIModel(ctx, client, campusID, campusName, myLogin, findLogin, clusterFilter, grids, width, height, time.Now())
	model.locations = locations
	model.knownHosts = knownHosts
	model.fetchHosts = !hostsFresh
	final, err := tea.NewProgram(model, tea.WithAltScreen()).Run()
	if fm, ok := final.(clusterTUIModel); ok {
		chatLogin = fm.chatLogin
	}
	return chatLogin, err
}
