package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/config"
)

const maxAPIMessageRunes = 160

var htmlTagRe = regexp.MustCompile(`<[^>]+>`)

// UserError represents a user-facing error with an optional detail line,
// actionable hint, and wrapped underlying cause for --debug inspection.
type UserError struct {
	Message string
	Detail  string
	Hint    string
	Cause   error
}

// Error returns a concise text representation of the error.
func (e *UserError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return e.Message + ": " + e.Detail
	}
	return e.Message
}

// Unwrap returns the underlying error cause, if any.
func (e *UserError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// FormatError renders an error into a concise, high-contrast, human-readable
// message with optional hints and --debug diagnostics.
func FormatError(err error, debug bool) string {
	if err == nil {
		return ""
	}

	msg, detail, hint := classifyError(err, debug)

	errIconStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"})
	msgStyle := lipgloss.NewStyle().Bold(true)
	mutedStyle := lipgloss.NewStyle().
		Foreground(lipgloss.AdaptiveColor{Light: "#5A6270", Dark: "#8B949E"})
	hintLabelStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.AdaptiveColor{Light: "#0969DA", Dark: "#58A6FF"})
	hintStyle := lipgloss.NewStyle()

	var lines []string
	lines = append(lines, errIconStyle.Render("✗")+" "+msgStyle.Render(msg))
	if detail != "" {
		lines = append(lines, "  "+mutedStyle.Render(detail))
	}
	if hint != "" {
		lines = append(lines, "  "+hintLabelStyle.Render("Hint:")+" "+hintStyle.Render(hint))
	}
	if debug {
		lines = append(lines, "  "+mutedStyle.Render("Debug: "+err.Error()))
	}

	return strings.Join(lines, "\n")
}

func classifyError(err error, debug bool) (msg, detail, hint string) {
	var ue *UserError
	if errors.As(err, &ue) {
		return ue.Message, ue.Detail, ue.Hint
	}

	var apiErr *api.APIError
	if errors.As(err, &apiErr) {
		return classifyAPIError(apiErr)
	}

	if isTimeoutError(err) {
		return "42 Intra took too long to respond (request timed out).",
			"",
			"42 Intra can be slow on large queries. Check your connection and try again."
	}

	if errors.Is(err, context.Canceled) {
		return "Operation canceled.", "", ""
	}

	if isNetworkError(err) {
		return "Could not reach 42 Intra (network error).",
			"",
			"Check your internet connection or campus proxy/VPN and try again."
	}

	if errors.Is(err, config.ErrNotFound) {
		return "You are not logged in to 42 Intra.",
			"",
			"Run 'intra auth login' to connect your 42 account."
	}

	raw := strings.TrimSpace(err.Error())
	if isCobraUsageError(raw) {
		return capitalizeSentence(raw),
			"",
			"Run 'intra --help' or add '--help' to the subcommand to see usage."
	}

	hint = ""
	if !debug {
		hint = "Re-run with --debug for technical details."
	}
	return capitalizeSentence(raw), "", hint
}

func classifyAPIError(apiErr *api.APIError) (msg, detail, hint string) {
	cleaned := cleanAPIMessage(apiErr.Message)

	switch {
	case apiErr.StatusCode == http.StatusUnauthorized:
		return "Your 42 Intra session has expired or is invalid.",
			"",
			"Run 'intra auth login' to sign in again."

	case apiErr.StatusCode == http.StatusForbidden:
		if len(apiErr.MissingScopes) > 0 {
			return fmt.Sprintf("Your 42 Intra token is missing required permissions (%s).", strings.Join(apiErr.MissingScopes, ", ")),
				"",
				"Run 'intra auth login' and authorize all requested scopes."
		}
		if strings.EqualFold(cleaned, "You are not authorized to access this page") {
			cleaned = ""
		}
		return "42 Intra denied access to this action.",
			cleaned,
			"This action may require prerequisites, a different Holy Graph ring, or must be done on the Intra web page."

	case apiErr.StatusCode == http.StatusNotFound:
		return "The requested item was not found on 42 Intra.",
			"",
			"Double-check the spelling, login, or project slug and try again."

	case apiErr.StatusCode == http.StatusUnprocessableEntity:
		return "42 Intra rejected this request.",
			cleaned,
			"You may already be registered, missing prerequisites, or outside your current ring."

	case apiErr.StatusCode == http.StatusTooManyRequests:
		return "42 Intra API rate limit reached.",
			"",
			"Wait a few seconds and try again."

	case apiErr.StatusCode == http.StatusBadRequest:
		return "42 Intra did not accept the request parameters.",
			cleaned,
			"Check the command arguments or run with --help."

	case apiErr.StatusCode >= 500:
		return fmt.Sprintf("42 Intra servers are temporarily unavailable (HTTP %d).", apiErr.StatusCode),
			"",
			"Wait a moment and try again."

	default:
		return fmt.Sprintf("42 Intra returned an unexpected error (HTTP %d).", apiErr.StatusCode),
			cleaned,
			"Re-run with --debug to inspect the full API response."
	}
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func isNetworkError(err error) bool {
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return true
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}

	lower := strings.ToLower(err.Error())
	for _, needle := range []string{
		"no such host",
		"connection refused",
		"network is unreachable",
		"tls handshake",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func isCobraUsageError(msg string) bool {
	lower := strings.ToLower(msg)
	for _, prefix := range []string{
		"unknown command ",
		"unknown flag:",
		"unknown shorthand flag:",
		"accepts ",
		"requires at least ",
		"requires at most ",
		"invalid argument ",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func cleanAPIMessage(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}

	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "<!doctype") ||
		strings.Contains(lower, "<html") ||
		strings.Contains(lower, "<head") ||
		strings.Contains(lower, "<body") {
		return ""
	}

	stripped := htmlTagRe.ReplaceAllString(trimmed, " ")
	collapsed := strings.Join(strings.Fields(stripped), " ")
	collapsed = strings.Trim(collapsed, `"' `)
	if collapsed == "" {
		return ""
	}

	if utf8.RuneCountInString(collapsed) > maxAPIMessageRunes {
		runes := []rune(collapsed)
		return string(runes[:maxAPIMessageRunes-1]) + "…"
	}
	return collapsed
}

func capitalizeSentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "An unexpected error occurred."
	}
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}
