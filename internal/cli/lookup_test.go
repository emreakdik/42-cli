package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/cache"
	"github.com/emreakdik/42-cli/internal/config"
)

type staticToken struct{}

func (staticToken) AccessToken(context.Context) (string, error)  { return "tok", nil }
func (staticToken) ForceRefresh(context.Context) (string, error) { return "tok", nil }

func TestLookupProjectSkipsTheDuplicateRequest(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_ = json.NewEncoder(w).Encode([]api.ProjectUser{
			{ID: 1, Project: api.ProjectRef{ID: 10, Name: "Libft", Slug: "42cursus-libft"}},
			{ID: 2, Project: api.ProjectRef{ID: 20, Name: "minishell", Slug: "42cursus-minishell"}},
		})
	}))
	defer srv.Close()
	client := api.NewClient(api.WithBaseURL(srv.URL), api.WithHTTPClient(srv.Client()), api.WithTokenProvider(staticToken{}))
	me := &api.User{ID: 5, ProjectsUsers: []api.ProjectUser{{ID: 1, Project: api.ProjectRef{ID: 10, Name: "Libft", Slug: "42cursus-libft"}}}}

	for _, q := range []string{"libft", "10", "42cursus-libft"} {
		res, err := lookupProject(context.Background(), client, me, q)
		if err != nil || res.ID != 10 || res.ProjectUser == nil {
			t.Fatalf("%s: got %+v, %v", q, res, err)
		}
	}
	if len(paths) != 0 {
		t.Errorf("a project listed in the profile needs no request, got %v", paths)
	}

	res, err := lookupProject(context.Background(), client, me, "minishell")
	if err != nil || res.ID != 20 || res.ProjectUser == nil {
		t.Fatalf("expected the full list as fallback, got %+v, %v", res, err)
	}
	if len(paths) != 1 || !strings.HasSuffix(paths[0], "/projects_users") {
		t.Errorf("unexpected requests %v", paths)
	}

	// Commands that change something always look at the full list.
	paths = nil
	if _, err := resolveProject(context.Background(), client, me, "libft"); err != nil || len(paths) != 1 {
		t.Errorf("resolveProject should ask 42: requests=%v err=%v", paths, err)
	}
}

func TestLogoutForgetsCachedIdentity(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_ = json.NewEncoder(w).Encode(api.User{ID: 1, Login: "me", Campus: []api.Campus{{ID: 50}}})
	}))
	defer srv.Close()
	store, err := config.NewDefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveConfig(&config.Config{ClientID: "id", ClientSecret: "test", APIBaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	dir, err := config.DefaultCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	client := api.NewClient(api.WithBaseURL(srv.URL), api.WithHTTPClient(srv.Client()), api.WithTokenProvider(staticToken{}),
		api.WithCache(cache.NewFileCache(dir)), api.WithIdentityScope(store.ConfigPath()))
	get := func() {
		t.Helper()
		if _, err := client.GetIdentity(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	get()
	get()
	if hits != 1 {
		t.Fatalf("expected the identity to be cached, got %d requests", hits)
	}
	cmd := newAuthLogoutCmd()
	cmd.SetArgs([]string{"--all"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	get()
	if hits != 2 {
		t.Error("the identity survived a logout")
	}
}
