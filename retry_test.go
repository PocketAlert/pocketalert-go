package pocketalert

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestGetRetriedOn503ThenSucceeds(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, attempt int) {
		if attempt == 1 {
			writeJSON(w, 503, `{"error":"unavailable"}`)
			return
		}
		writeJSON(w, 200, `[]`)
	})
	if _, err := env.client.Devices.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := env.rec.count(); n != 2 {
		t.Errorf("attempts = %d, want 2", n)
	}
	if len(env.sleeps) != 1 || env.sleeps[0] < 375*time.Millisecond || env.sleeps[0] > 625*time.Millisecond {
		t.Errorf("sleeps = %v, want one of 500ms ±25%%", env.sleeps)
	}
}

func TestRetryableStatuses(t *testing.T) {
	for _, status := range []int{408, 500, 502, 503, 504} {
		env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, attempt int) {
			if attempt == 1 {
				writeJSON(w, status, `{"error":"boom"}`)
				return
			}
			writeJSON(w, 200, `{"data":"success"}`)
		})
		if err := env.client.Devices.Update(context.Background(), "d1", UpdateDeviceParams{Name: "x"}); err != nil {
			t.Errorf("%d: %v", status, err)
		}
		if n := env.rec.count(); n != 2 {
			t.Errorf("%d: attempts = %d, want 2", status, n)
		}
	}
}

func TestNonRetryableStatuses(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 409, 422} {
		env := newTestEnv(t, respond(status, `{"error":"no"}`))
		if err := env.client.Devices.Delete(context.Background(), "d1"); err == nil {
			t.Errorf("%d: want error", status)
		}
		if n := env.rec.count(); n != 1 {
			t.Errorf("%d: attempts = %d, want 1", status, n)
		}
	}
}

func TestMaxRetriesExhausted(t *testing.T) {
	env := newTestEnv(t, respond(503, `{"error":"unavailable"}`), WithMaxRetries(3))
	_, err := env.client.Devices.List(context.Background())
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 503 {
		t.Fatalf("err = %v", err)
	}
	if n := env.rec.count(); n != 4 {
		t.Errorf("attempts = %d, want 4", n)
	}
	bounds := [][2]time.Duration{{375, 625}, {750, 1250}, {1500, 2500}}
	for i, s := range env.sleeps {
		if s < bounds[i][0]*time.Millisecond || s > bounds[i][1]*time.Millisecond {
			t.Errorf("sleep %d = %v, want within %v ms", i, s, bounds[i])
		}
	}
}

func TestZeroMaxRetries(t *testing.T) {
	env := newTestEnv(t, respond(503, `{}`), WithMaxRetries(0))
	if _, err := env.client.Devices.List(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if n := env.rec.count(); n != 1 {
		t.Errorf("attempts = %d, want 1", n)
	}
}

func TestPostNotRetriedOn503(t *testing.T) {
	env := newTestEnv(t, respond(503, `{"error":"unavailable"}`))
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{Title: "T", Message: "M"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 503 {
		t.Fatalf("err = %v", err)
	}
	if n := env.rec.count(); n != 1 {
		t.Errorf("attempts = %d, want 1", n)
	}
}

func TestPostRetriedOn429WithShortRetryAfter(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, attempt int) {
		if attempt < 3 {
			w.Header().Set("Retry-After", "0")
			writeJSON(w, 429, `{"error":"slow down","limit":0,"used":0,"resets_at":"2026-09-25T00:00:00Z"}`)
			return
		}
		writeJSON(w, 201, sentMessageJSON)
	})
	res, err := env.client.Messages.Send(context.Background(), SendMessageParams{Title: "T", Message: "M"})
	if err != nil {
		t.Fatal(err)
	}
	if res.TID != "m1" {
		t.Errorf("result = %+v", res)
	}

	reqs := env.rec.all()
	if len(reqs) != 3 {
		t.Fatalf("attempts = %d, want 3", len(reqs))
	}
	key := reqs[0].Header.Get("Idempotency-Key")
	if key == "" {
		t.Fatal("no Idempotency-Key")
	}
	for i, r := range reqs {
		if got := r.Header.Get("Idempotency-Key"); got != key {
			t.Errorf("attempt %d Idempotency-Key = %q, want %q", i+1, got, key)
		}
		jsonEqual(t, r.Body, `{"title":"T","message":"M"}`)
	}
	if len(env.sleeps) != 2 || env.sleeps[0] != 0 || env.sleeps[1] != 0 {
		t.Errorf("sleeps = %v, want Retry-After (0s) twice", env.sleeps)
	}
}

func TestMultipartBodyReplayedOn429(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, attempt int) {
		if attempt == 1 {
			w.Header().Set("Retry-After", "1")
			writeJSON(w, 429, `{"error":"slow down"}`)
			return
		}
		writeJSON(w, 201, sentMessageJSON)
	})
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{
		Title: "T", Message: "M", ImageFile: bytes.NewReader(pngBytes),
	})
	if err != nil {
		t.Fatal(err)
	}
	reqs := env.rec.all()
	if len(reqs) != 2 || string(reqs[0].Body) != string(reqs[1].Body) || len(reqs[1].Body) == 0 {
		t.Errorf("multipart body not replayed identically")
	}
	if len(env.sleeps) != 1 || env.sleeps[0] != time.Second {
		t.Errorf("sleeps = %v, want [1s]", env.sleeps)
	}
}

func TestNoRetryOn429WithLongRetryAfter(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		w.Header().Set("Retry-After", "3600")
		writeJSON(w, 429, `{"error":"Daily message limit reached","limit":50,"used":50,"resets_at":"2026-09-25T00:00:00Z"}`)
	})
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{Title: "T", Message: "M"})
	if !IsRateLimited(err) {
		t.Fatalf("err = %v", err)
	}
	if n := env.rec.count(); n != 1 {
		t.Errorf("attempts = %d, want 1", n)
	}
}

func TestNoRetryOn429WithoutRetryAfter(t *testing.T) {
	env := newTestEnv(t, respond(429, `{"error":"limit"}`))
	if _, err := env.client.Devices.List(context.Background()); !IsRateLimited(err) {
		t.Fatalf("err = %v", err)
	}
	if n := env.rec.count(); n != 1 {
		t.Errorf("attempts = %d, want 1", n)
	}
}

func TestGetRetried429WithRetryAfter(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, attempt int) {
		if attempt == 1 {
			w.Header().Set("Retry-After", "60")
			writeJSON(w, 429, `{"error":"slow down"}`)
			return
		}
		writeJSON(w, 200, `[]`)
	})
	if _, err := env.client.Devices.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(env.sleeps) != 1 || env.sleeps[0] != time.Minute {
		t.Errorf("sleeps = %v, want [1m]", env.sleeps)
	}
}

func TestRetryAfterUsedFor503(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, attempt int) {
		if attempt == 1 {
			w.Header().Set("Retry-After", "2")
			writeJSON(w, 503, `{}`)
			return
		}
		writeJSON(w, 200, `[]`)
	})
	if _, err := env.client.Devices.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(env.sleeps) != 1 || env.sleeps[0] != 2*time.Second {
		t.Errorf("sleeps = %v, want [2s]", env.sleeps)
	}
}

func TestRecordNotFoundNotRetried(t *testing.T) {
	env := newTestEnv(t, respond(500, `{"error":"record not found"}`))
	_, err := env.client.Applications.Get(context.Background(), "missing")
	if !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
	if n := env.rec.count(); n != 1 {
		t.Errorf("attempts = %d, want 1", n)
	}
}

func TestGetRetriedOnConnectionError(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, attempt int) {
		if attempt == 1 {
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("hijacking unsupported")
				return
			}
			conn, _, _ := hj.Hijack()
			conn.Close()
			return
		}
		writeJSON(w, 200, `[]`)
	})
	if _, err := env.client.Devices.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := env.rec.count(); n != 2 {
		t.Errorf("attempts = %d, want 2", n)
	}
}

func TestPostNotRetriedOnConnectionError(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
	})
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{Title: "T", Message: "M"})
	var connErr *ConnectionError
	if !errors.As(err, &connErr) {
		t.Fatalf("err = %T %v", err, err)
	}
	if n := env.rec.count(); n != 1 {
		t.Errorf("attempts = %d, want 1", n)
	}
}

func TestTimeoutRetriedForGet(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, r *http.Request, attempt int) {
		if attempt == 1 {
			<-r.Context().Done()
			return
		}
		writeJSON(w, 200, `[]`)
	}, WithTimeout(50*time.Millisecond))
	if _, err := env.client.Devices.List(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := env.rec.count(); n != 2 {
		t.Errorf("attempts = %d, want 2", n)
	}
}

func TestCancelDuringBackoff(t *testing.T) {
	env := newTestEnv(t, respond(503, `{"error":"unavailable"}`))
	ctx, cancel := context.WithCancel(context.Background())
	env.client.sleep = func(ctx context.Context, d time.Duration) error {
		cancel()
		return sleepContext(ctx, d)
	}
	_, err := env.client.Devices.List(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 503 {
		t.Errorf("last APIError not kept: %v", err)
	}
	if n := env.rec.count(); n != 1 {
		t.Errorf("attempts = %d, want 1", n)
	}
}

func TestBackoffBounds(t *testing.T) {
	for attempt, base := range []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second} {
		for range 50 {
			d := backoff(attempt)
			if d < base*3/4 || d > base*5/4 {
				t.Fatalf("backoff(%d) = %v, want %v ±25%%", attempt, d, base)
			}
		}
	}
	if d := backoff(100); d > 10*time.Second {
		t.Errorf("backoff(100) = %v", d)
	}
}

func TestParseRetryAfter(t *testing.T) {
	cases := map[string]struct {
		d  time.Duration
		ok bool
	}{
		"":            {0, false},
		"0":           {0, true},
		"5":           {5 * time.Second, true},
		"-1":          {0, false},
		"soon":        {0, false},
		"99999999999": {365 * 24 * time.Hour, true},
	}
	for v, want := range cases {
		h := http.Header{}
		if v != "" {
			h.Set("Retry-After", v)
		}
		d, ok := parseRetryAfter(h)
		if d != want.d || ok != want.ok {
			t.Errorf("parseRetryAfter(%q) = %v, %v; want %v, %v", v, d, ok, want.d, want.ok)
		}
	}
	h := http.Header{"Retry-After": {time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)}}
	if d, ok := parseRetryAfter(h); !ok || d != 0 {
		t.Errorf("past HTTP date = %v, %v", d, ok)
	}
}
