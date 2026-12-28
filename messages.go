package pocketalert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// MessagesService sends and manages push notifications.
type MessagesService service

// SendMessageParams are the parameters of MessagesService.Send. Title and
// Message are required; zero values of the other fields are omitted.
type SendMessageParams struct {
	Title   string
	Message string
	// ApplicationID is an application TID.
	ApplicationID string
	// DeviceID is a device TID, or "all". Empty reaches every device.
	DeviceID string
	Level    Level
	// Actions holds up to 3 action buttons.
	Actions []Action
	// SendAt schedules delivery, at most 30 days ahead. It is sent
	// as RFC 3339. Mutually exclusive with Delay.
	SendAt time.Time
	// Delay schedules delivery after a relative delay, truncated
	// to whole seconds. Mutually exclusive with SendAt.
	Delay time.Duration
	// Image is an image to attach (paid plans), given as an http(s) URL to
	// download, a data URL or base64.
	Image string
	// ImageFile uploads an image (paid plans, max 10 MB). When set, the request
	// is sent as multipart/form-data. The reader is read to the end, not closed.
	ImageFile io.Reader
	// ImageFileName is the file name of ImageFile. It defaults to the name of
	// an *os.File, else to "image" with an extension matching the content.
	ImageFileName string
	// IdempotencyKey is sent as the Idempotency-Key header. When empty, a
	// random UUID is generated per call and reused across its retries.
	IdempotencyKey string
}

// SendResult is the outcome of MessagesService.Send.
//
// The API answers with one of two shapes, merged here: a message delivered
// immediately (Scheduled is false; CreatedAt is set) or one stored for later
// delivery because SendAt or Delay is in the future (Scheduled is true;
// Status, DeliverAt, DeliverAtUTC and TZ are set).
type SendResult struct {
	TID       string `json:"tid"`
	Scheduled bool   `json:"scheduled"`
	Title     string `json:"title"`
	Message   string `json:"message"`
	// Priority is the level the server resolved and plan-gated, from -2
	// (silent) to 2 (critical).
	Priority int `json:"priority"`
	// Application is the application name, when one was set.
	Application string `json:"application,omitempty"`
	// Device is the device name, when one device was targeted.
	Device     string      `json:"device,omitempty"`
	Actions    []Action    `json:"actions,omitempty"`
	Attachment *Attachment `json:"attachment,omitempty"`
	// CreatedAt is a display time (DD.MM.YYYY HH:MM:SS, account timezone);
	// immediate messages only.
	CreatedAt string `json:"created_at,omitempty"`

	// Status is "pending"; scheduled messages only.
	Status ScheduledStatus `json:"status,omitempty"`
	// DeliverAt is a display time in TZ; scheduled messages only.
	DeliverAt string `json:"deliver_at,omitempty"`
	// DeliverAtUTC is RFC 3339; scheduled messages only.
	DeliverAtUTC string `json:"deliver_at_utc,omitempty"`
	// TZ is the account timezone, e.g. "Europe/Berlin"; scheduled messages only.
	TZ string `json:"tz,omitempty"`
}

// Message is a stored notification.
type Message struct {
	TID     string `json:"tid"`
	Title   string `json:"title"`
	Message string `json:"message"`
	// Application is the application name, empty when none.
	Application string `json:"application"`
	// Device is the device name, "All devices", or empty.
	Device string `json:"device"`
	IsRead bool   `json:"is_read"`
	// Priority is the resolved level, from -2 (silent) to 2 (critical).
	Priority     int         `json:"priority"`
	WasScheduled bool        `json:"was_scheduled"`
	Actions      []Action    `json:"actions,omitempty"`
	Attachment   *Attachment `json:"attachment,omitempty"`
	// Question is set only on messages created by Questions.Create or Client.Ask.
	Question *MessageQuestion `json:"question,omitempty"`
	// CreatedAt is a display time (DD.MM.YYYY HH:MM:SS, account timezone).
	CreatedAt string `json:"created_at"`
}

// MessageQuestion is the outcome of the question a message carries. Read it
// from here, not from the message text: whoever sends a message writes its text.
type MessageQuestion struct {
	// TID is the question TID, for QuestionsService.Get.
	TID    string         `json:"tid"`
	Status QuestionStatus `json:"status"`
	// Answer is nil until the question is answered, or expires with a
	// default answer.
	Answer *QuestionAnswer `json:"answer"`
	// AnsweredAt is RFC 3339, empty while unanswered.
	AnsweredAt string `json:"answered_at"`
	// ExpiresAt is RFC 3339.
	ExpiresAt string `json:"expires_at"`
}

// MessagePage is one page of MessagesService.List.
type MessagePage struct {
	Data []Message `json:"data"`
	Meta PageMeta  `json:"meta"`
}

// PageMeta describes the position of a page.
type PageMeta struct {
	Total      int  `json:"total"`
	HasMore    bool `json:"has_more"`
	NextOffset int  `json:"next_offset"`
}

// ListMessagesParams are the parameters of MessagesService.List and
// MessagesService.Iter. Zero values are omitted.
type ListMessagesParams struct {
	Offset int
	// Size is the page size (server default 1000).
	Size int
	// Sort defaults to SortDesc (newest first).
	Sort SortOrder
	// DeviceID limits results to messages targeted at this device TID.
	DeviceID string
}

// MessageStat is the message count of one day in the account timezone.
type MessageStat struct {
	// Date is YYYY-MM-DD.
	Date  string `json:"date"`
	Count int    `json:"count"`
}

// MessageUsage is today's usage against the daily message limit.
type MessageUsage struct {
	// Used is the number of messages accepted today (UTC day).
	Used int `json:"used"`
	// Limit is the daily limit; nil when unlimited.
	Limit     *int `json:"limit"`
	Unlimited bool `json:"unlimited"`
	// Rejected is the number of requests rejected today by the limit.
	Rejected int `json:"rejected"`
	// ResetsAt is RFC 3339.
	ResetsAt string `json:"resets_at"`
}

// Send delivers a notification to every device on the account, or to one
// device when DeviceID is set. With SendAt or Delay in the future the message
// is stored and delivered later.
//
// Send is not retried on network errors or 5xx responses, because the API
// cannot yet deduplicate a repeated request; it is retried on 429 with a
// short Retry-After, since a rejected request stored nothing.
func (s *MessagesService) Send(ctx context.Context, params SendMessageParams) (*SendResult, error) {
	var (
		r   *request
		err error
	)
	if params.ImageFile != nil {
		r, err = params.multipartRequest()
	} else {
		r, err = newJSONRequest(http.MethodPost, "/v1/messages", params.jsonBody())
	}
	if err != nil {
		return nil, err
	}

	key := params.IdempotencyKey
	if key == "" {
		if key, err = newIdempotencyKey(); err != nil {
			return nil, err
		}
	}
	r.header = http.Header{"Idempotency-Key": {key}}

	var out SendResult
	if err := s.client.do(ctx, r, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type sendMessageBody struct {
	Title         string   `json:"title"`
	Message       string   `json:"message"`
	ApplicationID string   `json:"application_id,omitempty"`
	DeviceID      string   `json:"device_id,omitempty"`
	Level         Level    `json:"level,omitempty"`
	Actions       []Action `json:"actions,omitempty"`
	SendAt        string   `json:"send_at,omitempty"`
	Delay         string   `json:"delay,omitempty"`
	Image         string   `json:"image,omitempty"`
}

func (p SendMessageParams) jsonBody() sendMessageBody {
	return sendMessageBody{
		Title:         p.Title,
		Message:       p.Message,
		ApplicationID: p.ApplicationID,
		DeviceID:      p.DeviceID,
		Level:         p.Level,
		Actions:       p.Actions,
		SendAt:        formatSendAt(p.SendAt),
		Delay:         formatDelay(p.Delay),
		Image:         p.Image,
	}
}

func formatSendAt(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}

func formatDelay(d time.Duration) string {
	if d == 0 {
		return ""
	}
	return strconv.FormatInt(int64(d/time.Second), 10)
}

var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

func (p SendMessageParams) multipartRequest() (*request, error) {
	if p.Image != "" {
		return nil, fmt.Errorf("%w: set Image or ImageFile, not both", ErrInvalidParams)
	}
	data, err := io.ReadAll(p.ImageFile)
	if err != nil {
		return nil, fmt.Errorf("pocketalert: read image: %w", err)
	}

	var actions string
	if len(p.Actions) > 0 {
		encoded, err := json.Marshal(p.Actions)
		if err != nil {
			return nil, fmt.Errorf("pocketalert: encode actions: %w", err)
		}
		actions = string(encoded)
	}

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := []struct {
		name, value string
		required    bool
	}{
		{"title", p.Title, true},
		{"message", p.Message, true},
		{"application_id", p.ApplicationID, false},
		{"device_id", p.DeviceID, false},
		{"level", string(p.Level), false},
		{"actions", actions, false},
		{"send_at", formatSendAt(p.SendAt), false},
		{"delay", formatDelay(p.Delay), false},
	}
	for _, f := range fields {
		if f.value == "" && !f.required {
			continue
		}
		if err := w.WriteField(f.name, f.value); err != nil {
			return nil, fmt.Errorf("pocketalert: build multipart body: %w", err)
		}
	}

	contentType := http.DetectContentType(data)
	name := p.imageFileName(contentType)
	if contentType == "application/octet-stream" {
		if byExt := mime.TypeByExtension(filepath.Ext(name)); byExt != "" {
			contentType = byExt
		}
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image"; filename="%s"`, quoteEscaper.Replace(name)))
	h.Set("Content-Type", contentType)
	part, err := w.CreatePart(h)
	if err == nil {
		_, err = part.Write(data)
	}
	if err == nil {
		err = w.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("pocketalert: build multipart body: %w", err)
	}

	return &request{
		method:      http.MethodPost,
		path:        "/v1/messages",
		body:        buf.Bytes(),
		contentType: w.FormDataContentType(),
	}, nil
}

func (p SendMessageParams) imageFileName(contentType string) string {
	if p.ImageFileName != "" {
		return p.ImageFileName
	}
	if f, ok := p.ImageFile.(interface{ Name() string }); ok && f.Name() != "" {
		return filepath.Base(f.Name())
	}
	switch contentType {
	case "image/png":
		return "image.png"
	case "image/jpeg":
		return "image.jpg"
	case "image/gif":
		return "image.gif"
	case "image/webp":
		return "image.webp"
	}
	return "image"
}

// List returns one page of messages, newest first by default. params may be
// nil.
func (s *MessagesService) List(ctx context.Context, params *ListMessagesParams) (*MessagePage, error) {
	var out MessagePage
	if err := s.client.get(ctx, "/v2/messages", params.query(), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (p *ListMessagesParams) query() url.Values {
	q := url.Values{}
	if p == nil {
		return q
	}
	if p.Offset != 0 {
		q.Set("offset", strconv.Itoa(p.Offset))
	}
	if p.Size != 0 {
		q.Set("size", strconv.Itoa(p.Size))
	}
	if p.Sort != "" {
		q.Set("sort", string(p.Sort))
	}
	if p.DeviceID != "" {
		q.Set("tid", p.DeviceID)
	}
	return q
}

// Iter returns an iterator over all messages matching params, fetching pages
// as needed. params may be nil; its Offset is where iteration starts.
//
//	it := client.Messages.Iter(ctx, nil)
//	for it.Next() {
//		m := it.Message()
//		// ...
//	}
//	if err := it.Err(); err != nil {
//		// ...
//	}
func (s *MessagesService) Iter(ctx context.Context, params *ListMessagesParams) *MessageIterator {
	it := &MessageIterator{svc: s, ctx: ctx}
	if params != nil {
		it.params = *params
	}
	return it
}

// MessageIterator walks the pages of MessagesService.List. It is not safe for
// concurrent use.
type MessageIterator struct {
	svc    *MessagesService
	ctx    context.Context
	params ListMessagesParams
	page   []Message
	idx    int
	cur    Message
	done   bool
	err    error
}

// Next advances to the next message. It returns false when there are no more
// messages or a request failed; check Err afterwards.
func (it *MessageIterator) Next() bool {
	for it.idx >= len(it.page) {
		if it.done || it.err != nil {
			return false
		}
		page, err := it.svc.List(it.ctx, &it.params)
		if err != nil {
			it.err = err
			return false
		}
		it.page, it.idx = page.Data, 0
		// A server that does not advance next_offset would loop forever.
		if !page.Meta.HasMore || len(page.Data) == 0 || page.Meta.NextOffset <= it.params.Offset {
			it.done = true
		} else {
			it.params.Offset = page.Meta.NextOffset
		}
	}
	it.cur = it.page[it.idx]
	it.idx++
	return true
}

// Message returns the current message. Call it after Next returns true.
func (it *MessageIterator) Message() Message { return it.cur }

// Err returns the error that stopped iteration, if any.
func (it *MessageIterator) Err() error { return it.err }

// Get returns one message. The server marks it as read.
func (s *MessagesService) Get(ctx context.Context, tid string) (*Message, error) {
	path, err := tidPath("/v1/messages/%s", tid)
	if err != nil {
		return nil, err
	}
	var out Message
	if err := s.client.get(ctx, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete deletes a message and its attachment.
func (s *MessagesService) Delete(ctx context.Context, tid string) error {
	// DELETE /v1/messages/bulk deletes every message on the account, and the
	// server redirects the same path with a slash at the end to it.
	for _, part := range strings.Split(tid, "/") {
		if strings.TrimSpace(part) == "bulk" {
			return fmt.Errorf("%w: %q is not a message tid", ErrInvalidParams, tid)
		}
	}
	path, err := tidPath("/v1/messages/%s", tid)
	if err != nil {
		return err
	}
	return s.client.do(ctx, &request{method: http.MethodDelete, path: path}, nil)
}

// MarkRead marks a message as read.
func (s *MessagesService) MarkRead(ctx context.Context, tid string) error {
	path, err := tidPath("/v1/messages/%s", tid)
	if err != nil {
		return err
	}
	return s.client.sendJSON(ctx, http.MethodPut, path, map[string]bool{"is_read": true}, nil)
}

// MarkAllRead marks every message on the account as read.
func (s *MessagesService) MarkAllRead(ctx context.Context) error {
	return s.client.do(ctx, &request{method: http.MethodPut, path: "/v1/messages/read-all"}, nil)
}

// Stats returns message counts per day in the account timezone.
func (s *MessagesService) Stats(ctx context.Context) ([]MessageStat, error) {
	var out []MessageStat
	if err := s.client.get(ctx, "/v1/messages/stat", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Usage returns today's usage against the daily message limit.
func (s *MessagesService) Usage(ctx context.Context) (*MessageUsage, error) {
	var out MessageUsage
	if err := s.client.get(ctx, "/v1/messages/usage", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
