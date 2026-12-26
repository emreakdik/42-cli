package cli

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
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
	peerFilterAll = iota
	peerFilterOnline
	peerFilterSolo
)

// peerDetailFetcher abstracts the API calls needed to inspect a candidate's profile card.
type peerDetailFetcher interface {
	GetUser(ctx context.Context, loginOrID string) (*api.User, error)
	GetUserCoalitions(ctx context.Context, userID int) ([]api.Coalition, error)
	GetUserLocationStats(ctx context.Context, userID int) (map[string]string, error)
}

type peerDetailData struct {
	User       *api.User
	Coalitions []api.Coalition
	LocStats   map[string]string
}

type peerDetailMsg struct {
	login string
	data  *peerDetailData
	err   error
}

type peersTUIModel struct {
	ctx         context.Context
	fetcher     peerDetailFetcher
	openURL     func(string) error
	projectName string
	campusName  string
	maxPeople   int
	all         []peerCandidate
	filterMode  int

	cursor     int
	offset     int
	width      int
	height     int
	now        time.Time
	statusNote string
	chatLogin  string // set when the user leaves this screen to message someone
	chatRoom   bool   // set when the user leaves this screen for the project room

	detailOpen    bool
	detailLoading bool
	detailPeer    peerCandidate
	detailErr     string
	detailData    *peerDetailData
	detailCache   map[string]*peerDetailData
}

func newPeersTUIModel(
	ctx context.Context,
	fetcher peerDetailFetcher,
	projectName, campusName string,
	maxPeople int,
	candidates []peerCandidate,
	width, height int,
	now time.Time,
) peersTUIModel {
	if width < clusterMinWidth {
		width = clusterDefaultWidth
	}
	if height <= 0 {
		height = defaultViewHeight
	}
	return peersTUIModel{
		ctx:         ctx,
		fetcher:     fetcher,
		openURL:     auth.OpenBrowser,
		projectName: projectName,
		campusName:  campusName,
		maxPeople:   maxPeople,
		all:         candidates,
		width:       width,
		height:      height,
		now:         now,
		detailCache: make(map[string]*peerDetailData),
	}
}

func (m peersTUIModel) filtered() []peerCandidate {
	if m.filterMode == peerFilterAll {
		return m.all
	}
	var out []peerCandidate
	for _, c := range m.all {
		switch m.filterMode {
		case peerFilterOnline:
			if c.Host != "" {
				out = append(out, c)
			}
		case peerFilterSolo:
			if c.Status == "searching_a_group" {
				out = append(out, c)
			}
		}
	}
	return out
}

func (m peersTUIModel) filterLabel() string {
	switch m.filterMode {
	case peerFilterOnline:
		return i18n.T("peers.summary.online")
	case peerFilterSolo:
		return i18n.T("peers.status.searching")
	default:
		return "all"
	}
}

func (m peersTUIModel) Init() tea.Cmd {
	return nil
}

func (m peersTUIModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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

	case peerDetailMsg:
		if !m.detailOpen || !strings.EqualFold(msg.login, m.detailPeer.Login) {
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
		return m.handleListKey(msg)
	}
	return m, nil
}

func (m peersTUIModel) handleDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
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
			m.openPeerInBrowser(m.detailPeer.Login)
			return m, nil
		case "c":
			m.chatLogin = m.detailPeer.Login
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m *peersTUIModel) closeDetail() {
	m.detailOpen = false
	m.detailLoading = false
	m.detailErr = ""
	m.detailData = nil
	m.statusNote = ""
}

func (m peersTUIModel) handleListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.statusNote = ""
	switch msg.Type {
	case tea.KeyCtrlC, tea.KeyEsc:
		return m, tea.Quit
	case tea.KeyUp, tea.KeyCtrlP:
		m.moveCursor(-1)
		return m, nil
	case tea.KeyDown, tea.KeyCtrlN:
		m.moveCursor(1)
		return m, nil
	case tea.KeyPgUp:
		m.moveCursor(-5)
		return m, nil
	case tea.KeyPgDown:
		m.moveCursor(5)
		return m, nil
	case tea.KeyEnter:
		return m.openSelectedDetail()
	case tea.KeyRunes:
		switch string(msg.Runes) {
		case "q":
			return m, tea.Quit
		case "k":
			m.moveCursor(-1)
		case "j":
			m.moveCursor(1)
		case "f":
			m.filterMode = (m.filterMode + 1) % 3
			m.cursor = 0
			m.offset = 0
			m.ensureVisible()
		case "o":
			if peer, ok := m.selectedPeer(); ok {
				m.openPeerInBrowser(peer.Login)
			}
		case "p":
			m.chatRoom = true
			return m, tea.Quit
		case "c":
			if peer, ok := m.selectedPeer(); ok {
				m.chatLogin = peer.Login
				return m, tea.Quit
			}
		}
	}
	return m, nil
}

func (m *peersTUIModel) openPeerInBrowser(login string) {
	login = strings.TrimSpace(login)
	if login == "" || m.openURL == nil {
		return
	}
	target := "https://profile.intra.42.fr/users/" + url.PathEscape(login)
	if err := m.openURL(target); err != nil {
		m.statusNote = "Could not open browser: " + err.Error()
		return
	}
	m.statusNote = fmt.Sprintf("Opened @%s in browser.", login)
}

func (m peersTUIModel) selectedPeer() (peerCandidate, bool) {
	list := m.filtered()
	if len(list) == 0 || m.cursor < 0 || m.cursor >= len(list) {
		return peerCandidate{}, false
	}
	return list[m.cursor], true
}

func (m *peersTUIModel) moveCursor(delta int) {
	list := m.filtered()
	if len(list) == 0 {
		m.cursor, m.offset = 0, 0
		return
	}
	m.cursor = clampInt(m.cursor+delta, 0, len(list)-1)
	m.ensureVisible()
}

func (m peersTUIModel) visibleRows() int {
	rows := m.height - 7
	if rows < 4 {
		rows = 4
	}
	return rows
}

func (m *peersTUIModel) ensureVisible() {
	list := m.filtered()
	vis := m.visibleRows()
	if m.cursor < m.offset {
		m.offset = m.cursor
	} else if m.cursor >= m.offset+vis {
		m.offset = m.cursor - vis + 1
	}
	maxOff := maxInt(len(list)-vis, 0)
	m.offset = clampInt(m.offset, 0, maxOff)
}

func (m peersTUIModel) openSelectedDetail() (tea.Model, tea.Cmd) {
	peer, ok := m.selectedPeer()
	if !ok {
		return m, nil
	}
	m.detailOpen = true
	m.detailPeer = peer
	m.detailErr = ""
	m.statusNote = ""

	if cached, hit := m.detailCache[strings.ToLower(peer.Login)]; hit {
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
	return m, m.fetchDetailCmd(peer.Login)
}

func (m peersTUIModel) fetchDetailCmd(login string) tea.Cmd {
	fetcher := m.fetcher
	parentCtx := m.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parentCtx, 20*time.Second)
		defer cancel()
		user, err := fetcher.GetUser(ctx, login)
		if err != nil {
			return peerDetailMsg{login: login, err: err}
		}
		coals, _ := fetcher.GetUserCoalitions(ctx, user.ID)
		stats, _ := fetcher.GetUserLocationStats(ctx, user.ID)
		return peerDetailMsg{
			login: login,
			data: &peerDetailData{
				User:       user,
				Coalitions: coals,
				LocStats:   stats,
			},
		}
	}
}

func (m peersTUIModel) View() string {
	if m.detailOpen {
		return m.renderDetailView()
	}
	return m.renderListView()
}

func (m peersTUIModel) renderDetailView() string {
	width := maxInt(m.width, clusterMinWidth)
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})

	var meta []string
	meta = append(meta, m.projectName)
	if m.detailPeer.Host != "" {
		meta = append(meta, "● "+m.detailPeer.Host)
	}
	if m.detailPeer.Status == "searching_a_group" {
		meta = append(meta, i18n.T("peers.status.searching"))
	} else {
		meta = append(meta, i18n.T("peers.status.open_team"))
	}

	var lines []string
	lines = append(lines, accentStyle.Render("PEER PROFILE")+"  "+mutedStyle.Render(strings.Join(meta, " · ")))
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", clampInt(width, clusterMinWidth, maxProfileWidth))))

	switch {
	case m.detailLoading:
		lines = append(lines, "", mutedStyle.Render(fmt.Sprintf("Loading @%s...", m.detailPeer.Login)))
	case m.detailErr != "":
		lines = append(lines, "", errStyle.Render(m.detailErr))
	case m.detailData != nil && m.detailData.User != nil:
		cardW := clampInt(width-2, minProfileWidth, maxProfileWidth)
		lines = append(lines, renderProfileCard(m.detailData.User, m.detailData.Coalitions, m.detailData.LocStats, nil, false, cardW, time.Now()))
	}

	if m.statusNote != "" {
		lines = append(lines, "", mutedStyle.Render(m.statusNote))
	}
	lines = append(lines, "", renderCLIKeyBar([]cliKeyHint{
		{"c", i18n.T("chat.key.dm")},
		{"o", i18n.T("tui.key.open")},
		{"Esc", i18n.T("tui.key.back")},
		{"q", i18n.T("tui.key.quit")},
	}, width))
	return strings.Join(lines, "\n")
}

func (m peersTUIModel) renderListView() string {
	width := clampInt(m.width, minProfileWidth, maxProfileWidth)

	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	boldStyle := lipgloss.NewStyle().Bold(true)
	okStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	pointerStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})

	list := m.filtered()
	onlineCount := 0
	for _, c := range m.all {
		if c.Host != "" {
			onlineCount++
		}
	}

	var lines []string
	title := fmt.Sprintf("%s  %s %s",
		accentStyle.Render("PEER FINDER"),
		boldStyle.Render(m.projectName),
		mutedStyle.Render("("+m.campusName+")"),
	)
	lines = append(lines, truncateStyledLine(title, width))

	summary := fmt.Sprintf("%d %s · %d %s · %s: %s",
		len(list), i18n.T("peers.summary.candidates"),
		onlineCount, i18n.T("peers.summary.online"),
		i18n.T("tui.key.filter"), m.filterLabel(),
	)
	if m.maxPeople > 1 {
		summary += fmt.Sprintf(" · max %d", m.maxPeople)
	}
	lines = append(lines, mutedStyle.Render(truncateRunes(summary, width)))
	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))

	vis := m.visibleRows()
	if len(list) == 0 {
		lines = append(lines, "", mutedStyle.Render("No candidates match the current filter. Press 'f' to cycle filter."))
	} else {
		end := min(m.offset+vis, len(list))
		for i := m.offset; i < end; i++ {
			c := list[i]
			pointer := "  "
			if i == m.cursor {
				pointer = pointerStyle.Render("❯ ")
			}

			var locBadge string
			if c.Host != "" {
				locBadge = okStyle.Render(truncatePad("● "+c.Host, 12))
			} else {
				locBadge = mutedStyle.Render(truncatePad("○ "+i18n.T("tui.label.offline"), 12))
			}

			loginPart := boldStyle.Render(truncatePad("@"+c.Login, 14))

			var statusBadge string
			if c.Status == "searching_a_group" {
				statusBadge = accentStyle.Render("● " + i18n.T("peers.status.searching"))
			} else {
				lbl := i18n.T("peers.status.open_team")
				if c.TeamMembers > 0 && c.MaxPeople > 0 {
					lbl = fmt.Sprintf("%s (%d/%d)", lbl, c.TeamMembers, c.MaxPeople)
				} else if c.TeamMembers > 0 {
					lbl = fmt.Sprintf("%s (%d)", lbl, c.TeamMembers)
				}
				statusBadge = warnStyle.Render("◐ " + lbl)
			}

			row := pointer + locBadge + " " + loginPart + " " + statusBadge
			if c.DisplayName != "" && width >= 70 {
				row += "  " + mutedStyle.Render(truncateRunes(c.DisplayName, maxInt(width-56, 12)))
			}
			if !c.UpdatedAt.IsZero() {
				agePart := mutedStyle.Render(formatRelativeAge(m.now.Sub(c.UpdatedAt)))
				gap := maxInt(width-lipgloss.Width(row)-lipgloss.Width(agePart), 2)
				if lipgloss.Width(row)+gap+lipgloss.Width(agePart) <= width {
					row += strings.Repeat(" ", gap) + agePart
				}
			}
			lines = append(lines, truncateStyledLine(row, width))
		}
	}

	lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	if m.statusNote != "" {
		lines = append(lines, okStyle.Render(truncateRunes(m.statusNote, width)))
	}
	lines = append(lines, renderCLIKeyBar([]cliKeyHint{
		{"↑↓", i18n.T("tui.key.select")},
		{"Enter", i18n.T("tui.key.details")},
		{"c", i18n.T("chat.key.dm")},
		{"p", i18n.T("chat.key.room")},
		{"o", i18n.T("tui.key.open")},
		{"f", i18n.T("tui.key.filter")},
		{"q", i18n.T("tui.key.quit")},
	}, width))

	return strings.Join(lines, "\n")
}

func runPeersTUI(
	ctx context.Context,
	client *api.Client,
	projectName, campusName string,
	maxPeople int,
	candidates []peerCandidate,
	out io.Writer,
) (chatLogin string, chatRoom bool, err error) {
	width := detectClusterTerminalWidth(out)
	height := defaultViewHeight
	if f, ok := out.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		if _, h, err := term.GetSize(int(f.Fd())); err == nil && h > 0 {
			height = h
		}
	} else if term.IsTerminal(int(os.Stdout.Fd())) {
		if _, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && h > 0 {
			height = h
		}
	}

	defer pauseGlobalSpinner()()
	model := newPeersTUIModel(ctx, client, projectName, campusName, maxPeople, candidates, width, height, time.Now())
	final, err := tea.NewProgram(model, tea.WithAltScreen()).Run()
	if fm, ok := final.(peersTUIModel); ok {
		chatLogin, chatRoom = fm.chatLogin, fm.chatRoom
	}
	return chatLogin, chatRoom, err
}
