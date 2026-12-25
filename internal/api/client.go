package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emreakdik/42-cli/internal/cache"
	"github.com/emreakdik/42-cli/internal/version"
)

const (
	defaultBaseURL        = "https://api.intra.42.fr"
	defaultRateLimit      = 2 // 42 allows 2 requests per sliding second
	defaultRateWindow     = 1050 * time.Millisecond
	defaultMaxRetries     = 2 // 3 total attempts (initial + 2 retries)
	defaultAttemptTimeout = 10 * time.Second
	defaultBaseBackoff    = 500 * time.Millisecond
	maxRetryAfterDelay    = 10 * time.Second
	maxResponseBytes      = 32 << 20 // 32 MB safety cap for large paginated lists

	ttlProfile         = 2 * time.Minute
	ttlIdentity        = 24 * time.Hour
	ttlCoalitions      = 10 * time.Minute
	ttlLocationStats   = 5 * time.Minute
	ttlEvaluations     = 1 * time.Minute
	ttlProject         = 10 * time.Minute
	ttlTeams           = 1 * time.Minute
	ttlSlots           = 1 * time.Minute
	ttlEvents          = 2 * time.Minute
	ttlCursusProjects  = 15 * time.Minute
	ttlGraphData       = 60 * time.Minute
	ttlCatalog         = 24 * time.Hour
	maxStaleCatalog    = 30 * 24 * time.Hour
	ttlActiveLocations = 30 * time.Second
	ttlCampusLayout    = 24 * time.Hour
	ttlPartialLayout   = 10 * time.Minute
	ttlProjectPeers    = 1 * time.Minute
)

var (
	missingScopeRe = regexp.MustCompile(`need the following scopes:\s*\[([^\]]+)\]`)
	sharedCacheRe  = []*regexp.Regexp{
		regexp.MustCompile(`^/v2/campus/\d+/locations$`),
		regexp.MustCompile(`^/v2/projects/\d+/projects_users$`),
		regexp.MustCompile(`^/v2/campus/\d+/events$`),
		regexp.MustCompile(`^/v2/projects/[^/]+$`),
		regexp.MustCompile(`^/v2/cursus/\d+/projects$`),
		regexp.MustCompile(`^/v2/project_data$`),
	}
)

// TokenProvider supplies bearer access tokens and refreshes them on 401.
type TokenProvider interface {
	AccessToken(ctx context.Context) (string, error)
	ForceRefresh(ctx context.Context) (string, error)
}

// RequestPhase describes the lifecycle stage of an outbound 42 API request.
type RequestPhase int

const (
	RequestStart RequestPhase = iota
	RequestRetry
	RequestDone
)

// RequestEvent carries progress metadata for RequestObserver callbacks.
type RequestEvent struct {
	Phase       RequestPhase
	Method      string
	Path        string
	Attempt     int // 1-based attempt number
	MaxAttempts int
}

// RequestObserver receives lifecycle events for live network requests (not cache hits).
type RequestObserver func(RequestEvent)

// Client talks to the 42 Intra v2 API with rate limiting, retries, and caching.
type Client struct {
	baseURL        string
	cacheProxyURL  string
	httpClient     *http.Client
	limiter        *windowLimiter
	cache          cache.Cache
	noCache        bool
	tokenProvider  TokenProvider
	maxRetries     int
	identityScope  string
	edge           edgeState
	attemptTimeout time.Duration
	baseBackoff    time.Duration
	observer       RequestObserver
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

// WithRateLimit allows burst requests at once and rps requests per second on average.
func WithRateLimit(rps float64, burst int) Option {
	return func(c *Client) {
		if rps > 0 && burst > 0 {
			c.limiter = newWindowLimiter(burst, time.Duration(float64(burst)/rps*float64(time.Second)))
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

// WithIdentityScope separates the cached identity of different sign-ins sharing one cache,
// for example by config file path.
func WithIdentityScope(scope string) Option {
	return func(c *Client) {
		c.identityScope = scope
	}
}

// WithMaxRetries overrides the maximum number of retry attempts after the initial request.
func WithMaxRetries(n int) Option {
	return func(c *Client) {
		if n >= 0 {
			c.maxRetries = n
		}
	}
}

// WithAttemptTimeout overrides the per-attempt timeout for idempotent GET requests.
func WithAttemptTimeout(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.attemptTimeout = d
		}
	}
}

// WithBaseBackoff overrides the base exponential backoff delay between retries (useful for tests).
func WithBaseBackoff(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.baseBackoff = d
		}
	}
}

// WithRequestObserver attaches a callback notified on live API request start, retry, and completion.
func WithRequestObserver(obs RequestObserver) Option {
	return func(c *Client) {
		c.observer = obs
	}
}

// WithCacheProxyURL configures the optional Cloudflare Worker base URL used to edge-cache
// shared, non-personal GET endpoints (falling back automatically to direct API calls on error).
func WithCacheProxyURL(proxyBase string) Option {
	return func(c *Client) {
		c.cacheProxyURL = strings.TrimRight(strings.TrimSpace(proxyBase), "/")
	}
}

// NewClient constructs a 42 API v2 Client with safe rate-limiting, transport timeouts, and retry defaults.
func NewClient(opts ...Option) *Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	c := &Client{
		baseURL:        defaultBaseURL,
		httpClient:     &http.Client{Transport: transport, Timeout: 45 * time.Second},
		limiter:        newWindowLimiter(defaultRateLimit, defaultRateWindow),
		maxRetries:     defaultMaxRetries,
		attemptTimeout: defaultAttemptTimeout,
		baseBackoff:    defaultBaseBackoff,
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
	if c.cache != nil && user.ID > 0 {
		_ = c.cache.Set(c.identityCacheKey(), User{
			ID: user.ID, Login: user.Login, Campus: user.Campus, CursusUsers: user.CursusUsers,
		}, ttlIdentity)
	}
	return &user, nil
}

// GetIdentity returns the signed-in student's ID, login, campus and cursus, which rarely change
// and are therefore reused for a day. Every other field may be empty; use GetMe for those.
func (c *Client) GetIdentity(ctx context.Context) (*User, error) {
	if c.cache != nil && !c.noCache {
		var user User
		if hit, err := c.cache.Get(c.identityCacheKey(), &user); err == nil && hit && user.ID > 0 && len(user.Campus) > 0 {
			return &user, nil
		}
	}
	return c.GetMe(ctx)
}

// ForgetUser drops cached data that belongs to whoever is signed in. Call it on login and logout.
func (c *Client) ForgetUser() {
	if c.cache == nil {
		return
	}
	_ = c.cache.Delete(c.identityCacheKey())
	c.InvalidateCache(
		"/v2/me",
		"/v2/me/scale_teams?filter[future]=true&sort=begin_at",
		"/v2/me/slots?filter[future]=true&sort=begin_at&page[size]=100",
	)
	for limit := 1; limit <= maxPastEvaluations; limit++ {
		c.InvalidateCache(pastEvaluationsPath(limit))
	}
}

const maxPastEvaluations = 100

func pastEvaluationsPath(limit int) string {
	return fmt.Sprintf("/v2/me/scale_teams?filter[future]=false&sort=-begin_at&page[size]=%d", limit)
}

func (c *Client) identityCacheKey() string {
	return "IDENTITY:" + c.baseURL + ":" + c.identityScope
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

// SearchUsers searches 42 students by login prefix, optionally scoped to campusID.
func (c *Client) SearchUsers(ctx context.Context, query string, campusID int) ([]User, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, errors.New("search query is required")
	}
	rangeVal := url.QueryEscape(q + "," + q + "z")
	queryStr := fmt.Sprintf("range[login]=%s&sort=login&page[size]=20", rangeVal)
	path := "/v2/users?" + queryStr
	if campusID > 0 {
		path = fmt.Sprintf("/v2/campus/%d/users?%s", campusID, queryStr)
	}
	var users []User
	if err := c.getJSON(ctx, path, ttlProfile, &users); err != nil {
		return nil, fmt.Errorf("search users %q: %w", q, err)
	}
	return users, nil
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

// CachedUserCoalitions returns the locally cached coalitions without any request, even when expired.
func (c *Client) CachedUserCoalitions(userID int) []Coalition {
	var coalitions []Coalition
	if c.cache != nil {
		key := fmt.Sprintf("GET:%s/v2/users/%d/coalitions", c.baseURL, userID)
		_, _, _ = c.cache.GetStale(key, &coalitions, maxStaleCatalog)
	}
	return coalitions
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

// GetMyPastEvaluations fetches past peer evaluations via GET /v2/me/scale_teams.
func (c *Client) GetMyPastEvaluations(ctx context.Context, limit int) ([]ScaleTeam, error) {
	if limit <= 0 {
		limit = 30
	}
	limit = min(limit, maxPastEvaluations)
	var evals []ScaleTeam
	path := pastEvaluationsPath(limit)
	if err := c.getJSON(ctx, path, ttlEvaluations, &evals); err != nil {
		return nil, fmt.Errorf("get past evaluations: %w", err)
	}
	return evals, nil
}

// GetMySlots fetches upcoming evaluation availability slots via GET /v2/me/slots.
func (c *Client) GetMySlots(ctx context.Context) ([]Slot, error) {
	var slots []Slot
	path := "/v2/me/slots?filter[future]=true&sort=begin_at&page[size]=100"
	if err := c.getJSON(ctx, path, ttlSlots, &slots); err != nil {
		return nil, fmt.Errorf("get my slots: %w", err)
	}
	return slots, nil
}

// GetProjectSlots fetches upcoming available evaluation slots for a project via GET /v2/projects/:id/slots.
func (c *Client) GetProjectSlots(ctx context.Context, projectID int) ([]Slot, error) {
	if projectID <= 0 {
		return nil, errors.New("project id must be positive")
	}
	var slots []Slot
	path := fmt.Sprintf("/v2/projects/%d/slots?filter[future]=true&page[size]=100", projectID)
	if err := c.getJSON(ctx, path, ttlSlots, &slots); err != nil {
		return nil, fmt.Errorf("get slots for project %d: %w", projectID, err)
	}
	return slots, nil
}

// CreateSlots creates evaluation availability slots via POST /v2/slots.
func (c *Client) CreateSlots(ctx context.Context, userID int, beginAt, endAt time.Time) ([]Slot, error) {
	if userID <= 0 {
		return nil, errors.New("user id must be positive")
	}
	if !endAt.After(beginAt) {
		return nil, errors.New("end time must be after begin time")
	}
	body := map[string]any{
		"slot": map[string]any{
			"user_id":  userID,
			"begin_at": beginAt.UTC().Format(time.RFC3339),
			"end_at":   endAt.UTC().Format(time.RFC3339),
		},
	}
	var raw json.RawMessage
	if err := c.postJSON(ctx, "/v2/slots", body, &raw); err != nil {
		return nil, fmt.Errorf("create slots: %w", err)
	}

	trimmed := bytes.TrimSpace(raw)
	var created []Slot
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &created); err != nil {
			return nil, fmt.Errorf("decode created slots array: %w", err)
		}
	} else if len(trimmed) > 0 {
		var single Slot
		if err := json.Unmarshal(trimmed, &single); err != nil {
			return nil, fmt.Errorf("decode created slot: %w", err)
		}
		created = []Slot{single}
	}

	c.InvalidateCache("/v2/me/slots?filter[future]=true&sort=begin_at&page[size]=100")
	return created, nil
}

// DeleteSlot deletes an evaluation availability slot via DELETE /v2/slots/:id.
func (c *Client) DeleteSlot(ctx context.Context, slotID int) error {
	if slotID <= 0 {
		return errors.New("slot id must be positive")
	}
	path := fmt.Sprintf("/v2/slots/%d", slotID)
	if err := c.deleteReq(ctx, path); err != nil {
		return fmt.Errorf("delete slot %d: %w", slotID, err)
	}
	c.InvalidateCache("/v2/me/slots?filter[future]=true&sort=begin_at&page[size]=100")
	return nil
}

// GetCampusActiveLocations fetches all currently active workstation sessions for a campus
// via GET /v2/campus/:id/locations?filter[active]=true.
func (c *Client) GetCampusActiveLocations(ctx context.Context, campusID int) ([]Location, error) {
	if campusID <= 0 {
		return nil, errors.New("campus id must be positive")
	}

	cacheKey := c.campusActiveLocationsCacheKey(campusID)
	var all []Location
	if c.fromCache(ctx, cacheKey, ttlActiveLocations, &all) {
		return all, nil
	}

	const pageSize = 100
	const maxPages = 10
	for page := 1; page <= maxPages; page++ {
		path := fmt.Sprintf("/v2/campus/%d/locations?filter[active]=true&sort=host&page[size]=%d&page[number]=%d", campusID, pageSize, page)
		var batch []Location
		if err := c.getJSON(ctx, path, 0, &batch); err != nil {
			return nil, fmt.Errorf("get active locations for campus %d (page %d): %w", campusID, page, err)
		}
		all = append(all, batch...)
		if len(batch) < pageSize {
			break
		}
	}

	if c.cache != nil {
		_ = c.cache.Set(cacheKey, all, ttlActiveLocations)
	}
	return all, nil
}

// InvalidateCampusLocationsCache deletes the cached active locations list for campusID.
func (c *Client) InvalidateCampusLocationsCache(campusID int) {
	if c.cache == nil || campusID <= 0 {
		return
	}
	_ = c.cache.Delete(c.campusActiveLocationsCacheKey(campusID))
}

func (c *Client) campusActiveLocationsCacheKey(campusID int) string {
	return fmt.Sprintf("CAMPUS_ACTIVE_LOCS:%s/v2/campus/%d/locations", c.baseURL, campusID)
}

func (c *Client) campusKnownHostsCacheKey(campusID int) string {
	return fmt.Sprintf("CAMPUS_KNOWN_HOSTS:%s/v2/campus/%d/locations", c.baseURL, campusID)
}

// knownHostWindows are the look-back periods (in days) tried to find enough recent sessions.
// Without a date range 42 sorts the campus's entire session history, which often times out.
var knownHostWindows = []int{7, 30, 180}

// GetCampusKnownHosts fetches recently seen workstation hostnames for a campus
// (via recent /v2/campus/:id/locations sorted by -begin_at) and caches them for 24h
// so empty edge rows and temporarily empty clusters stay visible in cluster grids.
// If 42 fails midway it returns the hosts gathered so far, or an expired cached list.
func (c *Client) GetCampusKnownHosts(ctx context.Context, campusID int) ([]string, error) {
	if campusID <= 0 {
		return nil, errors.New("campus id must be positive")
	}

	cacheKey := c.campusKnownHostsCacheKey(campusID)
	var hosts []string
	if c.cache != nil && !c.noCache {
		if hit, err := c.cache.Get(cacheKey, &hosts); err == nil && hit {
			return hosts, nil
		}
	}

	const pageSize = 100
	var sessions []Location
	var err error
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for _, days := range knownHostWindows {
		from := today.AddDate(0, 0, -days).Format(time.RFC3339)
		to := today.AddDate(0, 0, 2).Format(time.RFC3339)
		sessions, err = fetchPages[Location](ctx, c, pageOptions{size: pageSize, max: 3, workers: 2}, func(page int) string {
			return fmt.Sprintf("/v2/campus/%d/locations?sort=-begin_at&range[begin_at]=%s,%s&page[size]=%d&page[number]=%d",
				campusID, from, to, pageSize, page)
		})
		if err != nil || len(sessions) >= pageSize {
			break
		}
	}

	hosts = uniqueHosts(sessions)
	if err != nil {
		if cached, _ := c.CachedCampusKnownHosts(campusID); len(cached) > len(hosts) {
			return cached, nil
		}
		if len(hosts) > 0 {
			if c.cache != nil {
				_ = c.cache.Set(cacheKey, hosts, ttlPartialLayout) // good enough until a retry
			}
			return hosts, nil
		}
		return nil, fmt.Errorf("get recent locations for campus %d: %w", campusID, err)
	}
	if c.cache != nil {
		_ = c.cache.Set(cacheKey, hosts, ttlCampusLayout)
	}
	return hosts, nil
}

// CachedCampusKnownHosts returns the locally cached hostnames without any request, even when
// expired. fresh reports whether they are recent enough to skip GetCampusKnownHosts.
func (c *Client) CachedCampusKnownHosts(campusID int) (hosts []string, fresh bool) {
	if c.cache == nil {
		return nil, false
	}
	cacheKey := c.campusKnownHostsCacheKey(campusID)
	if hit, err := c.cache.Get(cacheKey, &hosts); err == nil && hit {
		return hosts, !c.noCache
	}
	_, _, _ = c.cache.GetStale(cacheKey, &hosts, maxStaleCatalog)
	return hosts, false
}

// uniqueHosts returns the sorted short hostnames in sessions, ignoring case and domain suffixes.
func uniqueHosts(sessions []Location) []string {
	seen := make(map[string]struct{})
	var hosts []string
	for _, loc := range sessions {
		host := strings.TrimSpace(loc.Host)
		if dot := strings.IndexByte(host, '.'); dot > 0 {
			host = host[:dot]
		}
		if host == "" {
			continue
		}
		lower := strings.ToLower(host)
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)
	return hosts
}

// GetCampusEvents fetches events for a campus via GET /v2/campus/:id/events.
func (c *Client) GetCampusEvents(ctx context.Context, campusID int, futureOnly bool) ([]Event, error) {
	if campusID <= 0 {
		return nil, errors.New("campus id must be positive")
	}
	path := fmt.Sprintf("/v2/campus/%d/events?sort=-begin_at&page[size]=50", campusID)
	if futureOnly {
		path = fmt.Sprintf("/v2/campus/%d/events?filter[future]=true&sort=begin_at&page[size]=50", campusID)
	}
	var events []Event
	if err := c.getJSON(ctx, path, ttlEvents, &events); err != nil {
		return nil, fmt.Errorf("get events for campus %d: %w", campusID, err)
	}
	return events, nil
}

// GetUserEventsUsers fetches events a student is registered for via GET /v2/users/:id/events_users.
func (c *Client) GetUserEventsUsers(ctx context.Context, userID int) ([]EventUser, error) {
	if userID <= 0 {
		return nil, errors.New("user id must be positive")
	}
	var list []EventUser
	path := fmt.Sprintf("/v2/users/%d/events_users?page[size]=100", userID)
	if err := c.getJSON(ctx, path, ttlEvents, &list); err != nil {
		return nil, fmt.Errorf("get events_users for user %d: %w", userID, err)
	}
	return list, nil
}

// RegisterEvent registers a user for a campus event via POST /v2/events_users.
func (c *Client) RegisterEvent(ctx context.Context, eventID, userID, campusID int) (*EventUser, error) {
	if eventID <= 0 || userID <= 0 {
		return nil, errors.New("event id and user id must be positive")
	}
	body := map[string]any{
		"events_user": map[string]int{
			"event_id": eventID,
			"user_id":  userID,
		},
	}
	var eu EventUser
	if err := c.postJSON(ctx, "/v2/events_users", body, &eu); err != nil {
		return nil, fmt.Errorf("register event %d: %w", eventID, err)
	}
	c.invalidateUserEventCaches(userID, campusID)
	return &eu, nil
}

// UnregisterEvent cancels a user's event registration via DELETE /v2/events_users/:id.
func (c *Client) UnregisterEvent(ctx context.Context, eventUserID, userID, campusID int) error {
	if eventUserID <= 0 {
		return errors.New("events_user id must be positive")
	}
	path := fmt.Sprintf("/v2/events_users/%d", eventUserID)
	if err := c.deleteReq(ctx, path); err != nil {
		return fmt.Errorf("unregister events_user %d: %w", eventUserID, err)
	}
	c.invalidateUserEventCaches(userID, campusID)
	return nil
}

func (c *Client) invalidateUserEventCaches(userID, campusID int) {
	if userID > 0 {
		c.InvalidateCache(fmt.Sprintf("/v2/users/%d/events_users?page[size]=100", userID))
	}
	if campusID > 0 {
		c.InvalidateCache(
			fmt.Sprintf("/v2/campus/%d/events?filter[future]=true&sort=begin_at&page[size]=50", campusID),
			fmt.Sprintf("/v2/campus/%d/events?sort=-begin_at&page[size]=50", campusID),
		)
	}
}

// GetProject fetches full details for a project by numeric ID or slug.
func (c *Client) GetProject(ctx context.Context, idOrSlug string) (*Project, error) {
	idOrSlug = strings.TrimSpace(idOrSlug)
	if idOrSlug == "" {
		return nil, errors.New("project id or slug is required")
	}
	var project Project
	path := "/v2/projects/" + url.PathEscape(idOrSlug)
	if err := c.getJSON(ctx, path, ttlCatalog, &project); err != nil {
		return nil, fmt.Errorf("get project %q: %w", idOrSlug, err)
	}
	return &project, nil
}

// GetProjectAttachments fetches attachments (PDF subjects, links) for a project.
func (c *Client) GetProjectAttachments(ctx context.Context, projectID int) ([]Attachment, error) {
	if projectID <= 0 {
		return nil, errors.New("project id must be positive")
	}
	var atts []Attachment
	path := fmt.Sprintf("/v2/projects/%d/attachments", projectID)
	// 42 forbids this endpoint to most students; remember that instead of asking every time.
	forbiddenKey := "FORBIDDEN:" + c.baseURL + path
	if c.cache != nil && !c.noCache {
		var forbidden bool
		if hit, err := c.cache.Get(forbiddenKey, &forbidden); err == nil && hit && forbidden {
			return nil, fmt.Errorf("get attachments for project %d: %w", projectID, &APIError{StatusCode: http.StatusForbidden})
		}
	}
	if err := c.getJSON(ctx, path, ttlProject, &atts); err != nil {
		var apiErr *APIError
		if c.cache != nil && errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
			_ = c.cache.Set(forbiddenKey, true, ttlProject)
		}
		return nil, fmt.Errorf("get attachments for project %d: %w", projectID, err)
	}
	return atts, nil
}

// GetProjectUsersByCampus fetches students registered for projectID in campusID with the given statuses
// (e.g. "searching_a_group,creating_group") via GET /v2/projects/:id/projects_users.
func (c *Client) GetProjectUsersByCampus(ctx context.Context, projectID, campusID int, statuses []string) ([]ProjectUserEntry, error) {
	if projectID <= 0 {
		return nil, errors.New("project id must be positive")
	}
	if campusID <= 0 {
		return nil, errors.New("campus id must be positive")
	}

	var statusParam string
	if len(statuses) > 0 {
		cleaned := make([]string, 0, len(statuses))
		for _, s := range statuses {
			if t := strings.TrimSpace(s); t != "" {
				cleaned = append(cleaned, t)
			}
		}
		statusParam = strings.Join(cleaned, ",")
	}

	cacheKey := fmt.Sprintf("PROJECT_PEERS:%s/v2/projects/%d/projects_users?campus=%d&status=%s", c.baseURL, projectID, campusID, statusParam)
	var all []ProjectUserEntry
	if c.cache != nil && !c.noCache {
		if hit, err := c.cache.Get(cacheKey, &all); err == nil && hit {
			return all, nil
		}
	}

	const pageSize = 100
	const maxPages = 5
	for page := 1; page <= maxPages; page++ {
		q := fmt.Sprintf("filter[campus]=%d&filter[marked]=false&page[size]=%d&page[number]=%d", campusID, pageSize, page)
		if statusParam != "" {
			q += "&filter[status]=" + url.QueryEscape(statusParam)
		}
		path := fmt.Sprintf("/v2/projects/%d/projects_users?%s", projectID, q)
		var batch []ProjectUserEntry
		if err := c.getJSON(ctx, path, 0, &batch); err != nil {
			return nil, fmt.Errorf("get project %d peers for campus %d (page %d): %w", projectID, campusID, page, err)
		}
		all = append(all, batch...)
		if len(batch) < pageSize {
			break
		}
	}

	if c.cache != nil {
		_ = c.cache.Set(cacheKey, all, ttlProjectPeers)
	}
	return all, nil
}

// GetUserProjectsUsers fetches all pages of project registrations for a user and caches the combined slice.
func (c *Client) GetUserProjectsUsers(ctx context.Context, userID int) ([]ProjectUser, error) {
	if userID <= 0 {
		return nil, errors.New("user id must be positive")
	}

	cacheKey := c.userProjectsAllCacheKey(userID)
	var all []ProjectUser
	if c.fromCache(ctx, cacheKey, ttlProfile, &all) {
		return all, nil
	}

	const pageSize = 100
	const maxPages = 5
	for page := 1; page <= maxPages; page++ {
		path := fmt.Sprintf("/v2/users/%d/projects_users?page[size]=%d&page[number]=%d", userID, pageSize, page)
		var batch []ProjectUser
		if err := c.getJSON(ctx, path, 0, &batch); err != nil {
			return nil, fmt.Errorf("get projects_users for user %d (page %d): %w", userID, page, err)
		}
		all = append(all, batch...)
		if len(batch) < pageSize {
			break
		}
	}

	if c.cache != nil {
		_ = c.cache.Set(cacheKey, all, ttlProfile)
	}
	return all, nil
}

func (c *Client) userProjectsAllCacheKey(userID int) string {
	return fmt.Sprintf("USER_PROJECTS_ALL:%s/v2/users/%d/projects_users", c.baseURL, userID)
}

// GetUserProjectTeams fetches the user's teams (and repo_url) for a specific project.
func (c *Client) GetUserProjectTeams(ctx context.Context, userID, projectID int) ([]Team, error) {
	if userID <= 0 || projectID <= 0 {
		return nil, errors.New("user id and project id must be positive")
	}
	var teams []Team
	path := fmt.Sprintf("/v2/users/%d/projects/%d/teams", userID, projectID)
	if err := c.getJSON(ctx, path, ttlTeams, &teams); err != nil {
		return nil, fmt.Errorf("get teams for user %d project %d: %w", userID, projectID, err)
	}
	return teams, nil
}

// GetRegisterableProjects fetches projects for which the user is eligible to register.
func (c *Client) GetRegisterableProjects(ctx context.Context, userID int) ([]Project, error) {
	if userID <= 0 {
		return nil, errors.New("user id must be positive")
	}
	var projects []Project
	path := fmt.Sprintf("/v2/users/%d/projects_users/registration", userID)
	if err := c.getJSON(ctx, path, ttlProfile, &projects); err != nil {
		return nil, fmt.Errorf("get registerable projects for user %d: %w", userID, err)
	}
	return projects, nil
}

// GetCursusProjects fetches all pages of projects in a cursus and caches the combined slice.
func (c *Client) GetCursusProjects(ctx context.Context, cursusID int) ([]Project, error) {
	if cursusID <= 0 {
		return nil, errors.New("cursus id must be positive")
	}

	cacheKey := fmt.Sprintf("CURSUS_ALL:%s/v2/cursus/%d/projects", c.baseURL, cursusID)
	var all []Project
	if c.fromCache(ctx, cacheKey, ttlCatalog, &all) {
		return all, nil
	}

	// Projects are heavy (~50 KB each): 100 per page takes 42 longer than the attempt timeout.
	// Finished pages are cached individually so a failed run resumes where it stopped.
	const pageSize = 30
	all, err := fetchPages[Project](ctx, c, pageOptions{
		size: pageSize, max: 40, workers: 4, ttl: ttlGraphData, timeout: 20 * time.Second, heavy: true,
	}, func(page int) string {
		return fmt.Sprintf("/v2/cursus/%d/projects?page[size]=%d&page[number]=%d", cursusID, pageSize, page)
	})
	if err != nil {
		var stale []Project
		if c.cache != nil && !c.noCache && ctx.Err() == nil {
			if _, hit, sErr := c.cache.GetStale(cacheKey, &stale, maxStaleCatalog); sErr == nil && hit {
				return stale, nil
			}
		}
		return nil, fmt.Errorf("get projects for cursus %d: %w", cursusID, err)
	}

	if c.cache != nil {
		_ = c.cache.Set(cacheKey, all, ttlCatalog)
	}
	return all, nil
}

// GetUserQuestsUsers fetches quest completion status (Common Core ranks) for a user.
func (c *Client) GetUserQuestsUsers(ctx context.Context, userID int) ([]QuestUser, error) {
	if userID <= 0 {
		return nil, errors.New("user id must be positive")
	}
	var quests []QuestUser
	path := fmt.Sprintf("/v2/users/%d/quests_users?page[size]=100", userID)
	if err := c.getJSON(ctx, path, ttlLocationStats, &quests); err != nil {
		return nil, fmt.Errorf("get quests_users for user %d: %w", userID, err)
	}
	return quests, nil
}

// GetProjectDataBySessions fetches Holy Graph coordinates for the given global project_session IDs.
func (c *Client) GetProjectDataBySessions(ctx context.Context, sessionIDs []int) ([]ProjectData, error) {
	seen := make(map[int]struct{}, len(sessionIDs))
	var unique []int
	for _, id := range sessionIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			unique = append(unique, id)
		}
	}
	if len(unique) == 0 {
		return nil, nil
	}
	sort.Ints(unique)

	const batchSize = 100
	var paths []string
	for start := 0; start < len(unique); start += batchSize {
		end := min(start+batchSize, len(unique))
		parts := make([]string, 0, end-start)
		for _, id := range unique[start:end] {
			parts = append(parts, strconv.Itoa(id))
		}
		paths = append(paths, "/v2/project_data?filter[project_session_id]="+strings.Join(parts, ",")+"&page[size]=100")
	}

	results := make([][]ProjectData, len(paths))
	errs := make([]error, len(paths))
	var wg sync.WaitGroup
	for i, path := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = c.getJSON(ctx, path, ttlCatalog, &results[i])
		}()
	}
	wg.Wait()

	var out []ProjectData
	for i := range paths {
		if errs[i] != nil {
			return nil, fmt.Errorf("get project_data batch: %w", errs[i])
		}
		out = append(out, results[i]...)
	}
	return out, nil
}

// RegisterProject registers a user for a project via POST /v2/projects/:id/register.
func (c *Client) RegisterProject(ctx context.Context, projectID, userID int) (*ProjectUser, error) {
	if projectID <= 0 || userID <= 0 {
		return nil, errors.New("project id and user id must be positive")
	}
	body := map[string]any{
		"projects_user": map[string]int{
			"project_id": projectID,
			"user_id":    userID,
		},
	}
	var pu ProjectUser
	path := fmt.Sprintf("/v2/projects/%d/register", projectID)
	if err := c.postJSON(ctx, path, body, &pu); err != nil {
		return nil, fmt.Errorf("register project %d: %w", projectID, err)
	}
	c.invalidateUserProjectCaches(userID)
	return &pu, nil
}

// UnregisterProject removes a user's registration via DELETE /v2/projects_users/:id.
func (c *Client) UnregisterProject(ctx context.Context, projectUserID, userID int) error {
	if projectUserID <= 0 {
		return errors.New("projects_user id must be positive")
	}
	path := fmt.Sprintf("/v2/projects_users/%d", projectUserID)
	if err := c.deleteReq(ctx, path); err != nil {
		return fmt.Errorf("unregister projects_user %d: %w", projectUserID, err)
	}
	if userID > 0 {
		c.invalidateUserProjectCaches(userID)
	}
	return nil
}

// RetryProject retries a project via PATCH /v2/projects/:id/retry.
func (c *Client) RetryProject(ctx context.Context, projectID, userID int) error {
	if projectID <= 0 {
		return errors.New("project id must be positive")
	}
	path := fmt.Sprintf("/v2/projects/%d/retry", projectID)
	if err := c.patchJSON(ctx, path, nil, nil); err != nil {
		return fmt.Errorf("retry project %d: %w", projectID, err)
	}
	if userID > 0 {
		c.invalidateUserProjectCaches(userID)
	}
	return nil
}

// InvalidateCache deletes cached GET responses for the given API paths.
func (c *Client) InvalidateCache(paths ...string) {
	if c.cache == nil {
		return
	}
	for _, p := range paths {
		_ = c.cache.Delete("GET:" + c.baseURL + p)
	}
}

func (c *Client) invalidateUserProjectCaches(userID int) {
	if c.cache != nil && userID > 0 {
		_ = c.cache.Delete(c.userProjectsAllCacheKey(userID))
	}
	c.InvalidateCache(
		"/v2/me",
		fmt.Sprintf("/v2/users/%d/projects_users?page[size]=100", userID),
		fmt.Sprintf("/v2/users/%d/projects_users/registration", userID),
	)
}

func (c *Client) postJSON(ctx context.Context, path string, payload any, dst any) error {
	return c.sendJSON(ctx, http.MethodPost, path, payload, dst)
}

func (c *Client) patchJSON(ctx context.Context, path string, payload any, dst any) error {
	return c.sendJSON(ctx, http.MethodPatch, path, payload, dst)
}

func (c *Client) sendJSON(ctx context.Context, method, path string, payload any, dst any) error {
	var bodyBytes []byte
	if payload != nil {
		var err error
		bodyBytes, err = json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode request for %s %s: %w", method, path, err)
		}
	}
	resp, err := c.doWithAuthAndRateLimit(ctx, method, path, bodyBytes, requestOptions{})
	if err != nil {
		return err
	}
	if dst != nil && len(bytes.TrimSpace(resp.body)) > 0 {
		if err := json.Unmarshal(resp.body, dst); err != nil {
			return fmt.Errorf("decode response for %s %s: %w", method, path, err)
		}
	}
	return nil
}

func (c *Client) deleteReq(ctx context.Context, path string) error {
	_, err := c.doWithAuthAndRateLimit(ctx, http.MethodDelete, path, nil, requestOptions{})
	return err
}

// requestOptions tunes a single API call.
type requestOptions struct {
	timeout time.Duration // per-attempt timeout for GET requests (0 keeps the client default)
	heavy   bool          // retry a slow or broken response only once; 42 needs seconds for each try
}

// apiResponse is a successful response body plus the list size reported by 42 (0 if unknown).
type apiResponse struct {
	body  []byte
	total int
}

func newAPIResponse(resp *http.Response, body []byte) *apiResponse {
	total, _ := strconv.Atoi(resp.Header.Get("X-Total"))
	return &apiResponse{body: body, total: total}
}

func (c *Client) getJSON(ctx context.Context, path string, ttl time.Duration, dst any) error {
	_, err := c.getJSONWith(ctx, path, ttl, dst, requestOptions{})
	return err
}

// getJSONWith is getJSON with per-request options. It also returns the X-Total list size
// (0 when unknown, including on cache hits).
func (c *Client) getJSONWith(ctx context.Context, path string, ttl time.Duration, dst any, opts requestOptions) (int, error) {
	cacheKey := "GET:" + c.baseURL + path
	if ttl > 0 {
		cacheCtx := ctx
		if opts.heavy {
			cacheCtx = RequireFresh(ctx) // the combined list must not count old pages as new
		}
		if c.fromCache(cacheCtx, cacheKey, ttl, dst) {
			return 0, nil
		}
	}

	resp, err := c.doWithAuthAndRateLimit(ctx, http.MethodGet, path, nil, opts)
	if err != nil {
		return 0, err
	}
	if err := json.Unmarshal(resp.body, dst); err != nil {
		return 0, fmt.Errorf("decode response for %s: %w", path, err)
	}

	if c.cache != nil && ttl > 0 {
		_ = c.cache.Set(cacheKey, dst, ttl)
	}
	return resp.total, nil
}

func (c *Client) notifyObserver(ev RequestEvent) {
	if c.observer != nil {
		c.observer(ev)
	}
}

func (c *Client) isSharedCacheablePath(rawPath string) bool {
	if c.cacheProxyURL == "" {
		return false
	}
	pathOnly := rawPath
	if idx := strings.IndexByte(pathOnly, '?'); idx >= 0 {
		pathOnly = pathOnly[:idx]
	}
	for _, re := range sharedCacheRe {
		if re.MatchString(pathOnly) {
			return true
		}
	}
	return false
}

const (
	// edgeTimeout leaves the Worker (9s upstream timeout) time to answer.
	edgeTimeout = 10 * time.Second
	// edgeCooldown is how long an unreachable Worker is skipped, so it delays one request only.
	edgeCooldown = time.Minute
)

// edgeState remembers how the Worker behaved recently.
type edgeState struct {
	mu        sync.Mutex
	hot       bool // the last answer came from its cache, so it did not cost a 42 request
	downUntil time.Time
}

// waitForEdge reports whether to ask the Worker. A cache miss there becomes a request to 42, so
// calls count toward the rate limit until the Worker is known to answer from its cache.
func (c *Client) waitForEdge(ctx context.Context) bool {
	c.edge.mu.Lock()
	down, hot := time.Now().Before(c.edge.downUntil), c.edge.hot
	c.edge.mu.Unlock()
	if down {
		return false
	}
	if !hot {
		if _, err := c.limiter.Wait(ctx); err != nil {
			return false
		}
	}
	return true
}

func (c *Client) recordEdge(hot, down bool) {
	c.edge.mu.Lock()
	defer c.edge.mu.Unlock()
	c.edge.hot = hot
	if down {
		c.edge.downUntil = time.Now().Add(edgeCooldown)
	}
}

func (c *Client) tryEdgeCacheGet(ctx context.Context, path, token string) (*apiResponse, bool) {
	if !c.isSharedCacheablePath(path) {
		return nil, false
	}
	if !c.waitForEdge(ctx) {
		return nil, false
	}
	reqCtx, cancel := context.WithTimeout(ctx, edgeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.cacheProxyURL+"/cache"+path, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "42-cli/"+version.Version)
	req.Header.Set("Accept", "application/json")
	if c.noCache {
		req.Header.Set("X-No-Cache", "1")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.recordEdge(false, ctx.Err() == nil)
		return nil, false
	}
	defer resp.Body.Close()
	xCache := resp.Header.Get("X-Cache")
	c.recordEdge(xCache == "HIT" || xCache == "STALE", false)
	if resp.StatusCode == http.StatusTooManyRequests {
		c.limiter.Pause(time.Second) // 42 rejected the Worker's request on our behalf
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(body) > maxResponseBytes {
		return nil, false
	}
	return newAPIResponse(resp, body), true
}

func (c *Client) doWithAuthAndRateLimit(ctx context.Context, method, path string, bodyBytes []byte, opts requestOptions) (*apiResponse, error) {
	if c.tokenProvider == nil {
		return nil, errors.New("token provider is not configured")
	}

	token, err := c.tokenProvider.AccessToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("obtain access token: %w", err)
	}

	isIdempotent := method == http.MethodGet || method == http.MethodHead
	maxAttempts := c.maxRetries + 1
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	c.notifyObserver(RequestEvent{
		Phase:       RequestStart,
		Method:      method,
		Path:        path,
		Attempt:     1,
		MaxAttempts: maxAttempts,
	})
	defer c.notifyObserver(RequestEvent{
		Phase:       RequestDone,
		Method:      method,
		Path:        path,
		Attempt:     maxAttempts,
		MaxAttempts: maxAttempts,
	})

	// Route allowlisted shared GET endpoints through the Cloudflare Worker edge cache first,
	// falling back seamlessly to direct 42 API calls on any proxy error.
	if method == http.MethodGet && c.isSharedCacheablePath(path) {
		if cached, ok := c.tryEdgeCacheGet(ctx, path, token); ok {
			return cached, nil
		}
	}

	attemptTimeout := c.attemptTimeout
	if opts.timeout > 0 {
		attemptTimeout = opts.timeout
	}

	maxNetRetries := maxAttempts - 1
	if opts.heavy {
		maxNetRetries = min(maxNetRetries, 1)
	}
	netRetries := 0
	refreshedOnce := false
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			c.notifyObserver(RequestEvent{
				Phase:       RequestRetry,
				Method:      method,
				Path:        path,
				Attempt:     attempt + 1,
				MaxAttempts: maxAttempts,
			})
		}

		start, err := c.limiter.Wait(ctx)
		if err != nil {
			return nil, fmt.Errorf("rate limiter wait: %w", err)
		}

		attemptCtx := ctx
		var cancelAttempt context.CancelFunc
		if isIdempotent && attemptTimeout > 0 {
			attemptCtx, cancelAttempt = context.WithTimeout(ctx, attemptTimeout)
		}

		var bodyReader io.Reader
		if len(bodyBytes) > 0 {
			bodyReader = bytes.NewReader(bodyBytes)
		}
		attemptCtx = httptrace.WithClientTrace(attemptCtx, &httptrace.ClientTrace{
			WroteRequest: func(httptrace.WroteRequestInfo) { c.limiter.Sent(start) },
		})
		req, err := http.NewRequestWithContext(attemptCtx, method, c.baseURL+path, bodyReader)
		if err != nil {
			if cancelAttempt != nil {
				cancelAttempt()
			}
			return nil, fmt.Errorf("build request %s %s: %w", method, path, err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("User-Agent", "42-cli/"+version.Version)
		req.Header.Set("Accept", "application/json")
		if len(bodyBytes) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			if cancelAttempt != nil {
				cancelAttempt()
			}
			if isIdempotent && netRetries < maxNetRetries && attempt+1 < maxAttempts && ctx.Err() == nil && isRetryableNetError(err) {
				netRetries++
				if waitErr := sleepBackoff(ctx, c.computeBackoffDelay("", attempt)); waitErr != nil {
					return nil, waitErr
				}
				continue
			}
			return nil, fmt.Errorf("execute %s %s: %w", method, path, err)
		}

		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
		_ = resp.Body.Close()
		if cancelAttempt != nil {
			cancelAttempt()
		}
		if readErr != nil {
			if isIdempotent && netRetries < maxNetRetries && attempt+1 < maxAttempts && ctx.Err() == nil && isRetryableNetError(readErr) {
				netRetries++
				if waitErr := sleepBackoff(ctx, c.computeBackoffDelay("", attempt)); waitErr != nil {
					return nil, waitErr
				}
				continue
			}
			return nil, fmt.Errorf("read response %s %s: %w", method, path, readErr)
		}
		if len(respBody) > maxResponseBytes {
			return nil, fmt.Errorf("response for %s %s exceeded %d bytes", method, path, maxResponseBytes)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return newAPIResponse(resp, respBody), nil
		}

		if resp.StatusCode == http.StatusUnauthorized && !refreshedOnce {
			newTok, refreshErr := c.tokenProvider.ForceRefresh(ctx)
			if refreshErr == nil && newTok != "" {
				token = newTok
				refreshedOnce = true
				attempt-- // token refresh does not consume a retry attempt
				continue
			}
		}

		shouldRetryStatus := resp.StatusCode == http.StatusTooManyRequests ||
			(isIdempotent && isRetryableHTTPStatus(resp.StatusCode))
		if shouldRetryStatus && attempt+1 < maxAttempts {
			delay := c.computeBackoffDelay(resp.Header.Get("Retry-After"), attempt)
			if resp.StatusCode == http.StatusTooManyRequests {
				c.limiter.Pause(delay)
			}
			if waitErr := sleepBackoff(ctx, delay); waitErr != nil {
				return nil, waitErr
			}
			continue
		}

		return nil, parseAPIError(resp.StatusCode, resp.Header.Get("WWW-Authenticate"), respBody)
	}

	return nil, errors.New("exhausted request retries")
}

func isRetryableHTTPStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func isRetryableNetError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "eof") ||
		strings.Contains(msg, "timeout")
}

func sleepBackoff(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("aborted during retry backoff: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}

func (c *Client) computeBackoffDelay(retryAfterHeader string, attempt int) time.Duration {
	if secs, err := strconv.Atoi(strings.TrimSpace(retryAfterHeader)); err == nil && secs > 0 {
		d := time.Duration(secs) * time.Second
		if d > maxRetryAfterDelay {
			return maxRetryAfterDelay
		}
		return d
	}
	base := c.baseBackoff
	if base <= 0 {
		base = defaultBaseBackoff
	}
	d := base << attempt // exponential: base, 2*base, 4*base...
	if d > maxRetryAfterDelay {
		d = maxRetryAfterDelay
	}
	// Add 0–25% jitter to spread concurrent retries.
	jitterRange := int64(d / 4)
	if jitterRange > 0 {
		d += time.Duration(rand.Int64N(jitterRange))
	}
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
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		Message          string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		if payload.Message != "" {
			apiErr.Message = payload.Message
		} else if payload.ErrorDescription != "" {
			apiErr.Message = payload.ErrorDescription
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
