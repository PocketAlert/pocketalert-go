package pocketalert

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		message  string
		check    func(error) bool
		checkNot []func(error) bool
	}{
		{"400", 400, `{"error":"Title and message are required"}`, "Title and message are required", nil, []func(error) bool{IsNotFound}},
		{"401", 401, `{"error":"Access denied. No token provided."}`, "Access denied. No token provided.", IsUnauthorized, nil},
		{"403", 403, `{"error":"File upload is available only for paid plans."}`, "File upload is available only for paid plans.", IsPermissionDenied, nil},
		{"404", 404, `{"error":"Webhook not found"}`, "Webhook not found", IsNotFound, nil},
		{"409", 409, `{"error":"Message already sent"}`, "Message already sent", IsConflict, nil},
		{"422", 422, `{"error":"unprocessable"}`, "unprocessable", nil, []func(error) bool{IsNotFound, IsConflict}},
		{"429", 429, `{"error":"Daily message limit reached"}`, "Daily message limit reached", IsRateLimited, nil},
		{"500 record not found", 500, `{"error":"record not found"}`, "record not found", IsNotFound, nil},
		{"500", 500, `{"error":"Failed to create message","details":"db down"}`, "Failed to create message", nil, []func(error) bool{IsNotFound}},
		{"non-JSON body", 502, `<html>Bad Gateway</html>`, "<html>Bad Gateway</html>", nil, nil},
		{"empty body", 503, ``, "Service Unavailable", nil, nil},
		{"JSON without error", 400, `{"message":"nope"}`, `{"message":"nope"}`, nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
				w.Header().Set("X-Request-Id", "req-1")
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}, WithMaxRetries(0))
			_, err := env.client.Applications.List(context.Background())

			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("err = %T %v, want *APIError", err, err)
			}
			if apiErr.StatusCode != tc.status || apiErr.Message != tc.message || string(apiErr.Body) != tc.body {
				t.Errorf("APIError = %+v", apiErr)
			}
			if apiErr.Header.Get("X-Request-Id") != "req-1" {
				t.Error("headers not exposed")
			}
			if tc.check != nil && !tc.check(err) {
				t.Error("helper returned false")
			}
			for _, not := range tc.checkNot {
				if not(err) {
					t.Error("unrelated helper returned true")
				}
			}
		})
	}
}

func TestAPIErrorDetailsAndMessage(t *testing.T) {
	env := newTestEnv(t, respond(500, `{"error":"Failed to upload","details":"minio down"}`))
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{Title: "T", Message: "M"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Details != "minio down" {
		t.Fatalf("err = %v", err)
	}
	if got, want := err.Error(), "pocketalert: 500 Internal Server Error: Failed to upload"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestRateLimitFields(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		w.Header().Set("Retry-After", "3600")
		w.Header().Set("X-PA-Daily-Limit", "50")
		writeJSON(w, 429, `{"error":"Daily message limit reached (50/50).","limit":50,"used":50,
			"resets_at":"2026-09-25T00:00:00Z","upgrade_url":"https://pocketalert.app/pricing"}`)
	})
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{Title: "T", Message: "M"})
	if !IsRateLimited(err) {
		t.Fatalf("err = %v", err)
	}
	var apiErr *APIError
	errors.As(err, &apiErr)
	if apiErr.Limit != 50 || apiErr.Used != 50 || apiErr.ResetsAt != "2026-09-25T00:00:00Z" ||
		apiErr.RetryAfter != time.Hour || apiErr.UpgradeURL != "https://pocketalert.app/pricing" {
		t.Errorf("APIError = %+v", apiErr)
	}
	if apiErr.Header.Get("X-PA-Daily-Limit") != "50" {
		t.Error("quota headers not exposed")
	}
}

func TestConnectionError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	c, err := NewClient(WithAPIKey("k"), WithBaseURL("http://"+addr), WithMaxRetries(0))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Devices.List(context.Background())
	var connErr *ConnectionError
	if !errors.As(err, &connErr) {
		t.Fatalf("err = %T %v, want *ConnectionError", err, err)
	}
	if connErr.Timeout() {
		t.Error("refused connection reported as timeout")
	}
	var opErr *net.OpError
	if !errors.As(err, &opErr) {
		t.Errorf("cause not unwrappable: %v", err)
	}
}

func TestTimeoutError(t *testing.T) {
	release := make(chan struct{})
	env := newTestEnv(t, func(_ http.ResponseWriter, r *http.Request, _ int) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}, WithTimeout(20*time.Millisecond), WithMaxRetries(0))
	defer close(release)

	_, err := env.client.Devices.List(context.Background())
	var connErr *ConnectionError
	if !errors.As(err, &connErr) || !connErr.Timeout() {
		t.Fatalf("err = %v, want timeout ConnectionError", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err does not wrap context.DeadlineExceeded: %v", err)
	}
}

func TestCanceledContext(t *testing.T) {
	env := newTestEnv(t, respond(200, `[]`))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := env.client.Devices.List(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(env.sleeps) != 0 {
		t.Errorf("retried a canceled request: %v", env.sleeps)
	}
}

func TestHelpersOnOtherErrors(t *testing.T) {
	for _, err := range []error{nil, errors.New("x"), &ConnectionError{Err: errors.New("y")}} {
		if IsNotFound(err) || IsUnauthorized(err) || IsRateLimited(err) || IsPermissionDenied(err) || IsConflict(err) {
			t.Errorf("helper true for %v", err)
		}
	}
	wrapped := fmt.Errorf("context: %w", &APIError{StatusCode: 404})
	if !IsNotFound(wrapped) {
		t.Error("IsNotFound does not unwrap")
	}
}
