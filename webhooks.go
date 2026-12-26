package pocketalert

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// WebhooksService manages inbound webhook receivers that turn third-party
// payloads into notifications.
type WebhooksService service

// Webhook is an inbound receiver. Third-party services post JSON to
// https://p4a.me/wh/{URL}.
type Webhook struct {
	TID  string `json:"tid"`
	Name string `json:"name"`
	// URL is the slug of the inbound URL https://p4a.me/wh/{URL}.
	URL            string `json:"url"`
	ApplicationTID string `json:"application_tid"`
	DeviceTID      string `json:"device_tid"`
	// Message is the template; "*" forwards the whole payload.
	Message string `json:"message"`
	// Actions is the JSON-encoded actions template, empty when none.
	Actions string `json:"actions"`
	// DefaultLevel is the priority (-2..2); only Get returns it.
	DefaultLevel *int `json:"default_level"`
	// IsActive is false in the Create response, which omits it; new webhooks
	// are active.
	IsActive bool `json:"is_active"`
	// CreatedAt is a display time (DD.MM.YYYY HH:MM:SS, account timezone).
	CreatedAt string `json:"created_at"`
}

// CreateWebhookParams are the parameters of WebhooksService.Create. Name and
// Message are required; zero values of the other fields are omitted.
type CreateWebhookParams struct {
	Name string
	// Message is the template rendered from the incoming JSON: "*" outputs the
	// whole payload, %field.path% extracts values.
	Message string
	// URL is a custom slug; generated when empty.
	URL string
	// ApplicationID is an application TID.
	ApplicationID string
	// DeviceID is a device TID, or "all".
	DeviceID string
	// DefaultLevel is the priority (-2..2) of the notifications.
	DefaultLevel *int
	// Actions holds up to 3 action buttons; Label and Value may contain
	// %field.path% placeholders. The SDK JSON-encodes them.
	Actions []Action
	// ActionsJSON is a pre-encoded alternative to Actions.
	ActionsJSON string
}

// UpdateWebhookParams are the parameters of WebhooksService.Update. The
// server applies them on top of the stored webhook, so nil fields keep their
// current values. Name, Message and URL cannot be emptied (the server answers
// 400); String("") on ApplicationID or DeviceID detaches the application or
// device. The default level can only be set on create.
type UpdateWebhookParams struct {
	Name *string
	// Message is the template rendered from the incoming JSON.
	Message *string
	// URL is the slug of the inbound URL.
	URL *string
	// ApplicationID is an application TID.
	ApplicationID *string
	// DeviceID is a device TID, or "all".
	DeviceID *string
	// Actions replaces the action buttons when non-empty. The SDK JSON-encodes
	// them.
	Actions []Action
	// ActionsJSON is a pre-encoded alternative to Actions; String("") removes
	// every action.
	ActionsJSON *string
	IsActive    *bool
}

// WebhookRequestStatus is the outcome of a recorded inbound request.
type WebhookRequestStatus string

// Webhook request outcomes.
const (
	WebhookRequestStatusSuccess WebhookRequestStatus = "success"
	WebhookRequestStatusError   WebhookRequestStatus = "error"
)

// WebhookHistoryParams are the parameters of WebhooksService.History. Zero
// values are omitted.
type WebhookHistoryParams struct {
	// Page starts at 1.
	Page int
	// Per is the page size, up to 200 (server default 50).
	Per int
	// Status filters by outcome.
	Status WebhookRequestStatus
}

// WebhookHistory is one page of recorded inbound requests.
type WebhookHistory struct {
	Requests []WebhookRequest `json:"requests"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	Per      int              `json:"per"`
	// RetentionDays is how long requests are kept; 0 means unlimited.
	RetentionDays int            `json:"retention_days"`
	Webhook       WebhookSummary `json:"webhook"`
}

// WebhookSummary identifies the webhook of a WebhookHistory.
type WebhookSummary struct {
	TID      string `json:"tid"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	IsActive bool   `json:"is_active"`
}

// WebhookRequest is a recorded inbound request.
type WebhookRequest struct {
	ID              int64                `json:"id"`
	Method          string               `json:"method"`
	SourceIP        string               `json:"source_ip"`
	ContentType     string               `json:"content_type"`
	Query           string               `json:"query"`
	Headers         map[string]string    `json:"headers"`
	Body            string               `json:"body"`
	Size            int64                `json:"size"`
	Status          WebhookRequestStatus `json:"status"`
	ErrorCode       string               `json:"error_code"`
	RenderedMessage string               `json:"rendered_message"`
	MessageTID      string               `json:"message_tid"`
	Priority        *int                 `json:"priority"`
	DurationMS      int64                `json:"duration_ms"`
	// CreatedAt is a display time (DD.MM.YYYY HH:MM:SS, account timezone).
	CreatedAt string `json:"created_at"`
}

type createWebhookBody struct {
	Name          string `json:"name"`
	Message       string `json:"message"`
	URL           string `json:"url,omitempty"`
	ApplicationID string `json:"application_id,omitempty"`
	DeviceID      string `json:"device_id,omitempty"`
	DefaultLevel  *int   `json:"default_level,omitempty"`
	Actions       string `json:"actions,omitempty"`
}

type updateWebhookBody struct {
	Name          *string `json:"name,omitempty"`
	Message       *string `json:"message,omitempty"`
	URL           *string `json:"url,omitempty"`
	ApplicationID *string `json:"application_id,omitempty"`
	DeviceID      *string `json:"device_id,omitempty"`
	Actions       *string `json:"actions,omitempty"`
	IsActive      *bool   `json:"is_active,omitempty"`
}

var errActionsConflict = fmt.Errorf("%w: set Actions or ActionsJSON, not both", ErrInvalidParams)

func encodeActions(actions []Action) (string, error) {
	b, err := json.Marshal(actions)
	if err != nil {
		return "", fmt.Errorf("pocketalert: encode actions: %w", err)
	}
	return string(b), nil
}

// List returns all webhooks.
func (s *WebhooksService) List(ctx context.Context) ([]Webhook, error) {
	var out []Webhook
	if err := s.client.get(ctx, "/v1/webhooks", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns one webhook.
func (s *WebhooksService) Get(ctx context.Context, tid string) (*Webhook, error) {
	path, err := tidPath("/v1/webhooks/%s", tid)
	if err != nil {
		return nil, err
	}
	var out Webhook
	if err := s.client.get(ctx, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Create creates a webhook receiver.
func (s *WebhooksService) Create(ctx context.Context, params CreateWebhookParams) (*Webhook, error) {
	body := createWebhookBody{
		Name:          params.Name,
		Message:       params.Message,
		URL:           params.URL,
		ApplicationID: params.ApplicationID,
		DeviceID:      params.DeviceID,
		DefaultLevel:  params.DefaultLevel,
		Actions:       params.ActionsJSON,
	}
	if len(params.Actions) > 0 {
		if params.ActionsJSON != "" {
			return nil, errActionsConflict
		}
		var err error
		if body.Actions, err = encodeActions(params.Actions); err != nil {
			return nil, err
		}
	}
	var out Webhook
	if err := s.client.sendJSON(ctx, http.MethodPost, "/v1/webhooks", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Update changes the non-nil fields of a webhook; see UpdateWebhookParams.
func (s *WebhooksService) Update(ctx context.Context, tid string, params UpdateWebhookParams) error {
	path, err := tidPath("/v1/webhooks/%s", tid)
	if err != nil {
		return err
	}
	body := updateWebhookBody{
		Name:          params.Name,
		Message:       params.Message,
		URL:           params.URL,
		ApplicationID: params.ApplicationID,
		DeviceID:      params.DeviceID,
		Actions:       params.ActionsJSON,
		IsActive:      params.IsActive,
	}
	if len(params.Actions) > 0 {
		if params.ActionsJSON != nil {
			return errActionsConflict
		}
		encoded, err := encodeActions(params.Actions)
		if err != nil {
			return err
		}
		body.Actions = &encoded
	}
	return s.client.sendJSON(ctx, http.MethodPut, path, body, nil)
}

// Delete deletes a webhook and its history.
func (s *WebhooksService) Delete(ctx context.Context, tid string) error {
	path, err := tidPath("/v1/webhooks/%s", tid)
	if err != nil {
		return err
	}
	return s.client.do(ctx, &request{method: http.MethodDelete, path: path}, nil)
}

// History returns recorded inbound requests of a webhook, newest first.
// params may be nil.
func (s *WebhooksService) History(ctx context.Context, tid string, params *WebhookHistoryParams) (*WebhookHistory, error) {
	path, err := tidPath("/v1/webhooks/%s/history", tid)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if params != nil {
		if params.Page != 0 {
			q.Set("page", strconv.Itoa(params.Page))
		}
		if params.Per != 0 {
			q.Set("per", strconv.Itoa(params.Per))
		}
		if params.Status != "" {
			q.Set("status", string(params.Status))
		}
	}
	var out WebhookHistory
	if err := s.client.get(ctx, path, q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
