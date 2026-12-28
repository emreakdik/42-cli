package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type fakeTokens struct {
	token     string
	refreshed int
}

func (f *fakeTokens) AccessToken(context.Context) (string, error) { return f.token, nil }
func (f *fakeTokens) ForceRefresh(context.Context) (string, error) {
	f.refreshed++
	f.token = "fresh"
	return f.token, nil
}

func TestCleanRemovesTerminalControls(t *testing.T) {
	cases := map[string]string{
		"plain çğş 日本 🎉":            "plain çğş 日本 🎉",
		"\x1b[2J\x1b]0;x\x07hi":     "[2J]0;xhi",
		"\u009b31mred":              "31mred",
		"a\u202eb\u200bc":           "abc",
		"line\r\nbreak\ttab":        "line  break tab",
		"bad\xffutf8":               "badutf8",
		"e\u0301\u0301\u0301\u0301": "e\u0301\u0301",
	}
	for in, want := range cases {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSessionRefreshesTokenAndExchangesFrames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/campus" || r.Header.Get("Authorization") != "Bearer fresh" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"type":"welcome","login":"me","messages":[{"id":1,"login":"bob","body":"\u001b[31mhi"}]}`))
		_, data, _ := conn.Read(r.Context())
		if string(data) != `{"type":"send","body":"yo"}` {
			t.Errorf("unexpected frame %s", data)
		}
		_ = conn.Close(closeReplaced, "replaced")
	}))
	defer srv.Close()

	tokens := &fakeTokens{token: "stale"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := NewClient(srv.URL+"/", tokens).Connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if tokens.refreshed != 1 {
		t.Fatalf("refreshed %d times, want 1", tokens.refreshed)
	}
	ev, err := s.Next()
	if err != nil || ev.Type != "welcome" || ev.Messages[0].Body != "[31mhi" {
		t.Fatalf("Next() = %+v, %v", ev, err)
	}
	if err := s.Send(Command{Type: "send", Body: "yo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Next(); !errors.Is(err, ErrReplaced) || !IsPermanent(err) {
		t.Fatalf("Next() after replace = %v", err)
	}
}

func TestConnectMapsHandshakeErrors(t *testing.T) {
	cases := []struct {
		status    int
		body      string
		want      error
		permanent bool
	}{
		{403, `{"error":"wrong_app"}`, ErrOneClickRequired, true},
		{503, `{"error":"chat_disabled"}`, ErrUnavailable, true},
		{403, `{"error":"banned"}`, ErrBanned, true},
		{401, `{"error":"unauthorized"}`, ErrUnauthorized, true},
		{404, `{"error":"not_found"}`, ErrUnavailable, true},
		{502, `{"error":"upstream_unavailable"}`, nil, false},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		_, err := NewClient(srv.URL, &fakeTokens{token: "t"}).Connect(context.Background())
		srv.Close()
		if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) || IsPermanent(err) != tc.permanent {
			t.Errorf("%d %s: got %v", tc.status, tc.body, err)
		}
	}
}

func TestMentions(t *testing.T) {
	for body, want := range map[string]bool{
		"@bob": true, "selam @Bob, naber": true, "(@bob)": true, "@bobby @bob!": true, "çay @bob'a": true,
		"bob": false, "@bobby": false, "@bob-x": false, "@bob_2": false, "mail@bob": false, "": false,
	} {
		if got := Mentions(body, "bob"); got != want {
			t.Errorf("Mentions(%q) = %v", body, got)
		}
	}
	if Mentions("@ hi", "") {
		t.Error("an empty login must never match")
	}
}

func TestRoomSlug(t *testing.T) {
	for in, want := range map[string]string{"42cursus-minishell": "minishell", "42next-push_swap": "push_swap", " Libft ": "libft", "": ""} {
		if got := RoomSlug(in); got != want {
			t.Errorf("RoomSlug(%q) = %q, want %q", in, got, want)
		}
	}
}
