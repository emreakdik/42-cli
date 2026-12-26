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

	view    string // "" for the campus room, "#slug" for a project room, otherwise a login
	threads []chat.Thread
	rooms   []chat.Room               // project rooms the user may enter, joined or not
	members map[string][]string       // members of the project rooms opened in this session, by slug
	loaded  map[string][]chat.Message // project rooms and direct conversations loaded in this session, by view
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

	typing     bool // the input has focus; otherwise a message is selected
	input      string
	inputTail  int               // characters after the text cursor
	lastSent   map[string]string // last text sent per view, restored if the server refuses it
	selectedID int64
	menu       chatMenu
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
	m.focusChatInput()
	if m.ds.Chat == nil {
		return m, nil
	}
	read := m.markChatRead()
	m.chat.joined = m.ds.Chat.Joined()
	if m.chat.joined && m.chat.phase == chatIdle {
		return m.connectChat()
	}
	return m, read
}

// roomView returns the view key of a project room; "#" cannot start a login.
func roomView(slug string) string {
	if slug == "" {
		return ""
	}
	return "#" + slug
}

// viewRoom returns the project room slug of a view, or "" for the campus room and direct messages.
func viewRoom(view string) string {
	if strings.HasPrefix(view, "#") {
		return view[1:]
	}
	return ""
}

// eventView returns the view an event with a room or login belongs to.
func eventView(room, login string) string {
	if room != "" {
		return roomView(room)
	}
	return login
}

// showChatView switches to the campus room (""), a project room ("#slug") or a direct conversation.
func (m DashboardModel) showChatView(view string) (DashboardModel, tea.Cmd) {
	view = strings.ToLower(strings.TrimSpace(view))
	c := &m.chat
	if view != "" && view == c.login {
		m.setStatus(chatErrorText("self", view), true)
		return m, nil
	}
	if view != c.view {
		drafts := map[string]string{}
		for k, v := range c.drafts {
			drafts[k] = v
		}
		drafts[c.view] = c.input
		c.setInput(drafts[view], 0)
		c.drafts = drafts
		c.view = view
	}
	m.focusChatInput()
	return m, m.loadChatView()
}

// loadChatView fetches the open conversation; for the campus room it only clears the unread count.
// Opening a project room joins it.
func (m *DashboardModel) loadChatView() tea.Cmd {
	if room := viewRoom(m.chat.view); room != "" && m.chat.phase == chatOnline {
		return m.sendChat(chat.Command{Type: "join", Room: room})
	}
	if m.chat.view != "" && m.chat.phase == chatOnline {
		return m.sendChat(chat.Command{Type: "open", Login: m.chat.view})
	}
	return m.markChatRead()
}

// openChatWith jumps from another tab to a project room or direct conversation.
func (m DashboardModel) openChatWith(view string) (DashboardModel, tea.Cmd) {
	m, openCmd := m.switchTab(tabChat)
	m, viewCmd := m.showChatView(view)
	return m, tea.Batch(openCmd, viewCmd)
}

// cycleChatView steps through the room and all conversations.
func (m DashboardModel) cycleChatView(delta int) (DashboardModel, tea.Cmd) {
	views := []string{""}
	for _, r := range m.joinedRooms() {
		views = append(views, roomView(r.Slug))
	}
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

func (m DashboardModel) joinedRooms() []chat.Room {
	var out []chat.Room
	for _, r := range m.chat.rooms {
		if r.Joined {
			out = append(out, r)
		}
	}
	return out
}

func (m DashboardModel) viewMessages() []chat.Message {
	if m.chat.view != "" {
		return m.chat.loaded[m.chat.view]
	}
	return m.chat.messages
}

// markChatRead clears the unread count of the visible view and tells the server, except for the
// campus room, whose count only lives in this session.
func (m *DashboardModel) markChatRead() tea.Cmd {
	if m.activeTab != tabChat {
		return nil
	}
	if m.chat.view == "" {
		m.chat.unread = 0
		return nil
	}
	view := m.chat.view
	wasUnread := false
	for _, t := range m.chat.threads {
		wasUnread = wasUnread || (t.Login == view && t.Unread > 0)
	}
	for _, r := range m.chat.rooms {
		wasUnread = wasUnread || (roomView(r.Slug) == view && r.Unread > 0)
	}
	msgs := m.chat.loaded[view]
	if !wasUnread || len(msgs) == 0 || m.chat.phase != chatOnline {
		return nil
	}
	m.clearUnread(view)
	cmd := chat.Command{Type: "read", MessageID: msgs[len(msgs)-1].ID}
	if cmd.Room = viewRoom(view); cmd.Room == "" {
		cmd.Login = view
	}
	return m.sendChat(cmd)
}

func (m *DashboardModel) clearUnread(view string) {
	threads := append([]chat.Thread(nil), m.chat.threads...)
	for i := range threads {
		if threads[i].Login == view {
			threads[i].Unread = 0
		}
	}
	rooms := append([]chat.Room(nil), m.chat.rooms...)
	for i := range rooms {
		if roomView(rooms[i].Slug) == view {
			rooms[i].Unread, rooms[i].Mentioned = 0, false
		}
	}
	m.chat.threads, m.chat.rooms = threads, rooms
}

// chatUnreadTotal counts unread messages outside the visible view.
func (m DashboardModel) chatUnreadTotal() int {
	total := m.chat.unread
	for _, t := range m.chat.threads {
		total += t.Unread
	}
	for _, r := range m.chat.rooms {
		total += r.Unread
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
	if chat.IsPermanent(err) {
		m.focusChatInput()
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
			m.restoreUnsent(eventView(msg.cmd.Room, msg.cmd.Login))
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
		c.rooms = ev.Rooms
		c.members = map[string][]string{}
		c.loaded = map[string][]chat.Message{} // may have missed messages while offline; reload on open
		return m.loadChatView()
	case "history":
		c.messages = ev.Messages
		c.blocked = ev.Blocked
		c.threads = ev.Threads
		c.rooms = ev.Rooms
		c.loaded = map[string][]chat.Message{}
		if containsString(c.blocked, c.view) {
			next, cmd := m.showChatView("")
			*m = next
			return cmd
		}
		return m.loadChatView()
	case "dm":
		return m.applyDirectMessage(ev.Message)
	case "thread":
		c.loaded[ev.Login] = ev.Messages
		if ev.Login == c.view {
			if !ev.Member && m.activeTab == tabChat {
				m.setStatus(chatErrorText("not_member", ev.Login), true)
			}
			return m.markChatRead()
		}
	case "room":
		c.loaded[roomView(ev.Room)] = ev.Messages
		c.members[ev.Room] = ev.Members
		if roomView(ev.Room) == c.view {
			return m.markChatRead()
		}
	case "rooms":
		c.rooms = ev.Rooms
	case "room_members":
		c.members[ev.Room] = ev.Members
	case "read":
		m.clearUnread(eventView(ev.Room, ev.Login))
	case "message":
		if ev.Message.Room != "" {
			return m.applyRoomMessage(ev.Message)
		}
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
		case "rate_limited", "too_long", "not_member", "you_blocked", "not_in_room":
			m.restoreUnsent(eventView(ev.Room, ev.Login))
		}
		var cmd tea.Cmd
		if ev.Code == "not_registered" && c.view == roomView(ev.Room) {
			*m, cmd = m.showChatView("")
		}
		if m.activeTab == tabChat {
			m.setStatus(chatErrorText(ev.Code, eventView(ev.Room, ev.Login)), true)
		}
		return cmd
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
		if len(msgs) == 1 {
			m.focusChatInput()
		}
	}
	if c.menu.message != 0 && c.menu.message == ev.ID {
		c.menu = chatMenu{}
	}
	for _, msg := range m.unreadRoomMessages() {
		if msg.ID == ev.ID {
			c.unread--
		}
	}
	c.messages = withoutMessage(c.messages, ev.ID)
	for view, msgs := range c.loaded {
		c.loaded[view] = withoutMessage(msgs, ev.ID)
	}
	if ev.Threads != nil {
		c.threads = ev.Threads
	}
	if ev.Rooms != nil {
		c.rooms = ev.Rooms
	}
	return m.markChatRead()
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

// mentionedAnywhere reports whether an unread message in any room mentions the user.
func (m DashboardModel) mentionedAnywhere() bool {
	for _, r := range m.chat.rooms {
		if r.Mentioned {
			return true
		}
	}
	return m.mentionedOnCampus()
}

func (m DashboardModel) mentionedOnCampus() bool {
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

func (m *DashboardModel) applyRoomMessage(msg chat.Message) tea.Cmd {
	c := &m.chat
	view := roomView(msg.Room)
	if loaded, ok := c.loaded[view]; ok {
		c.loaded[view] = pruneMessages(append(loaded, msg), c.dmKeep, m.now())
	}
	if msg.Login != c.login {
		rooms := append([]chat.Room(nil), c.rooms...)
		for i := range rooms {
			if rooms[i].Slug == msg.Room {
				rooms[i].Unread++
				rooms[i].Mentioned = rooms[i].Mentioned || chat.Mentions(msg.Body, c.login)
			}
		}
		c.rooms = rooms
	}
	if c.view == view {
		return m.markChatRead()
	}
	return nil
}

func (m *DashboardModel) applyDirectMessage(msg chat.Message) tea.Cmd {
	c := &m.chat
	peer := msg.Login
	if msg.Login == c.login {
		peer = msg.To
	}
	// Conversations not opened yet are fetched whole when opened, so only loaded ones are extended.
	if loaded, ok := c.loaded[peer]; ok {
		c.loaded[peer] = pruneMessages(append(loaded, msg), c.dmKeep, m.now())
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
	case "not_member", "you_blocked", "not_registered", "not_in_room":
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
	next, cmd := m, tea.Cmd(nil)
	switch {
	case m.chat.menu.kind != chatMenuNone:
		next, cmd = m.handleChatMenuKey(msg)
	case m.chat.typing:
		next, cmd = m.handleChatTyping(msg)
	default:
		next, cmd = m.handleChatSelecting(msg)
	}
	return next, cmd, true
}

// focusChatInput closes any menu, drops the message selection and returns to writing.
func (m *DashboardModel) focusChatInput() {
	m.chat.menu = chatMenu{}
	m.chat.selectedID = 0
	m.chat.typing = true
}

// handleChatSelecting handles keys while a message is selected. Anything that is not navigation
// goes to the input, so typing always writes.
func (m DashboardModel) handleChatSelecting(msg tea.KeyMsg) (DashboardModel, tea.Cmd) {
	switch msg.Type {
	case tea.KeyUp:
		m.moveChatSelection(-1)
	case tea.KeyDown:
		m.moveChatSelection(1)
	case tea.KeyPgUp:
		m.moveChatSelection(-5)
	case tea.KeyPgDown:
		m.moveChatSelection(5)
	case tea.KeyEsc:
		m.focusChatInput()
	case tea.KeyEnter:
		if sel, ok := m.selectedChatMessage(); ok {
			return m.openMessageMenu(sel), nil
		}
		m.focusChatInput()
	default:
		m.focusChatInput()
		return m.handleChatTyping(msg)
	}
	return m, nil
}

func (m DashboardModel) handleChatTyping(msg tea.KeyMsg) (DashboardModel, tea.Cmd) {
	c := &m.chat
	text := []rune(c.input)
	at := len(text) - c.inputTail

	if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
		switch typed := typedText(msg); {
		case msg.Alt && typed == "b": // Option+← in most macOS terminals
			c.inputTail = len(text) - wordStart(text, at)
		case msg.Alt && typed == "f":
			c.inputTail = len(text) - wordEnd(text, at)
		case msg.Alt:
		case strings.HasPrefix(typed, "/") && !msg.Paste && c.input == "":
			return m.openChatList(typed[1:]), nil
		default:
			m.insertChatInput(typed)
		}
		return m, nil
	}

	switch msg.String() {
	case "esc":
		return m.openChatList(""), nil
	case "up":
		m.moveChatSelection(-1)
	case "pgup":
		m.moveChatSelection(-5)
	case "enter":
		return m.submitChatInput()
	case "left":
		c.inputTail = minInt(c.inputTail+1, len(text))
	case "right":
		c.inputTail = maxInt(c.inputTail-1, 0)
	case "alt+left", "ctrl+left":
		c.inputTail = len(text) - wordStart(text, at)
	case "alt+right", "ctrl+right":
		c.inputTail = len(text) - wordEnd(text, at)
	case "home", "ctrl+a":
		c.inputTail = len(text)
	case "end", "ctrl+e":
		c.inputTail = 0
	case "backspace":
		if at > 0 {
			c.setInput(string(text[:at-1])+string(text[at:]), c.inputTail)
		}
	case "delete":
		if at < len(text) {
			c.setInput(string(text[:at])+string(text[at+1:]), c.inputTail-1)
		}
	case "alt+backspace", "ctrl+w":
		c.setInput(string(text[:wordStart(text, at)])+string(text[at:]), c.inputTail)
	case "ctrl+u":
		c.setInput(string(text[at:]), c.inputTail)
	case "ctrl+k":
		c.setInput(string(text[:at]), 0)
	}
	return m, nil
}

// typedText returns the text of a rune or space key press.
func typedText(msg tea.KeyMsg) string {
	if msg.Type == tea.KeySpace {
		return " "
	}
	return string(msg.Runes)
}

func (c *chatState) setInput(text string, tail int) {
	c.input, c.inputTail = text, tail
}

func wordStart(text []rune, at int) int {
	for at > 0 && text[at-1] == ' ' {
		at--
	}
	for at > 0 && text[at-1] != ' ' {
		at--
	}
	return at
}

func wordEnd(text []rune, at int) int {
	for at < len(text) && text[at] == ' ' {
		at++
	}
	for at < len(text) && text[at] != ' ' {
		at++
	}
	return at
}

// insertChatInput writes text at the cursor, up to the message length limit.
func (m *DashboardModel) insertChatInput(text string) {
	limit := m.chat.maxChars
	if limit <= 0 {
		limit = chatDefaultMaxChars
	}
	old, added := []rune(m.chat.input), []rune(chat.Clean(text))
	if free := maxInt(limit-len(old), 0); len(added) > free {
		added = added[:free]
		m.setStatus(chatErrorText("too_long", ""), true)
	} else {
		m.setStatus("", false)
	}
	at := len(old) - m.chat.inputTail
	m.chat.input = string(old[:at]) + string(added) + string(old[at:])
}

func (m DashboardModel) submitChatInput() (DashboardModel, tea.Cmd) {
	text := strings.TrimSpace(m.chat.input)
	if text == "" {
		return m, nil
	}
	if m.chat.phase != chatOnline {
		m.setStatus(i18n.T("chat.err.not_connected"), true)
		return m, nil
	}

	m.chat.setInput("", 0)
	m.setStatus("", false)
	lastSent := map[string]string{}
	for k, v := range m.chat.lastSent {
		lastSent[k] = v
	}
	lastSent[m.chat.view] = text
	m.chat.lastSent = lastSent
	if room := viewRoom(m.chat.view); room != "" {
		return m, m.sendChat(chat.Command{Type: "send", Room: room, Body: text})
	}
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
		m.focusChatInput()
		return
	}
	if i < 0 {
		i = n
	}
	m.chat.typing = false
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
	room := viewRoom(m.chat.view)
	switch {
	case room != "":
		title = m.chat.view
	case m.chat.view != "":
		title = "@" + m.chat.view
	}
	var state string
	switch m.chat.phase {
	case chatOnline:
		switch {
		case m.chat.view == "":
			state = okStyle.Render("●") + " " + mutedStyle.Render(i18n.T("chat.online", len(m.chat.online)))
		case room != "":
			state = okStyle.Render("●") + " " + mutedStyle.Render(i18n.T("chat.room_members", len(m.chat.members[room]), len(m.viewOnline())))
		case containsString(m.chat.online, m.chat.view):
			state = okStyle.Render("●") + " " + mutedStyle.Render(i18n.T("tui.label.online"))
		default:
			state = mutedStyle.Render("○ " + i18n.T("tui.label.offline"))
		}
		if width < 80 && m.chatUnreadTotal() > 0 {
			state += "  " + accentStyle.Render(strings.TrimSpace(chatBadge(m.chatUnreadTotal(), m.mentionedAnywhere()))+" Esc")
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
	menu := m.renderChatMenu(feedWidth, rows, accentStyle, boldStyle, mutedStyle)
	feed := m.renderChatFeed(feedWidth, rows-len(menu), accentStyle, boldStyle, mutedStyle)
	for len(menu) > 0 && len(feed) < rows-len(menu) {
		feed = append(feed, "")
	}
	feed = append(feed, menu...)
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
	entry := func(label, view string, unread int, mentioned bool) string {
		badge := chatBadge(unread, mentioned)
		text := truncateRunes(label, chatSidebarWidth-2-len(badge)) + badge
		switch {
		case view == m.chat.view:
			return accentStyle.Render("› " + text)
		case unread > 0:
			return "  " + boldStyle.Render(text)
		}
		return "  " + text
	}

	side := []string{entry(i18n.T("chat.room"), "", m.chat.unread, m.mentionedOnCampus())}
	limit := maxInt(rows/3, 1)
	rooms := m.joinedRooms()
	for i, r := range rooms {
		if i == limit {
			side = append(side, mutedStyle.Render(fmt.Sprintf("  +%d", len(rooms)-i)))
			break
		}
		side = append(side, entry("#"+r.Slug, roomView(r.Slug), r.Unread, r.Mentioned))
	}
	threads := m.chat.threads
	listed := m.chat.view == "" || viewRoom(m.chat.view) != ""
	for _, t := range threads {
		listed = listed || t.Login == m.chat.view
	}
	if !listed {
		threads = append([]chat.Thread{{Login: m.chat.view}}, threads...)
	}
	for i, t := range threads {
		if i == limit {
			side = append(side, mutedStyle.Render(fmt.Sprintf("  +%d", len(threads)-i)))
			break
		}
		side = append(side, entry("@"+t.Login, t.Login, t.Unread, false))
	}

	online := m.viewOnline()
	side = append(side, mutedStyle.Render(truncateRunes("─ "+i18n.T("chat.online", len(online)), chatSidebarWidth)))
	for i, login := range online {
		if len(side) == rows-1 && len(online)-i > 1 {
			side = append(side, mutedStyle.Render(fmt.Sprintf("  +%d", len(online)-i)))
			break
		}
		side = append(side, mutedStyle.Render("  "+truncateRunes(login, chatSidebarWidth-2)))
	}
	return side
}

// viewOnline returns who is online, limited to the members when a project room is open.
func (m DashboardModel) viewOnline() []string {
	room := viewRoom(m.chat.view)
	if room == "" {
		return m.chat.online
	}
	var out []string
	for _, login := range m.chat.members[room] {
		if containsString(m.chat.online, login) {
			out = append(out, login)
		}
	}
	return out
}

func (m DashboardModel) renderChatInput(width int, accentStyle, mutedStyle lipgloss.Style) []string {
	const prompt = " > "
	text, tail, placeholder := m.chat.input, m.chat.inputTail, i18n.T("chat.placeholder")
	switch {
	case m.chat.menu.kind == chatMenuChats:
		text, tail, placeholder = m.chat.menu.query, 0, i18n.T("chat.menu.search")
	case !m.chat.typing:
		return []string{mutedStyle.Render(truncateRunes(prompt+text, width))}
	case viewRoom(m.chat.view) != "":
		placeholder = i18n.T("chat.placeholder_room", m.chat.view)
	case m.chat.view != "":
		placeholder = i18n.T("chat.placeholder_dm", m.chat.view)
	}
	if text == "" {
		return []string{accentStyle.Render(prompt) + "█" + mutedStyle.Render(truncateRunes(" "+placeholder, maxInt(width-5, 0)))}
	}

	wrap := func(s string) []string { return strings.Split(ansi.Hardwrap(s, maxInt(width-4, 10), true), "\n") }
	r := []rune(text)
	at := len(r) - tail
	cursor, after := "█", ""
	if tail > 0 {
		cursor, after = string(r[at]), string(r[at+1:])
	}
	cursorRow := len(wrap(string(r[:at])+cursor)) - 1
	if tail > 0 {
		cursor = "\x1b[7m" + cursor + "\x1b[27m" // written directly so it stays visible without colors
	}
	wrapped := wrap(string(r[:at]) + cursor + after)
	start := clampInt(cursorRow-2, 0, maxInt(len(wrapped)-3, 0))
	wrapped = wrapped[start:minInt(start+3, len(wrapped))]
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

	if rows <= 0 {
		return nil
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
	case m.chat.menu.kind != chatMenuNone:
		return []tuiKeyHint{{"↑↓", i18n.T("tui.key.select")}, {"Enter", i18n.T("chat.key.pick")}, {"Esc", i18n.T("chat.key.back")}}
	case !m.chat.typing:
		return []tuiKeyHint{{"↑↓", i18n.T("tui.key.select")}, {"Enter", i18n.T("chat.key.options")}, {"Esc", i18n.T("chat.key.back")}}
	}
	return []tuiKeyHint{
		{"Enter", i18n.T("chat.key.send")},
		{"Esc", i18n.T("chat.key.chats")},
		{"↑", i18n.T("chat.key.messages")},
		tabs,
		{"Ctrl+C", i18n.T("tui.key.quit")},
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
