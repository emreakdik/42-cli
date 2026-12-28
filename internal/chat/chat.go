// Package chat connects to the hosted 42-cli campus chat room over a WebSocket.
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/emreakdik/42-cli/internal/version"
)

const (
	dialTimeout  = 15 * time.Second
	writeTimeout = 10 * time.Second
	pingInterval = 30 * time.Second
	readLimit    = 1 << 20

	closeLeft     = websocket.StatusCode(4001)
	closeBanned   = websocket.StatusCode(4003)
	closeReplaced = websocket.StatusCode(4008)
)

// Permanent failures: reconnecting automatically would not help.
var (
	ErrOneClickRequired = errors.New("chat requires one-click login")
	ErrUnauthorized     = errors.New("42 session rejected by chat")
	ErrBanned           = errors.New("banned from chat")
	ErrLeft             = errors.New("left the chat from another session")
	ErrReplaced         = errors.New("chat session replaced by a newer one")
	ErrUnavailable      = errors.New("chat is not available on this server")
	ErrNoCampus         = errors.New("no campus on this 42 account")
)

// IsPermanent reports whether err should stop automatic reconnects.
func IsPermanent(err error) bool {
	for _, target := range []error{ErrOneClickRequired, ErrUnauthorized, ErrBanned, ErrLeft, ErrReplaced, ErrUnavailable, ErrNoCampus} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// Message is a single chat message. To is set in direct messages and Room in project rooms.
type Message struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	To    string `json:"to"`
	Room  string `json:"room"`
	Body  string `json:"body"`
	TS    int64  `json:"ts"`
}

// Thread summarizes a direct conversation.
type Thread struct {
	Login  string  `json:"login"`
	Unread int     `json:"unread"`
	Last   Message `json:"last"`
}

// Time returns the server timestamp in local time.
func (m Message) Time() time.Time { return time.UnixMilli(m.TS) }

// Room is a project room the user may enter. Unread and Mentioned are only set for joined rooms.
type Room struct {
	Slug      string  `json:"slug"`
	Name      string  `json:"name"`
	Active    bool    `json:"active"`
	Joined    bool    `json:"joined"`
	Unread    int     `json:"unread"`
	Mentioned bool    `json:"mentioned"`
	Last      Message `json:"last"`
}

// RoomSlug maps a 42 project slug to its room, which the classic and "42next" versions share.
func RoomSlug(projectSlug string) string {
	slug := strings.ToLower(strings.TrimSpace(projectSlug))
	for _, prefix := range []string{"42cursus-", "42next-", "c-piscine-"} {
		if strings.HasPrefix(slug, prefix) {
			return strings.TrimPrefix(slug, prefix)
		}
	}
	return slug
}

// Event is a server-to-client frame. Type is one of welcome, message, dm, thread, read, deleted,
// room, rooms, room_members, join, leave, history, ok, error.
type Event struct {
	Type           string    `json:"type"`
	ID             int64     `json:"id"`
	Login          string    `json:"login"`
	Campus         string    `json:"campus"`
	Online         []string  `json:"online"`
	Messages       []Message `json:"messages"`
	Blocked        []string  `json:"blocked"`
	CampusRead     int64     `json:"campus_read"`
	Threads        []Thread  `json:"threads"`
	Room           string    `json:"room"`
	Rooms          []Room    `json:"rooms"`
	Members        []string  `json:"members"`
	Member         bool      `json:"member"`
	RetentionHours float64   `json:"retention_hours"`
	DMRetention    float64   `json:"dm_retention_hours"`
	MaxChars       int       `json:"max_chars"`
	Message        Message   `json:"message"`
	Action         string    `json:"action"`
	Code           string    `json:"code"`
}

// Command is a client-to-server frame. Type is one of send, dm, open, read, leave, block, unblock,
// delete, report, join, part.
type Command struct {
	Type      string `json:"type"`
	Body      string `json:"body,omitempty"`
	Login     string `json:"login,omitempty"`
	Room      string `json:"room,omitempty"`
	MessageID int64  `json:"message_id,omitempty"`
}

// TokenProvider supplies 42 access tokens.
type TokenProvider interface {
	AccessToken(ctx context.Context) (string, error)
	ForceRefresh(ctx context.Context) (string, error)
}

// Client opens chat sessions against a 42-cli broker.
type Client struct {
	brokerURL string
	tokens    TokenProvider
}

// NewClient creates a chat Client for brokerURL.
func NewClient(brokerURL string, tokens TokenProvider) *Client {
	return &Client{brokerURL: strings.TrimRight(brokerURL, "/"), tokens: tokens}
}

// Session is a live chat connection. Next and Send may be used concurrently.
type Session struct {
	conn   *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
}

// Connect opens a session, refreshing the 42 token once if the server rejects it.
func (c *Client) Connect(ctx context.Context) (*Session, error) {
	token, err := c.tokens.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	s, err := c.dial(ctx, token)
	if errors.Is(err, ErrUnauthorized) {
		if token, err = c.tokens.ForceRefresh(ctx); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnauthorized, err)
		}
		s, err = c.dial(ctx, token)
	}
	return s, err
}

func (c *Client) dial(ctx context.Context, token string) (*Session, error) {
	dialCtx, cancelDial := context.WithTimeout(ctx, dialTimeout)
	defer cancelDial()

	conn, resp, err := websocket.Dial(dialCtx, c.brokerURL+"/chat/campus", &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": {"Bearer " + token},
			"User-Agent":    {"42-cli/" + version.Version},
		},
	})
	if err != nil {
		if resp != nil {
			return nil, handshakeError(resp)
		}
		return nil, fmt.Errorf("connect to chat: %w", err)
	}
	conn.SetReadLimit(readLimit)

	sessCtx, cancel := context.WithCancel(ctx)
	s := &Session{conn: conn, ctx: sessCtx, cancel: cancel}
	go s.keepAlive()
	return s, nil
}

func handshakeError(resp *http.Response) error {
	var body struct {
		Error string `json:"error"`
	}
	if resp.Body != nil {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		_ = json.Unmarshal(data, &body)
	}
	switch {
	case body.Error == "wrong_app":
		return ErrOneClickRequired
	case body.Error == "banned":
		return ErrBanned
	case body.Error == "no_campus":
		return ErrNoCampus
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrUnauthorized
	case resp.StatusCode == http.StatusNotFound || body.Error == "chat_not_configured" || body.Error == "chat_disabled":
		return ErrUnavailable
	}
	return fmt.Errorf("connect to chat: HTTP %d", resp.StatusCode)
}

// keepAlive detects dead connections; a failed ping ends the session, which unblocks Next.
func (s *Session) keepAlive() {
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(s.ctx, writeTimeout)
			err := s.conn.Ping(ctx)
			cancel()
			if err != nil {
				s.Close()
				return
			}
		}
	}
}

// Next blocks until the next event arrives or the session ends.
func (s *Session) Next() (Event, error) {
	for {
		_, data, err := s.conn.Read(s.ctx)
		if err != nil {
			s.Close()
			switch websocket.CloseStatus(err) {
			case closeLeft:
				return Event{}, ErrLeft
			case closeBanned:
				return Event{}, ErrBanned
			case closeReplaced:
				return Event{}, ErrReplaced
			}
			return Event{}, fmt.Errorf("chat connection lost: %w", err)
		}
		var ev Event
		if json.Unmarshal(data, &ev) != nil {
			continue
		}
		ev.clean()
		return ev, nil
	}
}

// Send writes a command to the server.
func (s *Session) Send(cmd Command) error {
	data, err := json.Marshal(cmd)
	if err != nil {
		return fmt.Errorf("encode chat command: %w", err)
	}
	ctx, cancel := context.WithTimeout(s.ctx, writeTimeout)
	defer cancel()
	if err := s.conn.Write(ctx, websocket.MessageText, data); err != nil {
		return fmt.Errorf("send chat command: %w", err)
	}
	return nil
}

// Close ends the session immediately.
func (s *Session) Close() {
	s.cancel()
	_ = s.conn.CloseNow()
}

func (e *Event) clean() {
	e.Login = Clean(e.Login)
	e.Campus = Clean(e.Campus)
	e.Message.clean()
	for i := range e.Messages {
		e.Messages[i].clean()
	}
	for i := range e.Threads {
		e.Threads[i].Login = Clean(e.Threads[i].Login)
		e.Threads[i].Last.clean()
	}
	e.Room = Clean(e.Room)
	for i := range e.Rooms {
		e.Rooms[i].Slug = Clean(e.Rooms[i].Slug)
		e.Rooms[i].Name = Clean(e.Rooms[i].Name)
		e.Rooms[i].Last.clean()
	}
	for _, list := range [][]string{e.Online, e.Blocked, e.Members} {
		for i := range list {
			list[i] = Clean(list[i])
		}
	}
}

func (m *Message) clean() {
	m.Login = Clean(m.Login)
	m.To = Clean(m.To)
	m.Room = Clean(m.Room)
	m.Body = Clean(m.Body)
}

// Clean makes untrusted text safe to print on one terminal line: it drops control, escape,
// bidi-override and invisible format characters, and caps stacked combining marks.
// The server does the same; the client must not have to trust it.
func Clean(s string) string {
	var b strings.Builder
	marks := 0
	for _, r := range strings.ToValidUTF8(s, "") {
		switch {
		case unicode.IsSpace(r):
			r, marks = ' ', 0
		case unicode.Is(unicode.C, r):
			continue
		case unicode.Is(unicode.M, r):
			if marks++; marks > 2 {
				continue
			}
		default:
			marks = 0
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Mentions reports whether body contains "@login" as a whole word, ignoring case.
func Mentions(body, login string) bool {
	if login == "" {
		return false
	}
	body, tag := strings.ToLower(body), "@"+strings.ToLower(login)
	isWord := func(r rune) bool { return r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; ; {
		i := strings.Index(body[from:], tag)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(tag)
		before, _ := utf8.DecodeLastRuneInString(body[:start])
		after, _ := utf8.DecodeRuneInString(body[end:])
		if !isWord(before) && !isWord(after) {
			return true
		}
		from = end
	}
}
