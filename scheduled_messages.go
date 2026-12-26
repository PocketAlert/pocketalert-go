package pocketalert

import (
	"context"
	"net/http"
	"net/url"
)

// ScheduledMessagesService manages messages waiting for delayed delivery.
type ScheduledMessagesService service

// ScheduledStatus is the state of a scheduled message.
type ScheduledStatus string

// Scheduled message states.
const (
	ScheduledStatusPending  ScheduledStatus = "pending"
	ScheduledStatusSending  ScheduledStatus = "sending"
	ScheduledStatusSent     ScheduledStatus = "sent"
	ScheduledStatusCanceled ScheduledStatus = "canceled"
	ScheduledStatusFailed   ScheduledStatus = "failed"
	// ScheduledStatusAll is a list filter only: messages in every state.
	ScheduledStatusAll ScheduledStatus = "all"
)

// ScheduledMessage is a message stored for delayed delivery.
type ScheduledMessage struct {
	TID     string `json:"tid"`
	Title   string `json:"title"`
	Message string `json:"message"`
	// Priority is the resolved level, from -2 (silent) to 2 (critical).
	Priority int             `json:"priority"`
	Status   ScheduledStatus `json:"status"`
	// DeliverAt is a display time (DD.MM.YYYY HH:MM:SS, account timezone).
	DeliverAt string `json:"deliver_at"`
	// DeliverAtUTC is RFC 3339.
	DeliverAtUTC string `json:"deliver_at_utc"`
	// TZ is the timezone the message was scheduled in.
	TZ          string   `json:"tz"`
	Application string   `json:"application"`
	Device      string   `json:"device"`
	Actions     []Action `json:"actions,omitempty"`
	// CreatedAt is a display time (DD.MM.YYYY HH:MM:SS, account timezone).
	CreatedAt string `json:"created_at"`
}

// ListScheduledMessagesParams are the parameters of
// ScheduledMessagesService.List.
type ListScheduledMessagesParams struct {
	// Status filters by state; the server default is ScheduledStatusPending.
	// Use ScheduledStatusAll for every state.
	Status ScheduledStatus
}

// List returns scheduled messages, soonest first. params may be nil.
func (s *ScheduledMessagesService) List(ctx context.Context, params *ListScheduledMessagesParams) ([]ScheduledMessage, error) {
	q := url.Values{}
	if params != nil && params.Status != "" {
		q.Set("status", string(params.Status))
	}
	var out []ScheduledMessage
	if err := s.client.get(ctx, "/v1/messages/scheduled", q, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Cancel cancels a pending scheduled message. A message that was already sent
// or canceled yields an error for which IsConflict is true.
func (s *ScheduledMessagesService) Cancel(ctx context.Context, tid string) error {
	path, err := tidPath("/v1/messages/scheduled/%s", tid)
	if err != nil {
		return err
	}
	return s.client.do(ctx, &request{method: http.MethodDelete, path: path}, nil)
}
