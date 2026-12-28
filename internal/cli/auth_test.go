package cli

import (
	"bufio"
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/emreakdik/42-cli/internal/config"
)

func TestPromptAppCredentialsFirstSetupDefaultOpensBrowser(t *testing.T) {
	cfg := config.DefaultConfig()
	flags := &loginFlags{}
	in := bufio.NewReader(strings.NewReader("\nmy-uid\nmy-secret\n"))
	var out bytes.Buffer

	var openedURL string
	openBrowser := func(u string) error {
		openedURL = u
		return nil
	}

	if err := promptAppCredentials(in, &out, &cfg, flags, openBrowser); err != nil {
		t.Fatalf("promptAppCredentials() error = %v", err)
	}

	if openedURL != intraNewOAuthAppURL {
		t.Fatalf("openedURL = %q, want %q", openedURL, intraNewOAuthAppURL)
	}
	if cfg.ClientID != "my-uid" {
		t.Fatalf("ClientID = %q, want %q", cfg.ClientID, "my-uid")
	}
	if cfg.ClientSecret != "my-secret" {
		t.Fatalf("ClientSecret = %q, want %q", cfg.ClientSecret, "my-secret")
	}
	if !strings.Contains(out.String(), "http://localhost:8080/callback") {
		t.Fatalf("expected redirect URI in output, got:\n%s", out.String())
	}
}

func TestPromptAppCredentialsFirstSetupDeclineBrowser(t *testing.T) {
	cfg := config.DefaultConfig()
	flags := &loginFlags{}
	in := bufio.NewReader(strings.NewReader("n\nuid-123\nsecret-456\n"))
	var out bytes.Buffer

	called := false
	openBrowser := func(string) error {
		called = true
		return nil
	}

	if err := promptAppCredentials(in, &out, &cfg, flags, openBrowser); err != nil {
		t.Fatalf("promptAppCredentials() error = %v", err)
	}

	if called {
		t.Fatal("openBrowser should not be called when user answers 'n'")
	}
	if cfg.ClientID != "uid-123" || cfg.ClientSecret != "secret-456" {
		t.Fatalf("unexpected credentials: id=%q secret=%q", cfg.ClientID, cfg.ClientSecret)
	}
}

func TestPromptAppCredentialsBrowserErrorIsNonFatal(t *testing.T) {
	cfg := config.DefaultConfig()
	flags := &loginFlags{}
	in := bufio.NewReader(strings.NewReader("y\nuid-err\nsecret-err\n"))
	var out bytes.Buffer

	openBrowser := func(string) error {
		return errors.New("no DISPLAY")
	}

	if err := promptAppCredentials(in, &out, &cfg, flags, openBrowser); err != nil {
		t.Fatalf("promptAppCredentials() error = %v", err)
	}

	if cfg.ClientID != "uid-err" || cfg.ClientSecret != "secret-err" {
		t.Fatalf("unexpected credentials: id=%q secret=%q", cfg.ClientID, cfg.ClientSecret)
	}
	if !strings.Contains(out.String(), "Could not open browser automatically") {
		t.Fatalf("expected fallback message in output, got:\n%s", out.String())
	}
}

func TestPromptAppCredentialsReconfigurePreservesExistingAndUpdatesRedirect(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.ClientID = "existing-uid"
	cfg.ClientSecret = "existing-secret"
	flags := &loginFlags{reconfigure: true}

	// Default Enter for browser, Enter for UID, Enter for Secret, custom Redirect URI.
	in := bufio.NewReader(strings.NewReader("\n\n\nhttp://localhost:9090/callback\n"))
	var out bytes.Buffer

	var openedURL string
	openBrowser := func(u string) error {
		openedURL = u
		return nil
	}

	if err := promptAppCredentials(in, &out, &cfg, flags, openBrowser); err != nil {
		t.Fatalf("promptAppCredentials() error = %v", err)
	}

	if openedURL != intraOAuthAppsURL {
		t.Fatalf("openedURL = %q, want %q", openedURL, intraOAuthAppsURL)
	}
	if cfg.ClientID != "existing-uid" {
		t.Fatalf("ClientID = %q, want %q", cfg.ClientID, "existing-uid")
	}
	if cfg.ClientSecret != "existing-secret" {
		t.Fatalf("ClientSecret = %q, want %q", cfg.ClientSecret, "existing-secret")
	}
	if cfg.RedirectURI != "http://localhost:9090/callback" {
		t.Fatalf("RedirectURI = %q, want %q", cfg.RedirectURI, "http://localhost:9090/callback")
	}
}

func TestPromptAppCredentialsEmptyEOFDoesNotOpenBrowser(t *testing.T) {
	cfg := config.DefaultConfig()
	flags := &loginFlags{}
	in := bufio.NewReader(strings.NewReader(""))
	var out bytes.Buffer

	called := false
	openBrowser := func(string) error {
		called = true
		return nil
	}

	if err := promptAppCredentials(in, &out, &cfg, flags, openBrowser); err != nil {
		t.Fatalf("promptAppCredentials() error = %v", err)
	}

	if called {
		t.Fatal("openBrowser must not be called on empty EOF stdin")
	}
	if cfg.ClientID != "" || cfg.ClientSecret != "" {
		t.Fatalf("expected empty credentials on EOF stdin, got id=%q secret=%q", cfg.ClientID, cfg.ClientSecret)
	}
}

func TestUsesBroker(t *testing.T) {
	own := config.Config{AuthMode: config.AuthModeCustom, ClientID: "id", ClientSecret: "secret"}
	for name, tc := range map[string]struct {
		cfg   config.Config
		flags loginFlags
		want  bool
	}{
		"first login":               {config.DefaultConfig(), loginFlags{}, true},
		"one-click again":           {config.Config{AuthMode: config.AuthModeBroker, ClientID: "id"}, loginFlags{}, true},
		"own app stays":             {own, loginFlags{}, false},
		"own app switches":          {own, loginFlags{oneClick: true}, true},
		"back to own app":           {config.Config{AuthMode: config.AuthModeBroker, ClientID: "id"}, loginFlags{custom: true}, false},
		"credentials given by flag": {config.DefaultConfig(), loginFlags{clientID: "id"}, false},
	} {
		if got := usesBroker(&tc.cfg, &tc.flags); got != tc.want {
			t.Errorf("%s: usesBroker() = %v", name, got)
		}
	}

	cmd := newAuthLoginCmd()
	cmd.SetArgs([]string{"--one-click", "--custom"})
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	if err := cmd.Execute(); err == nil {
		t.Error("--one-click and --custom must not be accepted together")
	}
}
