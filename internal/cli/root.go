// Package cli implements the intra command tree and terminal output formatting.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/auth"
	"github.com/emreakdik/42-cli/internal/cache"
	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/tui"
	"github.com/emreakdik/42-cli/internal/version"
)

const tokenRefreshSkew = 2 * time.Minute

type rootOptions struct {
	noCache bool
	jsonOut bool
	debug   bool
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

func newRootCmd(opts *rootOptions) *cobra.Command {
	if opts == nil {
		opts = &rootOptions{}
	}

	cmd := &cobra.Command{
		Use:           "intra",
		Short:         "42 School Intra CLI & TUI",
		Long:          "Manage your 42 School Intra profile, projects, Vogsphere repositories, evaluations, and slots from the terminal.",
		Version:       version.String(),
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
				client, err := buildAPIClient(opts)
				if err != nil {
					return err
				}
				return tui.RunDashboard(cmd.Context(), client)
			}
			return cmd.Help()
		},
	}

	cmd.PersistentFlags().BoolVar(&opts.noCache, "no-cache", false, "Bypass local response cache")
	cmd.PersistentFlags().BoolVar(&opts.jsonOut, "json", false, "Output raw JSON where supported")
	cmd.PersistentFlags().BoolVar(&opts.debug, "debug", false, "Show technical details when an error occurs")

	cmd.AddCommand(
		newDashboardCmd(opts),
		newAuthCmd(),
		newMeCmd(opts),
		newUserCmd(opts),
		newSearchCmd(opts),
		newProjectCmd(opts),
		newEvalCmd(opts),
		newSlotCmd(opts),
		newEventCmd(opts),
		newNormCmd(opts),
		newCacheCmd(),
	)

	return cmd
}

func newDashboardCmd(opts *rootOptions) *cobra.Command {
	return &cobra.Command{
		Use:     "dashboard",
		Aliases: []string{"ui", "tui"},
		Short:   "Launch the full-screen 42 Intra TUI dashboard",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !isInteractiveTTY() {
				return &UserError{
					Message: "The interactive dashboard requires a terminal (TTY).",
					Hint:    "Run 'intra dashboard' in an interactive terminal, or use CLI commands such as 'intra me' and 'intra project list'.",
				}
			}
			client, err := buildAPIClient(opts)
			if err != nil {
				return err
			}
			return tui.RunDashboard(cmd.Context(), client)
		},
	}
}

type storedTokenProvider struct {
	mu         sync.Mutex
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
				Message: "You are not logged in to 42 Intra.",
				Hint:    "Run 'intra auth login' to connect your 42 account.",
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
			Message: "Your 42 Intra session has expired.",
			Hint:    "Run 'intra auth login' to sign in again.",
		}
	}

	refreshed, err := p.authClient.Refresh(ctx, p.cfg, tok.RefreshToken)
	if err != nil {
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
	if tok.RefreshToken == "" {
		return "", &UserError{
			Message: "Your 42 Intra session has expired and cannot be refreshed automatically.",
			Hint:    "Run 'intra auth login' to sign in again.",
		}
	}

	refreshed, err := p.authClient.Refresh(ctx, p.cfg, tok.RefreshToken)
	if err != nil {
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
				Message: "42 CLI is not configured yet.",
				Hint:    "Run 'intra auth login' to set up your 42 API application and sign in.",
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

	return api.NewClient(
		api.WithBaseURL(cfg.APIBaseURL),
		api.WithCache(apiCache),
		api.WithNoCache(opts != nil && opts.noCache),
		api.WithTokenProvider(provider),
	), nil
}
