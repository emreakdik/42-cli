// Package cli implements the intra command tree and terminal output formatting.
package cli

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/auth"
	"github.com/emreakdik/42-cli/internal/cache"
	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/version"
)

const tokenRefreshSkew = 2 * time.Minute

type rootOptions struct {
	noCache bool
	jsonOut bool
}

// Execute builds and runs the root intra command.
func Execute() error {
	return newRootCmd().Execute()
}

func newRootCmd() *cobra.Command {
	opts := &rootOptions{}

	cmd := &cobra.Command{
		Use:           "intra",
		Short:         "42 School Intra CLI & TUI",
		Long:          "Manage your 42 School Intra profile, projects, Vogsphere repositories, evaluations, and slots from the terminal.",
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	cmd.PersistentFlags().BoolVar(&opts.noCache, "no-cache", false, "Bypass local response cache")
	cmd.PersistentFlags().BoolVar(&opts.jsonOut, "json", false, "Output raw JSON where supported")

	cmd.AddCommand(
		newAuthCmd(),
		newMeCmd(opts),
		newUserCmd(opts),
		newSearchCmd(opts),
		newAvatarCmd(opts),
		newProjectCmd(opts),
		newNormCmd(opts),
		newCacheCmd(),
	)

	return cmd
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
			return "", errors.New("not authenticated; run 'intra auth login'")
		}
		return "", fmt.Errorf("load token: %w", err)
	}

	if !tok.IsExpired(tokenRefreshSkew) {
		return tok.AccessToken, nil
	}

	if tok.RefreshToken == "" {
		return "", errors.New("access token expired and no refresh token is available; run 'intra auth login'")
	}

	refreshed, err := p.authClient.Refresh(ctx, p.cfg, tok.RefreshToken)
	if err != nil {
		return "", fmt.Errorf("refresh expired token (run 'intra auth login' to re-authenticate): %w", err)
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
		return "", fmt.Errorf("load token for refresh: %w", err)
	}
	if tok.RefreshToken == "" {
		return "", errors.New("no refresh token available; run 'intra auth login'")
	}

	refreshed, err := p.authClient.Refresh(ctx, p.cfg, tok.RefreshToken)
	if err != nil {
		return "", fmt.Errorf("refresh token: %w", err)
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
			return nil, errors.New("no configuration found; run 'intra auth login'")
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
