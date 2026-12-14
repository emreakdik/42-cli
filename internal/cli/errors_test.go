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
			wantContain: []string{"did not accept the request parameters", "difficulty field is not sortable", "Hint:"},
		},
		{
			name:        "api 401",
			err:         &api.APIError{StatusCode: http.StatusUnauthorized, Message: "The access token expired"},
			wantContain: []string{"session has expired", "intra auth login"},
		},
		{
			name:        "api 403 missing scopes",
			err:         &api.APIError{StatusCode: http.StatusForbidden, MissingScopes: []string{"projects", "profile"}},
			wantContain: []string{"missing required permissions (projects, profile)", "intra auth login"},
		},
		{
			name:        "api 403 denied generic",
			err:         &api.APIError{StatusCode: http.StatusForbidden, Message: "You are not authorized to access this page"},
			wantContain: []string{"denied access", "prerequisites"},
			wantExclude: []string{"You are not authorized to access this page"},
		},
		{
			name:        "api 403 denied custom detail",
			err:         &api.APIError{StatusCode: http.StatusForbidden, Message: "Only campus admins may edit this"},
			wantContain: []string{"denied access", "Only campus admins may edit this"},
		},
		{
			name:        "api 404",
			err:         &api.APIError{StatusCode: http.StatusNotFound, Message: "Record not found"},
			wantContain: []string{"was not found on 42 Intra", "Double-check"},
		},
		{
			name:        "api 422",
			err:         &api.APIError{StatusCode: http.StatusUnprocessableEntity, Message: "User is already subscribed"},
			wantContain: []string{"rejected this request", "User is already subscribed", "already be registered"},
		},
		{
			name:        "api 429",
			err:         &api.APIError{StatusCode: http.StatusTooManyRequests, Message: "Retry later"},
			wantContain: []string{"rate limit reached", "Wait a few seconds"},
		},
		{
			name:        "api 502",
			err:         &api.APIError{StatusCode: http.StatusBadGateway, Message: "<html><body><h1>502 Bad Gateway</h1></body></html>"},
			wantContain: []string{"temporarily unavailable (HTTP 502)", "Wait a moment"},
			wantExclude: []string{"<html>"},
		},
		{
			name:        "api unexpected 418",
			err:         &api.APIError{StatusCode: http.StatusTeapot, Message: "short and stout"},
			wantContain: []string{"unexpected error (HTTP 418)", "short and stout", "--debug"},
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
		err := handleMutationError("register", "Libft", intraURL, false, &out, &api.APIError{StatusCode: http.StatusForbidden})
		if out.Len() != 0 {
			t.Errorf("expected empty stdout without --open, got %q", out.String())
		}
		var ue *UserError
		if !errors.As(err, &ue) {
			t.Fatalf("expected *UserError, got %T: %v", err, err)
		}
		if !strings.Contains(ue.Message, "does not allow API register for Libft") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
		if !strings.Contains(ue.Detail, intraURL) {
			t.Errorf("expected intraURL in detail: %q", ue.Detail)
		}
		if !strings.Contains(ue.Hint, "--open") {
			t.Errorf("expected --open in hint: %q", ue.Hint)
		}
	})

	t.Run("422 register", func(t *testing.T) {
		var out bytes.Buffer
		err := handleMutationError("register", "Libft", intraURL, false, &out, &api.APIError{
			StatusCode: http.StatusUnprocessableEntity,
			Message:    "Already subscribed to this project",
		})
		var ue *UserError
		if !errors.As(err, &ue) {
			t.Fatalf("expected *UserError, got %T: %v", err, err)
		}
		if !strings.Contains(ue.Message, "Could not register for Libft") {
			t.Errorf("unexpected message: %q", ue.Message)
		}
		if ue.Detail != "Already subscribed to this project" {
			t.Errorf("unexpected detail: %q", ue.Detail)
		}
		if !strings.Contains(ue.Hint, "Holy Graph ring") {
			t.Errorf("unexpected hint: %q", ue.Hint)
		}
	})

	t.Run("404", func(t *testing.T) {
		var out bytes.Buffer
		err := handleMutationError("retry", "UnknownProj", intraURL, false, &out, &api.APIError{StatusCode: http.StatusNotFound})
		var ue *UserError
		if !errors.As(err, &ue) {
			t.Fatalf("expected *UserError, got %T: %v", err, err)
		}
		if !strings.Contains(ue.Message, `Project "UnknownProj" was not found`) {
			t.Errorf("unexpected message: %q", ue.Message)
		}
	})
}
