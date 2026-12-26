package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/chat"
)

type fakeChatSession struct {
	sent   []chat.Command
	closed bool
}

func (f *fakeChatSession) Next() (chat.Event, error) { select {} }
func (f *fakeChatSession) Send(c chat.Command) error { f.sent = append(f.sent, c); return nil }
func (f *fakeChatSession) Close()                    { f.closed = true }

type fakeChatService struct {
	joined   bool
	connects int
	session  *fakeChatSession
	err      error
}

func (f *fakeChatService) Joined() bool           { return f.joined }
func (f *fakeChatService) SetJoined(j bool) error { f.joined = j; return nil }
func (f *fakeChatService) Connect(context.Context) (ChatSession, error) {
	f.connects++
	if f.err != nil {
		return nil, f.err
	}
	return f.session, nil
}

type chatHarness struct {
	t *testing.T
	m DashboardModel
}

func (h *chatHarness) update(msg tea.Msg) tea.Cmd {
	next, cmd := h.m.Update(msg)
	h.m = next.(DashboardModel)
	return cmd
}

func (h *chatHarness) key(k tea.KeyType) tea.Cmd { return h.update(tea.KeyMsg{Type: k}) }
func (h *chatHarness) runes(s string) tea.Cmd {
	return h.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}
func (h *chatHarness) event(ev chat.Event) { h.update(chatEventMsg{gen: h.m.chat.gen, event: ev}) }

func newChatHarness(t *testing.T, svc *fakeChatService) *chatHarness {
	ds, now := sampleDashboardFixture()
	ds.Chat = svc
	m := NewDashboardModel(context.Background(), ds)
	m.now = func() time.Time { return now }
	h := &chatHarness{t: t, m: m}
	h.update(m.loadProfileCmd()())
	return h
}

func onlineHarness(t *testing.T) (*chatHarness, *fakeChatService) {
	svc := &fakeChatService{joined: true, session: &fakeChatSession{}}
	h := newChatHarness(t, svc)
	h.update(h.runes("6")())
	ts := h.m.now().UnixMilli()
	h.event(chat.Event{
		Type: "welcome", Login: "yuakdik", Campus: "Kocaeli", Online: []string{"bob", "yuakdik"}, RetentionHours: 24, MaxChars: 500,
		Messages: []chat.Message{{ID: 1, Login: "yuakdik", Body: "mine", TS: ts}, {ID: 2, Login: "bob", Body: "selam 6q?", TS: ts}},
	})
	return h, svc
}

func TestChatRequiresOptInBeforeConnecting(t *testing.T) {
	svc := &fakeChatService{session: &fakeChatSession{}}
	h := newChatHarness(t, svc)
	if cmd := h.runes("6"); cmd != nil || h.m.activeTab != tabChat {
		t.Fatal("opening the tab must not connect before opt-in")
	}
	if !strings.Contains(h.m.View(), "24 hours") {
		t.Error("privacy notice missing")
	}
	cmd := h.key(tea.KeyEnter)
	if !svc.joined || cmd == nil {
		t.Fatal("Enter should opt in and connect")
	}
	h.update(cmd())
	if svc.connects != 1 || h.m.chat.session == nil {
		t.Fatalf("connects=%d session=%v", svc.connects, h.m.chat.session)
	}
}

func TestChatTypingSendsAndDoesNotTriggerShortcuts(t *testing.T) {
	h, svc := onlineHarness(t)
	h.runes("q1?")
	h.key(tea.KeySpace)
	h.runes("a\x1b[2J\nb")
	if h.m.quitting || h.m.activeTab != tabChat || h.m.chat.input != "q1? a[2J b" {
		t.Fatalf("typing leaked into shortcuts: input=%q", h.m.chat.input)
	}
	h.key(tea.KeyEnter)()
	if len(svc.session.sent) != 1 || svc.session.sent[0].Body != "q1? a[2J b" || h.m.chat.input != "" {
		t.Fatalf("sent=%+v input=%q", svc.session.sent, h.m.chat.input)
	}
	h.event(chat.Event{Type: "error", Code: "rate_limited"})
	if h.m.chat.input != "q1? a[2J b" || !h.m.statusErr {
		t.Fatal("rate-limited text should be restored to the input")
	}
	h.key(tea.KeyCtrlU)
	h.runes("/blok bob")
	if cmd := h.key(tea.KeyEnter); cmd != nil || !h.m.statusErr {
		t.Fatal("a mistyped command must not be posted to the room")
	}
}

func TestChatBlockAndReportNeedConfirmation(t *testing.T) {
	h, svc := onlineHarness(t)
	h.key(tea.KeyEsc)
	h.runes("b")
	if cmd := h.runes("n"); cmd != nil {
		t.Fatal("n must cancel")
	}
	h.runes("b")
	h.runes("y")()
	h.runes("x")
	h.runes("y")()
	want := []chat.Command{{Type: "block", Login: "bob"}, {Type: "report", MessageID: 2}}
	if fmt.Sprint(svc.session.sent) != fmt.Sprint(want) {
		t.Fatalf("sent=%+v want %+v", svc.session.sent, want)
	}
	h.key(tea.KeyUp)
	h.runes("b")
	if h.m.chat.confirm != "" || !h.m.statusErr {
		t.Fatal("blocking yourself must be refused")
	}
}

func TestChatUnreadPresenceAndRetention(t *testing.T) {
	h, _ := onlineHarness(t)
	h.key(tea.KeyTab)
	if h.m.activeTab != tabProfile {
		t.Fatal("Tab should leave the chat while typing")
	}
	later := h.m.now().Add(25 * time.Hour)
	h.m.now = func() time.Time { return later }
	h.event(chat.Event{Type: "message", Message: chat.Message{ID: 3, Login: "bob", Body: "hey", TS: later.UnixMilli()}})
	if h.m.chat.unread != 1 || !strings.Contains(h.m.View(), "(1)") {
		t.Fatal("unread badge missing")
	}
	if len(h.m.chat.messages) != 1 {
		t.Fatalf("expired messages kept: %d", len(h.m.chat.messages))
	}
	h.event(chat.Event{Type: "join", Login: "ada"})
	h.event(chat.Event{Type: "leave", Login: "bob"})
	if got := strings.Join(h.m.chat.online, ","); got != "ada,yuakdik" {
		t.Fatalf("online=%s", got)
	}
	h.runes("6")
	if h.m.chat.unread != 0 {
		t.Fatal("opening the tab should clear unread")
	}
}

func TestChatReconnectsOnlyAfterTransientErrors(t *testing.T) {
	h, svc := onlineHarness(t)
	old := h.m.chat.gen
	if cmd := h.update(chatEventMsg{gen: old, err: errors.New("eof")}); cmd == nil || h.m.chat.phase != chatWaitingRetry {
		t.Fatal("transient error should schedule a retry")
	}
	cmd := h.update(chatRetryMsg{gen: old})
	h.update(cmd())
	if svc.connects != 2 {
		t.Fatalf("connects=%d", svc.connects)
	}
	h.event(chat.Event{Type: "welcome", Login: "yuakdik"})
	h.update(chatEventMsg{gen: old, err: errors.New("stale")})
	if h.m.chat.phase != chatOnline {
		t.Fatal("events from an old connection must be ignored")
	}
	if cmd := h.update(chatEventMsg{gen: h.m.chat.gen, err: chat.ErrBanned}); cmd != nil || h.m.chat.phase != chatStopped {
		t.Fatal("a ban must stop reconnects")
	}
	h.runes("q")
	if !h.m.quitting {
		t.Fatal("q should quit when chat is stopped")
	}
}

func TestChatLeave(t *testing.T) {
	h, svc := onlineHarness(t)
	prev := chatLeaveGrace
	chatLeaveGrace = 0
	defer func() { chatLeaveGrace = prev }()
	h.runes("/leave")
	h.update(h.key(tea.KeyEnter)())
	if svc.joined || !svc.session.closed || h.m.chat.session != nil || h.m.statusErr {
		t.Fatal("/leave should close the session and forget the opt-in")
	}
	if len(svc.session.sent) != 1 || svc.session.sent[0].Type != "leave" {
		t.Fatalf("server was not told: %+v", svc.session.sent)
	}
}

func TestChatRenderStaysInBounds(t *testing.T) {
	h, _ := onlineHarness(t)
	for i := 3; i < 60; i++ {
		h.event(chat.Event{Type: "message", Message: chat.Message{
			ID: int64(i), Login: "averyveryverylonglogin", TS: h.m.now().UnixMilli(),
			Body: strings.Repeat("日本語🎉 word ", i%9) + strings.Repeat("x", i*3),
		}})
		h.event(chat.Event{Type: "join", Login: fmt.Sprintf("user%02d", i)})
	}
	check := func(label string) {
		for _, sz := range [][2]int{{42, 14}, {60, 20}, {88, 28}, {120, 36}} {
			h.update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
			lines := strings.Split(h.m.View(), "\n")
			if len(lines) != sz[1] {
				t.Errorf("%s %v: %d lines", label, sz, len(lines))
			}
			for _, l := range lines {
				if w := lipgloss.Width(l); w > sz[0] {
					t.Errorf("%s %v: width %d: %q", label, sz, w, l)
				}
			}
		}
	}
	h.m.chat.unread = 120
	h.runes(strings.Repeat("uzun mesaj ", 40))
	check("typing")
	h.key(tea.KeyEsc)
	for i := 0; i < 8; i++ {
		h.key(tea.KeyPgUp)
	}
	check("browsing")
	for i := 0; i < 20; i++ {
		h.event(chat.Event{Type: "dm", Message: chat.Message{ID: int64(100 + i), Login: fmt.Sprintf("averylongpeerlogin%02d", i), To: "yuakdik", Body: "x", TS: h.m.now().UnixMilli()}})
	}
	check("many threads")
	if !strings.Contains(h.m.View(), "▌") {
		t.Error("selected message is not visible")
	}
	h.m.chat.joined = false
	check("intro")
}

func (h *chatHarness) dm(id int64, from, to, body string) tea.Cmd {
	cmd := h.m.applyChatEvent(chat.Event{Type: "dm", Message: chat.Message{ID: id, Login: from, To: to, Body: body, TS: h.m.now().UnixMilli()}})
	return cmd
}

func TestDirectMessageFlow(t *testing.T) {
	h, svc := onlineHarness(t)
	sess := svc.session

	// A message for a closed conversation only raises unread counts and never enters the room.
	if cmd := h.dm(10, "ada", "yuakdik", "gizli"); cmd != nil {
		t.Fatal("must not be marked read while hidden")
	}
	if h.m.chatUnreadTotal() != 1 || strings.Contains(h.m.View(), "gizli") {
		t.Fatal("hidden DM should be unread and not shown in the room")
	}

	h.runes("room draft")
	h.key(tea.KeyCtrlN)() // -> ada
	if h.m.chat.view != "ada" || h.m.chat.input != "" {
		t.Fatalf("view=%q input=%q", h.m.chat.view, h.m.chat.input)
	}
	h.event(chat.Event{Type: "thread", Login: "ada", Member: true, Messages: []chat.Message{{ID: 10, Login: "ada", To: "yuakdik", Body: "gizli", TS: h.m.now().UnixMilli()}}})
	if h.m.chatUnreadTotal() != 0 || !strings.Contains(h.m.View(), "gizli") {
		t.Fatal("opening should show the DM and clear unread")
	}
	if cmd := h.dm(11, "ada", "yuakdik", "2"); cmd == nil {
		t.Fatal("a DM in the open view should be marked read")
	}

	h.runes("cevap")
	h.key(tea.KeyEnter)()
	last := sess.sent[len(sess.sent)-1]
	if last != (chat.Command{Type: "dm", Login: "ada", Body: "cevap"}) {
		t.Fatalf("sent %+v", last)
	}

	// Refused text returns to its own conversation, even after switching away.
	h.key(tea.KeyCtrlP)
	if h.m.chat.view != "" || h.m.chat.input != "room draft" {
		t.Fatalf("view=%q input=%q", h.m.chat.view, h.m.chat.input)
	}
	h.event(chat.Event{Type: "error", Code: "rate_limited", Login: "ada"})
	if h.m.chat.input != "room draft" {
		t.Fatal("DM text leaked into the room input")
	}
	h.key(tea.KeyCtrlN)
	if h.m.chat.input != "cevap" {
		t.Fatalf("draft lost: %q", h.m.chat.input)
	}

	// Room messages count as unread while a DM is open; blocking the open peer returns to the room.
	h.event(chat.Event{Type: "message", Message: chat.Message{ID: 12, Login: "bob", Body: "hey", TS: h.m.now().UnixMilli()}})
	if h.m.chat.unread != 1 {
		t.Fatal("room message should be unread behind a DM")
	}
	h.event(chat.Event{Type: "history", Blocked: []string{"ada"}})
	if h.m.chat.view != "" || h.m.chat.unread != 0 {
		t.Fatal("blocking the open peer should return to the room")
	}
}

func TestClusterShortcutOpensDirectMessage(t *testing.T) {
	h, svc := onlineHarness(t)
	h.key(tea.KeyTab)
	h.update(h.runes("5")())
	target := ""
	for ri, row := range h.m.clusterGrids[h.m.clusterIdx].Seats {
		for si, cell := range row {
			if cell.Location != nil && cell.Location.User.Login != "yuakdik" {
				h.m.clusterRowCursor, h.m.clusterSeatCursor = ri, si
				target = cell.Location.User.Login
			}
		}
	}
	if target == "" {
		t.Fatal("fixture has no other student")
	}
	cmd := h.runes("c")
	if h.m.activeTab != tabChat || h.m.chat.view != strings.ToLower(target) || cmd == nil {
		t.Fatalf("tab=%d view=%q", h.m.activeTab, h.m.chat.view)
	}
	cmd()
	if last := svc.session.sent[len(svc.session.sent)-1]; last.Type != "open" {
		t.Fatalf("sent %+v", last)
	}
}

func TestDirectMessageTargetSurvivesOptIn(t *testing.T) {
	svc := &fakeChatService{session: &fakeChatSession{}}
	h := newChatHarness(t, svc)
	h.m, _ = h.m.openChatWith("Bob")
	h.update(h.key(tea.KeyEnter)())
	h.event(chat.Event{Type: "welcome", Login: "yuakdik", MaxChars: 500})
	if h.m.chat.view != "bob" {
		t.Fatalf("view=%q", h.m.chat.view)
	}
	h.event(chat.Event{Type: "thread", Login: "bob", Member: false})
	if !h.m.statusErr {
		t.Fatal("should warn that bob does not use chat")
	}
}

func TestChatDeleteOwnMessage(t *testing.T) {
	h, svc := onlineHarness(t)
	h.key(tea.KeyEsc) // selects bob's message
	h.runes("d")
	if h.m.chat.confirm != "" || !h.m.statusErr {
		t.Fatal("deleting someone else's message must be refused")
	}
	h.key(tea.KeyUp)
	h.runes("d")
	h.runes("y")()
	if last := svc.session.sent[len(svc.session.sent)-1]; last != (chat.Command{Type: "delete", MessageID: 1}) {
		t.Fatalf("sent %+v", last)
	}

	// The selected message vanishing must cancel a pending confirmation.
	h.runes("d")
	h.event(chat.Event{Type: "deleted", ID: 1})
	if h.m.chat.confirm != "" || h.m.chat.selectedID != 2 || strings.Contains(h.m.View(), "mine") {
		t.Fatalf("confirm=%q selected=%d", h.m.chat.confirm, h.m.chat.selectedID)
	}
	h.event(chat.Event{Type: "ok", Action: "delete"})
	if strings.Contains(h.m.statusMsg, "%!") {
		t.Fatalf("status %q", h.m.statusMsg)
	}
}

func TestChatMentionBadgeAndDeletion(t *testing.T) {
	h, _ := onlineHarness(t)
	h.key(tea.KeyTab)
	say := func(id int64, body string) {
		h.event(chat.Event{Type: "message", Message: chat.Message{ID: id, Login: "bob", Body: body, TS: h.m.now().UnixMilli()}})
	}
	say(5, "hey @yuakdikx")
	if strings.Contains(h.m.View(), "(1) @") {
		t.Fatal("a longer login is not a mention")
	}
	say(6, "hey @Yuakdik!")
	if !strings.Contains(h.m.View(), "(2) @") {
		t.Fatal("mention badge missing")
	}
	h.event(chat.Event{Type: "deleted", ID: 6})
	if h.m.chat.unread != 1 || strings.Contains(h.m.View(), "(1) @") {
		t.Fatalf("unread=%d after deleting the mention", h.m.chat.unread)
	}
	h.event(chat.Event{Type: "deleted", ID: 2}) // already read
	if h.m.chat.unread != 1 {
		t.Fatal("deleting a read message must not change the unread count")
	}
}
