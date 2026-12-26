package pocketalert

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const recordNotFound = "record not found"

// APIError is returned for any non-2xx response.
type APIError struct {
	// StatusCode is the HTTP status as received. The API answers some missing
	// resources with 500 "record not found"; IsNotFound treats those as 404.
	StatusCode int
	// Message is the "error" field of the body, else the raw body, else the
	// HTTP status text.
	Message string
	// Details is the optional "details" field of the body.
	Details string
	// Body is the raw response body.
	Body []byte
	// Header holds the response headers.
	Header http.Header

	// Limit is the daily message limit (429 only).
	Limit int
	// Used is the number of messages accepted today (429 only).
	Used int
	// ResetsAt is when the daily counter resets, as RFC 3339 (429 only).
	ResetsAt string
	// UpgradeURL points to the plan upgrade page (429 only).
	UpgradeURL string
	// RetryAfter is the Retry-After header value, zero when absent.
	RetryAfter time.Duration
}

func newAPIError(resp *http.Response, body []byte) *APIError {
	e := &APIError{StatusCode: resp.StatusCode, Body: body, Header: resp.Header}

	var payload struct {
		Error      string `json:"error"`
		Details    string `json:"details"`
		Limit      int    `json:"limit"`
		Used       int    `json:"used"`
		ResetsAt   string `json:"resets_at"`
		UpgradeURL string `json:"upgrade_url"`
	}
	decoded := json.Unmarshal(body, &payload) == nil
	switch {
	case decoded && payload.Error != "":
		e.Message = payload.Error
	case strings.TrimSpace(string(body)) != "":
		e.Message = strings.TrimSpace(string(body))
	default:
		e.Message = http.StatusText(resp.StatusCode)
	}
	if decoded {
		e.Details = payload.Details
		if resp.StatusCode == http.StatusTooManyRequests {
			e.Limit = payload.Limit
			e.Used = payload.Used
			e.ResetsAt = payload.ResetsAt
			e.UpgradeURL = payload.UpgradeURL
		}
	}
	e.RetryAfter, _ = parseRetryAfter(resp.Header)
	return e
}

func (e *APIError) Error() string {
	status := http.StatusText(e.StatusCode)
	if e.Message == "" || e.Message == status {
		return fmt.Sprintf("pocketalert: %d %s", e.StatusCode, status)
	}
	return fmt.Sprintf("pocketalert: %d %s: %s", e.StatusCode, status, e.Message)
}

func (e *APIError) isRecordNotFound() bool {
	return e.StatusCode == http.StatusInternalServerError && e.Message == recordNotFound
}

// ConnectionError reports a request that got no HTTP response: a DNS, TCP or
// TLS failure, a timeout or a canceled context. Err is the underlying error.
type ConnectionError struct {
	Err error
}

func (e *ConnectionError) Error() string {
	if e.Timeout() {
		return "pocketalert: request timed out: " + e.Err.Error()
	}
	return "pocketalert: connection error: " + e.Err.Error()
}

func (e *ConnectionError) Unwrap() error { return e.Err }

// Timeout reports whether the request failed because a deadline passed.
func (e *ConnectionError) Timeout() bool {
	if errors.Is(e.Err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(e.Err, &netErr) && netErr.Timeout()
}

func asAPIError(err error) (*APIError, bool) {
	var apiErr *APIError
	ok := errors.As(err, &apiErr)
	return apiErr, ok
}

// IsNotFound reports whether err is a 404, or a 500 whose error is
// "record not found" (how the API currently answers some missing resources).
func IsNotFound(err error) bool {
	e, ok := asAPIError(err)
	return ok && (e.StatusCode == http.StatusNotFound || e.isRecordNotFound())
}

// IsUnauthorized reports whether err is a 401: missing, malformed or revoked
// credentials.
func IsUnauthorized(err error) bool {
	e, ok := asAPIError(err)
	return ok && e.StatusCode == http.StatusUnauthorized
}

// IsPermissionDenied reports whether err is a 403: the feature is not on the
// current plan, or a plan limit was reached.
func IsPermissionDenied(err error) bool {
	e, ok := asAPIError(err)
	return ok && e.StatusCode == http.StatusForbidden
}

// IsConflict reports whether err is a 409, for example canceling a scheduled
// message that was already sent.
func IsConflict(err error) bool {
	e, ok := asAPIError(err)
	return ok && e.StatusCode == http.StatusConflict
}

// IsRateLimited reports whether err is a 429. The APIError carries Limit,
// Used, ResetsAt and RetryAfter.
func IsRateLimited(err error) bool {
	e, ok := asAPIError(err)
	return ok && e.StatusCode == http.StatusTooManyRequests
}

func parseRetryAfter(h http.Header) (time.Duration, bool) {
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
		if secs < 0 {
			return 0, false
		}
		const maxSecs = int64(365 * 24 * time.Hour / time.Second)
		return time.Duration(min(secs, maxSecs)) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0), true
	}
	return 0, false
}
