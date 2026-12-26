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

// chatLeaveGrace is how long to wait for the server to close the session after leaving.
var chatLeaveGrace = 2 * time.Second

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

	view    string // "" for the campus room, otherwise the login of the open direct conversation
	threads []chat.Thread
	dms     map[string][]chat.Message // conversations loaded in this session
	drafts  map[string]string         // unsent text per view, so it never follows you to another one

	login     string
	campus    string
	online    []string
	blocked   []string
	messages  []chat.Message
	retention time.Duration
	dmKeep    time.Duration
	maxChars  int
	unread    int // unread campus room messages

	typing     bool
	input      string
	lastSent   map[string]string // last text sent per view, restored if the server refuses it
	selectedID int64
	confirm    string // pending "block", "report" or "delete" on the selected message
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
	gen int
	cmd chat.Command
}

type chatLeftMsg struct{ err error }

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
	m.chat.confirm = ""
	if m.ds.Chat == nil {
		return m, nil
	}
	m.chat.typing = true
	read := m.markChatRead()
	m.chat.joined = m.ds.Chat.Joined()
	if m.chat.joined && m.chat.phase == chatIdle {
		return m.connectChat()
	}
	return m, read
}

// showChatView switches to the campus room ("") or to a direct conversation.
func (m DashboardModel) showChatView(login string) (DashboardModel, tea.Cmd) {
	login = strings.ToLower(strings.TrimSpace(login))
	c := &m.chat
	if login != "" && login == c.login {
		m.setStatus(chatErrorText("self", login), true)
		return m, nil
	}
	if login != c.view {
		drafts := map[string]string{}
		for k, v := range c.drafts {
			drafts[k] = v
		}
		drafts[c.view] = c.input
		c.input = drafts[login]
		c.drafts = drafts
		c.view = login
	}
	c.typing = true
	c.selectedID = 0
	c.confirm = ""
	return m, m.loadChatView()
}

// loadChatView fetches the open conversation; for the room it only clears the unread count.
func (m *DashboardModel) loadChatView() tea.Cmd {
	if m.chat.view != "" && m.chat.phase == chatOnline {
		return m.sendChat(chat.Command{Type: "open", Login: m.chat.view})
	}
	return m.markChatRead()
}

// openChatWith jumps from another tab to a direct conversation with login.
func (m DashboardModel) openChatWith(login string) (DashboardModel, tea.Cmd) {
	m, openCmd := m.switchTab(tabChat)
	m, viewCmd := m.showChatView(login)
	return m, tea.Batch(openCmd, viewCmd)
}

// cycleChatView steps through the room and all conversations.
func (m DashboardModel) cycleChatView(delta int) (DashboardModel, tea.Cmd) {
	views := []string{""}
	for _, t := range m.chat.threads {
		views = append(views, t.Login)
	}
	at := -1
	for i, v := range views {
		if v == m.chat.view {
			at = i
		}
	}
	if at < 0 && delta < 0 {
		at = 0
	}
	return m.showChatView(views[(at+delta+len(views))%len(views)])
}

func (m DashboardModel) viewMessages() []chat.Message {
	if m.chat.view != "" {
		return m.chat.dms[m.chat.view]
	}
	return m.chat.messages
}

// markChatRead clears the unread count of the visible view and tells the server for direct messages.
func (m *DashboardModel) markChatRead() tea.Cmd {
	if m.activeTab != tabChat {
		return nil
	}
	if m.chat.view == "" {
		m.chat.unread = 0
		return nil
	}
	peer := m.chat.view
	wasUnread := false
	for _, t := range m.chat.threads {
		wasUnread = wasUnread || (t.Login == peer && t.Unread > 0)
	}
	msgs := m.chat.dms[peer]
	if !wasUnread || len(msgs) == 0 || m.chat.phase != chatOnline {
		return nil
	}
	m.setThreadUnread(peer, 0)
	return m.sendChat(chat.Command{Type: "read", Login: peer, MessageID: msgs[len(msgs)-1].ID})
}

func (m *DashboardModel) setThreadUnread(login string, unread int) {
	threads := append([]chat.Thread(nil), m.chat.threads...)
	for i := range threads {
		if threads[i].Login == login {
			threads[i].Unread = unread
		}
	}
	m.chat.threads = threads
}

// chatUnreadTotal counts unread messages outside the visible view.
func (m DashboardModel) chatUnreadTotal() int {
	total := m.chat.unread
	for _, t := range m.chat.threads {
		total += t.Unread
	}
	return total
}

func waitChatEvent(gen int, s ChatSession) tea.Cmd {
	return func() tea.Msg {
		ev, err := s.Next()
		return chatEventMsg{gen: gen, event: ev, err: err}
	}
}

func (m DashboardModel) sendChat(cmd chat.Command) tea.Cmd {
	gen, s := m.chat.gen, m.chat.session
	if s == nil {
		return nil
	}
	return func() tea.Msg {
		if err := s.Send(cmd); err != nil {
			return chatSendFailedMsg{gen: gen, cmd: cmd}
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
		cmd := m.applyChatEvent(msg.event)
		return m, tea.Batch(waitChatEvent(msg.gen, m.chat.session), cmd)

	case chatRetryMsg:
		if msg.gen == m.chat.gen && m.chat.phase == chatWaitingRetry {
			return m.connectChat()
		}

	case chatSendFailedMsg:
		if msg.gen == m.chat.gen {
			if msg.cmd.Body == "" {
				return m, nil // the lost connection is already shown
			}
			view := ""
			if msg.cmd.Type == "dm" {
				view = msg.cmd.Login
			}
			m.restoreUnsent(view)
			m.setStatus(i18n.T("chat.err.not_connected"), true)
		}

	case chatLeftMsg:
		if msg.err != nil {
			m.setStatus(i18n.T("chat.left_offline"), true)
		}
	}
	return m, nil
}

func (m *DashboardModel) applyChatEvent(ev chat.Event) tea.Cmd {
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
		c.dmKeep = time.Duration(ev.DMRetention * float64(time.Hour))
		c.maxChars = ev.MaxChars
		c.threads = ev.Threads
		c.dms = map[string][]chat.Message{} // may have missed messages while offline; reload on open
		return m.loadChatView()
	case "history":
		c.messages = ev.Messages
		c.blocked = ev.Blocked
		c.threads = ev.Threads
		c.dms = map[string][]chat.Message{}
		if containsString(c.blocked, c.view) {
			next, cmd := m.showChatView("")
			*m = next
			return cmd
		}
		return m.loadChatView()
	case "dm":
		return m.applyDirectMessage(ev.Message)
	case "thread":
		c.dms[ev.Login] = ev.Messages
		if ev.Login == c.view {
			if !ev.Member && m.activeTab == tabChat {
				m.setStatus(chatErrorText("not_member", ev.Login), true)
			}
			return m.markChatRead()
		}
	case "read":
		m.setThreadUnread(ev.Login, 0)
	case "message":
		c.messages = append(c.messages, ev.Message)
		m.pruneChatMessages()
		if (m.activeTab != tabChat || c.view != "") && ev.Message.Login != c.login {
			c.unread++
		}
	case "deleted":
		return m.applyDeletion(ev)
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
		if m.activeTab == tabChat && ev.Action == "delete" {
			m.setStatus(i18n.T("chat.ok.delete"), false)
		} else if m.activeTab == tabChat {
			m.setStatus(i18n.T("chat.ok."+ev.Action, ev.Login), false)
		}
	case "error":
		switch ev.Code {
		case "rate_limited", "too_long", "not_member", "you_blocked":
			m.restoreUnsent(ev.Login)
		}
		if m.activeTab == tabChat {
			m.setStatus(chatErrorText(ev.Code, ev.Login), true)
		}
	}
	return nil
}

func (m *DashboardModel) applyDeletion(ev chat.Event) tea.Cmd {
	c := &m.chat
	if i := m.selectedChatIndex(); i >= 0 && c.selectedID == ev.ID {
		msgs := m.viewMessages()
		switch {
		case i+1 < len(msgs):
			c.selectedID = msgs[i+1].ID
		case i > 0:
			c.selectedID = msgs[i-1].ID
		}
		if c.confirm != "" { // never let a pending "y" hit the neighbouring message
			c.confirm = ""
			m.setStatus("", false)
		}
	}
	for _, msg := range m.unreadRoomMessages() {
		if msg.ID == ev.ID {
			c.unread--
		}
	}
	c.messages = withoutMessage(c.messages, ev.ID)
	for peer, msgs := range c.dms {
		c.dms[peer] = withoutMessage(msgs, ev.ID)
	}
	if ev.Threads != nil {
		c.threads = ev.Threads
		return m.markChatRead()
	}
	return nil
}

func withoutMessage(msgs []chat.Message, id int64) []chat.Message {
	for i, msg := range msgs {
		if msg.ID == id {
			return append(append([]chat.Message(nil), msgs[:i]...), msgs[i+1:]...)
		}
	}
	return msgs
}

// unreadRoomMessages returns the room messages behind the unread count: the latest ones from others.
func (m DashboardModel) unreadRoomMessages() []chat.Message {
	var out []chat.Message
	for i := len(m.chat.messages) - 1; i >= 0 && len(out) < m.chat.unread; i-- {
		if m.chat.messages[i].Login != m.chat.login {
			out = append(out, m.chat.messages[i])
		}
	}
	return out
}

// mentionedUnread reports whether an unread room message mentions the user.
func (m DashboardModel) mentionedUnread() bool {
	for _, msg := range m.unreadRoomMessages() {
		if chat.Mentions(msg.Body, m.chat.login) {
			return true
		}
	}
	return false
}

// chatBadge renders an unread count, with "@" when the user was mentioned.
func chatBadge(unread int, mentioned bool) string {
	if unread <= 0 {
		return ""
	}
	badge := fmt.Sprintf(" (%d)", minInt(unread, 99))
	if mentioned {
		badge += " @"
	}
	return badge
}

func (m *DashboardModel) applyDirectMessage(msg chat.Message) tea.Cmd {
	c := &m.chat
	peer := msg.Login
	if msg.Login == c.login {
		peer = msg.To
	}
	// Conversations not opened yet are fetched whole when opened, so only loaded ones are extended.
	if loaded, ok := c.dms[peer]; ok {
		c.dms[peer] = pruneMessages(append(loaded, msg), c.dmKeep, m.now())
	}

	thread := chat.Thread{Login: peer}
	threads := []chat.Thread{}
	for _, t := range c.threads {
		if t.Login == peer {
			thread = t
		} else {
			threads = append(threads, t)
		}
	}
	thread.TS = msg.TS
	if msg.Login != c.login {
		thread.Unread++
	}
	c.threads = append([]chat.Thread{thread}, threads...)
	if c.view == peer {
		return m.markChatRead()
	}
	return nil
}

func (m *DashboardModel) pruneChatMessages() {
	m.chat.messages = pruneMessages(m.chat.messages, m.chat.retention, m.now())
}

// pruneMessages drops messages past their retention so an open dashboard forgets them too.
func pruneMessages(msgs []chat.Message, keep time.Duration, now time.Time) []chat.Message {
	start := maxInt(0, len(msgs)-chatMaxMessages)
	if keep > 0 {
		cutoff := now.Add(-keep)
		for start < len(msgs) && msgs[start].Time().Before(cutoff) {
			start++
		}
	}
	return msgs[start:]
}

// restoreUnsent puts refused text back into the view it was written in.
func (m *DashboardModel) restoreUnsent(view string) {
	body := m.chat.lastSent[view]
	switch {
	case view == m.chat.view && m.chat.input == "":
		m.chat.input = body
	case view != m.chat.view && m.chat.drafts[view] == "" && m.chat.drafts != nil:
		m.chat.drafts[view] = body
	}
}

func (m *DashboardModel) setStatus(text string, isErr bool) {
	m.statusMsg = text
	m.statusErr = isErr
}

func chatErrorText(code, login string) string {
	switch code {
	case "not_member", "you_blocked":
		return i18n.T("chat.err."+code, login)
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
	case errors.Is(err, chat.ErrLeft):
		return i18n.T("chat.err.left")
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
	if msg.Type == tea.KeyCtrlN || msg.Type == tea.KeyCtrlP {
		m.setStatus("", false)
		delta := 1
		if msg.Type == tea.KeyCtrlP {
			delta = -1
		}
		next, cmd := m.cycleChatView(delta)
		return next, cmd, true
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
		if msgs := m.viewMessages(); len(msgs) > 0 {
			m.chat.selectedID = msgs[len(msgs)-1].ID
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
		m.setStatus(chatErrorText("too_long", ""), true)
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
	case fields[0] == "/room" && len(fields) == 1:
		m.chat.input = ""
		return m.showChatView("")
	case fields[0] == "/dm" && len(fields) == 2:
		m.chat.input = ""
		return m.showChatView(strings.TrimPrefix(fields[1], "@"))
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
	lastSent := map[string]string{}
	for k, v := range m.chat.lastSent {
		lastSent[k] = v
	}
	lastSent[m.chat.view] = text
	m.chat.lastSent = lastSent
	if m.chat.view != "" {
		return m, m.sendChat(chat.Command{Type: "dm", Login: m.chat.view, Body: text})
	}
	return m, m.sendChat(chat.Command{Type: "send", Body: text})
}

func (m DashboardModel) leaveChat() (DashboardModel, tea.Cmd) {
	if err := m.ds.Chat.SetJoined(false); err != nil {
		m.setStatus(err.Error(), true)
		return m, nil
	}
	s, online := m.chat.session, m.chat.phase == chatOnline
	m.chat = chatState{gen: m.chat.gen + 1}
	m.setStatus(i18n.T("chat.left"), false)
	return m, func() tea.Msg {
		if s == nil || !online {
			if s != nil {
				s.Close()
			}
			return chatLeftMsg{err: errors.New("not connected")}
		}
		err := s.Send(chat.Command{Type: "leave"})
		if err == nil {
			time.Sleep(chatLeaveGrace) // the server closes the session; this is only a fallback
		}
		s.Close()
		return chatLeftMsg{err: err}
	}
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
	case "c":
		if sel, ok := m.selectedChatMessage(); ok && m.chat.view == "" {
			next, cmd := m.showChatView(sel.Login)
			return next, cmd, true
		}
	case "b", "x", "d":
		sel, ok := m.selectedChatMessage()
		if !ok || m.chat.phase != chatOnline {
			return m, nil, true
		}
		own := sel.Login == m.chat.login
		switch {
		case key == "d" && !own:
			m.setStatus(i18n.T("chat.err.not_yours"), true)
		case key == "d":
			m.chat.confirm = "delete"
			m.setStatus(i18n.T("chat.confirm.delete"), false)
		case own:
			m.setStatus(chatErrorText("self", ""), true)
		default:
			m.chat.confirm = map[string]string{"b": "block", "x": "report"}[key]
			m.setStatus(i18n.T("chat.confirm."+m.chat.confirm, sel.Login), false)
		}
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
	if action == "report" || action == "delete" {
		return m, m.sendChat(chat.Command{Type: action, MessageID: sel.ID})
	}
	return m, m.sendChat(chat.Command{Type: "block", Login: sel.Login})
}

func (m DashboardModel) selectedChatIndex() int {
	for i, msg := range m.viewMessages() {
		if msg.ID == m.chat.selectedID {
			return i
		}
	}
	return -1
}

func (m DashboardModel) selectedChatMessage() (chat.Message, bool) {
	if i := m.selectedChatIndex(); i >= 0 {
		return m.viewMessages()[i], true
	}
	return chat.Message{}, false
}

// moveChatSelection moves the selection; stepping below the newest message returns to typing.
func (m *DashboardModel) moveChatSelection(delta int) {
	msgs := m.viewMessages()
	n := len(msgs)
	i := m.selectedChatIndex()
	if n == 0 || (delta > 0 && i == n-1) {
		m.chat.typing = true
		return
	}
	if i < 0 {
		i = n
	}
	m.chat.selectedID = msgs[clampInt(i+delta, 0, n-1)].ID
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
	if m.chat.view != "" {
		title = "@" + m.chat.view
	}
	var state string
	switch m.chat.phase {
	case chatOnline:
		switch {
		case m.chat.view == "":
			state = okStyle.Render("●") + " " + mutedStyle.Render(i18n.T("chat.online", len(m.chat.online)))
		case containsString(m.chat.online, m.chat.view):
			state = okStyle.Render("●") + " " + mutedStyle.Render(i18n.T("tui.label.online"))
		default:
			state = mutedStyle.Render("○ " + i18n.T("tui.label.offline"))
		}
		if width < 80 && m.chatUnreadTotal() > 0 {
			state += "  " + accentStyle.Render(strings.TrimSpace(chatBadge(m.chatUnreadTotal(), m.mentionedUnread()))+" Ctrl+N")
		}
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
	var side []string
	if sidebar {
		side = m.renderChatSidebar(rows, accentStyle, boldStyle, mutedStyle)
	}
	for i := 0; i < rows; i++ {
		row := ""
		if i < len(feed) {
			row = feed[i]
		}
		if sidebar {
			row = padStyledRight(row, feedWidth) + mutedStyle.Render(" │ ")
			if i < len(side) {
				row += side[i]
			}
		}
		lines = append(lines, row)
	}
	return append(lines, inputLines...)
}

// renderChatSidebar lists the room and conversations, then who is online.
func (m DashboardModel) renderChatSidebar(rows int, accentStyle, boldStyle, mutedStyle lipgloss.Style) []string {
	entry := func(label, view string, unread int) string {
		badge := chatBadge(unread, view == "" && m.mentionedUnread())
		text := truncateRunes(label, chatSidebarWidth-2-len(badge)) + badge
		switch {
		case view == m.chat.view:
			return accentStyle.Render("› " + text)
		case unread > 0:
			return "  " + boldStyle.Render(text)
		}
		return "  " + text
	}

	side := []string{entry(i18n.T("chat.room"), "", m.chat.unread)}
	threads := m.chat.threads
	listed := m.chat.view == ""
	for _, t := range threads {
		listed = listed || t.Login == m.chat.view
	}
	if !listed {
		threads = append([]chat.Thread{{Login: m.chat.view}}, threads...)
	}
	maxThreads := maxInt(rows/2-1, 1)
	for i, t := range threads {
		if i == maxThreads {
			side = append(side, mutedStyle.Render(fmt.Sprintf("  +%d", len(threads)-i)))
			break
		}
		side = append(side, entry("@"+t.Login, t.Login, t.Unread))
	}

	side = append(side, mutedStyle.Render(truncateRunes("─ "+i18n.T("chat.online", len(m.chat.online)), chatSidebarWidth)))
	for i, login := range m.chat.online {
		if len(side) == rows-1 && len(m.chat.online)-i > 1 {
			side = append(side, mutedStyle.Render(fmt.Sprintf("  +%d", len(m.chat.online)-i)))
			break
		}
		side = append(side, mutedStyle.Render("  "+truncateRunes(login, chatSidebarWidth-2)))
	}
	return side
}

func (m DashboardModel) renderChatInput(width int, accentStyle, mutedStyle lipgloss.Style) []string {
	prompt := " > "
	if !m.chat.typing {
		return []string{mutedStyle.Render(truncateRunes(prompt+m.chat.input, width))}
	}
	if m.chat.input == "" {
		placeholder := i18n.T("chat.placeholder")
		if m.chat.view != "" {
			placeholder = i18n.T("chat.placeholder_dm", m.chat.view)
		}
		return []string{accentStyle.Render(prompt) + "█" + mutedStyle.Render(truncateRunes(" "+placeholder, maxInt(width-5, 0)))}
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
	msgs := m.viewMessages()
	if len(msgs) == 0 {
		if m.chat.phase != chatOnline {
			return nil
		}
		return []string{"", "  " + mutedStyle.Render(truncateRunes(i18n.T("chat.empty"), width-2))}
	}

	const prefixWidth = 1 + 5 + 1 + chatLoginWidth + 1
	bodyWidth := maxInt(width-prefixWidth, 10)
	mentionStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	today := m.now().Format("2006-01-02")
	var lines []string
	selStart, selEnd := -1, -1
	for _, msg := range msgs {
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
		mentioned := msg.To == "" && msg.Login != m.chat.login && chat.Mentions(msg.Body, m.chat.login)
		for i, part := range strings.Split(ansi.Wrap(msg.Body, bodyWidth, ""), "\n") {
			if mentioned {
				part = mentionStyle.Render(part)
			}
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
		return []tuiKeyHint{{"Enter", i18n.T("chat.key.send")}, {"Esc", i18n.T("chat.key.browse")}, {"Ctrl+N", i18n.T("chat.key.next")}, tabs, {"/leave", i18n.T("chat.key.leave")}}
	}
	return []tuiKeyHint{
		{"i", i18n.T("chat.key.write")},
		{"↑↓", i18n.T("tui.key.select")},
		{"c", i18n.T("chat.key.dm")},
		{"d", i18n.T("chat.key.delete")},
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
