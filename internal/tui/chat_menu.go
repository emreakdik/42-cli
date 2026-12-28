package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/emreakdik/42-cli/internal/chat"
	"github.com/emreakdik/42-cli/internal/i18n"
)

type chatMenuKind int

const (
	chatMenuNone    chatMenuKind = iota
	chatMenuMessage              // what can be done with the selected message
	chatMenuConfirm              // asks before running pending
)

// chatMenu is the short list of options shown above the input.
type chatMenu struct {
	kind    chatMenuKind
	items   []chatMenuItem
	cursor  int
	message int64 // the message the menu is about, if any
	pending chatMenuItem
}

type chatMenuItem struct {
	label  string
	action string // open, unblock, part, leave, profile, block, report, delete or cancel
	target string // view, login or room slug
}

func (m ChatModel) openMessageMenu(sel chat.Message) ChatModel {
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

func (m ChatModel) handleChatMenuKey(msg tea.KeyMsg) (ChatModel, tea.Cmd) {
	menu := &m.chat.menu
	n := len(menu.items)
	switch msg.Type {
	case tea.KeyEsc:
		m.chat.menu = chatMenu{}
	case tea.KeyUp:
		menu.cursor = (menu.cursor - 1 + n) % n
	case tea.KeyDown:
		menu.cursor = (menu.cursor + 1) % n
	case tea.KeyEnter:
		return m.runChatAction(menu.items[menu.cursor])
	}
	return m, nil
}

// runChatAction runs an entry of the chat list or a menu, asking first where it matters.
func (m ChatModel) runChatAction(it chatMenuItem) (ChatModel, tea.Cmd) {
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
		m.openProfile(it.target)
		return m, nil
	}
	if m.chat.phase != chatOnline {
		m.setStatus(i18n.T("chat.reconnecting"), true)
		return m, nil
	}
	m.focusChatInput()
	switch it.action {
	case "part":
		m.setStatus(i18n.T("chat.parted", "#"+it.target), false)
		return m, m.sendChat(chat.Command{Type: "part", Room: it.target})
	case "report", "delete":
		return m, m.sendChat(chat.Command{Type: it.action, MessageID: menu.message})
	}
	return m, m.sendChat(chat.Command{Type: it.action, Login: it.target})
}

func (m ChatModel) renderChatMenu(width int, st chatStyles) []string {
	menu := m.chat.menu
	if menu.kind == chatMenuNone {
		return nil
	}
	lines := []string{st.muted.Render(strings.Repeat("─", width))}
	if menu.kind == chatMenuConfirm {
		question := i18n.T("chat.confirm." + menu.pending.action)
		if menu.pending.target != "" {
			question = i18n.T("chat.confirm."+menu.pending.action, menu.pending.target)
		}
		lines = append(lines, " "+st.bold.Render(truncateRunes(question, width-1)))
	}
	for i, it := range menu.items {
		label := truncateRunes(it.label, width-3)
		if i == menu.cursor {
			lines = append(lines, st.accent.Render(" › "+label))
		} else {
			lines = append(lines, "   "+label)
		}
	}
	return lines
}
