package pocketalert

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAPIKeyHeader(t *testing.T) {
	env := newTestEnv(t, respond(200, `[]`))
	if _, err := env.client.Devices.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := env.rec.last(t).Header
	if got := h.Get("Token"); got != "test-key" {
		t.Errorf("Token = %q, want test-key", got)
	}
	if got := h.Get("Authorization"); got != "" {
		t.Errorf("Authorization = %q, want empty", got)
	}
}

func TestBearerTokenHeader(t *testing.T) {
	t.Setenv(envAPIKey, "env-key")
	rec := &recorder{}
	srv := newRecordingServer(t, rec, `[]`)
	c, err := NewClient(WithBearerToken("jwt-token"), WithBaseURL(srv))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Devices.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := rec.last(t).Header
	if got := h.Get("Authorization"); got != "Bearer jwt-token" {
		t.Errorf("Authorization = %q, want %q", got, "Bearer jwt-token")
	}
	if got := h.Get("Token"); got != "" {
		t.Errorf("Token = %q, want empty (env key must not be used with a bearer token)", got)
	}
}

func TestDefaultHeaders(t *testing.T) {
	env := newTestEnv(t, respond(200, `[]`), WithHeader("X-Trace", "abc"))
	if _, err := env.client.Applications.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := env.rec.last(t).Header
	if got, want := h.Get("User-Agent"), "pocketalert-go/"+Version; got != want {
		t.Errorf("User-Agent = %q, want %q", got, want)
	}
	if got := h.Get("Accept"); got != "application/json" {
		t.Errorf("Accept = %q, want application/json", got)
	}
	if got := h.Get("X-Trace"); got != "abc" {
		t.Errorf("X-Trace = %q, want abc", got)
	}
	if got := h.Get("Content-Type"); got != "" {
		t.Errorf("GET sent Content-Type %q", got)
	}
}

func TestEnvFallback(t *testing.T) {
	rec := &recorder{}
	srv := newRecordingServer(t, rec, `[]`)
	t.Setenv(envAPIKey, "env-key")
	t.Setenv(envBaseURL, srv+"/")

	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if c.baseURL != srv {
		t.Errorf("baseURL = %q, want %q (trailing slash stripped)", c.baseURL, srv)
	}
	if _, err := c.APIKeys.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	last := rec.last(t)
	if got := last.Header.Get("Token"); got != "env-key" {
		t.Errorf("Token = %q, want env-key", got)
	}
	if last.Path != "/v1/apikeys" {
		t.Errorf("path = %q, want /v1/apikeys", last.Path)
	}
}

func TestOptionsOverrideEnv(t *testing.T) {
	t.Setenv(envAPIKey, "env-key")
	t.Setenv(envBaseURL, "https://env.example.com")
	c, err := NewClient(WithAPIKey("opt-key"), WithBaseURL("https://opt.example.com/"))
	if err != nil {
		t.Fatal(err)
	}
	if c.apiKey != "opt-key" || c.baseURL != "https://opt.example.com" {
		t.Errorf("apiKey=%q baseURL=%q", c.apiKey, c.baseURL)
	}
}

func TestDefaults(t *testing.T) {
	t.Setenv(envBaseURL, "")
	c, err := NewClient(WithAPIKey("k"))
	if err != nil {
		t.Fatal(err)
	}
	if c.baseURL != DefaultBaseURL || c.timeout != 30*time.Second || c.maxRetries != 2 || c.httpClient == nil {
		t.Errorf("unexpected defaults: baseURL=%q timeout=%v maxRetries=%d", c.baseURL, c.timeout, c.maxRetries)
	}
}

func TestMissingCredentials(t *testing.T) {
	t.Setenv(envAPIKey, "")
	_, err := NewClient()
	if !errors.Is(err, ErrMissingCredentials) || !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrMissingCredentials", err)
	}
}

func TestInvalidConfig(t *testing.T) {
	t.Setenv(envAPIKey, "")
	cases := map[string][]Option{
		"both credentials": {WithAPIKey("k"), WithBearerToken("t")},
		"relative URL":     {WithAPIKey("k"), WithBaseURL("api.pocketalert.app")},
		"bad scheme":       {WithAPIKey("k"), WithBaseURL("ftp://api.pocketalert.app")},
		"negative timeout": {WithAPIKey("k"), WithTimeout(-time.Second)},
		"negative retries": {WithAPIKey("k"), WithMaxRetries(-1)},
	}
	for name, opts := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := NewClient(opts...); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

func TestWithHTTPClient(t *testing.T) {
	rec := &recorder{}
	srv := newRecordingServer(t, rec, `[]`)
	var used bool
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		used = true
		return http.DefaultTransport.RoundTrip(r)
	})}
	c, err := NewClient(WithAPIKey("k"), WithBaseURL(srv), WithHTTPClient(hc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Webhooks.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !used {
		t.Error("custom HTTP client was not used")
	}
}

func TestEmptyTIDRejected(t *testing.T) {
	env := newTestEnv(t, respond(200, `{}`))
	ctx := context.Background()
	calls := map[string]error{
		"Messages.Get":             func() error { _, err := env.client.Messages.Get(ctx, ""); return err }(),
		"Messages.Delete":          env.client.Messages.Delete(ctx, " "),
		"ScheduledMessages.Cancel": env.client.ScheduledMessages.Cancel(ctx, ""),
		"Devices.Update":           env.client.Devices.Update(ctx, "", UpdateDeviceParams{Name: "x"}),
		"Webhooks.Update":          env.client.Webhooks.Update(ctx, "", UpdateWebhookParams{IsActive: Bool(true)}),
		"APIKeys.Delete":           env.client.APIKeys.Delete(ctx, ""),
	}
	for name, err := range calls {
		if !errors.Is(err, ErrInvalidParams) {
			t.Errorf("%s: err = %v, want ErrInvalidParams", name, err)
		}
	}
	if n := env.rec.count(); n != 0 {
		t.Errorf("%d requests sent, want 0", n)
	}
}

func TestTIDIsPathEscaped(t *testing.T) {
	env := newTestEnv(t, respond(200, `{"data":"success"}`))
	if err := env.client.Messages.Delete(context.Background(), "a/b c"); err != nil {
		t.Fatal(err)
	}
	if got := env.rec.last(t).Path; got != "/v1/messages/a%2Fb%20c" {
		t.Errorf("path = %q", got)
	}
}

func TestDeleteRefusesIDsThatAddressTheCollection(t *testing.T) {
	env := newTestEnv(t, respond(200, `{"data":"success"}`))
	for _, tid := range []string{"bulk", "bulk/", ".", ".."} {
		if err := env.client.Messages.Delete(context.Background(), tid); !errors.Is(err, ErrInvalidParams) {
			t.Errorf("Delete(%q) = %v, want ErrInvalidParams", tid, err)
		}
	}
	if n := env.rec.count(); n != 0 {
		t.Errorf("%d requests sent, want 0", n)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var paths []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/elsewhere" {
			_, _ = w.Write([]byte("[]"))
			return
		}
		http.Redirect(w, r, srv.URL+"/elsewhere", http.StatusFound)
	}))
	defer srv.Close()

	custom := &http.Client{}
	for name, opts := range map[string][]Option{"default": nil, "custom": {WithHTTPClient(custom)}} {
		paths = nil
		c, err := NewClient(append(opts, WithAPIKey("k"), WithBaseURL(srv.URL))...)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Devices.List(context.Background())
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusFound {
			t.Errorf("%s: err = %v, want a 302 APIError", name, err)
		}
		if len(paths) != 1 {
			t.Errorf("%s: requests = %v, want one", name, paths)
		}
	}
	if custom.CheckRedirect != nil {
		t.Error("the caller's client was modified")
	}

	follow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return nil }}
	c, err := NewClient(WithHTTPClient(follow), WithAPIKey("k"), WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Devices.List(context.Background()); err != nil {
		t.Errorf("own CheckRedirect was not used: %v", err)
	}
}

func TestUnknownFieldsIgnored(t *testing.T) {
	env := newTestEnv(t, respond(200, `{"tid":"d1","serial_number":"s","name":"Phone","is_active":true,
		"created_at":"04.01.2025 09:12:08","brand_new_field":{"nested":[1,2]},"another":42}`))
	d, err := env.client.Devices.Get(context.Background(), "d1")
	if err != nil {
		t.Fatal(err)
	}
	if d.TID != "d1" || d.Name != "Phone" || !d.IsActive || d.CreatedAt != "04.01.2025 09:12:08" {
		t.Errorf("device = %+v", d)
	}
}

func TestInvalidJSONResponse(t *testing.T) {
	env := newTestEnv(t, respond(200, `not json`))
	_, err := env.client.Devices.List(context.Background())
	if err == nil {
		t.Fatal("want decode error")
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		t.Errorf("decode failure reported as APIError: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newRecordingServer(t *testing.T, rec *recorder, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		writeJSON(w, 200, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
