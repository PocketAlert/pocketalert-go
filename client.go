package pocketalert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// DefaultBaseURL is the production API endpoint.
const DefaultBaseURL = "https://api.pocketalert.app"

const (
	defaultTimeout    = 30 * time.Second
	defaultMaxRetries = 2

	envAPIKey  = "POCKETALERT_API_KEY"
	envBaseURL = "POCKETALERT_BASE_URL"

	// Longer Retry-After values mean the daily limit, which must surface
	// immediately instead of blocking the caller for hours.
	maxRetryAfter = 60 * time.Second
	baseBackoff   = 500 * time.Millisecond
	maxBackoff    = 8 * time.Second

	maxResponseBody = 32 << 20
)

var userAgent = "pocketalert-go/" + Version

var (
	// ErrInvalidConfig is wrapped by every error NewClient returns.
	ErrInvalidConfig = errors.New("pocketalert: invalid client configuration")

	// ErrMissingCredentials is returned by NewClient when neither an API key
	// nor a bearer token is configured. It wraps ErrInvalidConfig.
	ErrMissingCredentials = fmt.Errorf("%w: no API key or bearer token (use WithAPIKey, WithBearerToken or set %s)", ErrInvalidConfig, envAPIKey)

	// ErrInvalidParams is wrapped by errors for arguments rejected before any
	// request is sent, such as an empty tid.
	ErrInvalidParams = errors.New("pocketalert: invalid parameters")
)

// Client is a Pocket Alert API client. It is safe for concurrent use.
type Client struct {
	Messages          *MessagesService
	ScheduledMessages *ScheduledMessagesService
	Applications      *ApplicationsService
	Devices           *DevicesService
	Webhooks          *WebhooksService
	APIKeys           *APIKeysService
	Questions         *QuestionsService

	apiKey      string
	bearerToken string
	baseURL     string
	httpClient  *http.Client
	timeout     time.Duration
	maxRetries  int
	header      http.Header

	sleep func(ctx context.Context, d time.Duration) error

	// Overridden in tests so the Ask loop runs fast.
	askWaitSlice time.Duration
	askPollGap   time.Duration
	askGrace     time.Duration
}

type service struct {
	client *Client
}

// Option configures a Client.
type Option func(*Client)

// WithAPIKey authenticates with an API key, sent in the Token header.
// Without it (and without WithBearerToken) the key is read from
// POCKETALERT_API_KEY.
func WithAPIKey(key string) Option {
	return func(c *Client) { c.apiKey = strings.TrimSpace(key) }
}

// WithBearerToken authenticates with a JWT, sent as "Authorization: Bearer".
// It cannot be combined with WithAPIKey.
func WithBearerToken(token string) Option {
	return func(c *Client) { c.bearerToken = strings.TrimSpace(token) }
}

// WithBaseURL overrides the API endpoint. Without it the base URL is read from
// POCKETALERT_BASE_URL, falling back to DefaultBaseURL.
func WithBaseURL(baseURL string) Option {
	return func(c *Client) { c.baseURL = strings.TrimSpace(baseURL) }
}

// WithHTTPClient sets the HTTP client used for requests. Redirects are not
// followed unless hc has its own CheckRedirect.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) { c.httpClient = hc }
}

// WithTimeout sets the timeout of each attempt (default 30s). Zero disables it.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.timeout = d }
}

// WithMaxRetries sets how many times a failed request is retried (default 2).
// Zero disables retries.
func WithMaxRetries(n int) Option {
	return func(c *Client) { c.maxRetries = n }
}

// WithHeader adds a header to every request.
func WithHeader(key, value string) Option {
	return func(c *Client) { c.header.Set(key, value) }
}

// NewClient creates a client. It fails with an error wrapping ErrInvalidConfig
// when the options are invalid, and with ErrMissingCredentials when no API key
// or bearer token is configured.
func NewClient(opts ...Option) (*Client, error) {
	c := &Client{
		timeout:    defaultTimeout,
		maxRetries: defaultMaxRetries,
		header:     make(http.Header),
		sleep:      sleepContext,

		askWaitSlice: defaultAskWaitSlice,
		askPollGap:   defaultAskPollGap,
		askGrace:     questionExpiryGrace,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}

	if c.apiKey == "" && c.bearerToken == "" {
		c.apiKey = strings.TrimSpace(os.Getenv(envAPIKey))
	}
	switch {
	case c.apiKey == "" && c.bearerToken == "":
		return nil, ErrMissingCredentials
	case c.apiKey != "" && c.bearerToken != "":
		return nil, fmt.Errorf("%w: use either WithAPIKey or WithBearerToken, not both", ErrInvalidConfig)
	}

	if c.baseURL == "" {
		c.baseURL = strings.TrimSpace(os.Getenv(envBaseURL))
	}
	if c.baseURL == "" {
		c.baseURL = DefaultBaseURL
	}
	c.baseURL = strings.TrimRight(c.baseURL, "/")
	if u, err := url.Parse(c.baseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: base URL %q must be an absolute http(s) URL", ErrInvalidConfig, c.baseURL)
	}

	if c.timeout < 0 {
		return nil, fmt.Errorf("%w: timeout must not be negative", ErrInvalidConfig)
	}
	if c.maxRetries < 0 {
		return nil, fmt.Errorf("%w: max retries must not be negative", ErrInvalidConfig)
	}
	if c.httpClient == nil {
		c.httpClient = &http.Client{}
	}
	if c.httpClient.CheckRedirect == nil {
		// No API call needs one, and net/http would forward the Token header to another host.
		// A copy, because the caller may use the client elsewhere.
		hc := *c.httpClient
		hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		c.httpClient = &hc
	}

	c.Messages = &MessagesService{client: c}
	c.ScheduledMessages = &ScheduledMessagesService{client: c}
	c.Applications = &ApplicationsService{client: c}
	c.Devices = &DevicesService{client: c}
	c.Webhooks = &WebhooksService{client: c}
	c.APIKeys = &APIKeysService{client: c}
	c.Questions = &QuestionsService{client: c}
	return c, nil
}

// String returns a pointer to v, for optional fields of update params.
func String(v string) *string { return &v }

// Int returns a pointer to v, for optional fields of params.
func Int(v int) *int { return &v }

// Bool returns a pointer to v, for optional fields of params.
func Bool(v bool) *bool { return &v }

type request struct {
	method      string
	path        string
	query       url.Values
	body        []byte
	contentType string
	header      http.Header
	// timeout raises the per-attempt timeout for long-polls, which hold the
	// connection open longer than the client default.
	timeout time.Duration
}

func newJSONRequest(method, path string, v any) (*request, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("pocketalert: encode request body: %w", err)
	}
	return &request{method: method, path: path, body: body, contentType: "application/json"}, nil
}

func tidPath(format, tid string) (string, error) {
	if strings.TrimSpace(tid) == "" {
		return "", fmt.Errorf("%w: tid is empty", ErrInvalidParams)
	}
	// URL normalization drops dot segments, so such a tid would address the whole collection.
	if tid == "." || tid == ".." {
		return "", fmt.Errorf("%w: invalid tid %q", ErrInvalidParams, tid)
	}
	return fmt.Sprintf(format, url.PathEscape(tid)), nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	return c.do(ctx, &request{method: http.MethodGet, path: path, query: query}, out)
}

func (c *Client) sendJSON(ctx context.Context, method, path string, in, out any) error {
	r, err := newJSONRequest(method, path, in)
	if err != nil {
		return err
	}
	return c.do(ctx, r, out)
}

func (c *Client) do(ctx context.Context, r *request, out any) error {
	for attempt := 0; ; attempt++ {
		resp, body, err := c.roundTrip(ctx, r)
		if err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if out == nil {
				return nil
			}
			if err := json.Unmarshal(body, out); err != nil {
				return fmt.Errorf("pocketalert: decode %s %s response: %w", r.method, r.path, err)
			}
			return nil
		}
		if err == nil {
			err = newAPIError(resp, body)
		}

		delay, retry := c.retryDelay(ctx, r.method, attempt, err)
		if !retry {
			return err
		}
		if sleepErr := c.sleep(ctx, delay); sleepErr != nil {
			return errors.Join(err, sleepErr)
		}
	}
}

func (c *Client) roundTrip(ctx context.Context, r *request) (*http.Response, []byte, error) {
	attemptCtx, cancel := ctx, context.CancelFunc(func() {})
	if c.timeout > 0 {
		attemptCtx, cancel = context.WithTimeout(ctx, max(c.timeout, r.timeout))
	}
	defer cancel()

	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(attemptCtx, r.method, c.baseURL+r.path, body)
	if err != nil {
		return nil, nil, fmt.Errorf("pocketalert: build request: %w", err)
	}
	if len(r.query) > 0 {
		req.URL.RawQuery = r.query.Encode()
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	for k, v := range c.header {
		req.Header[k] = append([]string(nil), v...)
	}
	if c.apiKey != "" {
		req.Header.Set("Token", c.apiKey)
	}
	if c.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearerToken)
	}
	if r.contentType != "" {
		req.Header.Set("Content-Type", r.contentType)
	}
	for k, v := range r.header {
		req.Header[k] = append([]string(nil), v...)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, &ConnectionError{Err: err}
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
	if err != nil {
		return nil, nil, &ConnectionError{Err: err}
	}
	return resp, data, nil
}

func (c *Client) retryDelay(ctx context.Context, method string, attempt int, err error) (time.Duration, bool) {
	if attempt >= c.maxRetries || ctx.Err() != nil {
		return 0, false
	}

	// POST /v1/messages is not idempotent server-side yet: repeating
	// a request whose outcome is unknown could deliver a duplicate push.
	idempotent := method == http.MethodGet || method == http.MethodPut || method == http.MethodDelete

	var connErr *ConnectionError
	if errors.As(err, &connErr) {
		return backoff(attempt), idempotent
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return 0, false
	}
	retryAfter, hasRetryAfter := parseRetryAfter(apiErr.Header)
	hasRetryAfter = hasRetryAfter && retryAfter <= maxRetryAfter

	switch apiErr.StatusCode {
	case http.StatusTooManyRequests:
		// A rejected request stored nothing, so every method may repeat it.
		return retryAfter, hasRetryAfter
	case http.StatusInternalServerError:
		if apiErr.isRecordNotFound() {
			return 0, false
		}
	case http.StatusRequestTimeout, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
	default:
		return 0, false
	}
	if !idempotent {
		return 0, false
	}
	if hasRetryAfter {
		return retryAfter, true
	}
	return backoff(attempt), true
}

func backoff(attempt int) time.Duration {
	d := maxBackoff
	if attempt < 5 {
		d = min(baseBackoff<<attempt, maxBackoff)
	}
	jitter := 0.75 + rand.Float64()*0.5
	return time.Duration(float64(d) * jitter)
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
