package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/emreakdik/42-cli/internal/cache"
	"github.com/emreakdik/42-cli/internal/version"
)

const (
	defaultBaseURL     = "https://api.intra.42.fr"
	defaultRateRPS     = 1.5 // strictly below 42's 2 req/s limit
	defaultRateBurst   = 2
	maxRateRetries     = 2
	maxRetryAfterDelay = 10 * time.Second

	ttlProfile       = 2 * time.Minute
	ttlCoalitions    = 10 * time.Minute
	ttlLocationStats = 5 * time.Minute
	ttlEvaluations   = 1 * time.Minute
)

var missingScopeRe = regexp.MustCompile(`need the following scopes:\s*\[([^\]]+)\]`)

// TokenProvider supplies bearer access tokens and refreshes them on 401.
type TokenProvider interface {
	AccessToken(ctx context.Context) (string, error)
	ForceRefresh(ctx context.Context) (string, error)
}

// Client talks to the 42 Intra v2 API with rate limiting, retries, and caching.
type Client struct {
	baseURL       string
	httpClient    *http.Client
	limiter       *rate.Limiter
	cache         cache.Cache
	noCache       bool
	tokenProvider TokenProvider
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL overrides the 42 API base URL (useful for tests).
func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		if trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/"); trimmed != "" {
			c.baseURL = trimmed
		}
	}
}

// WithHTTPClient overrides the underlying *http.Client.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithRateLimit sets a custom requests-per-second limit and burst size.
func WithRateLimit(rps float64, burst int) Option {
	return func(c *Client) {
		if rps > 0 && burst > 0 {
			c.limiter = rate.NewLimiter(rate.Limit(rps), burst)
		}
	}
}

// WithCache attaches a response cache.
func WithCache(c cache.Cache) Option {
	return func(cl *Client) {
		cl.cache = c
	}
}

// WithNoCache disables cache reads when true.
func WithNoCache(noCache bool) Option {
	return func(c *Client) {
		c.noCache = noCache
	}
}

// WithTokenProvider sets the bearer token provider.
func WithTokenProvider(tp TokenProvider) Option {
	return func(c *Client) {
		c.tokenProvider = tp
	}
}

// NewClient constructs a 42 API v2 Client with safe rate-limiting defaults.
func NewClient(opts ...Option) *Client {
	c := &Client{
		baseURL:    defaultBaseURL,
		httpClient: &http.Client{Timeout: 15 * time.Second},
		limiter:    rate.NewLimiter(rate.Limit(defaultRateRPS), defaultRateBurst),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// GetMe fetches the authenticated student's profile via GET /v2/me.
func (c *Client) GetMe(ctx context.Context) (*User, error) {
	var user User
	if err := c.getJSON(ctx, "/v2/me", ttlProfile, &user); err != nil {
		return nil, fmt.Errorf("get /v2/me: %w", err)
	}
	return &user, nil
}

// GetUser fetches a 42 user by login or numeric ID via GET /v2/users/:id.
func (c *Client) GetUser(ctx context.Context, loginOrID string) (*User, error) {
	loginOrID = strings.TrimSpace(loginOrID)
	if loginOrID == "" {
		return nil, errors.New("login or user id is required")
	}
	var user User
	path := "/v2/users/" + url.PathEscape(loginOrID)
	if err := c.getJSON(ctx, path, ttlProfile, &user); err != nil {
		return nil, fmt.Errorf("get user %q: %w", loginOrID, err)
	}
	return &user, nil
}

// GetUserCoalitions fetches a user's coalitions via GET /v2/users/:id/coalitions.
func (c *Client) GetUserCoalitions(ctx context.Context, userID int) ([]Coalition, error) {
	if userID <= 0 {
		return nil, errors.New("user id must be positive")
	}
	var coalitions []Coalition
	path := fmt.Sprintf("/v2/users/%d/coalitions", userID)
	if err := c.getJSON(ctx, path, ttlCoalitions, &coalitions); err != nil {
		return nil, fmt.Errorf("get coalitions for user %d: %w", userID, err)
	}
	return coalitions, nil
}

// GetUserLocationStats fetches daily campus logtime durations via GET /v2/users/:id/locations_stats.
func (c *Client) GetUserLocationStats(ctx context.Context, userID int) (map[string]string, error) {
	if userID <= 0 {
		return nil, errors.New("user id must be positive")
	}
	var stats map[string]string
	path := fmt.Sprintf("/v2/users/%d/locations_stats", userID)
	if err := c.getJSON(ctx, path, ttlLocationStats, &stats); err != nil {
		return nil, fmt.Errorf("get location stats for user %d: %w", userID, err)
	}
	return stats, nil
}

// GetMyUpcomingEvaluations fetches upcoming peer evaluations via GET /v2/me/scale_teams.
func (c *Client) GetMyUpcomingEvaluations(ctx context.Context) ([]ScaleTeam, error) {
	var evals []ScaleTeam
	path := "/v2/me/scale_teams?filter[future]=true&sort=begin_at"
	if err := c.getJSON(ctx, path, ttlEvaluations, &evals); err != nil {
		return nil, fmt.Errorf("get upcoming evaluations: %w", err)
	}
	return evals, nil
}

func (c *Client) getJSON(ctx context.Context, path string, ttl time.Duration, dst any) error {
	cacheKey := "GET:" + c.baseURL + path
	if c.cache != nil && !c.noCache && ttl > 0 {
		if hit, err := c.cache.Get(cacheKey, dst); err == nil && hit {
			return nil
		}
	}

	raw, err := c.doWithAuthAndRateLimit(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("decode response for %s: %w", path, err)
	}

	if c.cache != nil && ttl > 0 {
		_ = c.cache.Set(cacheKey, dst, ttl)
	}
	return nil
}

func (c *Client) doWithAuthAndRateLimit(ctx context.Context, method, path string, body io.Reader) ([]byte, error) {
	if c.tokenProvider == nil {
		return nil, errors.New("token provider is not configured")
	}

	token, err := c.tokenProvider.AccessToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("obtain access token: %w", err)
	}

	refreshedOnce := false
	for attempt := 0; attempt <= maxRateRetries; attempt++ {
		if c.limiter != nil {
			if err := c.limiter.Wait(ctx); err != nil {
				return nil, fmt.Errorf("rate limiter wait: %w", err)
			}
		}

		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
		if err != nil {
			return nil, fmt.Errorf("build request %s %s: %w", method, path, err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("User-Agent", "42-cli/"+version.Version)
		req.Header.Set("Accept", "application/json")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("execute %s %s: %w", method, path, err)
		}

		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read response %s %s: %w", method, path, readErr)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return respBody, nil
		}

		if resp.StatusCode == http.StatusUnauthorized && !refreshedOnce {
			newTok, refreshErr := c.tokenProvider.ForceRefresh(ctx)
			if refreshErr == nil && newTok != "" {
				token = newTok
				refreshedOnce = true
				continue
			}
		}

		if resp.StatusCode == http.StatusTooManyRequests && attempt < maxRateRetries {
			delay := parseRetryAfter(resp.Header.Get("Retry-After"), attempt)
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, fmt.Errorf("aborted during 429 backoff: %w", ctx.Err())
			case <-timer.C:
			}
			continue
		}

		return nil, parseAPIError(resp.StatusCode, resp.Header.Get("WWW-Authenticate"), respBody)
	}

	return nil, errors.New("exhausted request retries")
}

func parseRetryAfter(header string, attempt int) time.Duration {
	if secs, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && secs > 0 {
		d := time.Duration(secs) * time.Second
		if d > maxRetryAfterDelay {
			return maxRetryAfterDelay
		}
		return d
	}
	d := time.Duration(attempt+1) * time.Second
	if d > maxRetryAfterDelay {
		return maxRetryAfterDelay
	}
	return d
}

func parseAPIError(status int, wwwAuth string, body []byte) *APIError {
	apiErr := &APIError{
		StatusCode:      status,
		WWWAuthenticate: wwwAuth,
	}

	var payload struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		if payload.Message != "" {
			apiErr.Message = payload.Message
		} else if payload.Error != "" {
			apiErr.Message = payload.Error
		}
	}
	if apiErr.Message == "" {
		apiErr.Message = strings.TrimSpace(string(body))
	}

	if m := missingScopeRe.FindStringSubmatch(wwwAuth); len(m) == 2 {
		parts := strings.Fields(strings.ReplaceAll(m[1], ",", " "))
		for _, p := range parts {
			p = strings.Trim(p, `"' `)
			if p != "" {
				apiErr.MissingScopes = append(apiErr.MissingScopes, p)
			}
		}
	}
	return apiErr
}
