package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/i18n"
)

const (
	refreshCacheCmd = "__refresh-cache"
	// refreshTimeout bounds one background process, including the wait for another one.
	refreshTimeout = 3 * time.Minute
	warmInterval   = 12 * time.Hour
	warmStampFile  = "warm.stamp"
	refreshLock    = "refresh.lock"
)

// instantCommands answer at once from the last known data and refresh it in the background.
// Only commands that change nothing belong here. The value is the command that refreshes the
// data; nil runs the same command again.
var instantCommands = map[string][]string{
	"intra me":              nil,
	"intra user":            nil,
	"intra search":          nil,
	"intra event list":      nil,
	"intra event info":      {"event", "list"},
	"intra eval list":       nil,
	"intra slot list":       nil,
	"intra slot available":  nil,
	"intra project list":    nil,
	"intra project next":    nil,
	"intra project info":    nil,
	"intra project subject": {"project", "list"}, // running it again would open the PDF
	"intra cluster":         nil,
	"intra peers":           nil,
	"intra project peers":   nil,
}

// warmCommands load what most commands and the dashboard need, slowest last.
var warmCommands = [][]string{
	{"me"},
	{"project", "list"},
	{"event", "list"},
	{"eval", "list"},
	{"slot", "list"},
	{"cluster", "--plain"},
	{"project", "next"},
}

// startBackgroundRefresh is replaced in tests.
var startBackgroundRefresh = spawnRefreshProcess

// allowInstantAnswer lets a read-only command use recently expired data. Scripts (--json, pipes)
// and --no-cache always get current data.
func allowInstantAnswer(cmd *cobra.Command, opts *rootOptions) {
	if _, ok := instantCommands[cmd.CommandPath()]; !ok || opts.jsonOut || opts.noCache || opts.background || !isInteractiveTTY() {
		return
	}
	ctx, staleness := api.AllowStale(cmd.Context())
	cmd.SetContext(ctx)
	opts.staleness = staleness
}

// finishInstantAnswer tells the user how old the data was and refreshes it in the background.
func finishInstantAnswer(cmd *cobra.Command, opts *rootOptions) {
	if opts.jsonOut || opts.noCache || opts.background || !isInteractiveTTY() {
		return
	}
	age := opts.staleness.Oldest()
	if age > 0 {
		muted := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
		fmt.Fprintln(cmd.ErrOrStderr(), muted.Render("↻ "+i18n.T("instant.stale", formatCompactAge(age))))
		startBackgroundRefresh(refreshArgs(cmd.CommandPath(), os.Args[1:]))
		return
	}
	if usesAccount(cmd) && warmDue(time.Now()) && !needsLogin() {
		startBackgroundRefresh(nil)
	}
}

// usesAccount reports whether cmd works with 42 data, as opposed to help, cache or auth commands.
func usesAccount(cmd *cobra.Command) bool {
	_, instant := instantCommands[cmd.CommandPath()]
	return instant || cmd.Name() == "dashboard" || !cmd.HasParent()
}

func refreshArgs(commandPath string, args []string) []string {
	if other := instantCommands[commandPath]; other != nil {
		return other
	}
	return args
}

// warmCacheAfterLogin prepares the first commands of a newly signed-in user.
func warmCacheAfterLogin() {
	if path, err := cacheFile(warmStampFile); err == nil {
		_ = os.Remove(path)
	}
	if isInteractiveTTY() {
		startBackgroundRefresh(nil)
	}
}

func cacheFile(name string) (string, error) {
	dir, err := config.DefaultCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

func warmDue(now time.Time) bool {
	path, err := cacheFile(warmStampFile)
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err != nil || now.Sub(info.ModTime()) > warmInterval
}

// spawnRefreshProcess starts a detached intra process that outlives this one. Failing to start is
// harmless: the next command simply waits for 42.
func spawnRefreshProcess(args []string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, append([]string{refreshCacheCmd}, args...)...)
	detach(cmd)
	if err := cmd.Start(); err == nil {
		_ = cmd.Process.Release()
	}
}

func newRefreshCacheCmd() *cobra.Command {
	return &cobra.Command{
		Use:                refreshCacheCmd,
		Hidden:             true,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), refreshTimeout)
			defer cancel()
			return refreshCache(ctx, args, runInBackground)
		},
	}
}

// refreshCache runs args, then the warm-up commands if they are due.
func refreshCache(ctx context.Context, args []string, run func(context.Context, []string)) error {
	unlock, err := lockRefresh(ctx)
	if err != nil {
		return err
	}
	defer unlock()

	if len(args) > 0 {
		run(ctx, args)
	}
	if !warmDue(time.Now()) {
		return nil
	}
	// Stamped first, so that a failing 42 is not asked for everything again on each command.
	if path, err := cacheFile(warmStampFile); err == nil {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			return fmt.Errorf("write warm-up stamp: %w", err)
		}
	}
	for _, warm := range warmCommands {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		run(ctx, warm)
	}
	return nil
}

// runInBackground runs a read-only command for its effect on the cache.
func runInBackground(ctx context.Context, args []string) {
	cmd := newRootCmd(&rootOptions{background: true})
	target, _, err := cmd.Find(args)
	if err != nil {
		return
	}
	if _, ok := instantCommands[target.CommandPath()]; !ok {
		return
	}
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	_ = cmd.ExecuteContext(ctx)
}

// lockRefresh waits until no other background refresh runs, so together they stay within 42's
// limits. What the other one loaded is then already cached.
func lockRefresh(ctx context.Context) (func(), error) {
	path, err := cacheFile(refreshLock)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(path) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("lock background refresh: %w", err)
		}
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) > refreshTimeout {
			_ = os.Remove(path) // left behind by a killed process
			continue
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
