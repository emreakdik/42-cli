package cli

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
)

func sendWizardKey(m authWizardModel, msg tea.KeyMsg) authWizardModel {
	next, _ := m.Update(msg)
	return next.(authWizardModel)
}

func TestAuthWizardStep1LanguageSelection(t *testing.T) {
	prev := i18n.Current()
	t.Cleanup(func() { i18n.Set(prev) })
	i18n.Set("en")

	cfg := config.DefaultConfig()
	m := newAuthWizardModel(&cfg, &loginFlags{}, nil, nil, &bytes.Buffer{})
	if m.step != wizardStepLang {
		t.Fatalf("initial step = %v, want wizardStepLang", m.step)
	}

	// Move down to Turkish ("tr") and press Enter.
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyDown})
	if i18n.Current() != "tr" {
		t.Fatalf("live preview language = %q, want %q", i18n.Current(), "tr")
	}
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyEnter})

	if cfg.Language != "tr" {
		t.Fatalf("cfg.Language = %q, want %q", cfg.Language, "tr")
	}
	if m.step != wizardStepApp {
		t.Fatalf("step after Enter = %v, want wizardStepApp", m.step)
	}
}

func TestAuthWizardStep2OpenBrowserAndCopyFields(t *testing.T) {
	prev := i18n.Current()
	t.Cleanup(func() { i18n.Set(prev) })
	i18n.Set("en")

	cfg := config.DefaultConfig()
	cfg.Language = "en"

	var openedURL string
	var copied []string
	m := newAuthWizardModel(
		&cfg,
		&loginFlags{},
		func(u string) error {
			openedURL = u
			return nil
		},
		func(text string, _ io.Writer) (string, error) {
			copied = append(copied, text)
			return "pbcopy", nil
		},
		&bytes.Buffer{},
	)
	if m.step != wizardStepApp {
		t.Fatalf("initial step = %v, want wizardStepApp when language is already set", m.step)
	}

	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	if openedURL != intraNewOAuthAppURL {
		t.Fatalf("openedURL = %q, want %q", openedURL, intraNewOAuthAppURL)
	}

	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'2'}})

	if len(copied) != 2 || copied[0] != defaultAppNameSuggestion || copied[1] != "http://localhost:8080/callback" {
		t.Fatalf("copied = %v, want [%q, %q]", copied, defaultAppNameSuggestion, "http://localhost:8080/callback")
	}

	view := m.View()
	if !strings.Contains(view, "✓") {
		t.Fatalf("expected checkmark badges in view, got:\n%s", view)
	}
}

func TestAuthWizardStep3ValidationAndCompletion(t *testing.T) {
	prev := i18n.Current()
	t.Cleanup(func() { i18n.Set(prev) })
	i18n.Set("en")

	cfg := config.DefaultConfig()
	cfg.Language = "en"
	m := newAuthWizardModel(&cfg, &loginFlags{}, nil, nil, &bytes.Buffer{})
	// Advance from Step 2 to Step 3.
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.step != wizardStepCreds {
		t.Fatalf("step = %v, want wizardStepCreds", m.step)
	}

	// Empty Enter moves to field 1, second Enter validates, focuses UID (field 0), and stays on Step 3.
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.done || m.step != wizardStepCreds || m.errMsg == "" || m.activeField != 0 {
		t.Fatalf("expected inline validation error focusing UID, got done=%v step=%v field=%d err=%q", m.done, m.step, m.activeField, m.errMsg)
	}

	// Paste UID into field 0, Tab to Secret (field 1), paste Secret, Enter to finish.
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("u-intra-123")})
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyTab})
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s-intra-456")})
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyEnter})

	if !m.done {
		t.Fatal("expected wizard to complete after valid UID & Secret")
	}
	if cfg.ClientID != "u-intra-123" || cfg.ClientSecret != "s-intra-456" {
		t.Fatalf("unexpected credentials: id=%q secret=%q", cfg.ClientID, cfg.ClientSecret)
	}
}

func TestAuthWizardEscCancels(t *testing.T) {
	cfg := config.DefaultConfig()
	m := newAuthWizardModel(&cfg, &loginFlags{}, nil, nil, &bytes.Buffer{})
	m = sendWizardKey(m, tea.KeyMsg{Type: tea.KeyEsc})
	if !m.canceled {
		t.Fatal("expected Esc to set canceled=true")
	}

	// Browser error on Step 2 should be non-fatal and show message.
	cfg2 := config.DefaultConfig()
	cfg2.Language = "en"
	m2 := newAuthWizardModel(&cfg2, &loginFlags{}, func(string) error { return errors.New("boom") }, nil, &bytes.Buffer{})
	m2 = sendWizardKey(m2, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	if !m2.browserErr || m2.browserStatus == "" {
		t.Fatal("expected browser error status on failed openBrowser")
	}
}
