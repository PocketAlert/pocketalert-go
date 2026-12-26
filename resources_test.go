package pocketalert

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestResourceEndpoints(t *testing.T) {
	ctx := context.Background()
	const (
		application = `{"tid":"a1","name":"CI","color":"#FF5733","default_level":1,"is_active":true,"created_at":"04.01.2025 09:12:08"}`
		device      = `{"tid":"d1","serial_number":"sn","name":"Work iPhone","is_active":true,"created_at":"04.01.2025 09:12:08"}`
		webhook     = `{"tid":"w1","name":"Grafana","url":"abc","application_tid":"a1","device_tid":"all","message":"*",
			"actions":"","default_level":1,"is_active":true,"created_at":"04.01.2025 09:12:08"}`
		apiKey  = `{"tid":"k1","name":"ci","token":"secret","is_active":true,"created_at":"04.01.2025 09:12:08"}`
		success = `{"data":"success"}`
	)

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
			name: "ScheduledMessages.List", response: `[{"tid":"s1","title":"T","message":"M","priority":0,"status":"sent",
				"deliver_at":"x","deliver_at_utc":"2026-10-01T09:00:00Z","tz":"UTC","application":"","device":"","created_at":"x"}]`,
			call: func(c *Client) error {
				list, err := c.ScheduledMessages.List(ctx, &ListScheduledMessagesParams{Status: ScheduledStatusAll})
				return expect(err, len(list) == 1 && list[0].Status == ScheduledStatusSent, list)
			},
			method: http.MethodGet, path: "/v1/messages/scheduled", query: "status=all",
		},
		{
			name: "ScheduledMessages.List default", response: `[]`,
			call: func(c *Client) error {
				_, err := c.ScheduledMessages.List(ctx, nil)
				return err
			},
			method: http.MethodGet, path: "/v1/messages/scheduled",
		},
		{
			name: "ScheduledMessages.Cancel", response: `{"message":"Scheduled message canceled"}`,
			call:   func(c *Client) error { return c.ScheduledMessages.Cancel(ctx, "s1") },
			method: http.MethodDelete, path: "/v1/messages/scheduled/s1",
		},
		{
			name: "Applications.List", response: "[" + application + "]",
			call: func(c *Client) error {
				list, err := c.Applications.List(ctx)
				return expect(err, len(list) == 1 && list[0].Color == "#FF5733" &&
					list[0].DefaultLevel != nil && *list[0].DefaultLevel == PriorityHigh, list)
			},
			method: http.MethodGet, path: "/v1/applications",
		},
		{
			name: "Applications.Get", response: application,
			call: func(c *Client) error {
				a, err := c.Applications.Get(ctx, "a1")
				return expect(err, a != nil && a.TID == "a1" && a.IsActive, a)
			},
			method: http.MethodGet, path: "/v1/applications/a1",
		},
		{
			name: "Applications.Create", response: application,
			call: func(c *Client) error {
				a, err := c.Applications.Create(ctx, CreateApplicationParams{
					Name: "CI", Color: "#FF5733", DefaultLevel: Int(PriorityDefault), IsActive: Bool(false),
				})
				return expect(err, a != nil && a.Name == "CI", a)
			},
			method: http.MethodPost, path: "/v1/applications",
			body: `{"name":"CI","color":"#FF5733","default_level":0,"is_active":false}`,
		},
		{
			name: "Applications.Update", response: success,
			call: func(c *Client) error {
				return c.Applications.Update(ctx, "a1", UpdateApplicationParams{Description: String(""), DefaultLevel: Int(-2)})
			},
			method: http.MethodPut, path: "/v1/applications/a1", body: `{"description":"","default_level":-2}`,
		},
		{
			name: "Applications.Delete", response: success,
			call:   func(c *Client) error { return c.Applications.Delete(ctx, "a1") },
			method: http.MethodDelete, path: "/v1/applications/a1",
		},
		{
			name: "Devices.List", response: "[" + device + "]",
			call: func(c *Client) error {
				list, err := c.Devices.List(ctx)
				return expect(err, len(list) == 1 && list[0].SerialNumber == "sn", list)
			},
			method: http.MethodGet, path: "/v1/devices",
		},
		{
			name: "Devices.Get", response: device,
			call: func(c *Client) error {
				d, err := c.Devices.Get(ctx, "d1")
				return expect(err, d != nil && d.Name == "Work iPhone", d)
			},
			method: http.MethodGet, path: "/v1/devices/tid/d1",
		},
		{
			name: "Devices.Update", response: success,
			call:   func(c *Client) error { return c.Devices.Update(ctx, "d1", UpdateDeviceParams{Name: "Pixel"}) },
			method: http.MethodPut, path: "/v1/devices/d1", body: `{"name":"Pixel"}`,
		},
		{
			name: "Devices.Delete", response: success,
			call:   func(c *Client) error { return c.Devices.Delete(ctx, "d1") },
			method: http.MethodDelete, path: "/v1/devices/d1",
		},
		{
			name: "Webhooks.List", response: "[" + webhook + "]",
			call: func(c *Client) error {
				list, err := c.Webhooks.List(ctx)
				return expect(err, len(list) == 1 && list[0].DeviceTID == "all", list)
			},
			method: http.MethodGet, path: "/v1/webhooks",
		},
		{
			name: "Webhooks.Get", response: webhook,
			call: func(c *Client) error {
				w, err := c.Webhooks.Get(ctx, "w1")
				return expect(err, w != nil && w.DefaultLevel != nil && *w.DefaultLevel == 1 && w.ApplicationTID == "a1", w)
			},
			method: http.MethodGet, path: "/v1/webhooks/w1",
		},
		{
			name: "Webhooks.Create with actions", response: webhook,
			call: func(c *Client) error {
				w, err := c.Webhooks.Create(ctx, CreateWebhookParams{
					Name: "Grafana", Message: "%title%: %message%", DeviceID: "all", DefaultLevel: Int(PriorityHigh),
					Actions: []Action{{Type: ActionView, Label: "Open", Value: "%url%"}},
				})
				return expect(err, w != nil && w.URL == "abc", w)
			},
			method: http.MethodPost, path: "/v1/webhooks",
			body: `{"name":"Grafana","message":"%title%: %message%","device_id":"all","default_level":1,
				"actions":"[{\"type\":\"view\",\"label\":\"Open\",\"value\":\"%url%\"}]"}`,
		},
		{
			name: "Webhooks.Create minimal", response: webhook,
			call: func(c *Client) error {
				_, err := c.Webhooks.Create(ctx, CreateWebhookParams{Name: "G", Message: "*", ActionsJSON: `[]`, URL: "slug"})
				return err
			},
			method: http.MethodPost, path: "/v1/webhooks", body: `{"name":"G","message":"*","url":"slug","actions":"[]"}`,
		},
		{
			name: "Webhooks.Update omits nil fields", response: success,
			call: func(c *Client) error {
				return c.Webhooks.Update(ctx, "w1", UpdateWebhookParams{IsActive: Bool(false)})
			},
			method: http.MethodPut, path: "/v1/webhooks/w1", body: `{"is_active":false}`,
		},
		{
			name: "Webhooks.Update with values", response: success,
			call: func(c *Client) error {
				return c.Webhooks.Update(ctx, "w1", UpdateWebhookParams{
					Name: String("G"), Message: String("*"), URL: String("slug"), ApplicationID: String(""),
					DeviceID: String("all"), IsActive: Bool(true),
					Actions: []Action{{Type: ActionCopy, Label: "Copy", Value: "%id%"}},
				})
			},
			method: http.MethodPut, path: "/v1/webhooks/w1",
			body: `{"name":"G","message":"*","url":"slug","application_id":"","device_id":"all",
				"actions":"[{\"type\":\"copy\",\"label\":\"Copy\",\"value\":\"%id%\"}]","is_active":true}`,
		},
		{
			name: "Webhooks.Update removes actions", response: success,
			call: func(c *Client) error {
				return c.Webhooks.Update(ctx, "w1", UpdateWebhookParams{ActionsJSON: String("")})
			},
			method: http.MethodPut, path: "/v1/webhooks/w1", body: `{"actions":""}`,
		},
		{
			name: "Webhooks.Delete", response: success,
			call:   func(c *Client) error { return c.Webhooks.Delete(ctx, "w1") },
			method: http.MethodDelete, path: "/v1/webhooks/w1",
		},
		{
			name: "Webhooks.History", response: `{"requests":[{"id":7,"method":"POST","source_ip":"1.2.3.4","content_type":"application/json",
				"query":"","headers":{"X-A":"b"},"body":"{}","size":2,"status":"error","error_code":"template","rendered_message":"",
				"message_tid":"","priority":null,"duration_ms":12,"created_at":"x"}],"total":1,"page":2,"per":10,"retention_days":0,
				"webhook":{"tid":"w1","name":"G","url":"abc","is_active":true}}`,
			call: func(c *Client) error {
				h, err := c.Webhooks.History(ctx, "w1", &WebhookHistoryParams{Page: 2, Per: 10, Status: WebhookRequestStatusError})
				return expect(err, h != nil && len(h.Requests) == 1 && h.Requests[0].Headers["X-A"] == "b" &&
					h.Requests[0].Priority == nil && h.Webhook.TID == "w1" && h.Page == 2, h)
			},
			method: http.MethodGet, path: "/v1/webhooks/w1/history", query: "page=2&per=10&status=error",
		},
		{
			name: "APIKeys.List", response: "[" + apiKey + "]",
			call: func(c *Client) error {
				list, err := c.APIKeys.List(ctx)
				return expect(err, len(list) == 1 && list[0].Token == "secret", list)
			},
			method: http.MethodGet, path: "/v1/apikeys",
		},
		{
			name: "APIKeys.Create", response: `{"tid":"k2","name":"ci-agent","token":"new-secret"}`,
			call: func(c *Client) error {
				k, err := c.APIKeys.Create(ctx, CreateAPIKeyParams{Name: "ci-agent"})
				return expect(err, k != nil && k.Token == "new-secret", k)
			},
			method: http.MethodPost, path: "/v1/apikeys", body: `{"name":"ci-agent"}`,
		},
		{
			name: "APIKeys.Delete", response: success,
			call:   func(c *Client) error { return c.APIKeys.Delete(ctx, "k1") },
			method: http.MethodDelete, path: "/v1/apikeys/k1",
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
			if tc.body == "" {
				if len(req.Body) != 0 {
					t.Errorf("unexpected body %s", req.Body)
				}
				return
			}
			if got := req.Header.Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q", got)
			}
			jsonEqual(t, req.Body, tc.body)
		})
	}
}

func TestWebhookActionsConflict(t *testing.T) {
	env := newTestEnv(t, respond(200, `{}`))
	ctx := context.Background()
	actions := []Action{{Type: ActionCopy, Label: "a", Value: "b"}}
	_, createErr := env.client.Webhooks.Create(ctx, CreateWebhookParams{Name: "G", Message: "*", ActionsJSON: "[]", Actions: actions})
	updateErr := env.client.Webhooks.Update(ctx, "w1", UpdateWebhookParams{ActionsJSON: String(""), Actions: actions})
	if !errors.Is(createErr, ErrInvalidParams) || !errors.Is(updateErr, ErrInvalidParams) {
		t.Fatalf("create err = %v, update err = %v", createErr, updateErr)
	}
	if n := env.rec.count(); n != 0 {
		t.Errorf("%d requests sent, want 0", n)
	}
}

func expect(err error, ok bool, v any) error {
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("unexpected result: %+v", v)
	}
	return nil
}
