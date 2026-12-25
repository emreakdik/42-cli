package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/cache"
)

type fixedToken struct{}

func (fixedToken) AccessToken(context.Context) (string, error)  { return "t", nil }
func (fixedToken) ForceRefresh(context.Context) (string, error) { return "t", nil }

// settle runs cmd and everything that follows from it, calling seen after each message.
func settle(m DashboardModel, cmd tea.Cmd, seen func(DashboardModel)) DashboardModel {
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && steps < 200; steps++ {
		next := queue[0]
		queue = queue[1:]
		if next == nil {
			continue
		}
		msg := next()
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		model, more := m.Update(msg)
		m = model.(DashboardModel)
		seen(m)
		queue = append(queue, more)
	}
	return m
}

func TestDashboardShowsOldDataThenReplacesIt(t *testing.T) {
	var wallet, hits atomic.Int32
	var down atomic.Bool
	wallet.Store(1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if down.Load() {
			http.Error(w, "{}", http.StatusBadRequest)
			return
		}
		switch {
		case r.URL.Path == "/v2/me":
			fmt.Fprintf(w, `{"id":7,"login":"me","wallet":%d,"campus":[{"id":50}]}`, wallet.Load())
		case strings.HasSuffix(r.URL.Path, "/events"):
			fmt.Fprintf(w, `[{"id":%d,"name":"event"}]`, wallet.Load())
		case strings.HasSuffix(r.URL.Path, "/locations_stats"):
			fmt.Fprint(w, `{}`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	newModel := func() DashboardModel {
		return NewDashboardModel(context.Background(), NewDataSource(api.NewClient(
			api.WithBaseURL(srv.URL), api.WithHTTPClient(srv.Client()), api.WithRateLimit(1000, 100),
			api.WithCache(cache.NewFileCache(dir)), api.WithTokenProvider(fixedToken{}))))
	}
	age := func(d time.Duration) {
		files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		for _, f := range files {
			raw, _ := os.ReadFile(f)
			var env map[string]json.RawMessage
			_ = json.Unmarshal(raw, &env)
			env["stored_at"], _ = json.Marshal(time.Now().Add(-d))
			raw, _ = json.Marshal(env)
			_ = os.WriteFile(f, raw, 0o600)
		}
	}

	m := newModel()
	settle(m, m.Init(), func(DashboardModel) {})
	age(3 * time.Hour)
	wallet.Store(2)

	hits.Store(0)
	m = newModel()
	var first *DashboardModel
	m = settle(m, m.Init(), func(now DashboardModel) {
		if first == nil {
			if hits.Load() != 0 {
				t.Errorf("the first screen must not wait for 42")
			}
			first = &now
		}
	})
	if first.me == nil || first.me.Wallet != 1 {
		t.Fatalf("expected the old profile first")
	}
	if m.me.Wallet != 2 || len(m.events) != 1 || m.events[0].ID != 2 {
		t.Errorf("old data was not replaced: wallet=%d events=%+v", m.me.Wallet, m.events)
	}
	if m.stale != [tabCount]bool{} || m.loadingProfile || m.loadingEvents {
		t.Errorf("still loading: stale=%v", m.stale)
	}

	age(3 * time.Hour)
	down.Store(true)
	m = newModel()
	m = settle(m, m.Init(), func(DashboardModel) {})
	if m.me == nil || m.me.Wallet != 2 || len(m.events) != 1 {
		t.Errorf("old data must stay when 42 fails")
	}
}
