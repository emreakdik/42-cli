package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/config"
)

func TestInstantCommandsAreReadOnlyCommands(t *testing.T) {
	root := newRootCmd(nil)
	find := func(args []string) string {
		cmd, _, err := root.Find(args)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return cmd.CommandPath()
	}
	for path, refresh := range instantCommands {
		if got := find(strings.Fields(path)[1:]); got != path {
			t.Errorf("%q does not exist (found %q)", path, got)
		}
		if refresh != nil {
			if _, ok := instantCommands[find(refresh)]; !ok {
				t.Errorf("%q is refreshed by a command that is not read-only", path)
			}
		}
		for _, change := range []string{"open", "close", "register", "unregister", "retry", "clone", "login", "logout"} {
			if strings.HasSuffix(path, " "+change) {
				t.Errorf("%q changes something and must use current data", path)
			}
		}
	}
	for _, args := range warmCommands {
		if _, ok := instantCommands[find(args)]; !ok {
			t.Errorf("warm-up command %v is not read-only", args)
		}
	}
	if got := refreshArgs("intra project subject", []string{"project", "subject", "libft"}); !slices.Equal(got, []string{"project", "list"}) {
		t.Errorf("subject must not open the PDF again: %v", got)
	}
}

func TestRefreshCacheWarmsUpOncePerInterval(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var ran []string
	run := func(_ context.Context, args []string) { ran = append(ran, strings.Join(args, " ")) }

	if err := refreshCache(context.Background(), []string{"user", "x"}, run); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 1+len(warmCommands) || ran[0] != "user x" {
		t.Fatalf("expected the command, then the warm-up: %v", ran)
	}
	ran = nil
	if err := refreshCache(context.Background(), []string{"me"}, run); err != nil || len(ran) != 1 {
		t.Errorf("warm-up must not repeat: %v err=%v", ran, err)
	}
	if !warmDue(time.Now().Add(warmInterval + time.Minute)) {
		t.Error("warm-up must be due again after the interval")
	}
}

func TestRefreshCacheRunsOneAtATime(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	unlock, err := lockRefresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := refreshCache(ctx, []string{"me"}, func(context.Context, []string) { t.Error("must wait for the other refresh") }); err == nil {
		t.Error("expected the wait to time out")
	}
	unlock()

	path, _ := cacheFile(refreshLock)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * refreshTimeout)
	_ = os.Chtimes(path, old, old)
	unlock, err = lockRefresh(context.Background())
	if err != nil {
		t.Fatalf("a lock left by a killed process must not block: %v", err)
	}
	unlock()
}

func TestRunInBackgroundRefusesOtherCommands(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	cacheDir, _ := config.DefaultCacheDir()
	marker := filepath.Join(cacheDir, "marker")
	_ = os.MkdirAll(cacheDir, 0o700)
	_ = os.WriteFile(marker, nil, 0o600)
	runInBackground(context.Background(), []string{"cache", "clear"})
	if _, err := os.Stat(marker); err != nil {
		t.Error("only read-only commands may run in the background")
	}
}

func TestTokenRenewedByAnotherProcess(t *testing.T) {
	store := config.NewStore(t.TempDir())
	if err := store.SaveToken(&config.Token{AccessToken: "old"}); err != nil {
		t.Fatal(err)
	}
	p := &storedTokenProvider{store: store}
	go func() {
		time.Sleep(100 * time.Millisecond)
		_ = store.SaveToken(&config.Token{AccessToken: "new"})
	}()
	if got := p.renewedElsewhere(context.Background(), "old"); got != "new" {
		t.Errorf("expected the other process's token, got %q", got)
	}
}
