package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/auth"
	"github.com/emreakdik/42-cli/internal/cache"
	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
)

const (
	intraNewOAuthAppURL = "https://profile.intra.42.fr/oauth/applications/new"
	intraOAuthAppsURL   = "https://profile.intra.42.fr/oauth/applications"
)

type loginFlags struct {
	clientID     string
	clientSecret string
	redirectURI  string
	brokerURL    string
	custom       bool
	oneClick     bool
	reconfigure  bool
}

func newAuthCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: i18n.T("cmd.auth.short"),
	}

	cmd.AddCommand(
		newAuthLoginCmd(),
		newAuthStatusCmd(),
		newAuthLogoutCmd(),
	)
	return cmd
}

func newAuthLoginCmd() *cobra.Command {
	flags := &loginFlags{}
	cmd := &cobra.Command{
		Use:   "login",
		Short: i18n.T("cmd.auth.login.short"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			err := runAuthLogin(cmd.Context(), flags, cmd.InOrStdin(), cmd.OutOrStdout())
			if errors.Is(err, ErrSetupCanceled) {
				muted := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
				fmt.Fprintln(cmd.OutOrStdout(), muted.Render(i18n.T("wizard.canceled")))
				return nil
			}
			return err
		},
	}

	cmd.Flags().StringVar(&flags.clientID, "client-id", "", "42 API application UID")
	cmd.Flags().StringVar(&flags.clientSecret, "client-secret", "", "42 API application secret")
	cmd.Flags().StringVar(&flags.redirectURI, "redirect-uri", "", "OAuth2 redirect URI registered on Intra")
	cmd.Flags().StringVar(&flags.brokerURL, "broker-url", "", "Hosted 42-cli auth broker URL (overrides default)")
	cmd.Flags().BoolVar(&flags.custom, "custom", false, "Use your own 42 OAuth application instead of one-click login")
	cmd.Flags().BoolVar(&flags.oneClick, "one-click", false, "Switch to one-click login from your own 42 OAuth application (needed for chat)")
	cmd.Flags().BoolVar(&flags.reconfigure, "reconfigure", false, "Prompt for new application credentials even if already saved")
	for _, own := range []string{"custom", "reconfigure", "client-id", "client-secret"} {
		cmd.MarkFlagsMutuallyExclusive("one-click", own)
	}
	return cmd
}

// usesBroker reports whether a login goes through the one-click broker instead of the user's own
// 42 application. Saved application credentials win unless a flag asks for the broker.
func usesBroker(cfg *config.Config, flags *loginFlags) bool {
	if cfg.EffectiveBrokerURL() == "" || flags.custom || flags.reconfigure || flags.clientID != "" || flags.clientSecret != "" {
		return false
	}
	return flags.oneClick || flags.brokerURL != "" || cfg.IsBrokerMode() || cfg.ClientID == ""
}

func runAuthLogin(parentCtx context.Context, flags *loginFlags, in io.Reader, out io.Writer) error {
	store, err := config.NewDefaultStore()
	if err != nil {
		return err
	}

	cfg, err := store.LoadConfig()
	if err != nil {
		if !errors.Is(err, config.ErrNotFound) {
			return err
		}
		d := config.DefaultConfig()
		cfg = &d
	}

	if flags.brokerURL != "" {
		cfg.BrokerURL = strings.TrimRight(strings.TrimSpace(flags.brokerURL), "/")
	}
	if flags.clientID != "" {
		cfg.ClientID = flags.clientID
	}
	if flags.clientSecret != "" {
		cfg.ClientSecret = flags.clientSecret
	}
	if flags.redirectURI != "" {
		cfg.RedirectURI = flags.redirectURI
	}

	brokerURL := cfg.EffectiveBrokerURL()
	useBroker := usesBroker(cfg, flags)

	okStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"})
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})

	loginCtx, cancel := context.WithTimeout(parentCtx, 3*time.Minute)
	defer cancel()
	authClient := auth.NewClient(nil)

	var tok *config.Token
	if useBroker {
		cfg.AuthMode = config.AuthModeBroker
		cfg.BrokerURL = brokerURL
		cfg.Normalize()
		fmt.Fprintln(out, accentStyle.Render("→")+" "+i18n.T("auth.authorizing"))
		tok, err = authClient.LoginViaBroker(loginCtx, brokerURL, auth.OpenBrowser, out)
		if err == nil {
			// Saved only now, so an abandoned login leaves the previous one working.
			if err := store.SaveConfig(cfg); err != nil {
				return fmt.Errorf("save config: %w", err)
			}
		}
	} else {
		cfg.AuthMode = config.AuthModeCustom
		if flags.reconfigure || flags.custom || cfg.ClientID == "" || cfg.ClientSecret == "" {
			if isInteractiveTTY() {
				if err := runAuthWizard(cfg, flags, auth.OpenBrowser, copyToClipboard, out); err != nil {
					return err
				}
			} else {
				reader := bufio.NewReader(in)
				if err := promptAppCredentials(reader, out, cfg, flags, auth.OpenBrowser); err != nil {
					return err
				}
			}
		}

		cfg.Normalize()
		if cfg.ClientID == "" || cfg.ClientSecret == "" {
			return &UserError{
				Message: i18n.T("auth.err_creds"),
				Hint:    i18n.T("auth.err_creds_hint"),
			}
		}

		if err := store.SaveConfig(cfg); err != nil {
			return fmt.Errorf("save config: %w", err)
		}
		fmt.Fprintln(out, okStyle.Render("✓")+" "+i18n.T("auth.saved_config", store.ConfigPath()))
		fmt.Fprintln(out, accentStyle.Render("→")+" "+i18n.T("auth.authorizing"))
		tok, err = authClient.Login(loginCtx, cfg, auth.OpenBrowser, out)
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return &UserError{
				Message: i18n.T("auth.err_timeout"),
				Hint:    i18n.T("auth.err_timeout_hint"),
				Cause:   err,
			}
		}
		return err
	}
	if err := store.SaveToken(tok); err != nil {
		return fmt.Errorf("save token: %w", err)
	}
	forgetCachedUser(store)

	// Single confirmation request to verify identity after login.
	verifyCtx, verifyCancel := context.WithTimeout(parentCtx, 15*time.Second)
	defer verifyCancel()

	apiClient := api.NewClient(
		api.WithBaseURL(cfg.APIBaseURL),
		api.WithTokenProvider(&storedTokenProvider{
			store:      store,
			cfg:        cfg,
			authClient: authClient,
		}),
	)
	me, err := apiClient.GetMe(verifyCtx)
	if err != nil {
		fmt.Fprintln(out, okStyle.Render("✓")+" "+i18n.T("auth.logged_in_no_me", store.TokenPath(), err))
		maybeShowFirstAuthStarReminder(out)
		return nil
	}

	fmt.Fprintln(out, okStyle.Render("✓")+" "+i18n.T("auth.logged_in", me.Login, me.DisplayName))
	maybeShowFirstAuthStarReminder(out)
	return nil
}

func newAuthStatusCmd() *cobra.Command {
	var verify bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: i18n.T("cmd.auth.status.short"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAuthStatus(cmd.Context(), verify, cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&verify, "verify", false, "Verify active access token against /oauth/token/info")
	return cmd
}

func runAuthStatus(ctx context.Context, verify bool, out io.Writer) error {
	store, err := config.NewDefaultStore()
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "Config dir:   %s\n", store.Dir())

	cfg, err := store.LoadConfig()
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			fmt.Fprintf(out, "Config:       %s\n", i18n.T("auth.status.no_cfg"))
			return nil
		}
		return err
	}

	fmt.Fprintf(out, "Client UID:   %s\n", cfg.ClientID)
	fmt.Fprintf(out, "Client Secret:%s\n", " "+cfg.RedactedSecret())
	fmt.Fprintf(out, "Redirect URI: %s\n", cfg.RedirectURI)
	fmt.Fprintf(out, "API Base URL: %s\n", cfg.APIBaseURL)
	if cfg.Language != "" {
		fmt.Fprintf(out, "Language:     %s (%s)\n", cfg.Language, i18n.NameFor(cfg.Language))
	}

	tok, err := store.LoadToken()
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			fmt.Fprintf(out, "Session:      %s\n", i18n.T("auth.status.no_tok"))
			return nil
		}
		return err
	}

	status := i18n.T("auth.status.active")
	if tok.IsExpired(0) {
		status = i18n.T("auth.status.expired")
	}
	fmt.Fprintf(out, "Session:      %s\n", status)
	if !tok.ExpiresAt.IsZero() {
		fmt.Fprintf(out, "Expires at:   %s\n", tok.ExpiresAt.Local().Format(time.RFC3339))
	}
	if len(tok.Scopes) > 0 {
		fmt.Fprintf(out, "Scopes:       %s\n", strings.Join(tok.Scopes, " "))
	}

	if verify {
		verifyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		info, err := auth.NewClient(nil).TokenInfo(verifyCtx, cfg, tok.AccessToken)
		if err != nil {
			return fmt.Errorf("verify token: %w", err)
		}
		fmt.Fprintf(out, "Token check:  valid (owner id=%d, expires in %ds, scopes=%s)\n",
			info.ResourceOwnerID, info.ExpiresInSeconds, strings.Join(info.Scopes, " "))
	}
	return nil
}

// forgetCachedUser removes locally cached data of the previously signed-in user.
func forgetCachedUser(store *config.Store) {
	dir, err := config.DefaultCacheDir()
	if err != nil {
		return
	}
	apiOpts := []api.Option{api.WithCache(cache.NewFileCache(dir)), api.WithIdentityScope(store.ConfigPath())}
	if cfg, err := store.LoadConfig(); err == nil {
		apiOpts = append(apiOpts, api.WithBaseURL(cfg.APIBaseURL))
	}
	api.NewClient(apiOpts...).ForgetUser()
}

func newAuthLogoutCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: i18n.T("cmd.auth.logout.short"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, err := config.NewDefaultStore()
			if err != nil {
				return err
			}
			forgetCachedUser(store) // needs the config, which --all removes below
			if err := store.DeleteToken(); err != nil {
				return err
			}
			if all {
				if err := store.DeleteConfig(); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), i18n.T("auth.logout.all"))
				return nil
			}
			fmt.Fprintln(cmd.OutOrStdout(), i18n.T("auth.logout.token"))
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "Also remove saved client_id/client_secret config")
	return cmd
}

func promptAppCredentials(reader *bufio.Reader, out io.Writer, cfg *config.Config, flags *loginFlags, openBrowser func(string) error) error {
	cfg.Normalize()

	isFirstSetup := cfg.ClientID == "" && cfg.ClientSecret == ""
	setupURL := intraOAuthAppsURL
	if isFirstSetup {
		setupURL = intraNewOAuthAppURL
	}

	fmt.Fprintln(out, "")
	if isFirstSetup {
		fmt.Fprintln(out, "First-time 42 Intra OAuth setup (~20s, saved locally in ~/.config/42-cli):")
	} else {
		fmt.Fprintln(out, "Update your 42 Intra OAuth application credentials (saved locally in ~/.config/42-cli):")
	}
	fmt.Fprintln(out, "Each student uses their own 42 API app so credentials stay local and rate limits are not shared.")
	fmt.Fprintf(out, "  1. Open: %s\n", setupURL)
	if isFirstSetup {
		fmt.Fprintln(out, "  2. Name: 42-cli (or any name)")
	} else {
		fmt.Fprintln(out, "  2. Select your existing app and copy the rotated Client Secret")
	}
	fmt.Fprintf(out, "  3. Redirect URI: %s\n", cfg.RedirectURI)
	fmt.Fprintln(out, "  4. Click Submit, then paste the Client UID and Client Secret below")
	fmt.Fprintln(out, "Tip: 42 Intra rotates Client Secrets monthly; re-run 'intra auth login --reconfigure' if refresh fails.")
	fmt.Fprintln(out, "")

	if openBrowser != nil {
		openNow, err := promptYesDefault(reader, out, "Open 42 Intra OAuth page in your browser now?")
		if err != nil {
			return err
		}
		if openNow {
			if err := openBrowser(setupURL); err != nil {
				fmt.Fprintf(out, "Could not open browser automatically (%v); open the URL above manually.\n", err)
			}
		}
	}

	if cfg.ClientID == "" || flags.reconfigure {
		val, err := promptValue(reader, out, "42 API Client UID", cfg.ClientID)
		if err != nil {
			return err
		}
		cfg.ClientID = val
	}
	if cfg.ClientSecret == "" || flags.reconfigure {
		val, err := promptValue(reader, out, "42 API Client Secret", "")
		if err != nil {
			return err
		}
		if val != "" {
			cfg.ClientSecret = val
		}
	}
	if flags.reconfigure && flags.redirectURI == "" {
		val, err := promptValue(reader, out, "Redirect URI", cfg.RedirectURI)
		if err != nil {
			return err
		}
		if val != "" {
			cfg.RedirectURI = val
		}
	}
	return nil
}

func promptYesDefault(reader *bufio.Reader, out io.Writer, prompt string) (bool, error) {
	fmt.Fprintf(out, "%s [Y/n]: ", prompt)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("read confirmation: %w", err)
	}
	if errors.Is(err, io.EOF) && strings.TrimSpace(line) == "" {
		return false, nil
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "" || ans == "y" || ans == "yes", nil
}

func promptValue(reader *bufio.Reader, out io.Writer, label, current string) (string, error) {
	if current != "" {
		fmt.Fprintf(out, "%s [%s]: ", label, current)
	} else {
		fmt.Fprintf(out, "%s: ", label)
	}
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read %s: %w", label, err)
	}
	val := strings.TrimSpace(line)
	if val == "" {
		return current, nil
	}
	return val, nil
}

func init() {
	// Ensure unused os import stays clean if stdout defaults are inspected.
	_ = os.Stdout
}
