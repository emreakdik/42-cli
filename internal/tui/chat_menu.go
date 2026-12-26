package tui

import (
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/chat"
	"github.com/emreakdik/42-cli/internal/i18n"
)

type chatMenuKind int

const (
	chatMenuNone    chatMenuKind = iota
	chatMenuChats                // every conversation, filtered by typing
	chatMenuMessage              // what can be done with the selected message
	chatMenuConfirm              // asks before running pending
)

// chatMenu is the list shown above the input. Items are fixed when it opens, so the entry under
// the cursor cannot change just before Enter is pressed.
type chatMenu struct {
	kind    chatMenuKind
	query   string
	items   []chatMenuItem
	cursor  int
	message int64 // the message a message or confirm menu is about, if any
	pending chatMenuItem
}

type chatMenuItem struct {
	label     string
	search    string // extra text matched by the filter
	action    string // open, unblock, part, leave, profile, block, report, delete or cancel
	target    string // view, login or room slug
	unread    int
	mentioned bool
}

var chatLoginPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]+$`)

func (m DashboardModel) openChatList(query string) DashboardModel {
	c := m.chat
	items := []chatMenuItem{{label: i18n.T("chat.room"), search: c.campus, action: "open", unread: c.unread, mentioned: m.mentionedOnCampus()}}
	for _, r := range m.joinedRooms() {
		items = append(items, chatMenuItem{label: "#" + r.Slug, search: r.Name, action: "open", target: roomView(r.Slug), unread: r.Unread, mentioned: r.Mentioned})
	}
	person := func(login string, unread int) {
		label := "@" + login
		if containsString(c.online, login) {
			label += " ●"
		}
		items = append(items, chatMenuItem{label: label, action: "open", target: login, unread: unread})
	}
	listed := append([]string{c.login}, c.blocked...)
	for _, t := range c.threads {
		person(t.Login, t.Unread)
		listed = append(listed, t.Login)
	}
	for _, login := range c.online {
		if !containsString(listed, login) {
			person(login, 0)
		}
	}
	for _, r := range c.rooms {
		if !r.Joined {
			items = append(items, chatMenuItem{label: "#" + r.Slug + " · " + i18n.T("chat.key.join"), search: r.Name, action: "open", target: roomView(r.Slug)})
		}
	}
	for _, login := range c.blocked {
		items = append(items, chatMenuItem{label: i18n.T("chat.menu.unblock", login), action: "unblock", target: login})
	}
	if room := viewRoom(c.view); room != "" {
		items = append(items, chatMenuItem{label: i18n.T("chat.menu.part", "#"+room), action: "part", target: room})
	}
	items = append(items, chatMenuItem{label: i18n.T("chat.menu.leave"), action: "leave"})

	// Start on the first conversation with something new, so Esc then Enter catches up.
	cursor := -1
	for i, it := range items {
		if it.action != "open" {
			continue
		}
		if it.unread > 0 && it.target != c.view {
			cursor = i
			break
		}
		if it.target == c.view {
			cursor = i
		}
	}
	m.focusChatInput()
	m.chat.menu = chatMenu{kind: chatMenuChats, items: items, cursor: maxInt(cursor, 0)}
	if query != "" {
		m.chat.menu.setQuery(query)
	}
	m.setStatus("", false)
	return m
}

func (m DashboardModel) openMessageMenu(sel chat.Message) DashboardModel {
	var items []chatMenuItem
	if sel.Login == m.chat.login {
		items = []chatMenuItem{{label: i18n.T("chat.menu.delete"), action: "delete"}}
	} else {
		if sel.To == "" {
			items = append(items, chatMenuItem{label: i18n.T("chat.menu.message", sel.Login), action: "open", target: sel.Login})
		}
		items = append(items,
			chatMenuItem{label: i18n.T("chat.menu.profile", sel.Login), action: "profile", target: sel.Login},
			chatMenuItem{label: i18n.T("chat.menu.block", sel.Login), action: "block", target: sel.Login},
			chatMenuItem{label: i18n.T("chat.menu.report"), action: "report", target: sel.Login},
		)
	}
	m.chat.menu = chatMenu{kind: chatMenuMessage, items: items, message: sel.ID}
	m.setStatus("", false)
	return m
}

func (menu *chatMenu) setQuery(query string) {
	menu.query = query
	menu.cursor = 0
}

// visible returns the items matching the filter, plus an entry to message a login that is not listed.
func (menu chatMenu) visible() []chatMenuItem {
	query := strings.ToLower(strings.TrimSpace(menu.query))
	if query == "" {
		return menu.items
	}
	name := strings.TrimLeft(query, "@#")
	var exact, rest []chatMenuItem
	for _, it := range menu.items {
		switch {
		case it.action == "open" && it.target != "" && strings.TrimPrefix(it.target, "#") == name:
			exact = append(exact, it)
		case strings.Contains(strings.ToLower(it.label+" "+it.search), query):
			rest = append(rest, it)
		}
	}
	out := append(exact, rest...)
	if len(exact) == 0 && !strings.HasPrefix(query, "#") && chatLoginPattern.MatchString(name) {
		out = append(out, chatMenuItem{label: i18n.T("chat.menu.message", name), action: "open", target: name})
	}
	return out
}

func (m DashboardModel) handleChatMenuKey(msg tea.KeyMsg) (DashboardModel, tea.Cmd) {
	menu := &m.chat.menu
	items := menu.visible()
	searchable := menu.kind == chatMenuChats
	switch msg.Type {
	case tea.KeyEsc:
		m.chat.menu = chatMenu{}
	case tea.KeyUp:
		if len(items) > 0 {
			menu.cursor = (menu.cursor - 1 + len(items)) % len(items)
		}
	case tea.KeyDown:
		if len(items) > 0 {
			menu.cursor = (menu.cursor + 1) % len(items)
		}
	case tea.KeyPgUp, tea.KeyHome:
		menu.cursor = 0
	case tea.KeyPgDown, tea.KeyEnd:
		menu.cursor = maxInt(len(items)-1, 0)
	case tea.KeyEnter:
		if menu.cursor < len(items) {
			return m.runChatMenuItem(items[menu.cursor])
		}
	case tea.KeyBackspace:
		if r := []rune(menu.query); searchable && len(r) > 0 {
			menu.setQuery(string(r[:len(r)-1]))
		}
	case tea.KeyCtrlU:
		menu.setQuery("")
	case tea.KeyRunes, tea.KeySpace:
		if searchable && !msg.Alt {
			r := []rune(menu.query + chat.Clean(typedText(msg)))
			menu.setQuery(string(r[:minInt(len(r), 64)]))
		}
	}
	return m, nil
}

func (m DashboardModel) runChatMenuItem(it chatMenuItem) (DashboardModel, tea.Cmd) {
	menu := m.chat.menu
	switch it.action {
	case "block", "report", "delete", "leave":
		if menu.kind != chatMenuConfirm {
			m.chat.menu = chatMenu{
				kind:    chatMenuConfirm,
				items:   []chatMenuItem{{label: i18n.T("chat.menu.cancel"), action: "cancel"}, it},
				message: menu.message,
				pending: it,
			}
			return m, nil
		}
	}

	m.chat.menu = chatMenu{}
	switch it.action {
	case "cancel":
		return m, nil
	case "open":
		return m.showChatView(it.target)
	case "leave":
		return m.leaveChat()
	case "profile":
		m.openActiveItemInBrowser()
		return m, nil
	}
	if m.chat.phase != chatOnline {
		m.setStatus(i18n.T("chat.reconnecting"), true)
		return m, nil
	}
	switch it.action {
	case "part":
		part := m.sendChat(chat.Command{Type: "part", Room: it.target})
		next, cmd := m.showChatView("")
		next.setStatus(i18n.T("chat.parted", "#"+it.target), false)
		return next, tea.Batch(part, cmd)
	case "report", "delete":
		m.focusChatInput()
		return m, m.sendChat(chat.Command{Type: it.action, MessageID: menu.message})
	}
	m.focusChatInput()
	return m, m.sendChat(chat.Command{Type: it.action, Login: it.target})
}

// renderChatMenu renders the open menu in at most rows lines, keeping the cursor visible.
func (m DashboardModel) renderChatMenu(width, rows int, accentStyle, boldStyle, mutedStyle lipgloss.Style) []string {
	menu := m.chat.menu
	var lines []string
	switch menu.kind {
	case chatMenuNone:
		return nil
	case chatMenuConfirm:
		question := i18n.T("chat.confirm." + menu.pending.action)
		if menu.pending.target != "" {
			question = i18n.T("chat.confirm."+menu.pending.action, menu.pending.target)
		}
		lines = append(lines, " "+boldStyle.Render(truncateRunes(question, maxInt(width-1, 1))))
	case chatMenuChats:
		lines = append(lines, sectionHeader(i18n.T("chat.menu.chats"), boldStyle, mutedStyle, width))
	case chatMenuMessage:
		lines = append(lines, mutedStyle.Render(strings.Repeat("─", width)))
	}
	if rows < 3 {
		lines = nil
	}
	items := menu.visible()
	if len(items) == 0 {
		return append(lines, mutedStyle.Render("  "+truncateRunes(i18n.T("chat.menu.none"), maxInt(width-2, 1))))
	}
	room := maxInt(rows-len(lines), 1)
	start := clampInt(menu.cursor-room/2, 0, maxInt(len(items)-room, 0))
	for i := start; i < minInt(start+room, len(items)); i++ {
		badge := chatBadge(items[i].unread, items[i].mentioned)
		text := truncateRunes(items[i].label, maxInt(width-3-len(badge), 1)) + badge
		switch {
		case i == menu.cursor:
			text = accentStyle.Render(" › " + text)
		case items[i].unread > 0:
			text = "   " + boldStyle.Render(text)
		default:
			text = "   " + text
		}
		lines = append(lines, truncateStyledLine(text, width))
	}
	return lines
}
