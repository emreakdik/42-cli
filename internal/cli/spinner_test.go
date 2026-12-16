package cli

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestAPISpinnerDebounceAndClear(t *testing.T) {
	prevLang := i18n.Current()
	defer i18n.Set(prevLang)
	i18n.Set("tr")

	// Fast request finishes before delay -> zero output written.
	fastBuf := &syncBuffer{}
	spFast := newAPISpinner(fastBuf, 80*time.Millisecond, 15*time.Millisecond)
	spFast.Observe(api.RequestEvent{Phase: api.RequestStart, Attempt: 1, MaxAttempts: 3})
	time.Sleep(10 * time.Millisecond)
	spFast.Observe(api.RequestEvent{Phase: api.RequestDone, Attempt: 1, MaxAttempts: 3})
	if got := fastBuf.String(); got != "" {
		t.Fatalf("expected no spinner output for fast request, got %q", got)
	}

	// Slow request with retry renders waiting message, updates to retry message, and clears on done.
	slowBuf := &syncBuffer{}
	spSlow := newAPISpinner(slowBuf, 10*time.Millisecond, 15*time.Millisecond)
	spSlow.Observe(api.RequestEvent{Phase: api.RequestStart, Attempt: 1, MaxAttempts: 3})
	time.Sleep(35 * time.Millisecond)
	spSlow.Observe(api.RequestEvent{Phase: api.RequestRetry, Attempt: 2, MaxAttempts: 3})
	time.Sleep(35 * time.Millisecond)
	spSlow.Observe(api.RequestEvent{Phase: api.RequestDone, Attempt: 2, MaxAttempts: 3})

	out := slowBuf.String()
	if !strings.Contains(out, "42 sunucularından cevap bekleniyor...") {
		t.Errorf("expected Turkish waiting message in spinner output, got %q", out)
	}
	if !strings.Contains(out, "tekrar deneniyor (2/3)") {
		t.Errorf("expected Turkish retry message in spinner output, got %q", out)
	}
	if !strings.HasSuffix(out, "\r\x1b[2K") {
		t.Errorf("expected spinner to erase line on completion, got suffix %q", out[maxInt(len(out)-12, 0):])
	}
}

func TestAPISpinnerPauseSuppressesOutput(t *testing.T) {
	buf := &syncBuffer{}
	sp := newAPISpinner(buf, 5*time.Millisecond, 10*time.Millisecond)
	resume := sp.Pause()

	sp.Observe(api.RequestEvent{Phase: api.RequestStart, Attempt: 1, MaxAttempts: 3})
	time.Sleep(30 * time.Millisecond)
	sp.Observe(api.RequestEvent{Phase: api.RequestDone, Attempt: 1, MaxAttempts: 3})
	resume()

	if got := buf.String(); got != "" {
		t.Fatalf("expected paused spinner to write nothing, got %q", got)
	}
}
