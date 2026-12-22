package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emreakdik/42-cli/internal/cache"
)

type fakeTokenProvider struct {
	token        string
	refreshToken string
	refreshCalls atomic.Int32
}

func (f *fakeTokenProvider) AccessToken(_ context.Context) (string, error) {
	return f.token, nil
}

func (f *fakeTokenProvider) ForceRefresh(_ context.Context) (string, error) {
	f.refreshCalls.Add(1)
	f.token = f.refreshToken
	return f.token, nil
}

func TestClientGetMeCachesResponse(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/v2/me" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok-valid" {
			http.Error(w, `{"message":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(User{
			ID:          42,
			Login:       "eakdik",
			DisplayName: "Emre Akdik",
			Wallet:      150,
		})
	}))
	defer srv.Close()

	fc := cache.NewFileCache(filepath.Join(t.TempDir(), "cache"))
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithCache(fc),
		WithTokenProvider(&fakeTokenProvider{token: "tok-valid"}),
	)

	ctx := context.Background()
	u1, err := cl.GetMe(ctx)
	if err != nil {
		t.Fatalf("first GetMe failed: %v", err)
	}
	u2, err := cl.GetMe(ctx)
	if err != nil {
		t.Fatalf("second GetMe failed: %v", err)
	}
	if u1.Login != "eakdik" || u2.Login != "eakdik" {
		t.Errorf("unexpected user: %+v / %+v", u1, u2)
	}
	if hits.Load() != 1 {
		t.Errorf("expected 1 HTTP hit thanks to cache, got %d", hits.Load())
	}
}

func TestClientRefreshesOn401AndRetries429(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch {
		case n == 1:
			// First call gets 401 -> triggers ForceRefresh.
			http.Error(w, `{"error":"invalid_token"}`, http.StatusUnauthorized)
		case n == 2:
			// Second call gets 429 with Retry-After: 1 -> triggers retry.
			w.Header().Set("Retry-After", "1")
			http.Error(w, `{"error":"rate_limit"}`, http.StatusTooManyRequests)
		default:
			if r.Header.Get("Authorization") != "Bearer tok-new" {
				http.Error(w, "wrong token", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(User{ID: 99, Login: "norminet"})
		}
	}))
	defer srv.Close()

	tp := &fakeTokenProvider{token: "tok-old", refreshToken: "tok-new"}
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithTokenProvider(tp),
	)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	u, err := cl.GetUser(ctx, "norminet")
	if err != nil {
		t.Fatalf("GetUser failed: %v", err)
	}
	if u.Login != "norminet" {
		t.Errorf("unexpected user: %+v", u)
	}
	if tp.refreshCalls.Load() != 1 {
		t.Errorf("expected 1 ForceRefresh call, got %d", tp.refreshCalls.Load())
	}
	if calls.Load() != 3 {
		t.Errorf("expected 3 HTTP calls (401 -> 429 -> 200), got %d", calls.Load())
	}
}

func TestClientParses403MissingScopes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="42 API", error="insufficient scope", error_description="The action need the following scopes: [projects profile]"`)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"Forbidden","message":"Insufficient scope"}`))
	}))
	defer srv.Close()

	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	_, err := cl.GetMe(context.Background())
	if err == nil {
		t.Fatal("expected error on 403")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403, got %d", apiErr.StatusCode)
	}
	if len(apiErr.MissingScopes) != 2 || apiErr.MissingScopes[0] != "projects" || apiErr.MissingScopes[1] != "profile" {
		t.Errorf("unexpected missing scopes: %v", apiErr.MissingScopes)
	}
}

func TestClientCoalitionsAndLocationStats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/users/42/coalitions":
			_ = json.NewEncoder(w).Encode([]Coalition{{ID: 1, Name: "Federation", Color: "#4180DB", Score: 9000}})
		case "/v2/users/42/locations_stats":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"2026-12-13": "03:30:00.000000",
				"2026-12-14": "04:15:00.000000",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	coals, err := cl.GetUserCoalitions(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetUserCoalitions failed: %v", err)
	}
	if len(coals) != 1 || coals[0].Name != "Federation" {
		t.Errorf("unexpected coalitions: %+v", coals)
	}

	stats, err := cl.GetUserLocationStats(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetUserLocationStats failed: %v", err)
	}
	if len(stats) != 2 {
		t.Errorf("unexpected stats: %+v", stats)
	}
}

func TestClientGetMyUpcomingEvaluations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/me/scale_teams" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("filter[future]") != "true" || r.URL.Query().Get("sort") != "begin_at" {
			http.Error(w, "unexpected query: "+r.URL.RawQuery, http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`[
			{
				"id": 1001,
				"scale_id": 55,
				"begin_at": "2026-12-15T14:00:00.000Z",
				"corrector": {"id": 10, "login": "yuakdik"},
				"correcteds": [{"id": 20, "login": "peer1"}],
				"scale": {"id": 55, "name": "push_swap", "duration": 1800},
				"team": {"id": 9, "name": "peer1's group", "project_id": 1471, "repo_url": "git@vogsphere.42.fr:vogsphere/123"}
			},
			{
				"id": 1002,
				"scale_id": 56,
				"begin_at": "2026-12-16T10:30:00.000Z",
				"corrector": "invisible",
				"correcteds": "invisible",
				"scale": {"id": 56, "name": "ft_printf", "duration": 1800}
			}
		]`))
	}))
	defer srv.Close()

	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	evals, err := cl.GetMyUpcomingEvaluations(context.Background())
	if err != nil {
		t.Fatalf("GetMyUpcomingEvaluations failed: %v", err)
	}
	if len(evals) != 2 {
		t.Fatalf("expected 2 evaluations, got %d", len(evals))
	}
	if evals[0].CorrectorLogin() != "yuakdik" {
		t.Errorf("expected corrector yuakdik, got %q", evals[0].CorrectorLogin())
	}
	if cl := evals[0].CorrectedLogins(); len(cl) != 1 || cl[0] != "peer1" {
		t.Errorf("unexpected correcteds: %v", cl)
	}
	if evals[0].DisplayTitle() != "push_swap" {
		t.Errorf("unexpected display title: %q", evals[0].DisplayTitle())
	}
	if evals[1].CorrectorLogin() != "invisible" {
		t.Errorf("expected invisible corrector, got %q", evals[1].CorrectorLogin())
	}
	if cl := evals[1].CorrectedLogins(); len(cl) != 1 || cl[0] != "invisible" {
		t.Errorf("expected invisible correcteds, got %v", cl)
	}
}

func TestClientProjectEndpointsAndMutations(t *testing.T) {
	var registerAttempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/1316":
			_ = json.NewEncoder(w).Encode(Project{
				ID:         1316,
				Name:       "ft_printf",
				Slug:       "42cursus-ft_printf",
				Difficulty: 882,
				ProjectSessions: []ProjectSession{
					{ID: 9423, Solo: true, EstimateTime: "55 hours", Description: "Recode printf."},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v2/users/42/projects/1316/teams":
			_ = json.NewEncoder(w).Encode([]Team{
				{ID: 77, Name: "eakdik's group", RepoURL: "git@vogsphere.42.fr:vogsphere/repo77", Status: "in_progress"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v2/users/42/projects_users/registration":
			_ = json.NewEncoder(w).Encode([]Project{{ID: 1314, Name: "Libft", Slug: "42cursus-libft"}})
		case r.Method == http.MethodGet && r.URL.Path == "/v2/cursus/21/projects":
			if r.URL.Query().Get("sort") != "" {
				http.Error(w, `{"error":"Bad Request","message":"The difficulty field is not sortable"}`, http.StatusBadRequest)
				return
			}
			page := r.URL.Query().Get("page[number]")
			if page == "1" || page == "" {
				batch := make([]Project, 100)
				for i := range batch {
					batch[i] = Project{ID: 1000 + i, Name: "p" + strconv.Itoa(i), Slug: "p-" + strconv.Itoa(i)}
				}
				_ = json.NewEncoder(w).Encode(batch)
				return
			}
			_ = json.NewEncoder(w).Encode([]Project{{ID: 1327, Name: "get_next_line", Slug: "42cursus-get_next_line", Difficulty: 882}})
		case r.Method == http.MethodGet && r.URL.Path == "/v2/users/42/quests_users":
			_ = json.NewEncoder(w).Encode([]QuestUser{{ID: 1, Quest: Quest{Slug: "common-core-rank-00"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/v2/project_data":
			_ = json.NewEncoder(w).Encode([]ProjectData{{ID: 852, ProjectSessionID: 3313, Coordinates: []float64{3001, 3165}, Kind: "project"}})
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/1316/attachments":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"Access Denied","message":"You are not authorized to access this page."}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v2/projects/1316/register":
			n := registerAttempts.Add(1)
			bodyBytes, _ := io.ReadAll(r.Body)
			if !json.Valid(bodyBytes) || len(bodyBytes) == 0 {
				http.Error(w, "missing JSON body on attempt", http.StatusBadRequest)
				return
			}
			if n == 1 {
				http.Error(w, `{"error":"invalid_token"}`, http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(ProjectUser{ID: 555, Status: "in_progress", Project: ProjectRef{ID: 1316, Name: "ft_printf"}})
		case r.Method == http.MethodDelete && r.URL.Path == "/v2/projects_users/555":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch && r.URL.Path == "/v2/projects/1316/retry":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	fc := cache.NewFileCache(filepath.Join(t.TempDir(), "cache"))
	tp := &fakeTokenProvider{token: "tok-old", refreshToken: "tok-fresh"}
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithCache(fc),
		WithTokenProvider(tp),
	)

	ctx := context.Background()

	proj, err := cl.GetProject(ctx, "1316")
	if err != nil {
		t.Fatalf("GetProject failed: %v", err)
	}
	if proj.Slug != "42cursus-ft_printf" || len(proj.ProjectSessions) != 1 {
		t.Errorf("unexpected project: %+v", proj)
	}

	teams, err := cl.GetUserProjectTeams(ctx, 42, 1316)
	if err != nil {
		t.Fatalf("GetUserProjectTeams failed: %v", err)
	}
	if len(teams) != 1 || teams[0].RepoURL == "" {
		t.Errorf("unexpected teams: %+v", teams)
	}

	regs, err := cl.GetRegisterableProjects(ctx, 42)
	if err != nil {
		t.Fatalf("GetRegisterableProjects failed: %v", err)
	}
	if len(regs) != 1 || regs[0].Slug != "42cursus-libft" {
		t.Errorf("unexpected registerable projects: %+v", regs)
	}

	cursusProjs, err := cl.GetCursusProjects(ctx, 21)
	if err != nil {
		t.Fatalf("GetCursusProjects failed: %v", err)
	}
	if len(cursusProjs) != 101 || cursusProjs[100].Slug != "42cursus-get_next_line" {
		t.Errorf("unexpected paginated cursus projects len=%d", len(cursusProjs))
	}

	quests, err := cl.GetUserQuestsUsers(ctx, 42)
	if err != nil {
		t.Fatalf("GetUserQuestsUsers failed: %v", err)
	}
	if len(quests) != 1 || quests[0].Quest.Slug != "common-core-rank-00" {
		t.Errorf("unexpected quests: %+v", quests)
	}

	pdata, err := cl.GetProjectDataBySessions(ctx, []int{3313, 3313})
	if err != nil {
		t.Fatalf("GetProjectDataBySessions failed: %v", err)
	}
	if len(pdata) != 1 || pdata[0].ProjectSessionID != 3313 {
		t.Errorf("unexpected project_data: %+v", pdata)
	}

	// Verify 403 on attachments returns typed *APIError.
	_, err = cl.GetProjectAttachments(ctx, 1316)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 *APIError, got %v", err)
	}

	// RegisterProject triggers 401 -> ForceRefresh -> retry with intact JSON body.
	pu, err := cl.RegisterProject(ctx, 1316, 42)
	if err != nil {
		t.Fatalf("RegisterProject failed: %v", err)
	}
	if pu.ID != 555 || registerAttempts.Load() != 2 {
		t.Errorf("unexpected register result pu=%+v attempts=%d", pu, registerAttempts.Load())
	}

	if err := cl.RetryProject(ctx, 1316, 42); err != nil {
		t.Fatalf("RetryProject failed: %v", err)
	}
	if err := cl.UnregisterProject(ctx, 555, 42); err != nil {
		t.Fatalf("UnregisterProject failed: %v", err)
	}
}

func TestClientSearchUsers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/users":
			if got := r.URL.Query().Get("range[login]"); got != "yu,yuz" {
				http.Error(w, "unexpected range: "+got, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode([]User{{ID: 1, Login: "yuakdik", DisplayName: "Yunus Emre Akdik"}})
		case "/v2/campus/50/users":
			if got := r.URL.Query().Get("range[login]"); got != "yu,yuz" {
				http.Error(w, "unexpected campus range: "+got, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode([]User{{ID: 1, Login: "yuakdik", DisplayName: "Yunus Emre Akdik"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	global, err := cl.SearchUsers(context.Background(), "YU", 0)
	if err != nil {
		t.Fatalf("global SearchUsers failed: %v", err)
	}
	if len(global) != 1 || global[0].Login != "yuakdik" {
		t.Errorf("unexpected global search result: %+v", global)
	}

	campus, err := cl.SearchUsers(context.Background(), "yu", 50)
	if err != nil {
		t.Fatalf("campus SearchUsers failed: %v", err)
	}
	if len(campus) != 1 || campus[0].Login != "yuakdik" {
		t.Errorf("unexpected campus search result: %+v", campus)
	}
}

func TestClientPhase3EvaluationsSlotsEvents(t *testing.T) {
	var slotFetchCount atomic.Int32
	var eventUserFetchCount atomic.Int32
	var createCallCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/me/scale_teams":
			if r.URL.Query().Get("filter[future]") == "false" {
				mark := 100
				_ = json.NewEncoder(w).Encode([]ScaleTeam{{
					ID:        9001,
					FinalMark: &mark,
					Flag:      &ScaleFlag{ID: 1, Name: "Ok", Positive: true},
				}})
				return
			}
			_ = json.NewEncoder(w).Encode([]ScaleTeam{{ID: 9002}})

		case r.Method == http.MethodGet && r.URL.Path == "/v2/me/slots":
			slotFetchCount.Add(1)
			_, _ = w.Write([]byte(`[
				{"id": 10, "begin_at": "2026-12-15T14:00:00Z", "end_at": "2026-12-15T14:15:00Z", "scale_team": null, "user": {"login": "yuakdik"}},
				{"id": 11, "begin_at": "2026-12-15T14:15:00Z", "end_at": "2026-12-15T14:30:00Z", "scale_team": "invisible", "user": "invisible"},
				{"id": 12, "begin_at": "2026-12-15T14:30:00Z", "end_at": "2026-12-15T14:45:00Z", "scale_team": {"id": 888}, "user": {"login": "yuakdik"}}
			]`))

		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/1314/slots":
			_, _ = w.Write([]byte(`[{"id": 20, "begin_at": "2026-12-15T15:00:00Z", "end_at": "2026-12-15T15:15:00Z", "scale_team": null}]`))

		case r.Method == http.MethodPost && r.URL.Path == "/v2/slots":
			call := createCallCount.Add(1)
			if call == 1 {
				_ = json.NewEncoder(w).Encode([]Slot{
					{ID: 31},
					{ID: 32},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(Slot{ID: 33})

		case r.Method == http.MethodDelete && r.URL.Path == "/v2/slots/10":
			w.WriteHeader(http.StatusNoContent)

		case r.Method == http.MethodGet && r.URL.Path == "/v2/campus/50/events":
			maxP := 20
			_ = json.NewEncoder(w).Encode([]Event{
				{ID: 700, Name: "Hackathon", MaxPeople: &maxP, NbrSubscribers: 20},
				{ID: 701, Name: "Workshop", MaxPeople: &maxP, NbrSubscribers: 5},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/v2/users/42/events_users":
			eventUserFetchCount.Add(1)
			_ = json.NewEncoder(w).Encode([]EventUser{{ID: 800, EventID: 701, UserID: 42}})

		case r.Method == http.MethodPost && r.URL.Path == "/v2/events_users":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(EventUser{ID: 801, EventID: 701, UserID: 42})

		case r.Method == http.MethodDelete && r.URL.Path == "/v2/events_users/801":
			w.WriteHeader(http.StatusNoContent)

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithCache(cache.NewFileCache(t.TempDir())),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)
	ctx := context.Background()

	past, err := cl.GetMyPastEvaluations(ctx, 200)
	if err != nil || len(past) != 1 || past[0].Flag == nil || past[0].Flag.Name != "Ok" {
		t.Fatalf("unexpected GetMyPastEvaluations: past=%+v err=%v", past, err)
	}

	slots, err := cl.GetMySlots(ctx)
	if err != nil || len(slots) != 3 {
		t.Fatalf("unexpected GetMySlots: slots=%+v err=%v", slots, err)
	}
	if slots[0].IsBooked() || slots[0].UserLogin() != "yuakdik" {
		t.Errorf("unexpected free slot helper values: %+v", slots[0])
	}
	if !slots[1].IsBooked() || !slots[1].IsInvisibleBooking() || slots[1].UserLogin() != "invisible" {
		t.Errorf("unexpected invisible slot helper values: %+v", slots[1])
	}
	if !slots[2].IsBooked() || slots[2].ScaleTeamID() != 888 {
		t.Errorf("unexpected booked object slot helper values: %+v", slots[2])
	}

	// Second call hits cache.
	if _, err := cl.GetMySlots(ctx); err != nil || slotFetchCount.Load() != 1 {
		t.Fatalf("expected GetMySlots cache hit (count=1), got count=%d err=%v", slotFetchCount.Load(), err)
	}

	projSlots, err := cl.GetProjectSlots(ctx, 1314)
	if err != nil || len(projSlots) != 1 {
		t.Fatalf("unexpected GetProjectSlots: %+v err=%v", projSlots, err)
	}

	begin := time.Now().Add(2 * time.Hour).Truncate(time.Hour)
	createdArr, err := cl.CreateSlots(ctx, 42, begin, begin.Add(30*time.Minute))
	if err != nil || len(createdArr) != 2 {
		t.Fatalf("unexpected CreateSlots array response: %+v err=%v", createdArr, err)
	}
	// CreateSlots invalidated /v2/me/slots cache.
	if _, err := cl.GetMySlots(ctx); err != nil || slotFetchCount.Load() != 2 {
		t.Fatalf("expected slot cache invalidation after CreateSlots, got count=%d err=%v", slotFetchCount.Load(), err)
	}

	createdSingle, err := cl.CreateSlots(ctx, 42, begin, begin.Add(15*time.Minute))
	if err != nil || len(createdSingle) != 1 || createdSingle[0].ID != 33 {
		t.Fatalf("unexpected CreateSlots single-object response: %+v err=%v", createdSingle, err)
	}

	if err := cl.DeleteSlot(ctx, 10); err != nil {
		t.Fatalf("DeleteSlot failed: %v", err)
	}
	if _, err := cl.GetMySlots(ctx); err != nil || slotFetchCount.Load() != 3 {
		t.Fatalf("expected slot cache invalidation after DeleteSlot, got count=%d err=%v", slotFetchCount.Load(), err)
	}

	events, err := cl.GetCampusEvents(ctx, 50, true)
	if err != nil || len(events) != 2 {
		t.Fatalf("unexpected GetCampusEvents: %+v err=%v", events, err)
	}
	if !events[0].IsFull() || events[1].IsFull() {
		t.Errorf("unexpected Event.IsFull results: %v %v", events[0].IsFull(), events[1].IsFull())
	}

	eus, err := cl.GetUserEventsUsers(ctx, 42)
	if err != nil || len(eus) != 1 {
		t.Fatalf("unexpected GetUserEventsUsers: %+v err=%v", eus, err)
	}

	eu, err := cl.RegisterEvent(ctx, 701, 42, 50)
	if err != nil || eu.ID != 801 {
		t.Fatalf("unexpected RegisterEvent: %+v err=%v", eu, err)
	}
	// RegisterEvent invalidated events_users cache.
	if _, err := cl.GetUserEventsUsers(ctx, 42); err != nil || eventUserFetchCount.Load() != 2 {
		t.Fatalf("expected events_users cache invalidation after RegisterEvent, got count=%d err=%v", eventUserFetchCount.Load(), err)
	}

	if err := cl.UnregisterEvent(ctx, 801, 42, 50); err != nil {
		t.Fatalf("UnregisterEvent failed: %v", err)
	}
	if _, err := cl.GetUserEventsUsers(ctx, 42); err != nil || eventUserFetchCount.Load() != 3 {
		t.Fatalf("expected events_users cache invalidation after UnregisterEvent, got count=%d err=%v", eventUserFetchCount.Load(), err)
	}
}

func TestClientGetCampusActiveLocations(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/campus/50/locations" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("filter[active]") != "true" {
			http.Error(w, "expected filter[active]=true", http.StatusBadRequest)
			return
		}
		hits.Add(1)
		page := r.URL.Query().Get("page[number]")
		if page == "1" {
			batch := make([]Location, 100)
			for i := range batch {
				batch[i] = Location{
					ID:       i + 1,
					Host:     "k1m1s" + strconv.Itoa(i+1),
					CampusID: 50,
					User:     LocationUser{ID: i + 100, Login: "user" + strconv.Itoa(i+1)},
				}
			}
			_ = json.NewEncoder(w).Encode(batch)
			return
		}
		_ = json.NewEncoder(w).Encode([]Location{
			{ID: 101, Host: "k2m1s1", CampusID: 50, User: LocationUser{ID: 201, Login: "eakdik"}},
		})
	}))
	defer srv.Close()

	fc := cache.NewFileCache(filepath.Join(t.TempDir(), "cache"))
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithCache(fc),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	ctx := context.Background()
	if _, err := cl.GetCampusActiveLocations(ctx, 0); err == nil {
		t.Fatal("expected error for non-positive campus id")
	}

	locs, err := cl.GetCampusActiveLocations(ctx, 50)
	if err != nil {
		t.Fatalf("GetCampusActiveLocations failed: %v", err)
	}
	if len(locs) != 101 || locs[100].User.Login != "eakdik" {
		t.Fatalf("unexpected locations len=%d last=%+v", len(locs), locs[len(locs)-1])
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 paginated HTTP calls, got %d", hits.Load())
	}

	// Second call hits cache (no extra HTTP requests).
	locsCached, err := cl.GetCampusActiveLocations(ctx, 50)
	if err != nil || len(locsCached) != 101 {
		t.Fatalf("cached GetCampusActiveLocations failed: len=%d err=%v", len(locsCached), err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected cached read without extra HTTP calls, got %d", hits.Load())
	}

	// Invalidation forces fresh paginated fetch.
	cl.InvalidateCampusLocationsCache(50)
	if _, err := cl.GetCampusActiveLocations(ctx, 50); err != nil {
		t.Fatalf("post-invalidation GetCampusActiveLocations failed: %v", err)
	}
	if hits.Load() != 4 {
		t.Fatalf("expected 4 total HTTP calls after invalidation, got %d", hits.Load())
	}
}

func TestClientRetryOnSlowTimeout5xxAndObserver(t *testing.T) {
	var getAttempts atomic.Int32
	var postAttempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/me":
			n := getAttempts.Add(1)
			if n == 1 {
				// Simulate a hung backend that exceeds the per-attempt timeout.
				select {
				case <-r.Context().Done():
					return
				case <-time.After(500 * time.Millisecond):
				}
				return
			}
			if n == 2 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"message":"temporarily unavailable"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(User{ID: 42, Login: "eakdik"})

		case r.Method == http.MethodPost && r.URL.Path == "/v2/slots":
			postAttempts.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"message":"bad gateway"}`))

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var phases []RequestPhase
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithMaxRetries(2),
		WithAttemptTimeout(80*time.Millisecond),
		WithBaseBackoff(10*time.Millisecond),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
		WithRequestObserver(func(ev RequestEvent) {
			phases = append(phases, ev.Phase)
		}),
	)

	me, err := cl.GetMe(context.Background())
	if err != nil {
		t.Fatalf("GetMe should have succeeded on 3rd attempt, got err: %v", err)
	}
	if me.Login != "eakdik" || getAttempts.Load() != 3 {
		t.Fatalf("unexpected GetMe result login=%q attempts=%d", me.Login, getAttempts.Load())
	}
	wantPhases := []RequestPhase{RequestStart, RequestRetry, RequestRetry, RequestDone}
	if len(phases) != len(wantPhases) {
		t.Fatalf("unexpected observer phases: got %v, want %v", phases, wantPhases)
	}
	for i := range wantPhases {
		if phases[i] != wantPhases[i] {
			t.Errorf("phases[%d] = %v, want %v", i, phases[i], wantPhases[i])
		}
	}

	// Mutations (POST) must NOT retry on 502 Bad Gateway.
	_, err = cl.CreateSlots(context.Background(), 42, time.Now().Add(2*time.Hour), time.Now().Add(3*time.Hour))
	if err == nil {
		t.Fatal("expected POST 502 to fail without retrying")
	}
	if postAttempts.Load() != 1 {
		t.Fatalf("expected exactly 1 POST attempt on 502, got %d", postAttempts.Load())
	}
}

func TestClientGetProjectUsersByCampus(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/projects/1331/projects_users" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("filter[campus]") != "50" {
			http.Error(w, "expected campus=50", http.StatusBadRequest)
			return
		}
		if r.URL.Query().Get("filter[status]") != "searching_a_group,creating_group" {
			http.Error(w, "unexpected status filter", http.StatusBadRequest)
			return
		}
		hits.Add(1)
		_ = json.NewEncoder(w).Encode([]ProjectUserEntry{
			{
				ID:     10,
				Status: "searching_a_group",
				User:   ProjectUserRef{ID: 101, Login: "peer1", DisplayName: "Peer One"},
			},
			{
				ID:     11,
				Status: "creating_group",
				User:   ProjectUserRef{ID: 102, Login: "peer2", DisplayName: "Peer Two"},
			},
		})
	}))
	defer srv.Close()

	fc := cache.NewFileCache(filepath.Join(t.TempDir(), "cache"))
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithCache(fc),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	if _, err := cl.GetProjectUsersByCampus(context.Background(), 0, 50, nil); err == nil {
		t.Fatal("expected error for non-positive project id")
	}
	if _, err := cl.GetProjectUsersByCampus(context.Background(), 1331, 0, nil); err == nil {
		t.Fatal("expected error for non-positive campus id")
	}

	entries, err := cl.GetProjectUsersByCampus(context.Background(), 1331, 50, []string{"searching_a_group", "creating_group"})
	if err != nil {
		t.Fatalf("GetProjectUsersByCampus failed: %v", err)
	}
	if len(entries) != 2 || entries[0].User.Login != "peer1" {
		t.Fatalf("unexpected entries: %+v", entries)
	}
	// Second call hits cache.
	if _, err := cl.GetProjectUsersByCampus(context.Background(), 1331, 50, []string{"searching_a_group", "creating_group"}); err != nil {
		t.Fatalf("cached GetProjectUsersByCampus failed: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit with caching, got %d", hits.Load())
	}
}

func TestClientEdgeCacheProxyAndFallback(t *testing.T) {
	var proxyHits atomic.Int32
	var directHits atomic.Int32
	var proxyDown atomic.Bool

	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		if proxyDown.Load() {
			http.Error(w, "edge unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/cache/v2/campus/50/locations" {
			_ = json.NewEncoder(w).Encode([]Location{{ID: 1, Host: "k1m1s1", User: LocationUser{Login: "cached_user"}}})
			return
		}
		http.NotFound(w, r)
	}))
	defer proxySrv.Close()

	directSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directHits.Add(1)
		switch r.URL.Path {
		case "/v2/me":
			_ = json.NewEncoder(w).Encode(User{ID: 1, Login: "private_me"})
		case "/v2/campus/50/locations":
			_ = json.NewEncoder(w).Encode([]Location{{ID: 2, Host: "k2m1s1", User: LocationUser{Login: "direct_user"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer directSrv.Close()

	cl := NewClient(
		WithBaseURL(directSrv.URL),
		WithCacheProxyURL(proxySrv.URL),
		WithHTTPClient(directSrv.Client()),
		WithRateLimit(100, 10),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	// 1. Personal /v2/me NEVER hits proxy.
	me, err := cl.GetMe(context.Background())
	if err != nil || me.Login != "private_me" || proxyHits.Load() != 0 || directHits.Load() != 1 {
		t.Fatalf("expected /v2/me direct only, got me=%+v proxy=%d direct=%d err=%v", me, proxyHits.Load(), directHits.Load(), err)
	}

	// 2. Shared campus locations hits proxy first.
	locs, err := cl.GetCampusActiveLocations(context.Background(), 50)
	if err != nil || len(locs) != 1 || locs[0].User.Login != "cached_user" || proxyHits.Load() != 1 {
		t.Fatalf("expected proxy hit, got locs=%+v proxy=%d err=%v", locs, proxyHits.Load(), err)
	}

	// 3. When proxy returns 503, transparently falls back to direct 42 API.
	proxyDown.Store(true)
	locs2, err := cl.GetCampusActiveLocations(context.Background(), 50)
	if err != nil || len(locs2) != 1 || locs2[0].User.Login != "direct_user" || directHits.Load() != 2 {
		t.Fatalf("expected fallback to direct API, got locs=%+v direct=%d err=%v", locs2, directHits.Load(), err)
	}
}

func TestClientGetUserProjectsUsersPaginationAndInvalidation(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/users/42/projects_users" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		switch r.URL.Query().Get("page[number]") {
		case "1":
			batch := make([]ProjectUser, 100)
			for i := range batch {
				batch[i] = ProjectUser{ID: i + 1, Status: "finished", Project: ProjectRef{ID: i + 100, Name: "p"}}
			}
			_ = json.NewEncoder(w).Encode(batch)
		case "2":
			_ = json.NewEncoder(w).Encode([]ProjectUser{
				{ID: 101, Status: "in_progress", Project: ProjectRef{ID: 1324, Name: "Exam Rank 06", Slug: "exam-rank-06"}},
			})
		default:
			http.Error(w, "unexpected page", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	fc := cache.NewFileCache(filepath.Join(t.TempDir(), "cache"))
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithCache(fc),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	list, err := cl.GetUserProjectsUsers(context.Background(), 42)
	if err != nil {
		t.Fatalf("GetUserProjectsUsers failed: %v", err)
	}
	if len(list) != 101 || list[100].Project.Slug != "exam-rank-06" {
		t.Fatalf("expected 101 paginated projects ending in exam-rank-06, got len=%d last=%+v", len(list), list[len(list)-1])
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 page requests, got %d", hits.Load())
	}

	// Second call hits combined cache.
	if _, err := cl.GetUserProjectsUsers(context.Background(), 42); err != nil {
		t.Fatalf("cached GetUserProjectsUsers failed: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected cache hit with no extra requests, got %d", hits.Load())
	}

	// Invalidation clears combined cache.
	cl.invalidateUserProjectCaches(42)
	if _, err := cl.GetUserProjectsUsers(context.Background(), 42); err != nil {
		t.Fatalf("post-invalidation GetUserProjectsUsers failed: %v", err)
	}
	if hits.Load() != 4 {
		t.Fatalf("expected 2 fresh requests after invalidation, got %d", hits.Load())
	}
}

func TestClientGetCampusKnownHosts(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/campus/50/locations" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("sort") != "-begin_at" {
			http.Error(w, "expected sort=-begin_at", http.StatusBadRequest)
			return
		}
		hits.Add(1)
		switch r.URL.Query().Get("page[number]") {
		case "1":
			batch := make([]Location, 100)
			for i := range batch {
				batch[i] = Location{ID: i + 1, Host: "k2r0p1.42mulhouse.fr"}
			}
			batch[1].Host = "K2R0P1"
			batch[2].Host = "k2r4p6"
			_ = json.NewEncoder(w).Encode(batch)
		case "2":
			_ = json.NewEncoder(w).Encode([]Location{
				{ID: 101, Host: "k2r0p2"},
				{ID: 102, Host: ""},
			})
		default:
			http.Error(w, "unexpected page", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	fc := cache.NewFileCache(filepath.Join(t.TempDir(), "cache"))
	cl := NewClient(
		WithBaseURL(srv.URL),
		WithHTTPClient(srv.Client()),
		WithRateLimit(100, 10),
		WithCache(fc),
		WithTokenProvider(&fakeTokenProvider{token: "tok"}),
	)

	if _, err := cl.GetCampusKnownHosts(context.Background(), 0); err == nil {
		t.Fatal("expected error for non-positive campus id")
	}

	hosts, err := cl.GetCampusKnownHosts(context.Background(), 50)
	if err != nil {
		t.Fatalf("GetCampusKnownHosts failed: %v", err)
	}
	want := []string{"k2r0p1", "k2r0p2", "k2r4p6"}
	if len(hosts) != len(want) {
		t.Fatalf("got hosts %v, want %v", hosts, want)
	}
	for i := range want {
		if hosts[i] != want[i] {
			t.Errorf("hosts[%d] = %q, want %q", i, hosts[i], want[i])
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 HTTP requests, got %d", hits.Load())
	}

	// Second call hits 24h cache.
	if _, err := cl.GetCampusKnownHosts(context.Background(), 50); err != nil {
		t.Fatalf("cached GetCampusKnownHosts failed: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected cache hit with 2 total requests, got %d", hits.Load())
	}

	// Invalidating active locations must NOT evict known hosts layout cache.
	cl.InvalidateCampusLocationsCache(50)
	if _, err := cl.GetCampusKnownHosts(context.Background(), 50); err != nil {
		t.Fatalf("post-locations-invalidation GetCampusKnownHosts failed: %v", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected known hosts cache to survive active locations invalidation, got %d requests", hits.Load())
	}
}
