package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/i18n"
)

func TestStarReminderShownOnlyOnceAfterFirstAuth(t *testing.T) {
	prev := i18n.Current()
	defer i18n.Set(prev)
	i18n.Set("tr")

	cacheDir := t.TempDir()
	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)

	// First call displays the reminder with repo URL.
	var buf bytes.Buffer
	if shown := maybeShowStarReminderOnce(cacheDir, now, &buf); !shown {
		t.Fatal("expected first-auth star reminder to be shown")
	}
	if !strings.Contains(buf.String(), starRepoURL) || !strings.Contains(buf.String(), "daha fazla 42 öğrencisine") {
		t.Fatalf("unexpected star reminder output: %q", buf.String())
	}

	// Subsequent calls (even months later) never show it again.
	buf.Reset()
	if shown := maybeShowStarReminderOnce(cacheDir, now.Add(90*24*time.Hour), &buf); shown || buf.Len() > 0 {
		t.Fatalf("expected star reminder never to repeat, got shown=%v out=%q", shown, buf.String())
	}
}
