package tui

import (
	"regexp"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/emreakdik/42-cli/internal/chat"
	"github.com/emreakdik/42-cli/internal/i18n"
)

type chatGroup int

const (
	chatGroupChats  chatGroup = iota
	chatGroupPeople           // online students without a conversation, shown while searching
	chatGroupRooms            // project rooms the user may join
	chatGroupOther            // unblock and leave
)

// chatRow is one entry of the chat list, the home screen of "intra chat".
type chatRow struct {
	chatMenuItem
	group     chatGroup
	search    string // extra text matched by the filter
	last      chat.Message
	unread    int
	mentioned bool
	online    bool
}

// key identifies a row, so the cursor stays on it when new messages reorder the list.
func (r chatRow) key() string { return r.action + ":" + r.target }

var chatLoginPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]+$`)

// showing reports whether view is the conversation on screen.
func (c chatState) showing(view string) bool { return !c.home && c.view == view }

// showChatHome returns to the chat list with the cursor on the conversation just left.
func (m *ChatModel) showChatHome(query string) {
	m.focusChatInput()
	m.chat.home = true
	m.chat.query = query
	m.chat.selectedRow = chatRow{chatMenuItem: chatMenuItem{action: "open", target: m.chat.view}}.key()
	if query != "" {
		m.pinFirstChatRow()
	}
}

// pinFirstChatRow puts the cursor on the row that is first right now, wherever it moves later.
func (m *ChatModel) pinFirstChatRow() {
	m.chat.selectedRow = ""
	if rows := m.chatRows(); len(rows) > 0 {
		m.chat.selectedRow = rows[0].key()
	}
}

// chatRows returns the visible rows: conversations by latest message, then rooms to join and the rest.
func (m ChatModel) chatRows() []chatRow {
	c := m.chat
	open := func(label, view string) chatRow {
		return chatRow{chatMenuItem: chatMenuItem{label: label, action: "open", target: view}}
	}

	campus := open(i18n.T("chat.room"), "")
	campus.search = c.campus
	campus.unread, campus.mentioned = len(m.unreadCampusMessages()), m.mentionedOnCampus()
	if n := len(c.messages); n > 0 {
		campus.last = c.messages[n-1]
	}
	rows := []chatRow{campus}
	var rest []chatRow
	for _, r := range c.rooms {
		row := open("#"+r.Slug, roomView(r.Slug))
		row.search, row.last, row.unread, row.mentioned = r.Name, r.Last, r.Unread, r.Mentioned
		if r.Joined {
			rows = append(rows, row)
		} else if r.Active || c.query != "" { // finished projects would only make the list longer
			row.group = chatGroupRooms
			rest = append(rest, row)
		}
	}
	listed := append([]string{c.login}, c.blocked...)
	for _, t := range c.threads {
		row := open("@"+t.Login, t.Login)
		row.last, row.unread, row.online = t.Last, t.Unread, containsString(c.online, t.Login)
		rows = append(rows, row)
		listed = append(listed, t.Login)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].last.TS > rows[j].last.TS })
	if c.query != "" {
		for _, login := range c.online {
			if !containsString(listed, login) {
				row := open("@"+login, login)
				row.group, row.online = chatGroupPeople, true
				rows = append(rows, row)
			}
		}
	}
	rows = append(rows, rest...)

	other := func(label, action, target string) {
		rows = append(rows, chatRow{chatMenuItem: chatMenuItem{label: label, action: action, target: target}, group: chatGroupOther})
	}
	for _, login := range c.blocked {
		other(i18n.T("chat.menu.unblock", login), "unblock", login)
	}
	for _, r := range m.joinedRooms() {
		other(i18n.T("chat.menu.part", "#"+r.Slug), "part", r.Slug)
	}
	other(i18n.T("chat.menu.leave"), "leave", "")
	return filterChatRows(rows, c)
}

// filterChatRows keeps the rows matching the search and offers to message a login that is not listed.
func filterChatRows(rows []chatRow, c chatState) []chatRow {
	query := strings.ToLower(strings.TrimSpace(c.query))
	if query == "" {
		return rows
	}
	name := strings.TrimLeft(query, "@#")
	var exact, partial []chatRow
	for _, r := range rows {
		switch {
		case r.action == "open" && r.target != "" && strings.TrimPrefix(r.target, "#") == name:
			exact = append(exact, r)
		case strings.Contains(strings.ToLower(r.label+" "+r.search), query):
			partial = append(partial, r)
		}
	}
	out := append(exact, partial...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].group < out[j].group })
	known := len(exact) > 0 || name == c.login || containsString(c.blocked, name)
	if !known && !strings.HasPrefix(query, "#") && chatLoginPattern.MatchString(name) {
		out = append(out, chatRow{
			chatMenuItem: chatMenuItem{label: i18n.T("chat.menu.message", name), action: "open", target: name},
			group:        chatGroupPeople,
		})
	}
	return out
}

// selectedChatRow returns the index of the cursor; rows that disappeared fall back to the first.
func (m ChatModel) selectedChatRow(rows []chatRow) int {
	for i, r := range rows {
		if r.key() == m.chat.selectedRow {
			return i
		}
	}
	return 0
}

func (m ChatModel) handleChatHome(msg tea.KeyMsg) (ChatModel, tea.Cmd) {
	rows := m.chatRows()
	at, last := m.selectedChatRow(rows), len(rows)-1
	move := func(to int) {
		if last >= 0 {
			m.chat.selectedRow = rows[to].key()
		}
	}
	search := func(query string) {
		m.chat.query = query
		m.pinFirstChatRow()
		m.setStatus("", false)
	}

	switch msg.Type {
	case tea.KeyUp:
		if at--; at < 0 {
			at = last
		}
		move(at)
	case tea.KeyDown:
		if at++; at > last {
			at = 0
		}
		move(at)
	case tea.KeyPgUp:
		move(maxInt(at-5, 0))
	case tea.KeyPgDown:
		move(minInt(at+5, last))
	case tea.KeyHome:
		move(0)
	case tea.KeyEnd:
		move(last)
	case tea.KeyEnter:
		if last >= 0 {
			return m.runChatAction(rows[at].chatMenuItem)
		}
	case tea.KeyEsc, tea.KeyCtrlU:
		search("")
	case tea.KeyBackspace:
		if r := []rune(m.chat.query); len(r) > 0 {
			search(string(r[:len(r)-1]))
		}
	case tea.KeyRunes, tea.KeySpace:
		if typed := chat.Clean(typedText(msg)); !msg.Alt {
			if m.chat.query == "" {
				typed = strings.TrimLeft(typed, "/ ")
			}
			r := []rune(m.chat.query + typed)
			search(string(r[:minInt(len(r), 64)]))
		}
	}
	return m, nil
}

// renderChatList renders the rows around the cursor in exactly the space it is given.
func (m ChatModel) renderChatList(width, height int, st chatStyles) []string {
	rows := m.chatRows()
	if len(rows) == 0 {
		return []string{"", st.muted.Render("   " + i18n.T("chat.menu.none"))}
	}
	cursor := m.selectedChatRow(rows)
	titles := map[chatGroup]string{
		chatGroupPeople: "chat.list.people",
		chatGroupRooms:  "chat.list.rooms",
		chatGroupOther:  "chat.list.other",
	}
	var lines []string
	cursorLine := 0
	for i, r := range rows {
		if key := titles[r.group]; key != "" && (i == 0 || rows[i-1].group != r.group) {
			if i > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, st.muted.Render("   "+i18n.T(key)))
		}
		if i == cursor {
			cursorLine = len(lines)
		}
		lines = append(lines, m.renderChatRow(r, i == cursor, width, st))
	}
	start := clampInt(cursorLine-height/2, 0, maxInt(len(lines)-height, 0))
	return lines[start:minInt(start+height, len(lines))]
}

func (m ChatModel) renderChatRow(r chatRow, selected bool, width int, st chatStyles) string {
	const stampWidth, badgeWidth = 9, 7
	marker, labelStyle := "   ", lipgloss.NewStyle()
	switch {
	case selected:
		marker, labelStyle = st.accent.Render(" › "), st.accent
	case r.unread > 0:
		labelStyle = st.bold
	}
	if r.group != chatGroupChats {
		label := labelStyle.Render(truncateRunes(r.label, width-6))
		if r.online {
			label += " " + st.ok.Render("●")
		}
		return marker + label
	}

	nameWidth := 20
	previewWidth := width - 3 - nameWidth - 2 - 1 - stampWidth - badgeWidth
	if previewWidth < 12 {
		nameWidth, previewWidth = width-3-1-stampWidth-badgeWidth, 0
	}
	name := labelStyle.Render(truncateRunes(r.label, nameWidth-2))
	if r.online {
		name += " " + st.ok.Render("●")
	}
	line := marker + padStyledRight(name, nameWidth)

	stamp := ""
	if r.last.ID != 0 {
		stamp = m.chatListStamp(r.last.Time())
	}
	if previewWidth > 0 {
		preview := i18n.T("chat.list.empty")
		if r.last.ID != 0 {
			preview = r.last.Body
			if r.last.Login == m.chat.login {
				preview = i18n.T("chat.list.you", preview)
			} else if r.target == "" || viewRoom(r.target) != "" {
				preview = r.last.Login + ": " + preview
			}
		}
		previewStyle := st.muted
		if r.unread > 0 {
			previewStyle = lipgloss.NewStyle()
		}
		line += "  " + padStyledRight(previewStyle.Render(ansi.Truncate(preview, previewWidth, "…")), previewWidth)
	}
	line += " " + st.muted.Render(strings.Repeat(" ", maxInt(stampWidth-lipgloss.Width(stamp), 0))+stamp)
	return line + st.accent.Render(chatBadge(r.unread, r.mentioned))
}

func (m ChatModel) chatListStamp(at time.Time) string {
	const day = "2006-01-02"
	now := m.now()
	switch at.Format(day) {
	case now.Format(day):
		return at.Format("15:04")
	case now.AddDate(0, 0, -1).Format(day):
		return i18n.T("chat.list.yesterday")
	}
	return at.Format("02/01")
}
