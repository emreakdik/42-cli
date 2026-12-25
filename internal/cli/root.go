// Package cli implements the intra command tree and terminal output formatting.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/auth"
	"github.com/emreakdik/42-cli/internal/cache"
	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
	"github.com/emreakdik/42-cli/internal/tui"
	"github.com/emreakdik/42-cli/internal/version"
)

const tokenRefreshSkew = 2 * time.Minute

type rootOptions struct {
	noCache bool
	jsonOut bool
	debug   bool

	background bool // refreshing the cache with nobody watching
	staleness  *api.Staleness
}

// Execute builds and runs the root intra command.
func Execute() error {
	return newRootCmd(&rootOptions{}).Execute()
}

// Run builds and executes the root intra command, writing formatted errors to errOut.
func Run(errOut io.Writer) int {
	opts := &rootOptions{}
	if err := newRootCmd(opts).Execute(); err != nil {
		fmt.Fprintln(errOut, FormatError(err, opts.debug))
		return 1
	}
	return 0
}

func initLanguage() {
	if envLang := os.Getenv("INTRA_LANG"); i18n.IsValid(envLang) {
		i18n.Set(envLang)
		return
	}
	store, err := config.NewDefaultStore()
	if err != nil {
		return
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		return
	}
	if i18n.IsValid(cfg.Language) {
		i18n.Set(cfg.Language)
	}
}

func needsLogin() bool {
	store, err := config.NewDefaultStore()
	if err != nil {
		return false
	}
	return storeNeedsLogin(store)
}

func storeNeedsLogin(store *config.Store) bool {
	if store == nil {
		return true
	}
	cfg, err := store.LoadConfig()
	if err != nil || !cfg.HasAuthConfig() {
		return true
	}
	tok, err := store.LoadToken()
	if err != nil {
		return true
	}
	if tok.IsExpired(tokenRefreshSkew) && tok.RefreshToken == "" {
		return true
	}
	return false
}

func runInteractiveDashboard(cmd *cobra.Command, opts *rootOptions) error {
	if needsLogin() {
		accentStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
		fmt.Fprintln(cmd.OutOrStdout(), accentStyle.Render("→")+" "+i18n.T("root.auto_login"))
		if err := runAuthLogin(cmd.Context(), &loginFlags{}, cmd.InOrStdin(), cmd.OutOrStdout()); err != nil {
			if errors.Is(err, ErrSetupCanceled) {
				muted := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
				fmt.Fprintln(cmd.OutOrStdout(), muted.Render(i18n.T("wizard.canceled")))
				return nil
			}
			return err
		}
	}
	client, err := buildAPIClient(opts)
	if err != nil {
		return err
	}
	defer pauseGlobalSpinner()()
	return tui.RunDashboard(cmd.Context(), client)
}

func newRootCmd(opts *rootOptions) *cobra.Command {
	if opts == nil {
		opts = &rootOptions{}
	}
	initLanguage()

	cmd := &cobra.Command{
		Use:     "intra",
		Short:   i18n.T("root.short"),
		Long:    i18n.T("root.long"),
		Version: version.String(),
		Example: strings.Join([]string{
			"intra # " + i18n.T("help.ex.dashboard"),
			"intra cluster # " + i18n.T("help.ex.cluster"),
			"intra cluster <login> # " + i18n.T("help.ex.cluster_find"),
			"intra me # " + i18n.T("help.ex.me"),
			"intra project next # " + i18n.T("help.ex.project_next"),
			"intra slot open +1h 2h # " + i18n.T("help.ex.slot_open"),
			"intra event list # " + i18n.T("help.ex.event_list"),
		}, "\n"),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("unknown command %q for %q", args[0], cmd.CommandPath())
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if isInteractiveTTY() && (opts == nil || !opts.jsonOut) {
				return runInteractiveDashboard(cmd, opts)
			}
			return cmd.Help()
		},
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			allowInstantAnswer(cmd, opts)
		},
		PersistentPostRun: func(cmd *cobra.Command, _ []string) {
			finishInstantAnswer(cmd, opts)
			maybePromptAutoUpdate(cmd, opts)
		},
	}

	cmd.PersistentFlags().BoolVar(&opts.noCache, "no-cache", false, i18n.T("root.flag.no_cache"))
	cmd.PersistentFlags().BoolVar(&opts.jsonOut, "json", false, i18n.T("root.flag.json"))
	cmd.PersistentFlags().BoolVar(&opts.debug, "debug", false, i18n.T("root.flag.debug"))

	cmd.AddGroup(
		&cobra.Group{ID: groupCampus, Title: i18n.T("help.group.campus")},
		&cobra.Group{ID: groupProfile, Title: i18n.T("help.group.profile")},
		&cobra.Group{ID: groupProjects, Title: i18n.T("help.group.projects")},
		&cobra.Group{ID: groupSystem, Title: i18n.T("help.group.system")},
	)
	cmd.SetHelpCommandGroupID(groupSystem)
	cmd.SetCompletionCommandGroupID(groupSystem)

	addGrouped := func(groupID string, sub *cobra.Command) {
		sub.GroupID = groupID
		cmd.AddCommand(sub)
	}

	addGrouped(groupCampus, newDashboardCmd(opts))
	addGrouped(groupCampus, newClusterCmd(opts))
	addGrouped(groupCampus, newEventCmd(opts))

	addGrouped(groupProfile, newMeCmd(opts))
	addGrouped(groupProfile, newUserCmd(opts))
	addGrouped(groupProfile, newSearchCmd(opts))
	addGrouped(groupProfile, newPeersCmd(opts))

	addGrouped(groupProjects, newProjectCmd(opts))
	addGrouped(groupProjects, newEvalCmd(opts))
	addGrouped(groupProjects, newSlotCmd(opts))
	addGrouped(groupProjects, newNormCmd(opts))

	addGrouped(groupSystem, newAuthCmd())
	addGrouped(groupSystem, newLangCmd())
	addGrouped(groupSystem, newCacheCmd())
	addGrouped(groupSystem, newUpdateCmd(opts))
	cmd.AddCommand(newRefreshCacheCmd())

	installStyledHelp(cmd)

	return cmd
}

func newDashboardCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:     "dashboard",
		Aliases: []string{"ui", "tui"},
		Short:   i18n.T("cmd.dashboard.short"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !isInteractiveTTY() {
				return &UserError{
					Message: i18n.T("root.err.tty_required"),
					Hint:    i18n.T("root.err.tty_hint"),
				}
			}
			return runInteractiveDashboard(cmd, opts)
		},
	}
}

type storedTokenProvider struct {
	mu         sync.Mutex
	renewedAt  time.Time // last forced refresh, shared by parallel requests that got a 401
	store      *config.Store
	cfg        *config.Config
	authClient *auth.Client
}

func (p *storedTokenProvider) AccessToken(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	tok, err := p.store.LoadToken()
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			return "", &UserError{
				Message: i18n.T("root.err.not_logged_in"),
				Hint:    i18n.T("root.err.run_login_hint"),
				Cause:   err,
			}
		}
		return "", &UserError{
			Message: "Could not read your saved 42 Intra session.",
			Hint:    "Run 'intra auth login' to re-authenticate.",
			Cause:   err,
		}
	}

	if !tok.IsExpired(tokenRefreshSkew) {
		return tok.AccessToken, nil
	}

	if tok.RefreshToken == "" {
		return "", &UserError{
			Message: i18n.T("root.err.session_expired"),
			Hint:    i18n.T("root.err.run_login_hint"),
		}
	}

	var refreshed *config.Token
	if p.cfg.IsBrokerMode() {
		refreshed, err = p.authClient.RefreshViaBroker(ctx, p.cfg.EffectiveBrokerURL(), tok.RefreshToken)
	} else {
		refreshed, err = p.authClient.Refresh(ctx, p.cfg, tok.RefreshToken)
	}
	if err != nil {
		if renewed := p.renewedElsewhere(ctx, tok.AccessToken); renewed != "" {
			return renewed, nil
		}
		return "", &UserError{
			Message: "Could not refresh your expired 42 Intra session.",
			Hint:    "Run 'intra auth login' to sign in again.",
			Cause:   err,
		}
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = tok.RefreshToken
	}
	if err := p.store.SaveToken(refreshed); err != nil {
		return "", fmt.Errorf("persist refreshed token: %w", err)
	}
	return refreshed.AccessToken, nil
}

// renewedElsewhere waits briefly for another intra process, such as the background refresh, to save
// a new token. A refresh token works only once, so of two processes renewing together one fails.
func (p *storedTokenProvider) renewedElsewhere(ctx context.Context, old string) string {
	for range 6 {
		if tok, err := p.store.LoadToken(); err == nil && tok.AccessToken != "" && tok.AccessToken != old {
			return tok.AccessToken
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(200 * time.Millisecond):
		}
	}
	return ""
}

func (p *storedTokenProvider) ForceRefresh(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	tok, err := p.store.LoadToken()
	if err != nil {
		return "", &UserError{
			Message: "Could not load your saved 42 Intra session.",
			Hint:    "Run 'intra auth login' to sign in again.",
			Cause:   err,
		}
	}
	if tok.AccessToken != "" && time.Since(p.renewedAt) < 30*time.Second {
		return tok.AccessToken, nil // another request just renewed it
	}
	if tok.RefreshToken == "" {
		return "", &UserError{
			Message: "Your 42 Intra session has expired and cannot be refreshed automatically.",
			Hint:    "Run 'intra auth login' to sign in again.",
		}
	}

	var refreshed *config.Token
	if p.cfg.IsBrokerMode() {
		refreshed, err = p.authClient.RefreshViaBroker(ctx, p.cfg.EffectiveBrokerURL(), tok.RefreshToken)
	} else {
		refreshed, err = p.authClient.Refresh(ctx, p.cfg, tok.RefreshToken)
	}
	if err != nil {
		if renewed := p.renewedElsewhere(ctx, tok.AccessToken); renewed != "" {
			return renewed, nil
		}
		return "", &UserError{
			Message: "Could not refresh your 42 Intra session.",
			Hint:    "Run 'intra auth login' to sign in again.",
			Cause:   err,
		}
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = tok.RefreshToken
	}
	if err := p.store.SaveToken(refreshed); err != nil {
		return "", fmt.Errorf("persist refreshed token: %w", err)
	}
	p.renewedAt = time.Now()
	return refreshed.AccessToken, nil
}

func buildAPIClient(opts *rootOptions) (*api.Client, error) {
	store, err := config.NewDefaultStore()
	if err != nil {
		return nil, err
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			return nil, &UserError{
				Message: i18n.T("root.err.not_configured"),
				Hint:    i18n.T("root.err.not_configured_hint"),
				Cause:   err,
			}
		}
		return nil, err
	}

	var apiCache cache.Cache
	if cacheDir, err := config.DefaultCacheDir(); err == nil {
		apiCache = cache.NewFileCache(cacheDir)
	}

	provider := &storedTokenProvider{
		store:      store,
		cfg:        cfg,
		authClient: auth.NewClient(nil),
	}

	clientOpts := []api.Option{
		api.WithBaseURL(cfg.APIBaseURL),
		api.WithCache(apiCache),
		api.WithNoCache(opts != nil && opts.noCache),
		api.WithTokenProvider(provider),
		api.WithIdentityScope(store.ConfigPath()),
	}
	if cfg.IsBrokerMode() {
		if brokerURL := cfg.EffectiveBrokerURL(); brokerURL != "" {
			clientOpts = append(clientOpts, api.WithCacheProxyURL(brokerURL))
		}
	}
	if opts != nil && opts.background {
		// Leave at least half of 42's limit to the command the user runs next.
		clientOpts = append(clientOpts, api.WithRateLimit(1, 1))
	}
	if opts == nil || !opts.jsonOut {
		if sp := getOrInitStderrSpinner(); sp != nil {
			clientOpts = append(clientOpts, api.WithRequestObserver(sp.Observe))
		}
	}

	return api.NewClient(clientOpts...), nil
}
