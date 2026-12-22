package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/config"
)

func TestUserErrorMethodsAndFormatError(t *testing.T) {
	cause := errors.New("root io error")
	ue := &UserError{
		Message: "Could not find project \"foo\".",
		Detail:  "Intra returned HTTP 404",
		Hint:    "Run 'intra project list'.",
		Cause:   cause,
	}

	if got := ue.Error(); got != `Could not find project "foo".: Intra returned HTTP 404` {
		t.Errorf("UserError.Error() = %q", got)
	}
	if !errors.Is(ue, cause) {
		t.Errorf("expected errors.Is(ue, cause) to be true")
	}

	ueNoDetail := &UserError{Message: "Not logged in."}
	if got := ueNoDetail.Error(); got != "Not logged in." {
		t.Errorf("UserError.Error() without detail = %q", got)
	}

	if got := FormatError(nil, false); got != "" {
		t.Errorf("FormatError(nil) = %q, want empty", got)
	}

	withoutDebug := FormatError(ue, false)
	for _, want := range []string{"✗", `Could not find project "foo".`, "Intra returned HTTP 404", "Hint:", "Run 'intra project list'."} {
		if !strings.Contains(withoutDebug, want) {
			t.Errorf("FormatError(false) missing %q in:\n%s", want, withoutDebug)
		}
	}
	if strings.Contains(withoutDebug, "Debug:") {
		t.Errorf("FormatError(false) should not contain Debug line:\n%s", withoutDebug)
	}

	withDebug := FormatError(ue, true)
	if !strings.Contains(withDebug, "Debug:") || !strings.Contains(withDebug, `Could not find project "foo".`) {
		t.Errorf("FormatError(true) missing Debug line:\n%s", withDebug)
	}
}

func TestFormatErrorClassification(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		debug       bool
		wantContain []string
		wantExclude []string
	}{
		{
			name:        "api 400",
			err:         &api.APIError{StatusCode: http.StatusBadRequest, Message: "The difficulty field is not sortable"},
			wantContain: []string{"could not process this request", "difficulty field is not sortable", "Hint:"},
			wantExclude: []string{"API", "HTTP"},
		},
		{
			name:        "api 401",
			err:         &api.APIError{StatusCode: http.StatusUnauthorized, Message: "The access token expired"},
			wantContain: []string{"session has expired", "intra auth login"},
			wantExclude: []string{"API", "HTTP"},
		},
		{
			name:        "api 403 missing scopes",
			err:         &api.APIError{StatusCode: http.StatusForbidden, MissingScopes: []string{"projects", "profile"}},
			wantContain: []string{"missing required permissions (projects, profile)", "intra auth login"},
			wantExclude: []string{"API", "HTTP"},
		},
		{
			name:        "api 403 denied generic",
			err:         &api.APIError{StatusCode: http.StatusForbidden, Message: "You are not authorized to access this page"},
			wantContain: []string{"don't have access", "prerequisites"},
			wantExclude: []string{"You are not authorized to access this page", "API", "HTTP"},
		},
		{
			name:        "api 403 denied custom detail",
			err:         &api.APIError{StatusCode: http.StatusForbidden, Message: "Only campus admins may edit this"},
			wantContain: []string{"don't have access", "Only campus admins may edit this"},
			wantExclude: []string{"API", "HTTP"},
		},
		{
			name:        "api 404",
			err:         &api.APIError{StatusCode: http.StatusNotFound, Message: "Record not found"},
			wantContain: []string{"Could not find that item on 42 Intra", "Check the spelling"},
			wantExclude: []string{"API", "HTTP"},
		},
		{
			name:        "api 422",
			err:         &api.APIError{StatusCode: http.StatusUnprocessableEntity, Message: "User is already subscribed"},
			wantContain: []string{"could not complete this action", "User is already subscribed", "already registered"},
			wantExclude: []string{"API", "HTTP"},
		},
		{
			name:        "api 429",
			err:         &api.APIError{StatusCode: http.StatusTooManyRequests, Message: "Retry later"},
			wantContain: []string{"Too many requests to 42 Intra", "Wait a few seconds"},
			wantExclude: []string{"API", "HTTP"},
		},
		{
			name:        "api 502",
			err:         &api.APIError{StatusCode: http.StatusBadGateway, Message: "<html><body><h1>502 Bad Gateway</h1></body></html>"},
			wantContain: []string{"temporarily unavailable", "Wait a moment"},
			wantExclude: []string{"<html>", "API", "HTTP"},
		},
		{
			name:        "api unexpected 418",
			err:         &api.APIError{StatusCode: http.StatusTeapot, Message: "short and stout"},
			wantContain: []string{"unexpected error", "short and stout", "--debug"},
			wantExclude: []string{"API", "HTTP"},
		},
		{
			name:        "timeout deadline exceeded",
			err:         fmt.Errorf("fetch projects: %w", context.DeadlineExceeded),
			wantContain: []string{"took too long to respond", "try again"},
		},
		{
			name:        "canceled",
			err:         fmt.Errorf("aborted: %w", context.Canceled),
			wantContain: []string{"Operation canceled."},
			wantExclude: []string{"Hint:"},
		},
		{
			name:        "network dns error",
			err:         &net.DNSError{Err: "no such host", Name: "api.intra.42.fr"},
			wantContain: []string{"Could not reach 42 Intra", "internet connection"},
		},
		{
			name:        "config not found",
			err:         fmt.Errorf("load token: %w", config.ErrNotFound),
			wantContain: []string{"not logged in", "intra auth login"},
		},
		{
			name:        "cobra unknown command",
			err:         errors.New(`unknown command "bogus" for "intra"`),
			wantContain: []string{`Unknown command "bogus" for "intra"`, "intra --help"},
		},
		{
			name:        "cobra args count",
			err:         errors.New("accepts 1 arg(s), received 0"),
			wantContain: []string{"Accepts 1 arg(s), received 0", "--help"},
		},
		{
			name:        "generic fallback no debug",
			err:         errors.New("unexpected disk failure"),
			debug:       false,
			wantContain: []string{"Unexpected disk failure", "--debug"},
			wantExclude: []string{"Debug:"},
		},
		{
			name:        "generic fallback with debug",
			err:         errors.New("unexpected disk failure"),
			debug:       true,
			wantContain: []string{"Unexpected disk failure", "Debug: unexpected disk failure"},
			wantExclude: []string{"Re-run with --debug"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatError(tc.err, tc.debug)
			for _, want := range tc.wantContain {
				if !strings.Contains(got, want) {
					t.Errorf("expected FormatError to contain %q, got:\n%s", want, got)
				}
			}
			for _, forbid := range tc.wantExclude {
				if strings.Contains(got, forbid) {
					t.Errorf("expected FormatError NOT to contain %q, got:\n%s", forbid, got)
				}
			}
		})
	}
}

func TestCleanAPIMessage(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "empty", raw: "   ", want: ""},
		{name: "html doctype", raw: "<!DOCTYPE html><html><body>502</body></html>", want: ""},
		{name: "html tag page", raw: "<html><head><title>Error</title></head></html>", want: ""},
		{name: "whitespace and quotes", raw: "  \"User   is   already\n registered\"  ", want: "User is already registered"},
		{name: "inline tag stripped", raw: "<b>Invalid</b>   token", want: "Invalid token"},
		{
			name: "long string truncated",
			raw:  strings.Repeat("a", 200),
			want: strings.Repeat("a", maxAPIMessageRunes-1) + "…",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := cleanAPIMessage(tc.raw)
			if got != tc.want {
				t.Errorf("cleanAPIMessage() = %q (runes=%d), want %q (runes=%d)",
					got, utf8.RuneCountInString(got), tc.want, utf8.RuneCountInString(tc.want))
			}
		})
	}
}

func TestHandleMutationError(t *testing.T) {
	intraURL := "https://projects.intra.42.fr/projects/libft"

	t.Run("403 without open", func(t *testing.T) {
		var out bytes.Buffer
		err := handleMutationError("register", "Libft", "42cursus-libft", intraURL, false, &out, &api.APIError{
			StatusCode: http.StatusForbidden,
			Message:    "You are not authorized to access this page",
		})
		if out.Len() != 0 {
			t.Errorf("expected empty stdout without --open, got %q", out.String())
		}
		var ue *UserError
		if !errors.As(err, &ue) {
			t.Fatalf("expected *UserError, got %T: %v", err, err)
		}
		if strings.Contains(ue.Message, "API") || strings.Contains(ue.Hint, "API") {
			t.Errorf("expected no technical API wording in message=%q hint=%q", ue.Message, ue.Hint)
		}
		if !strings.Contains(ue.Message, "not eligible to register for Libft right now") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
		if !strings.Contains(ue.Detail, intraURL) {
			t.Errorf("expected intraURL in detail: %q", ue.Detail)
		}
		if !strings.Contains(ue.Hint, "--open") {
			t.Errorf("expected --open in hint: %q", ue.Hint)
		}
	})

	t.Run("422 unregister", func(t *testing.T) {
		var out bytes.Buffer
		err := handleMutationError("unregister", "Libft", "42cursus-libft", intraURL, false, &out, &api.APIError{
			StatusCode: http.StatusUnprocessableEntity,
			Message:    "Team is already locked",
		})
		var ue *UserError
		if !errors.As(err, &ue) {
			t.Fatalf("expected *UserError, got %T: %v", err, err)
		}
		if !strings.Contains(ue.Message, "cannot unregister from Libft") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
		if ue.Detail != "Team is already locked" {
			t.Errorf("unexpected detail: %q", ue.Detail)
		}
	})

	t.Run("403 retry", func(t *testing.T) {
		var out bytes.Buffer
		err := handleMutationError("retry", "Libft", "42cursus-libft", intraURL, false, &out, &api.APIError{
			StatusCode: http.StatusForbidden,
		})
		var ue *UserError
		if !errors.As(err, &ue) {
			t.Fatalf("expected *UserError, got %T: %v", err, err)
		}
		if !strings.Contains(ue.Message, "cannot retry Libft") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
		if strings.Contains(ue.Message, "API") || strings.Contains(ue.Hint, "API") {
			t.Errorf("expected no technical API wording: %q / %q", ue.Message, ue.Hint)
		}
	})

	t.Run("404", func(t *testing.T) {
		var out bytes.Buffer
		err := handleMutationError("retry", "UnknownProj", "unknown-proj", intraURL, false, &out, &api.APIError{StatusCode: http.StatusNotFound})
		var ue *UserError
		if !errors.As(err, &ue) {
			t.Fatalf("expected *UserError, got %T: %v", err, err)
		}
		if !strings.Contains(ue.Message, `Project "UnknownProj" was not found`) {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})
}

func TestDiagnoseRegisterBlock(t *testing.T) {
	now := time.Now()
	campus50 := 50
	campus99 := 99
	cursus21 := 21
	intraURL := "https://projects.intra.42.fr/projects/example"
	cause := &api.APIError{StatusCode: http.StatusForbidden, Message: "You are not authorized to access this page"}

	me := &api.User{
		ID:     274129,
		Campus: []api.Campus{{ID: 50, Name: "Kocaeli"}},
		CursusUsers: []api.CursusUser{
			{CursusID: 21, Cursus: api.Cursus{ID: 21, Name: "42cursus", Slug: "42cursus"}},
		},
	}

	questsClassicR1 := []api.QuestUser{
		{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core-rank-00"}},
	}
	quests42NextR1 := []api.QuestUser{
		{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core-rank-00"}},
		{ValidatedAt: &now, Quest: api.Quest{Slug: "42next"}},
	}

	t.Run("1_exam_project", func(t *testing.T) {
		questsClassicR6 := []api.QuestUser{
			{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core-rank-05"}},
		}
		proj := &api.Project{
			ID: 1324, Name: "Exam Rank 06", Slug: "exam-rank-06", Exam: true,
			ProjectSessions: []api.ProjectSession{
				{ID: 9133, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		ue := diagnoseRegisterBlock(proj, me, questsClassicR6, nil, "", proj.Name, proj.Slug, intraURL, cause)
		if !strings.Contains(ue.Message, "is an exam") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
		if !strings.Contains(ue.Hint, "--open") || !strings.Contains(ue.Hint, "intra project open") {
			t.Errorf("expected --open / intra project open hint, got %q", ue.Hint)
		}
	})

	t.Run("1b_exam_project_ring_locked", func(t *testing.T) {
		proj := &api.Project{
			ID: 1324, Name: "Exam Rank 06", Slug: "exam-rank-06", Exam: true,
			ProjectSessions: []api.ProjectSession{
				{ID: 9133, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		ue := diagnoseRegisterBlock(proj, me, questsClassicR1, nil, "", proj.Name, proj.Slug, intraURL, cause)
		if !strings.Contains(ue.Message, "it is in Rank 06, and you are currently in Rank 01") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})

	t.Run("1c_rank_06_completed_outer_circle_not_rank_07", func(t *testing.T) {
		questsRank06Done := []api.QuestUser{
			{ValidatedAt: &now, Quest: api.Quest{Slug: "common-core-rank-06"}},
		}
		proj := &api.Project{
			ID: 1338, Name: "libasm", Slug: "libasm",
			ProjectSessions: []api.ProjectSession{
				{ID: 14, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		ue := diagnoseRegisterBlock(proj, me, questsRank06Done, []float64{3960, 2468}, "", proj.Name, proj.Slug, intraURL, cause)
		if strings.Contains(ue.Message, "Rank 07") {
			t.Errorf("must not report Rank 07 after completing Rank 06, got %q", ue.Message)
		}
		if !strings.Contains(ue.Message, "not eligible to register") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})

	t.Run("2_campus_unavailable", func(t *testing.T) {
		proj := &api.Project{
			ID:   2,
			Name: "Paris Only",
			Slug: "paris-only",
			ProjectSessions: []api.ProjectSession{
				{ID: 10, CampusID: &campus99, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		ue := diagnoseRegisterBlock(proj, me, questsClassicR1, nil, "", proj.Name, proj.Slug, intraURL, cause)
		if !strings.Contains(ue.Message, "not available at your campus (Kocaeli)") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})

	t.Run("3_wrong_track_42next", func(t *testing.T) {
		proj := &api.Project{
			ID:   1331,
			Name: "minishell",
			Slug: "42cursus-minishell",
			ProjectSessions: []api.ProjectSession{
				{ID: 11, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		// Classic coordinates around Rank 03 (dist ~498 -> ring 3).
		ue := diagnoseRegisterBlock(proj, me, quests42NextR1, []float64{3407, 3284}, "", proj.Name, proj.Slug, intraURL, cause)
		if !strings.Contains(ue.Message, "not part of your current curriculum track (42next)") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})

	t.Run("3b_wrong_track_classic", func(t *testing.T) {
		proj := &api.Project{
			ID:   2689,
			Name: "Call Me Maybe",
			Slug: "call-me-maybe",
			ProjectSessions: []api.ProjectSession{
				{ID: 12, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		ue := diagnoseRegisterBlock(proj, me, questsClassicR1, []float64{0, 0}, "", proj.Name, proj.Slug, intraURL, cause)
		if !strings.Contains(ue.Message, "belongs to the 42next curriculum track") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})

	t.Run("4a_locked_rank_02_while_rank_01", func(t *testing.T) {
		proj := &api.Project{
			ID:   2686,
			Name: "Born2beroot",
			Slug: "42next-born2beroot",
			ProjectSessions: []api.ProjectSession{
				{ID: 13, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		ue := diagnoseRegisterBlock(proj, me, quests42NextR1, []float64{0, 0}, "", proj.Name, proj.Slug, intraURL, cause)
		if !strings.Contains(ue.Message, "it is in Rank 02, and you are currently in Rank 01") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})

	t.Run("4b_locked_outer_circle_while_rank_01", func(t *testing.T) {
		proj := &api.Project{
			ID:   1338,
			Name: "libasm",
			Slug: "libasm",
			ProjectSessions: []api.ProjectSession{
				{ID: 14, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		ue := diagnoseRegisterBlock(proj, me, questsClassicR1, []float64{3960, 2468}, "", proj.Name, proj.Slug, intraURL, cause)
		if !strings.Contains(ue.Message, "it is in Outer Circle, and you are currently in Rank 01") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})

	t.Run("5_missing_parent_prerequisite", func(t *testing.T) {
		proj := &api.Project{
			ID:     999,
			Name:   "Child Project",
			Slug:   "child-project",
			Parent: &api.ProjectRef{ID: 1327, Name: "get_next_line", Slug: "42next-get_next_line"},
			ProjectSessions: []api.ProjectSession{
				{ID: 15, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		ue := diagnoseRegisterBlock(proj, me, questsClassicR1, []float64{3001, 3165}, "", proj.Name, proj.Slug, intraURL, cause)
		if !strings.Contains(ue.Message, "need to complete get_next_line before registering for Child Project") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})

	t.Run("6_custom_intra_reason", func(t *testing.T) {
		proj := &api.Project{
			ID:   1327,
			Name: "get_next_line",
			Slug: "42next-get_next_line",
			ProjectSessions: []api.ProjectSession{
				{ID: 16, CampusID: &campus50, CursusID: &cursus21, IsSubscriptable: true},
			},
		}
		ue := diagnoseRegisterBlock(proj, me, quests42NextR1, []float64{0, 0}, "Not enough correction points", proj.Name, proj.Slug, intraURL, cause)
		if !strings.Contains(ue.Message, "Could not register for get_next_line") || ue.Detail != "Not enough correction points" {
			t.Errorf("unexpected result: msg=%q detail=%q", ue.Message, ue.Detail)
		}
	})

	t.Run("7_generic_fallback_no_api_wording", func(t *testing.T) {
		ue := diagnoseRegisterBlock(nil, me, quests42NextR1, nil, "You are not authorized to access this page", "Libft", "42next-libft", intraURL, cause)
		if !strings.Contains(ue.Message, "not eligible to register for Libft right now") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
		if strings.Contains(ue.Message, "API") || strings.Contains(ue.Hint, "API") || strings.Contains(ue.Detail, "API") {
			t.Errorf("unexpected technical API wording: msg=%q detail=%q hint=%q", ue.Message, ue.Detail, ue.Hint)
		}
	})
}

func TestRootCommandUnknownSubcommand(t *testing.T) {
	cmd := newRootCmd(&rootOptions{})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"unknowncmd"})

	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for unknown subcommand")
	}
	formatted := FormatError(err, false)
	if !strings.Contains(formatted, `Unknown command "unknowncmd" for "intra"`) {
		t.Errorf("unexpected formatted error for unknowncmd:\n%s", formatted)
	}
}
