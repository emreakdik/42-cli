package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
)

func TestRunLangSetAndShow(t *testing.T) {
	prev := i18n.Current()
	t.Cleanup(func() { i18n.Set(prev) })
	i18n.Set("en")

	store := config.NewStore(t.TempDir())
	var out bytes.Buffer

	if err := runLang(store, "tr", false, &out); err != nil {
		t.Fatalf("runLang(tr) error = %v", err)
	}
	if i18n.Current() != "tr" {
		t.Fatalf("i18n.Current() = %q, want %q", i18n.Current(), "tr")
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.Language != "tr" {
		t.Fatalf("cfg.Language = %q, want %q", cfg.Language, "tr")
	}

	out.Reset()
	if err := runLang(store, "", false, &out); err != nil {
		t.Fatalf("runLang(show) error = %v", err)
	}
	if !strings.Contains(out.String(), "tr (Türkçe)") {
		t.Fatalf("expected current language in output, got:\n%s", out.String())
	}

	err = runLang(store, "zz", false, &out)
	var ue *UserError
	if !errors.As(err, &ue) {
		t.Fatalf("expected *UserError for invalid language, got %v", err)
	}
}

func TestStoreNeedsLogin(t *testing.T) {
	store := config.NewStore(t.TempDir())
	if !storeNeedsLogin(store) {
		t.Fatal("expected empty store to need login")
	}

	cfg := config.DefaultConfig()
	cfg.ClientID = "uid"
	cfg.ClientSecret = "secret"
	if err := store.SaveConfig(&cfg); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	if !storeNeedsLogin(store) {
		t.Fatal("expected store without token to need login")
	}

	expiredNoRefresh := &config.Token{
		AccessToken: "tok",
		ExpiresAt:   time.Now().Add(-time.Hour),
	}
	if err := store.SaveToken(expiredNoRefresh); err != nil {
		t.Fatalf("SaveToken() error = %v", err)
	}
	if !storeNeedsLogin(store) {
		t.Fatal("expected expired token without refresh token to need login")
	}

	validTok := &config.Token{
		AccessToken:  "tok",
		RefreshToken: "ref",
		ExpiresAt:    time.Now().Add(time.Hour),
	}
	if err := store.SaveToken(validTok); err != nil {
		t.Fatalf("SaveToken() error = %v", err)
	}
	if storeNeedsLogin(store) {
		t.Fatal("expected store with valid config and token not to need login")
	}
}

func TestInitLanguageFromEnv(t *testing.T) {
	prev := i18n.Current()
	t.Cleanup(func() { i18n.Set(prev) })

	t.Setenv("INTRA_LANG", "fr")
	initLanguage()
	if i18n.Current() != "fr" {
		t.Fatalf("i18n.Current() = %q, want %q", i18n.Current(), "fr")
	}
}
