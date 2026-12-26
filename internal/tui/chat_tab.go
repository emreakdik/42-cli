package tui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/emreakdik/42-cli/internal/chat"
	"github.com/emreakdik/42-cli/internal/i18n"
)

const (
	chatMaxMessages     = 500
	chatDefaultMaxChars = 500
	chatMaxRetryDelay   = 60 * time.Second
	chatLoginWidth      = 12
	chatSidebarWidth    = 18
)

// ChatSession is a live campus chat connection.
type ChatSession interface {
	Next() (chat.Event, error)
	Send(chat.Command) error
	Close()
}

// ChatService opens chat sessions and remembers whether the user opted in.
type ChatService interface {
	Joined() bool
	SetJoined(joined bool) error
	Connect(ctx context.Context) (ChatSession, error)
}

type chatPhase int

const (
	chatIdle chatPhase = iota
	chatConnecting
	chatOnline
	chatWaitingRetry
	chatStopped // permanent failure; only a manual refresh reconnects
)

type chatState struct {
	phase   chatPhase
	joined  bool
	gen     int // identifies the current connection; events from older ones are ignored
	session ChatSession
	retries int
	err     error

	login     string
	campus    string
	online    []string
	blocked   []string
	messages  []chat.Message
	retention time.Duration
	maxChars  int
	unread    int

	typing     bool
	input      string
	lastSent   string
	selectedID int64
	confirm    string // pending "block" or "report" on the selected message
}

type chatConnectedMsg struct {
	gen     int
	session ChatSession
	err     error
}

type chatEventMsg struct {
	gen   int
	event chat.Event
	err   error
}

type chatRetryMsg struct{ gen int }

type chatSendFailedMsg struct {
	gen  int
	body string
}

// connectChat starts a new connection and invalidates any previous one.
func (m DashboardModel) connectChat() (DashboardModel, tea.Cmd) {
	if m.ds.Chat == nil {
		return m, nil
	}
	if m.chat.session != nil {
		m.chat.session.Close()
		m.chat.session = nil
	}
	m.chat.gen++
	m.chat.phase = chatConnecting
	m.chat.err = nil
	gen, svc, ctx := m.chat.gen, m.ds.Chat, m.ctx
	return m, func() tea.Msg {
		s, err := svc.Connect(ctx)
		return chatConnectedMsg{gen: gen, session: s, err: err}
	}
}

func (m DashboardModel) openChatTab() (DashboardModel, tea.Cmd) {
	m.chat.unread = 0
	m.chat.confirm = ""
	if m.ds.Chat == nil {
		return m, nil
	}
	m.chat.typing = true
	m.chat.joined = m.ds.Chat.Joined()
	if m.chat.joined && m.chat.phase == chatIdle {
		return m.connectChat()
	}
	return m, nil
}

func waitChatEvent(gen int, s ChatSession) tea.Cmd {
	return func() tea.Msg {
		ev, err := s.Next()
		return chatEventMsg{gen: gen, event: ev, err: err}
	}
}

func (m DashboardModel) sendChat(cmd chat.Command) tea.Cmd {
	gen, s := m.chat.gen, m.chat.session
	return func() tea.Msg {
		if err := s.Send(cmd); err != nil {
			return chatSendFailedMsg{gen: gen, body: cmd.Body}
		}
		return nil
	}
}

func (m DashboardModel) chatDisconnected(err error) (DashboardModel, tea.Cmd) {
	m.chat.session = nil
	m.chat.err = err
	m.chat.online = nil
	m.chat.confirm = ""
	if chat.IsPermanent(err) {
		m.chat.phase = chatStopped
		return m, nil
	}
	m.chat.phase = chatWaitingRetry
	delay := chatMaxRetryDelay
	if m.chat.retries < 5 {
		delay = time.Duration(2<<m.chat.retries) * time.Second
	}
	m.chat.retries++
	gen := m.chat.gen
	return m, tea.Tick(delay, func(time.Time) tea.Msg { return chatRetryMsg{gen: gen} })
}

func (m DashboardModel) handleChatMsg(msg tea.Msg) (DashboardModel, tea.Cmd) {
	switch msg := msg.(type) {
	case chatConnectedMsg:
		if msg.gen != m.chat.gen {
			if msg.session != nil {
				msg.session.Close()
			}
			return m, nil
		}
		if msg.err != nil {
			return m.chatDisconnected(msg.err)
		}
		m.chat.session = msg.session
		return m, waitChatEvent(msg.gen, msg.session)

	case chatEventMsg:
		if msg.gen != m.chat.gen {
			return m, nil
		}
		if msg.err != nil {
			return m.chatDisconnected(msg.err)
		}
		m.applyChatEvent(msg.event)
		return m, waitChatEvent(msg.gen, m.chat.session)

	case chatRetryMsg:
		if msg.gen == m.chat.gen && m.chat.phase == chatWaitingRetry {
			return m.connectChat()
		}

	case chatSendFailedMsg:
		if msg.gen == m.chat.gen {
			m.restoreUnsent(msg.body)
			m.setStatus(i18n.T("chat.err.not_connected"), true)
		}
	}
	return m, nil
}

func (m *DashboardModel) applyChatEvent(ev chat.Event) {
	c := &m.chat
	switch ev.Type {
	case "welcome":
		c.phase = chatOnline
		c.retries = 0
		c.login = ev.Login
		c.campus = ev.Campus
		c.online = ev.Online
		c.blocked = ev.Blocked
		c.messages = ev.Messages
		c.retention = time.Duration(ev.RetentionHours * float64(time.Hour))
		c.maxChars = ev.MaxChars
	case "history":
		c.messages = ev.Messages
		c.blocked = ev.Blocked
	case "message":
		c.messages = append(c.messages, ev.Message)
		m.pruneChatMessages()
		if m.activeTab != tabChat && ev.Message.Login != c.login {
			c.unread++
		}
	case "join":
		if !containsString(c.online, ev.Login) {
			c.online = append(append([]string(nil), c.online...), ev.Login)
			sort.Strings(c.online)
		}
	case "leave":
		var rest []string
		for _, l := range c.online {
			if l != ev.Login {
				rest = append(rest, l)
			}
		}
		c.online = rest
	case "ok":
		if m.activeTab == tabChat {
			m.setStatus(i18n.T("chat.ok."+ev.Action, ev.Login), false)
		}
	case "error":
		if ev.Code == "rate_limited" || ev.Code == "too_long" {
			m.restoreUnsent(c.lastSent)
		}
		if m.activeTab == tabChat {
			m.setStatus(chatErrorText(ev.Code), true)
		}
	}
}

// pruneChatMessages drops messages past the room's retention so an open dashboard forgets them too.
func (m *DashboardModel) pruneChatMessages() {
	msgs := m.chat.messages
	start := maxInt(0, len(msgs)-chatMaxMessages)
	if m.chat.retention > 0 {
		cutoff := m.now().Add(-m.chat.retention)
		for start < len(msgs) && msgs[start].Time().Before(cutoff) {
			start++
		}
	}
	m.chat.messages = msgs[start:]
}

func (m *DashboardModel) restoreUnsent(body string) {
	if m.chat.input == "" {
		m.chat.input = body
	}
}

func (m *DashboardModel) setStatus(text string, isErr bool) {
	m.statusMsg = text
	m.statusErr = isErr
}

func chatErrorText(code string) string {
	switch code {
	case "rate_limited", "too_long", "unknown_user", "unknown_message", "self", "too_many_blocks":
		return i18n.T("chat.err." + code)
	}
	return i18n.T("chat.err.generic")
}

func chatConnectionErrorText(err error) string {
	switch {
	case errors.Is(err, chat.ErrOneClickRequired):
		return i18n.T("chat.err.one_click")
	case errors.Is(err, chat.ErrUnauthorized):
		return i18n.T("chat.err.unauthorized")
	case errors.Is(err, chat.ErrBanned):
		return i18n.T("chat.err.banned")
	case errors.Is(err, chat.ErrReplaced):
		return i18n.T("chat.err.replaced")
	case errors.Is(err, chat.ErrUnavailable):
		return i18n.T("chat.err.unavailable")
	case errors.Is(err, chat.ErrNoCampus):
		return i18n.T("chat.err.no_campus")
	}
	return i18n.T("chat.reconnecting")
}

// handleChatKey handles keys on the Chat tab. handled=false falls through to the global shortcuts.
func (m DashboardModel) handleChatKey(msg tea.KeyMsg) (_ DashboardModel, _ tea.Cmd, handled bool) {
	switch msg.Type {
	case tea.KeyCtrlC, tea.KeyTab, tea.KeyShiftTab:
		return m, nil, false
	}
	if m.ds.Chat == nil {
		return m, nil, false
	}
	if !m.chat.joined {
		if msg.Type != tea.KeyEnter {
			return m, nil, false
		}
		if err := m.ds.Chat.SetJoined(true); err != nil {
			m.setStatus(err.Error(), true)
			return m, nil, true
		}
		m.chat.joined = true
		m.chat.typing = true
		next, cmd := m.connectChat()
		return next, cmd, true
	}
	if m.chat.phase == chatStopped {
		return m, nil, false
	}
	if m.chat.confirm != "" {
		next, cmd := m.finishChatConfirm(string(msg.Runes) == "y")
		return next, cmd, true
	}
	if m.chat.typing {
		next, cmd := m.handleChatTyping(msg)
		return next, cmd, true
	}
	return m.handleChatBrowsing(msg)
}

func (m DashboardModel) handleChatTyping(msg tea.KeyMsg) (DashboardModel, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc, tea.KeyUp, tea.KeyPgUp:
		m.chat.typing = false
		m.chat.selectedID = 0
		if n := len(m.chat.messages); n > 0 {
			m.chat.selectedID = m.chat.messages[n-1].ID
		}
	case tea.KeyEnter:
		return m.submitChatInput()
	case tea.KeyBackspace:
		if r := []rune(m.chat.input); len(r) > 0 {
			m.chat.input = string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		m.chat.input = ""
	case tea.KeyCtrlW:
		trimmed := strings.TrimRight(m.chat.input, " ")
		m.chat.input = trimmed[:strings.LastIndex(trimmed, " ")+1]
	case tea.KeySpace:
		m.appendChatInput(" ")
	case tea.KeyRunes:
		m.appendChatInput(string(msg.Runes))
	}
	return m, nil
}

func (m *DashboardModel) appendChatInput(text string) {
	limit := m.chat.maxChars
	if limit <= 0 {
		limit = chatDefaultMaxChars
	}
	r := []rune(m.chat.input + chat.Clean(text))
	if len(r) > limit {
		r = r[:limit]
		m.setStatus(chatErrorText("too_long"), true)
	} else {
		m.setStatus("", false)
	}
	m.chat.input = string(r)
}

func (m DashboardModel) submitChatInput() (DashboardModel, tea.Cmd) {
	text := strings.TrimSpace(m.chat.input)
	if text == "" {
		return m, nil
	}
	fields := strings.Fields(text)
	switch {
	case fields[0] == "/leave":
		return m.leaveChat()
	case fields[0] == "/blocked":
		m.chat.input = ""
		if len(m.chat.blocked) == 0 {
			m.setStatus(i18n.T("chat.blocked_none"), false)
		} else {
			m.setStatus(i18n.T("chat.blocked_list", strings.Join(m.chat.blocked, ", ")), false)
		}
		return m, nil
	case strings.HasPrefix(text, "/") && !((fields[0] == "/block" || fields[0] == "/unblock") && len(fields) == 2):
		m.setStatus(i18n.T("chat.err.command"), true)
		return m, nil
	}
	if m.chat.phase != chatOnline {
		m.setStatus(i18n.T("chat.err.not_connected"), true)
		return m, nil
	}

	m.chat.input = ""
	m.setStatus("", false)
	if strings.HasPrefix(text, "/") {
		return m, m.sendChat(chat.Command{Type: fields[0][1:], Login: strings.TrimPrefix(fields[1], "@")})
	}
	m.chat.lastSent = text
	return m, m.sendChat(chat.Command{Type: "send", Body: text})
}

func (m DashboardModel) leaveChat() (DashboardModel, tea.Cmd) {
	if err := m.ds.Chat.SetJoined(false); err != nil {
		m.setStatus(err.Error(), true)
		return m, nil
	}
	if m.chat.session != nil {
		m.chat.session.Close()
	}
	m.chat = chatState{gen: m.chat.gen + 1}
	m.setStatus(i18n.T("chat.left"), false)
	return m, nil
}

func (m DashboardModel) handleChatBrowsing(msg tea.KeyMsg) (_ DashboardModel, _ tea.Cmd, handled bool) {
	key := msg.String()
	switch key {
	case "esc", "i", "enter":
		m.chat.typing = true
	case "up", "k":
		m.moveChatSelection(-1)
	case "down", "j":
		m.moveChatSelection(1)
	case "pgup":
		m.moveChatSelection(-5)
	case "pgdown":
		m.moveChatSelection(5)
	case "b", "x":
		sel, ok := m.selectedChatMessage()
		if !ok || m.chat.phase != chatOnline {
			return m, nil, true
		}
		if sel.Login == m.chat.login {
			m.setStatus(chatErrorText("self"), true)
			return m, nil, true
		}
		m.chat.confirm = map[string]string{"b": "block", "x": "report"}[key]
		m.setStatus(i18n.T("chat.confirm."+m.chat.confirm, sel.Login), false)
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m DashboardModel) finishChatConfirm(yes bool) (DashboardModel, tea.Cmd) {
	action := m.chat.confirm
	m.chat.confirm = ""
	m.setStatus("", false)
	sel, ok := m.selectedChatMessage()
	if !yes || !ok || m.chat.phase != chatOnline {
		return m, nil
	}
	if action == "report" {
		return m, m.sendChat(chat.Command{Type: "report", MessageID: sel.ID})
	}
	return m, m.sendChat(chat.Command{Type: "block", Login: sel.Login})
}

func (m DashboardModel) selectedChatIndex() int {
	for i, msg := range m.chat.messages {
		if msg.ID == m.chat.selectedID {
			return i
		}
	}
	return -1
}

func (m DashboardModel) selectedChatMessage() (chat.Message, bool) {
	if i := m.selectedChatIndex(); i >= 0 {
		return m.chat.messages[i], true
	}
	return chat.Message{}, false
}

// moveChatSelection moves the selection; stepping below the newest message returns to typing.
func (m *DashboardModel) moveChatSelection(delta int) {
	n := len(m.chat.messages)
	i := m.selectedChatIndex()
	if n == 0 || (delta > 0 && i == n-1) {
		m.chat.typing = true
		return
	}
	if i < 0 {
		i = n
	}
	m.chat.selectedID = m.chat.messages[clampInt(i+delta, 0, n-1)].ID
}

func (m DashboardModel) renderChatTab(width, bodyHeight int) []string {
	boldStyle := lipgloss.NewStyle().Bold(true)
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})

	paragraph := func(text string, st lipgloss.Style) []string {
		var out []string
		for _, l := range strings.Split(ansi.Wrap(text, maxInt(width-4, 10), ""), "\n") {
			out = append(out, "  "+st.Render(l))
		}
		return out
	}

	if m.ds.Chat == nil {
		return paragraph(i18n.T("chat.err.unavailable"), mutedStyle)
	}
	if !m.chat.joined {
		lines := []string{sectionHeader(i18n.T("chat.intro.title"), boldStyle, mutedStyle, width)}
		for _, key := range []string{"chat.intro.what", "chat.intro.privacy", "chat.intro.rules"} {
			lines = append(lines, paragraph(i18n.T(key), mutedStyle)...)
		}
		return append(lines, "", "  "+accentStyle.Render(i18n.T("chat.intro.join")))
	}

	title := i18n.T("chat.title")
	if m.chat.campus != "" {
		title = m.chat.campus
	}
	var state string
	switch m.chat.phase {
	case chatOnline:
		state = okStyle.Render("●") + " " + mutedStyle.Render(i18n.T("chat.online", len(m.chat.online)))
	case chatStopped, chatWaitingRetry:
		state = errStyle.Render("● " + chatConnectionErrorText(m.chat.err))
	default:
		state = mutedStyle.Render("○ " + i18n.T("chat.connecting"))
	}
	lines := []string{truncateStyledLine(" "+boldStyle.Render(title)+"  "+state, width)}

	inputLines := m.renderChatInput(width, accentStyle, mutedStyle)
	rows := maxInt(bodyHeight-len(lines)-len(inputLines), 1)

	feedWidth := width
	sidebar := width >= 80
	if sidebar {
		feedWidth = width - chatSidebarWidth - 3
	}
	feed := m.renderChatFeed(feedWidth, rows, accentStyle, boldStyle, mutedStyle)
	for i := 0; i < rows; i++ {
		row := ""
		if i < len(feed) {
			row = feed[i]
		}
		if sidebar {
			row = padStyledRight(row, feedWidth) + mutedStyle.Render(" │ ")
			switch {
			case i < len(m.chat.online) && i == rows-1 && len(m.chat.online) > rows:
				row += mutedStyle.Render(fmt.Sprintf("+%d", len(m.chat.online)-i))
			case i < len(m.chat.online):
				row += truncateRunes(m.chat.online[i], chatSidebarWidth)
			}
		}
		lines = append(lines, row)
	}
	return append(lines, inputLines...)
}

func (m DashboardModel) renderChatInput(width int, accentStyle, mutedStyle lipgloss.Style) []string {
	prompt := " > "
	if !m.chat.typing {
		return []string{mutedStyle.Render(truncateRunes(prompt+m.chat.input, width))}
	}
	if m.chat.input == "" {
		return []string{accentStyle.Render(prompt) + "█" + mutedStyle.Render(truncateRunes(" "+i18n.T("chat.placeholder"), maxInt(width-5, 0)))}
	}
	wrapped := strings.Split(ansi.Hardwrap(m.chat.input+"█", maxInt(width-4, 10), true), "\n")
	if len(wrapped) > 3 {
		wrapped = wrapped[len(wrapped)-3:]
	}
	for i := range wrapped {
		if i == 0 {
			wrapped[i] = accentStyle.Render(prompt) + wrapped[i]
		} else {
			wrapped[i] = "   " + wrapped[i]
		}
	}
	return wrapped
}

func (m DashboardModel) renderChatFeed(width, rows int, accentStyle, boldStyle, mutedStyle lipgloss.Style) []string {
	if len(m.chat.messages) == 0 {
		if m.chat.phase != chatOnline {
			return nil
		}
		return []string{"", "  " + mutedStyle.Render(truncateRunes(i18n.T("chat.empty"), width-2))}
	}

	const prefixWidth = 1 + 5 + 1 + chatLoginWidth + 1
	bodyWidth := maxInt(width-prefixWidth, 10)
	today := m.now().Format("2006-01-02")
	var lines []string
	selStart, selEnd := -1, -1
	for _, msg := range m.chat.messages {
		selected := !m.chat.typing && msg.ID == m.chat.selectedID
		loginStyle := boldStyle
		if msg.Login == m.chat.login {
			loginStyle = accentStyle
		}
		at := msg.Time()
		stamp := at.Format("15:04")
		if at.Format("2006-01-02") != today {
			stamp = at.Format("02/01")
		}
		marker := " "
		if selected {
			marker = accentStyle.Render("▌")
			selStart = len(lines)
		}
		for i, part := range strings.Split(ansi.Wrap(msg.Body, bodyWidth, ""), "\n") {
			prefix := strings.Repeat(" ", prefixWidth-1)
			if i == 0 {
				prefix = mutedStyle.Render(stamp) + " " + loginStyle.Render(truncatePad(msg.Login, chatLoginWidth)) + " "
			}
			lines = append(lines, marker+prefix+part)
		}
		if selected {
			selEnd = len(lines)
		}
	}

	start := maxInt(0, len(lines)-rows)
	if selStart >= 0 && selStart < start {
		start = selStart
	}
	end := minInt(len(lines), start+rows)
	if selEnd > end {
		end = selEnd
		start = maxInt(0, end-rows)
	}
	return lines[start:end]
}

func (m DashboardModel) chatKeyHints() []tuiKeyHint {
	tabs := tuiKeyHint{"Tab", i18n.T("tui.key.tabs")}
	quit := tuiKeyHint{"q", i18n.T("tui.key.quit")}
	switch {
	case m.ds.Chat == nil:
		return []tuiKeyHint{tabs, quit}
	case !m.chat.joined:
		return []tuiKeyHint{{"Enter", i18n.T("chat.key.join")}, tabs, quit}
	case m.chat.phase == chatStopped:
		return []tuiKeyHint{{"r", i18n.T("tui.key.refresh")}, tabs, quit}
	case m.chat.confirm != "":
		return []tuiKeyHint{{"y", i18n.T("chat.key.yes")}, {"Esc", i18n.T("chat.key.cancel")}}
	case m.chat.typing:
		return []tuiKeyHint{{"Enter", i18n.T("chat.key.send")}, {"Esc", i18n.T("chat.key.browse")}, tabs, {"/leave", i18n.T("chat.key.leave")}}
	}
	return []tuiKeyHint{
		{"i", i18n.T("chat.key.write")},
		{"↑↓", i18n.T("tui.key.select")},
		{"b", i18n.T("chat.key.block")},
		{"x", i18n.T("chat.key.report")},
		{"o", i18n.T("tui.key.open")},
		tabs,
		quit,
	}
}

func containsString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}
