package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
	"github.com/emreakdik/42-cli/internal/update"
	"github.com/emreakdik/42-cli/internal/version"
)

type updateFlags struct {
	checkOnly bool
	yes       bool
	force     bool
}

func newUpdateCmd(opts *rootOptions) *cobra.Command {
	flags := &updateFlags{}
	cmd := &cobra.Command{
		Use:     "update",
		Aliases: []string{"upgrade"},
		Short:   i18n.T("cmd.update.short"),
		Long:    i18n.T("cmd.update.long"),
		Example: strings.Join([]string{
			"intra update # " + i18n.T("update.ex.default"),
			"intra update --check # " + i18n.T("update.ex.check"),
			"intra update -y # " + i18n.T("update.ex.yes"),
		}, "\n"),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runUpdate(cmd.Context(), opts, flags, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}

	cmd.Flags().BoolVar(&flags.checkOnly, "check", false, i18n.T("update.flag.check"))
	cmd.Flags().BoolVarP(&flags.yes, "yes", "y", false, i18n.T("update.flag.yes"))
	cmd.Flags().BoolVar(&flags.force, "force", false, i18n.T("update.flag.force"))
	return cmd
}

func newDefaultUpdater() *update.Updater {
	cacheDir, _ := config.DefaultCacheDir()
	return update.NewUpdater(cacheDir)
}

func runUpdate(parentCtx context.Context, opts *rootOptions, flags *updateFlags, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithTimeout(parentCtx, 60*time.Second)
	defer cancel()

	u := newDefaultUpdater()
	res, err := u.CheckLatest(ctx, version.Version)
	if err != nil {
		return &UserError{
			Message: i18n.T("update.err.check_failed"),
			Detail:  err.Error(),
			Hint:    i18n.T("update.err.check_hint"),
			Cause:   err,
		}
	}

	if opts != nil && opts.jsonOut {
		return writeJSON(out, struct {
			CurrentVersion string `json:"current_version"`
			LatestVersion  string `json:"latest_version"`
			UpdateAvail    bool   `json:"update_available"`
			ReleaseURL     string `json:"release_url,omitempty"`
		}{
			CurrentVersion: res.CurrentVersion,
			LatestVersion:  res.LatestVersion,
			UpdateAvail:    res.UpdateAvail,
			ReleaseURL:     res.ReleaseURL,
		})
	}

	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	okStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})

	if !res.UpdateAvail && !(flags != nil && flags.force) {
		fmt.Fprintln(out, okStyle.Render("✓")+" "+i18n.T("update.up_to_date", res.CurrentVersion))
		return nil
	}

	fmt.Fprintf(out, "%s %s\n",
		accentStyle.Render("↑"),
		i18n.T("update.available", res.CurrentVersion, res.LatestVersion),
	)
	if flags != nil && flags.checkOnly {
		fmt.Fprintln(out, "  "+mutedStyle.Render(i18n.T("update.run_hint")))
		return nil
	}

	if flags == nil || !flags.yes {
		if !confirmUpdatePrompt(in, out) {
			fmt.Fprintln(out, mutedStyle.Render(i18n.T("update.canceled")))
			return nil
		}
	}

	fmt.Fprintln(out, mutedStyle.Render("→ "+i18n.T("update.downloading", res.LatestVersion)))
	if err := u.Apply(ctx, res.Release, ""); err != nil {
		return &UserError{
			Message: i18n.T("update.err.apply_failed"),
			Detail:  err.Error(),
			Hint:    i18n.T("update.err.apply_hint"),
			Cause:   err,
		}
	}

	fmt.Fprintln(out, okStyle.Render("✓")+" "+i18n.T("update.done", res.LatestVersion))
	return nil
}

// maybePromptAutoUpdate checks (via the 12h cache) if a newer 42-cli release exists
// and offers an interactive one-key confirmation prompt to update immediately.
// It returns true if an update prompt was displayed.
func maybePromptAutoUpdate(cmd *cobra.Command, opts *rootOptions) bool {
	if cmd == nil || (opts != nil && opts.jsonOut) {
		return false
	}
	if strings.TrimSpace(os.Getenv("INTRA_NO_UPDATE_CHECK")) != "" {
		return false
	}
	if !isInteractiveTTY() {
		return false
	}
	switch cmd.Name() {
	case "update", "upgrade", "completion", "help", "__complete", "__completeNoDesc":
		return false
	}

	u := newDefaultUpdater()
	res := u.CheckPassive(cmd.Context(), version.Version)
	if res == nil || !res.UpdateAvail {
		return false
	}

	out := os.Stderr
	accentStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	okStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	mutedStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})

	fmt.Fprintln(out)
	fmt.Fprintf(out, "%s %s\n",
		accentStyle.Render("↑"),
		i18n.T("update.available", res.CurrentVersion, res.LatestVersion),
	)
	if !confirmUpdatePrompt(cmd.InOrStdin(), out) {
		u.RecordDeclined(res.LatestVersion)
		return true
	}

	fmt.Fprintln(out, mutedStyle.Render("→ "+i18n.T("update.downloading", res.LatestVersion)))
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := u.Apply(ctx, res.Release, ""); err != nil {
		fmt.Fprintln(out, errStyle.Render("✗ "+i18n.T("update.err.apply_failed")+": "+err.Error()))
		return true
	}
	fmt.Fprintln(out, okStyle.Render("✓")+" "+i18n.T("update.done", res.LatestVersion))
	return true
}

func confirmUpdatePrompt(in io.Reader, out io.Writer) bool {
	if in == nil {
		in = os.Stdin
	}
	fmt.Fprintf(out, "  %s ", i18n.T("update.prompt"))
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		return false
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "" || ans == "y" || ans == "yes" || ans == "e" || ans == "evet" || ans == "o" || ans == "oui" || ans == "s" || ans == "si" || ans == "sim"
}
