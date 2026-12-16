package cli

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/i18n"
)

const (
	defaultSpinnerDelay    = 250 * time.Millisecond
	defaultSpinnerInterval = 80 * time.Millisecond
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// apiSpinner renders a debounced loading animation on stderr while live 42 API
// requests are in flight, updating its message automatically on retries and
// erasing itself cleanly before command output is printed.
type apiSpinner struct {
	mu          sync.Mutex
	out         io.Writer
	delay       time.Duration
	interval    time.Duration
	activeCount int
	paused      bool
	message     string
	visible     bool
	stopCh      chan struct{}
	doneCh      chan struct{}
}

func newAPISpinner(out io.Writer, delay, interval time.Duration) *apiSpinner {
	if delay < 0 {
		delay = 0
	}
	if interval <= 0 {
		interval = defaultSpinnerInterval
	}
	return &apiSpinner{
		out:      out,
		delay:    delay,
		interval: interval,
	}
}

func (s *apiSpinner) Observe(ev api.RequestEvent) {
	if s == nil {
		return
	}
	switch ev.Phase {
	case api.RequestStart:
		s.mu.Lock()
		s.activeCount++
		if s.activeCount == 1 {
			s.message = i18n.T("spinner.waiting")
		}
		if !s.paused && s.stopCh == nil {
			s.startLocked()
		}
		s.mu.Unlock()

	case api.RequestRetry:
		s.mu.Lock()
		s.message = i18n.T("spinner.retrying", ev.Attempt, ev.MaxAttempts)
		s.mu.Unlock()

	case api.RequestDone:
		s.mu.Lock()
		if s.activeCount > 0 {
			s.activeCount--
		}
		var doneCh chan struct{}
		if s.activeCount == 0 && s.stopCh != nil {
			doneCh = s.stopLocked()
		}
		s.mu.Unlock()
		if doneCh != nil {
			<-doneCh
		}
	}
}

// Pause temporarily disables spinner rendering (e.g. while a full-screen TUI owns the terminal)
// and returns a resume function.
func (s *apiSpinner) Pause() func() {
	if s == nil {
		return func() {}
	}
	s.mu.Lock()
	wasPaused := s.paused
	s.paused = true
	var doneCh chan struct{}
	if s.stopCh != nil {
		doneCh = s.stopLocked()
	}
	s.mu.Unlock()
	if doneCh != nil {
		<-doneCh
	}

	return func() {
		s.mu.Lock()
		s.paused = wasPaused
		if !s.paused && s.activeCount > 0 && s.stopCh == nil {
			s.startLocked()
		}
		s.mu.Unlock()
	}
}

func (s *apiSpinner) startLocked() {
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	s.stopCh = stopCh
	s.doneCh = doneCh
	go s.runLoop(stopCh, doneCh)
}

func (s *apiSpinner) stopLocked() chan struct{} {
	close(s.stopCh)
	doneCh := s.doneCh
	s.stopCh = nil
	s.doneCh = nil
	return doneCh
}

func (s *apiSpinner) runLoop(stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)

	if s.delay > 0 {
		delayTimer := time.NewTimer(s.delay)
		select {
		case <-stopCh:
			delayTimer.Stop()
			return
		case <-delayTimer.C:
		}
	}

	accent := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#007A7C", Dark: "#00BABC"})
	muted := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})

	frameIdx := 0
	draw := func() {
		s.mu.Lock()
		msg := s.message
		if msg == "" {
			msg = i18n.T("spinner.waiting")
		}
		s.visible = true
		out := s.out
		s.mu.Unlock()

		if out != nil {
			frame := spinnerFrames[frameIdx%len(spinnerFrames)]
			fmt.Fprintf(out, "\r\x1b[2K%s %s", accent.Render(frame), muted.Render(msg))
		}
		frameIdx++
	}

	draw()
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-stopCh:
			s.mu.Lock()
			wasVisible := s.visible
			s.visible = false
			out := s.out
			s.mu.Unlock()
			if wasVisible && out != nil {
				fmt.Fprint(out, "\r\x1b[2K")
			}
			return
		case <-ticker.C:
			draw()
		}
	}
}

var (
	globalSpinnerMu sync.Mutex
	globalSpinner   *apiSpinner
)

func getOrInitStderrSpinner() *apiSpinner {
	if !term.IsTerminal(int(os.Stderr.Fd())) {
		return nil
	}
	globalSpinnerMu.Lock()
	defer globalSpinnerMu.Unlock()
	if globalSpinner == nil {
		globalSpinner = newAPISpinner(os.Stderr, defaultSpinnerDelay, defaultSpinnerInterval)
	}
	return globalSpinner
}

func pauseGlobalSpinner() func() {
	globalSpinnerMu.Lock()
	sp := globalSpinner
	globalSpinnerMu.Unlock()
	if sp == nil {
		return func() {}
	}
	return sp.Pause()
}
