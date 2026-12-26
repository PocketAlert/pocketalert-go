package pocketalert

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func questionJSON(status, answer string) string {
	if answer == "" {
		answer = "null"
	}
	return fmt.Sprintf(`{"tid":"q1","status":%q,"question":"Deploy?","options":[{"id":"approve","label":"Approve"},{"id":"deny","label":"Deny"}],
		"allow_text":false,"answer":%s,"answered_at":null,"expires_at":"2026-12-20T11:00:00Z","created_at":"2026-12-20T10:00:00Z",
		"message_tid":"m1","unknown_field":1}`, status, answer)
}

const approveAnswer = `{"option":"approve","label":"Approve","text":null}`

func newAskEnv(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, attempt int), opts ...Option) *testEnv {
	t.Helper()
	env := newTestEnv(t, handler, opts...)
	env.client.askWaitSlice = 2 * time.Second
	env.client.askPollGap = time.Second
	return env
}

func TestQuestionEndpoints(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		response string
		call     func(c *Client) error
		method   string
		path     string
		query    string
		body     string
	}{
		{
			name: "Create", response: questionJSON("pending", ""),
			call: func(c *Client) error {
				q, err := c.Questions.Create(ctx, CreateQuestionParams{
					Question: "Deploy?", Title: "CI", Details: "v1.4.2",
					Options:   []QuestionOption{{ID: "approve", Label: "Approve", Auth: true}, {Label: "Deny", Destructive: true}},
					AllowText: true, TextPlaceholder: "Why?", DefaultAnswer: "deny",
					Timeout: 10 * time.Minute, Wait: 5 * time.Second,
					ApplicationID: "a1", DeviceID: "d1", Level: LevelHigh, CallbackURL: "https://example.com/cb",
				})
				return expect(err, q != nil && q.TID == "q1" && q.Status == QuestionStatusPending && q.Answer == nil && len(q.Options) == 2, q)
			},
			method: http.MethodPost, path: "/v1/ask",
			body: `{"question":"Deploy?","title":"CI","details":"v1.4.2",
				"options":[{"id":"approve","label":"Approve","auth":true},{"label":"Deny","destructive":true}],
				"allow_text":true,"text_placeholder":"Why?","default_answer":"deny","timeout":600,"wait":5,
				"application_id":"a1","device_id":"d1","level":"high","callback_url":"https://example.com/cb"}`,
		},
		{
			name: "Create minimal", response: questionJSON("pending", ""),
			call: func(c *Client) error {
				_, err := c.Questions.Create(ctx, CreateQuestionParams{Question: "Deploy?"})
				return err
			},
			method: http.MethodPost, path: "/v1/ask", body: `{"question":"Deploy?"}`,
		},
		{
			name: "Get", response: questionJSON("answered", approveAnswer),
			call: func(c *Client) error {
				q, err := c.Questions.Get(ctx, "q1", nil)
				return expect(err, q != nil && q.Answer != nil && q.Answer.Option == "approve" && q.Answer.Text == "", q)
			},
			method: http.MethodGet, path: "/v1/ask/q1",
		},
		{
			name: "Get wait", response: questionJSON("pending", ""),
			call: func(c *Client) error {
				_, err := c.Questions.Get(ctx, "q1", &GetQuestionParams{Wait: 20 * time.Second})
				return err
			},
			method: http.MethodGet, path: "/v1/ask/q1", query: "wait=20",
		},
		{
			name: "List", response: "[" + questionJSON("expired", "") + "]",
			call: func(c *Client) error {
				list, err := c.Questions.List(ctx, &ListQuestionsParams{Status: QuestionStatusExpired})
				return expect(err, len(list) == 1 && list[0].Status == QuestionStatusExpired, list)
			},
			method: http.MethodGet, path: "/v1/ask", query: "status=expired",
		},
		{
			name: "List default", response: `[]`,
			call: func(c *Client) error {
				_, err := c.Questions.List(ctx, nil)
				return err
			},
			method: http.MethodGet, path: "/v1/ask",
		},
		{
			name: "Cancel", response: questionJSON("cancelled", ""),
			call: func(c *Client) error {
				q, err := c.Questions.Cancel(ctx, "q1")
				return expect(err, q != nil && q.Status == QuestionStatusCancelled, q)
			},
			method: http.MethodPost, path: "/v1/ask/q1/cancel",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newTestEnv(t, respond(200, tc.response))
			if err := tc.call(env.client); err != nil {
				t.Fatal(err)
			}
			req := env.rec.last(t)
			if req.Method != tc.method || req.Path != tc.path {
				t.Errorf("request = %s %s, want %s %s", req.Method, req.Path, tc.method, tc.path)
			}
			if got := req.Query.Encode(); got != tc.query {
				t.Errorf("query = %q, want %q", got, tc.query)
			}
			if tc.body != "" {
				jsonEqual(t, req.Body, tc.body)
			}
		})
	}
}

func TestQuestionEmptyTID(t *testing.T) {
	env := newTestEnv(t, respond(200, `{}`))
	if _, err := env.client.Questions.Get(context.Background(), " ", nil); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("Get err = %v", err)
	}
	if _, err := env.client.Questions.Cancel(context.Background(), ""); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("Cancel err = %v", err)
	}
	if n := env.rec.count(); n != 0 {
		t.Errorf("requests = %d, want 0", n)
	}
}

func TestLongPollTimeout(t *testing.T) {
	for wait, want := range map[time.Duration]time.Duration{
		0:                       0,
		500 * time.Millisecond:  0,
		25 * time.Second:        40 * time.Second,
		1500 * time.Millisecond: 16 * time.Second,
	} {
		if got := longPollTimeout(wait); got != want {
			t.Errorf("longPollTimeout(%v) = %v, want %v", wait, got, want)
		}
	}
}

func TestLongPollRaisesAttemptTimeout(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		time.Sleep(150 * time.Millisecond)
		writeJSON(w, 200, questionJSON("pending", ""))
	}, WithTimeout(50*time.Millisecond), WithMaxRetries(0))

	if _, err := env.client.Questions.Get(context.Background(), "q1", nil); err == nil {
		t.Fatal("plain Get should hit the 50ms client timeout")
	}
	if _, err := env.client.Questions.Get(context.Background(), "q1", &GetQuestionParams{Wait: time.Second}); err != nil {
		t.Fatalf("long-poll Get should use wait+15s: %v", err)
	}
}

func TestAskAnsweredOnCreate(t *testing.T) {
	env := newAskEnv(t, respond(201, questionJSON("answered", approveAnswer)))
	q, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?", Wait: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if q.Answer == nil || q.Answer.Option != "approve" {
		t.Errorf("answer = %+v", q.Answer)
	}
	reqs := env.rec.all()
	if len(reqs) != 1 || reqs[0].Method != http.MethodPost || reqs[0].Path != "/v1/ask" {
		t.Fatalf("requests = %+v", reqs)
	}
	jsonEqual(t, reqs[0].Body, `{"question":"Deploy?"}`)
}

func TestAskPollsUntilAnswered(t *testing.T) {
	env := newAskEnv(t, func(w http.ResponseWriter, r *http.Request, attempt int) {
		switch {
		case r.Method == http.MethodPost:
			writeJSON(w, 201, questionJSON("pending", ""))
		case attempt < 4:
			writeJSON(w, 200, questionJSON("pending", ""))
		default:
			writeJSON(w, 200, questionJSON("answered", approveAnswer))
		}
	})
	q, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?"})
	if err != nil {
		t.Fatal(err)
	}
	if q.Status != QuestionStatusAnswered || q.Answer.Option != "approve" {
		t.Errorf("question = %+v", q)
	}

	reqs := env.rec.all()
	if len(reqs) != 4 {
		t.Fatalf("requests = %d, want 4", len(reqs))
	}
	for _, r := range reqs[1:] {
		if r.Method != http.MethodGet || r.Path != "/v1/ask/q1" || r.Query.Get("wait") != "2" {
			t.Errorf("poll = %s %s?%s", r.Method, r.Path, r.Query.Encode())
		}
	}
	// The test server answers at once, so every poll waits out the gap.
	if len(env.sleeps) != 3 {
		t.Errorf("sleeps = %v, want 3", env.sleeps)
	}
	for _, s := range env.sleeps {
		if s <= 0 || s > time.Second {
			t.Errorf("sleep = %v, want within (0, 1s]", s)
		}
	}
}

func TestAskExpiredWithDefaultAnswer(t *testing.T) {
	answer := `{"option":"deny","label":"Deny","text":null,"default":true}`
	env := newAskEnv(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		if r.Method == http.MethodPost {
			writeJSON(w, 201, questionJSON("pending", ""))
			return
		}
		writeJSON(w, 200, questionJSON("expired", answer))
	})
	q, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?", DefaultAnswer: "deny"})
	if err != nil {
		t.Fatal(err)
	}
	if q.Status != QuestionStatusExpired || q.Answer == nil || !q.Answer.Default || q.Answer.Option != "deny" {
		t.Errorf("question = %+v answer = %+v", q, q.Answer)
	}
}

func TestAskExpiredWithoutAnswer(t *testing.T) {
	env := newAskEnv(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		if r.Method == http.MethodPost {
			writeJSON(w, 201, questionJSON("pending", ""))
			return
		}
		writeJSON(w, 200, questionJSON("expired", ""))
	})
	_, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?"})
	var qErr *QuestionError
	if !errors.Is(err, ErrQuestionTimeout) || !errors.As(err, &qErr) || qErr.Question == nil || qErr.Question.TID != "q1" {
		t.Fatalf("err = %v", err)
	}
}

func TestAskCancelled(t *testing.T) {
	env := newAskEnv(t, respond(201, questionJSON("cancelled", "")))
	_, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?"})
	var qErr *QuestionError
	if !errors.Is(err, ErrQuestionCancelled) || !errors.As(err, &qErr) || qErr.Question.Status != QuestionStatusCancelled {
		t.Fatalf("err = %v", err)
	}
}

func TestAskKeepsPollingOnTransientErrors(t *testing.T) {
	env := newAskEnv(t, func(w http.ResponseWriter, r *http.Request, attempt int) {
		switch {
		case r.Method == http.MethodPost:
			writeJSON(w, 201, questionJSON("pending", ""))
		case attempt == 2:
			writeJSON(w, 503, `{"error":"unavailable"}`)
		case attempt == 3:
			w.Header().Set("Retry-After", "2")
			writeJSON(w, 429, `{"error":"slow down"}`)
		default:
			writeJSON(w, 200, questionJSON("answered", approveAnswer))
		}
	}, WithMaxRetries(0))
	q, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?"})
	if err != nil {
		t.Fatal(err)
	}
	if q.Status != QuestionStatusAnswered {
		t.Errorf("status = %s", q.Status)
	}
	if n := env.rec.count(); n != 4 {
		t.Errorf("requests = %d, want 4", n)
	}
	found := false
	for _, s := range env.sleeps {
		found = found || s == 2*time.Second
	}
	if !found {
		t.Errorf("sleeps = %v, want one honoring Retry-After 2s", env.sleeps)
	}
}

func TestAskPropagatesNonTransientPollError(t *testing.T) {
	env := newAskEnv(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		if r.Method == http.MethodPost {
			writeJSON(w, 201, questionJSON("pending", ""))
			return
		}
		writeJSON(w, 404, `{"error":"not found"}`)
	})
	_, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?"})
	if !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
	if n := env.rec.count(); n != 2 {
		t.Errorf("requests = %d, want 2", n)
	}
}

func TestAskCreateNotRetriedOn5xx(t *testing.T) {
	env := newAskEnv(t, respond(503, `{"error":"unavailable"}`))
	_, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 503 {
		t.Fatalf("err = %v", err)
	}
	if n := env.rec.count(); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

func TestAskAbortCancelsQuestion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env := newAskEnv(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/ask":
			writeJSON(w, 201, questionJSON("pending", ""))
		case "GET /v1/ask/q1":
			cancel()
			writeJSON(w, 200, questionJSON("pending", ""))
		case "POST /v1/ask/q1/cancel":
			writeJSON(w, 200, questionJSON("cancelled", ""))
		default:
			writeJSON(w, 404, `{"error":"unexpected"}`)
		}
	})
	_, err := env.client.Ask(ctx, CreateQuestionParams{Question: "Deploy?"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	last := env.rec.last(t)
	if last.Method != http.MethodPost || last.Path != "/v1/ask/q1/cancel" {
		t.Errorf("last request = %s %s, want the cancel", last.Method, last.Path)
	}
}

func TestAskAbortIgnoresCancelFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env := newAskEnv(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/ask":
			writeJSON(w, 201, questionJSON("pending", ""))
		case "GET /v1/ask/q1":
			cancel()
			writeJSON(w, 200, questionJSON("pending", ""))
		default:
			writeJSON(w, 500, `{"error":"boom"}`)
		}
	})
	_, err := env.client.Ask(ctx, CreateQuestionParams{Question: "Deploy?"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func deadlineEnv(t *testing.T, cancelReply string) *testEnv {
	t.Helper()
	env := newAskEnv(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/ask":
			writeJSON(w, 201, questionJSON("pending", ""))
		case "GET /v1/ask/q1":
			writeJSON(w, 200, questionJSON("pending", ""))
		case "POST /v1/ask/q1/cancel":
			writeJSON(w, 200, cancelReply)
		default:
			writeJSON(w, 404, `{"error":"unexpected"}`)
		}
	})
	env.client.askGrace = 0
	env.client.askPollGap = time.Millisecond
	return env
}

func TestAskDeadlineCancelsAndTimesOut(t *testing.T) {
	env := deadlineEnv(t, questionJSON("cancelled", ""))
	_, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?", Timeout: 50 * time.Millisecond})
	if !errors.Is(err, ErrQuestionTimeout) {
		t.Fatalf("err = %v, want ErrQuestionTimeout", err)
	}
	if last := env.rec.last(t); last.Path != "/v1/ask/q1/cancel" {
		t.Errorf("last request = %s %s, want the cancel", last.Method, last.Path)
	}
}

func TestAskDeadlineKeepsLateAnswer(t *testing.T) {
	env := deadlineEnv(t, questionJSON("answered", approveAnswer))
	q, err := env.client.Ask(context.Background(), CreateQuestionParams{Question: "Deploy?", Timeout: 50 * time.Millisecond})
	if err != nil || q.Answer == nil || q.Answer.Option != "approve" {
		t.Fatalf("q = %+v, err = %v; want the answer the cancel revealed", q, err)
	}
}

// A ctx cancelled while the create is in flight must still take the question
// back, or it stays on the phone and nobody knows its id.
func TestAskCancelDuringCreateCancelsQuestion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env := newAskEnv(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/ask":
			cancel()
			time.Sleep(50 * time.Millisecond)
			writeJSON(w, 201, questionJSON("pending", ""))
		case "POST /v1/ask/q1/cancel":
			writeJSON(w, 200, questionJSON("cancelled", ""))
		default:
			writeJSON(w, 404, `{"error":"unexpected"}`)
		}
	})
	_, err := env.client.Ask(ctx, CreateQuestionParams{Question: "Deploy?"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if last := env.rec.last(t); last.Path != "/v1/ask/q1/cancel" {
		t.Errorf("last request = %s %s, want the cancel", last.Method, last.Path)
	}
}
