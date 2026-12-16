package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
)

const (
	starRepoURL   = "https://github.com/emreakdik/42-cli"
	starStateFile = "star_reminder.json"
)

type starReminderState struct {
	Shown   bool      `json:"shown"`
	ShownAt time.Time `json:"shown_at,omitempty"`
}

// maybeShowStarReminderOnce prints a one-time GitHub star reminder on first successful auth
// and persists state so it is never displayed again.
func maybeShowStarReminderOnce(cacheDir string, now time.Time, out io.Writer) bool {
	if strings.TrimSpace(os.Getenv("INTRA_NO_STAR_PROMPT")) != "" || out == nil || cacheDir == "" {
		return false
	}

	path := filepath.Join(cacheDir, starStateFile)
	var st starReminderState
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &st)
	}
	if st.Shown {
		return false
	}

	starStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#D29922"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	fmt.Fprintf(out, "\n%s %s\n", starStyle.Render("★"), mutedStyle.Render(i18n.T("star.reminder", starRepoURL)))

	st.Shown = true
	st.ShownAt = now
	if err := os.MkdirAll(cacheDir, 0o700); err == nil {
		if raw, err := json.MarshalIndent(&st, "", "  "); err == nil {
			_ = os.WriteFile(path, raw, 0o600)
		}
	}
	return true
}

func maybeShowFirstAuthStarReminder(out io.Writer) {
	if !isInteractiveTTY() {
		return
	}
	cacheDir, err := config.DefaultCacheDir()
	if err != nil {
		return
	}
	maybeShowStarReminderOnce(cacheDir, time.Now(), out)
}
