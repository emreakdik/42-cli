package cli

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/chat"
	"github.com/emreakdik/42-cli/internal/config"
)

func TestChatServicePersistsOptInAndRefusesCustomApps(t *testing.T) {
	store := config.NewStore(t.TempDir())
	cfg := config.DefaultConfig()
	cfg.AuthMode = config.AuthModeCustom
	cfg.ClientID, cfg.ClientSecret = "id", "secret"
	if err := store.SaveConfig(&cfg); err != nil {
		t.Fatal(err)
	}
	svc := newChatService(&storedTokenProvider{store: store, cfg: &cfg})
	if svc.Joined() {
		t.Fatal("chat must be off by default")
	}
	if err := svc.SetJoined(true); err != nil {
		t.Fatal(err)
	}
	saved, err := store.LoadConfig()
	if err != nil || !saved.ChatJoined || saved.ClientSecret != "secret" {
		t.Fatalf("saved=%+v err=%v", saved, err)
	}
	if _, err := svc.Connect(context.Background()); !errors.Is(err, chat.ErrOneClickRequired) {
		t.Fatalf("Connect() with a custom app = %v", err)
	}
}

func TestChatShortcutLeavesPeersAndClusterScreens(t *testing.T) {
	key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")}

	peers := newPeersTUIModel(context.Background(), nil, "p", "k", 2, []peerCandidate{{Login: "zeynep"}}, 80, 24, time.Now())
	next, cmd := peers.Update(key)
	if got := next.(peersTUIModel).chatLogin; got != "zeynep" || cmd == nil {
		t.Fatalf("peers chatLogin=%q cmd=%v", got, cmd)
	}

	next, cmd = peers.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
	if !next.(peersTUIModel).chatRoom || cmd == nil {
		t.Fatal("p should leave for the project room")
	}

	loc := api.Location{Host: "k1r1s1", User: api.LocationUser{Login: "ahmet"}}
	grids := buildClusterGridsWithHosts([]api.Location{loc}, nil)
	for _, tc := range []struct{ me, want string }{{"zeynep", "ahmet"}, {"ahmet", ""}} {
		m := newClusterTUIModel(context.Background(), nil, 1, "k", tc.me, "", "", grids, 100, 30, time.Now())
		next, _ := m.Update(key)
		if got := next.(clusterTUIModel).chatLogin; got != tc.want {
			t.Fatalf("cluster as %s: chatLogin=%q want %q", tc.me, got, tc.want)
		}
	}
}
