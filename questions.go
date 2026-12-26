package pocketalert

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	// Proxies in front of the API cut requests held open much longer than
	// this, so Ask never asks the server to wait more per request.
	defaultAskWaitSlice = 25 * time.Second
	defaultAskPollGap   = time.Second

	longPollMargin       = 15 * time.Second
	defaultQuestionTTL   = time.Hour
	questionExpiryGrace  = 30 * time.Second
	cancelQuestionBudget = 5 * time.Second
	// Bounds the create, which ignores the caller's ctx (see Ask).
	askCreateBudget = time.Minute
)

var (
	// ErrQuestionTimeout is wrapped by the *QuestionError Ask returns when the
	// question expired without an answer or default answer.
	ErrQuestionTimeout = errors.New("pocketalert: question expired without an answer")

	// ErrQuestionCancelled is wrapped by the *QuestionError Ask returns when the
	// question was cancelled before it was answered.
	ErrQuestionCancelled = errors.New("pocketalert: question was cancelled")
)

// QuestionError is returned by Client.Ask when a question closes without an
// answer. Err is ErrQuestionTimeout or ErrQuestionCancelled; use errors.Is.
type QuestionError struct {
	Err error
	// Question is the last state of the question.
	Question *Question
}

func (e *QuestionError) Error() string {
	if e.Question == nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("%s (tid %s)", e.Err.Error(), e.Question.TID)
}

func (e *QuestionError) Unwrap() error { return e.Err }

// QuestionsService asks questions that are answered with the buttons of a
// push notification (approvals).
type QuestionsService service

// QuestionStatus is the state of a question.
type QuestionStatus string

// Question states.
const (
	QuestionStatusPending   QuestionStatus = "pending"
	QuestionStatusAnswered  QuestionStatus = "answered"
	QuestionStatusExpired   QuestionStatus = "expired"
	QuestionStatusCancelled QuestionStatus = "cancelled"
)

// QuestionOption is an answer button. In CreateQuestionParams only Label is
// required; ID defaults to the label. Responses carry only ID and Label.
type QuestionOption struct {
	// ID is reported as QuestionAnswer.Option.
	ID    string `json:"id,omitempty"`
	Label string `json:"label"`
	// Auth requires unlocking the phone to press the button.
	Auth bool `json:"auth,omitempty"`
	// Destructive shows the button in red.
	Destructive bool `json:"destructive,omitempty"`
}

// QuestionAnswer is how a question was answered. Fields the API reports as
// null are empty strings.
type QuestionAnswer struct {
	// Option is the ID of the pressed option.
	Option string `json:"option"`
	Label  string `json:"label"`
	// Text is the text reply.
	Text string `json:"text"`
	// Default is true when the question expired and this is its default answer.
	Default bool `json:"default"`
}

// Question is a question sent to the phone and its answer.
type Question struct {
	TID       string           `json:"tid"`
	Status    QuestionStatus   `json:"status"`
	Question  string           `json:"question"`
	Options   []QuestionOption `json:"options"`
	AllowText bool             `json:"allow_text"`
	// DefaultAnswer is the option ID applied if the question expires.
	DefaultAnswer string `json:"default_answer,omitempty"`
	// Answer is nil until the question is answered, or expires with a
	// default answer.
	Answer *QuestionAnswer `json:"answer"`
	// AnsweredAt is RFC 3339, empty while unanswered.
	AnsweredAt string `json:"answered_at"`
	// ExpiresAt is RFC 3339.
	ExpiresAt string `json:"expires_at"`
	// CreatedAt is RFC 3339 (unlike messages, not a display time).
	CreatedAt string `json:"created_at"`
	// MessageTID is the TID of the push notification carrying the question.
	MessageTID string `json:"message_tid"`
	// CallbackSecret signs the CallbackURL request; only in the Create
	// response, when CallbackURL was given.
	CallbackSecret string `json:"callback_secret,omitempty"`
}

// CreateQuestionParams are the parameters of QuestionsService.Create and
// Client.Ask. Question is required; zero values of the other fields are
// omitted. Without Options and AllowText the buttons are Approve ("approve")
// and Deny ("deny").
type CreateQuestionParams struct {
	Question string
	Title    string
	// Details is extra text shown under the question.
	Details string
	// Options holds up to 3 buttons, the text field included.
	Options []QuestionOption
	// AllowText adds a text reply field.
	AllowText       bool
	TextPlaceholder string
	// DefaultAnswer is an option ID reported as the answer if the question
	// expires.
	DefaultAnswer string
	// Timeout is how long the question stays open, 30s to 24h (server default
	// 1h). It is truncated to whole seconds.
	Timeout time.Duration
	// Wait holds the request open up to this long (max 15m) for the answer.
	// It is truncated to whole seconds. Client.Ask ignores it.
	Wait          time.Duration
	ApplicationID string
	DeviceID      string
	Level         Level
	// CallbackURL is POSTed the question once it closes, signed with
	// Question.CallbackSecret.
	CallbackURL string
}

type createQuestionBody struct {
	Question        string           `json:"question"`
	Title           string           `json:"title,omitempty"`
	Details         string           `json:"details,omitempty"`
	Options         []QuestionOption `json:"options,omitempty"`
	AllowText       bool             `json:"allow_text,omitempty"`
	TextPlaceholder string           `json:"text_placeholder,omitempty"`
	DefaultAnswer   string           `json:"default_answer,omitempty"`
	Timeout         int64            `json:"timeout,omitempty"`
	Wait            int64            `json:"wait,omitempty"`
	ApplicationID   string           `json:"application_id,omitempty"`
	DeviceID        string           `json:"device_id,omitempty"`
	Level           Level            `json:"level,omitempty"`
	CallbackURL     string           `json:"callback_url,omitempty"`
}

func (p CreateQuestionParams) jsonBody() createQuestionBody {
	return createQuestionBody{
		Question:        p.Question,
		Title:           p.Title,
		Details:         p.Details,
		Options:         p.Options,
		AllowText:       p.AllowText,
		TextPlaceholder: p.TextPlaceholder,
		DefaultAnswer:   p.DefaultAnswer,
		Timeout:         int64(p.Timeout / time.Second),
		Wait:            int64(p.Wait / time.Second),
		ApplicationID:   p.ApplicationID,
		DeviceID:        p.DeviceID,
		Level:           p.Level,
		CallbackURL:     p.CallbackURL,
	}
}

// GetQuestionParams are the parameters of QuestionsService.Get.
type GetQuestionParams struct {
	// Wait holds the request open up to this long (max 15m) while the
	// question is pending. It is truncated to whole seconds.
	Wait time.Duration
}

// ListQuestionsParams are the parameters of QuestionsService.List.
type ListQuestionsParams struct {
	// Status filters by state.
	Status QuestionStatus
}

// Create sends a question to the phone. Its Status is QuestionStatusPending
// unless it was answered within Wait. It counts against the daily message
// limit.
//
// Like MessagesService.Send, Create is not retried on network errors or 5xx
// responses, because a repeated request would send a second push.
func (s *QuestionsService) Create(ctx context.Context, params CreateQuestionParams) (*Question, error) {
	r, err := newJSONRequest(http.MethodPost, "/v1/ask", params.jsonBody())
	if err != nil {
		return nil, err
	}
	r.timeout = longPollTimeout(params.Wait)
	var out Question
	if err := s.client.do(ctx, r, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Get returns a question and its answer. With params.Wait the request is
// held open while the question is pending. params may be nil.
func (s *QuestionsService) Get(ctx context.Context, tid string, params *GetQuestionParams) (*Question, error) {
	path, err := tidPath("/v1/ask/%s", tid)
	if err != nil {
		return nil, err
	}
	r := &request{method: http.MethodGet, path: path}
	if params != nil && params.Wait >= time.Second {
		r.query = url.Values{"wait": {strconv.FormatInt(int64(params.Wait/time.Second), 10)}}
		r.timeout = longPollTimeout(params.Wait)
	}
	var out Question
	if err := s.client.do(ctx, r, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// List returns the 50 newest questions. params may be nil.
func (s *QuestionsService) List(ctx context.Context, params *ListQuestionsParams) ([]Question, error) {
	q := url.Values{}
	if params != nil && params.Status != "" {
		q.Set("status", string(params.Status))
	}
	var out []Question
	if err := s.client.get(ctx, "/v1/ask", q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Cancel cancels a pending question and removes its push from the phone. A
// question that is already closed is returned unchanged.
func (s *QuestionsService) Cancel(ctx context.Context, tid string) (*Question, error) {
	path, err := tidPath("/v1/ask/%s/cancel", tid)
	if err != nil {
		return nil, err
	}
	var out Question
	if err := s.client.do(ctx, &request{method: http.MethodPost, path: path}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func longPollTimeout(wait time.Duration) time.Duration {
	if wait < time.Second {
		return 0
	}
	return wait.Truncate(time.Second) + longPollMargin
}

// Ask sends a question to the phone and blocks until it is answered.
//
// It returns the question when it is answered, or when it expired with a
// default answer (Answer.Default is true). It returns a *QuestionError
// wrapping ErrQuestionTimeout when the question expired without an answer
// and ErrQuestionCancelled when it was cancelled.
//
// The answer is awaited with long-polls of at most 25s; network errors, 5xx
// and 429 responses while polling are retried until the question's Timeout
// (default 1h) plus 30s of grace has passed. params.Wait is ignored.
//
// When ctx is canceled or its deadline passes, Ask cancels the question so
// its push disappears from the phone (best effort) and returns an error for
// which errors.Is(err, ctx.Err()) is true.
func (c *Client) Ask(ctx context.Context, params CreateQuestionParams) (*Question, error) {
	ttl := params.Timeout
	if ttl <= 0 {
		ttl = defaultQuestionTTL
	}
	deadline := time.Now().Add(ttl + c.askGrace)

	// Created without waiting and without the caller's cancellation: a ctx
	// cancelled while the create is in flight would leave a question on the
	// phone whose id we never learn. Long waits happen only in the polls.
	params.Wait = 0
	createCtx, cancelCreate := context.WithTimeout(context.WithoutCancel(ctx), askCreateBudget)
	q, err := c.Questions.Create(createCtx, params)
	cancelCreate()
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil && q.Status == QuestionStatusPending {
		return nil, c.abortQuestion(ctx, q.TID, ctx.Err())
	}

	lastPoll := time.Now()
	for q.Status == QuestionStatusPending {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return c.giveUpQuestion(ctx, q)
		}
		if gap := c.askPollGap - time.Since(lastPoll); gap > 0 {
			if err := c.sleep(ctx, gap); err != nil {
				return nil, c.abortQuestion(ctx, q.TID, err)
			}
		}

		wait := time.Duration(math.Ceil(min(c.askWaitSlice, remaining).Seconds())) * time.Second
		lastPoll = time.Now()
		next, err := c.Questions.Get(ctx, q.TID, &GetQuestionParams{Wait: wait})
		switch {
		case ctx.Err() != nil:
			return nil, c.abortQuestion(ctx, q.TID, err)
		case err == nil:
			q = next
		case !isTransient(err):
			return nil, err
		default:
			if apiErr, ok := asAPIError(err); ok && apiErr.RetryAfter > 0 {
				if err := c.sleep(ctx, min(apiErr.RetryAfter, maxRetryAfter)); err != nil {
					return nil, c.abortQuestion(ctx, q.TID, err)
				}
			}
		}
	}

	switch q.Status {
	case QuestionStatusAnswered:
		return q, nil
	case QuestionStatusExpired:
		if q.Answer != nil {
			return q, nil
		}
		return nil, &QuestionError{Err: ErrQuestionTimeout, Question: q}
	case QuestionStatusCancelled:
		return nil, &QuestionError{Err: ErrQuestionCancelled, Question: q}
	default:
		return nil, fmt.Errorf("pocketalert: question %s has unknown status %q", q.TID, q.Status)
	}
}

// giveUpQuestion runs when Ask's own deadline passes with the question open:
// it takes the question back so the phone stops offering it, and keeps an
// answer that arrived between the last poll and the cancel.
func (c *Client) giveUpQuestion(ctx context.Context, q *Question) (*Question, error) {
	cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelQuestionBudget)
	defer cancel()
	if closed, err := c.Questions.Cancel(cancelCtx, q.TID); err == nil && closed != nil {
		if closed.Status != QuestionStatusPending && closed.Answer != nil {
			return closed, nil
		}
		q = closed
	}
	return nil, &QuestionError{Err: ErrQuestionTimeout, Question: q}
}

// abortQuestion cancels the question on a context the caller already gave up
// on, so the push does not linger on the phone, and returns the abort error.
func (c *Client) abortQuestion(ctx context.Context, tid string, err error) error {
	cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelQuestionBudget)
	defer cancel()
	_, _ = c.Questions.Cancel(cancelCtx, tid)

	if err == nil || !errors.Is(err, ctx.Err()) {
		return ctx.Err()
	}
	return err
}

func isTransient(err error) bool {
	var connErr *ConnectionError
	if errors.As(err, &connErr) {
		return true
	}
	apiErr, ok := asAPIError(err)
	if !ok {
		return false
	}
	if apiErr.isRecordNotFound() {
		return false
	}
	return apiErr.StatusCode == http.StatusTooManyRequests || apiErr.StatusCode >= 500
}
