package cli

import (
	"context"
	"errors"
	"testing"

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
