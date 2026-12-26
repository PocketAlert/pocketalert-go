package pocketalert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

const sentMessageJSON = `{"tid":"m1","title":"Deploy finished","message":"v1.4.2 is live","priority":1,
	"application":"CI","device":"Work iPhone","created_at":"04.01.2025 09:12:08"}`

func TestSendJSONBodyAllParams(t *testing.T) {
	env := newTestEnv(t, respond(201, sentMessageJSON))
	sendAt := time.Date(2026, 10, 1, 9, 0, 0, 0, time.FixedZone("CEST", 2*60*60))

	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{
		Title:         "Deploy finished",
		Message:       "v1.4.2 is live",
		ApplicationID: "app1",
		DeviceID:      "dev1",
		Level:         LevelCritical,
		Actions: []Action{
			{Type: ActionView, Label: "Open", Value: "https://status.example.com"},
			{Type: ActionCopy, Label: "Copy", Value: "v1.4.2"},
		},
		SendAt: sendAt,
		Image:  "https://example.com/chart.png",
	})
	if err != nil {
		t.Fatal(err)
	}

	req := env.rec.last(t)
	if req.Method != http.MethodPost || req.Path != "/v1/messages" {
		t.Errorf("request = %s %s", req.Method, req.Path)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	jsonEqual(t, req.Body, `{
		"title": "Deploy finished",
		"message": "v1.4.2 is live",
		"application_id": "app1",
		"device_id": "dev1",
		"level": "critical",
		"actions": [
			{"type": "view", "label": "Open", "value": "https://status.example.com"},
			{"type": "copy", "label": "Copy", "value": "v1.4.2"}
		],
		"send_at": "2026-10-01T09:00:00+02:00",
		"image": "https://example.com/chart.png"
	}`)
}

func TestSendOmitsZeroValues(t *testing.T) {
	env := newTestEnv(t, respond(201, sentMessageJSON))
	if _, err := env.client.Messages.Send(context.Background(), SendMessageParams{Title: "T", Message: "M"}); err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, env.rec.last(t).Body, `{"title":"T","message":"M"}`)
}

func TestSendDelayInSeconds(t *testing.T) {
	env := newTestEnv(t, respond(201, sentMessageJSON))
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{
		Title: "T", Message: "M", Delay: 90*time.Minute + 700*time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, env.rec.last(t).Body, `{"title":"T","message":"M","delay":"5400"}`)
}

func TestSendSendAtUTC(t *testing.T) {
	env := newTestEnv(t, respond(201, sentMessageJSON))
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{
		Title: "T", Message: "M", SendAt: time.Date(2026, 10, 1, 7, 30, 15, 999, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeBody(t, env.rec.last(t).Body)["send_at"]; got != "2026-10-01T07:30:15Z" {
		t.Errorf("send_at = %v", got)
	}
}

// A minimal PNG signature is enough for content sniffing.
var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0x42}, 64)...)

func TestSendMultipartImage(t *testing.T) {
	env := newTestEnv(t, respond(201, sentMessageJSON))
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{
		Title:         "Chart",
		Message:       "Daily chart",
		DeviceID:      "dev1",
		Level:         LevelHigh,
		Actions:       []Action{{Type: ActionView, Label: "Open", Value: "https://example.com"}},
		Delay:         30 * time.Minute,
		ImageFile:     bytes.NewReader(pngBytes),
		ImageFileName: "chart.png",
	})
	if err != nil {
		t.Fatal(err)
	}

	req := env.rec.last(t)
	mediaType, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("Content-Type = %q (%v)", req.Header.Get("Content-Type"), err)
	}
	form, err := multipart.NewReader(bytes.NewReader(req.Body), params["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}

	wantFields := map[string]string{
		"title":     "Chart",
		"message":   "Daily chart",
		"device_id": "dev1",
		"level":     "high",
		"actions":   `[{"type":"view","label":"Open","value":"https://example.com"}]`,
		"delay":     "1800",
	}
	for k, want := range wantFields {
		if got := form.Value[k]; len(got) != 1 || got[0] != want {
			t.Errorf("field %s = %q, want %q", k, got, want)
		}
	}
	for _, k := range []string{"application_id", "send_at", "image"} {
		if _, ok := form.Value[k]; ok {
			t.Errorf("unexpected text field %s", k)
		}
	}

	files := form.File["image"]
	if len(files) != 1 {
		t.Fatalf("image parts = %d, want 1", len(files))
	}
	fh := files[0]
	if fh.Filename != "chart.png" {
		t.Errorf("filename = %q", fh.Filename)
	}
	if got := fh.Header.Get("Content-Type"); got != "image/png" {
		t.Errorf("part Content-Type = %q", got)
	}
	f, err := fh.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, _ := io.ReadAll(f)
	if !bytes.Equal(data, pngBytes) {
		t.Error("file content differs")
	}
}

func TestSendMultipartDefaultFileName(t *testing.T) {
	env := newTestEnv(t, respond(201, sentMessageJSON))
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{
		Title: "T", Message: "M", ImageFile: bytes.NewReader(pngBytes),
	})
	if err != nil {
		t.Fatal(err)
	}
	req := env.rec.last(t)
	_, params, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	form, err := multipart.NewReader(bytes.NewReader(req.Body), params["boundary"]).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	if got := form.File["image"][0].Filename; got != "image.png" {
		t.Errorf("filename = %q, want image.png", got)
	}
}

func TestSendImageAndImageFileConflict(t *testing.T) {
	env := newTestEnv(t, respond(201, sentMessageJSON))
	_, err := env.client.Messages.Send(context.Background(), SendMessageParams{
		Title: "T", Message: "M", Image: "https://example.com/a.png", ImageFile: bytes.NewReader(pngBytes),
	})
	if !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("err = %v, want ErrInvalidParams", err)
	}
	if env.rec.count() != 0 {
		t.Error("request was sent")
	}
}

func TestSendImmediateResult(t *testing.T) {
	env := newTestEnv(t, respond(201, `{"tid":"m1","title":"T","message":"M","priority":2,
		"actions":[{"type":"copy","label":"Copy","value":"x"}],
		"attachment":{"tid":"a1","file_name":"f.png","content_type":"image/png","file_size":123},
		"created_at":"04.01.2025 09:12:08"}`))
	res, err := env.client.Messages.Send(context.Background(), SendMessageParams{Title: "T", Message: "M"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scheduled || res.TID != "m1" || res.Priority != 2 || res.CreatedAt != "04.01.2025 09:12:08" {
		t.Errorf("result = %+v", res)
	}
	if len(res.Actions) != 1 || res.Actions[0].Type != ActionCopy {
		t.Errorf("actions = %+v", res.Actions)
	}
	if res.Attachment == nil || res.Attachment.FileSize != 123 || res.Attachment.ContentType != "image/png" {
		t.Errorf("attachment = %+v", res.Attachment)
	}
}

func TestSendScheduledResult(t *testing.T) {
	env := newTestEnv(t, respond(201, `{"tid":"s1","scheduled":true,"status":"pending","title":"T","message":"M",
		"priority":0,"deliver_at":"01.10.2026 11:00:00","deliver_at_utc":"2026-10-01T09:00:00Z","tz":"Europe/Berlin"}`))
	res, err := env.client.Messages.Send(context.Background(), SendMessageParams{Title: "T", Message: "M", Delay: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Scheduled || res.Status != ScheduledStatusPending || res.DeliverAtUTC != "2026-10-01T09:00:00Z" ||
		res.DeliverAt != "01.10.2026 11:00:00" || res.TZ != "Europe/Berlin" || res.CreatedAt != "" {
		t.Errorf("result = %+v", res)
	}
}

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestSendIdempotencyKey(t *testing.T) {
	env := newTestEnv(t, respond(201, sentMessageJSON))
	ctx := context.Background()
	for range 2 {
		if _, err := env.client.Messages.Send(ctx, SendMessageParams{Title: "T", Message: "M"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.client.Messages.Send(ctx, SendMessageParams{Title: "T", Message: "M", IdempotencyKey: "my-key"}); err != nil {
		t.Fatal(err)
	}

	reqs := env.rec.all()
	k1, k2 := reqs[0].Header.Get("Idempotency-Key"), reqs[1].Header.Get("Idempotency-Key")
	if !uuidV4.MatchString(k1) || !uuidV4.MatchString(k2) {
		t.Errorf("generated keys %q, %q are not UUID v4", k1, k2)
	}
	if k1 == k2 {
		t.Error("generated keys are equal across calls")
	}
	if got := reqs[2].Header.Get("Idempotency-Key"); got != "my-key" {
		t.Errorf("explicit key = %q", got)
	}
}

func TestListQueryParams(t *testing.T) {
	env := newTestEnv(t, respond(200, `{"data":[],"meta":{"total":0,"has_more":false,"next_offset":0}}`))
	ctx := context.Background()

	if _, err := env.client.Messages.List(ctx, nil); err != nil {
		t.Fatal(err)
	}
	req := env.rec.last(t)
	if req.Method != http.MethodGet || req.Path != "/v2/messages" || len(req.Query) != 0 {
		t.Errorf("request = %s %s ?%v", req.Method, req.Path, req.Query)
	}

	_, err := env.client.Messages.List(ctx, &ListMessagesParams{Offset: 20, Size: 10, Sort: SortAsc, DeviceID: "dev1"})
	if err != nil {
		t.Fatal(err)
	}
	q := env.rec.last(t).Query
	want := map[string]string{"offset": "20", "size": "10", "sort": "asc", "tid": "dev1"}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("query %s = %q, want %q", k, q.Get(k), v)
		}
	}
	if len(q) != len(want) {
		t.Errorf("query = %v", q)
	}
}

func TestListDecodesPage(t *testing.T) {
	env := newTestEnv(t, respond(200, `{"data":[{"tid":"m1","title":"T","message":"M","application":"CI","device":"All devices",
		"is_read":true,"priority":-1,"was_scheduled":true,"created_at":"04.01.2025 09:12:08",
		"attachment":{"tid":"a1","file_name":"f.png","content_type":"image/png","file_size":5,"link":"https://cdn/x/f.png"}}],
		"meta":{"total":7,"has_more":true,"next_offset":1}}`))
	page, err := env.client.Messages.List(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if page.Meta != (PageMeta{Total: 7, HasMore: true, NextOffset: 1}) {
		t.Errorf("meta = %+v", page.Meta)
	}
	m := page.Data[0]
	if m.TID != "m1" || !m.IsRead || m.Priority != -1 || !m.WasScheduled || m.Device != "All devices" ||
		m.Attachment == nil || m.Attachment.Link != "https://cdn/x/f.png" {
		t.Errorf("message = %+v", m)
	}
}

func messagePageJSON(tids []string, total int, hasMore bool, next int) string {
	items := make([]string, len(tids))
	for i, tid := range tids {
		items[i] = fmt.Sprintf(`{"tid":%q,"title":"T","message":"M","application":"","device":"","is_read":false,
			"priority":0,"was_scheduled":false,"created_at":"04.01.2025 09:12:08"}`, tid)
	}
	return fmt.Sprintf(`{"data":[%s],"meta":{"total":%d,"has_more":%t,"next_offset":%d}}`,
		strings.Join(items, ","), total, hasMore, next)
}

func TestIterAutoPaging(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		switch r.URL.Query().Get("offset") {
		case "":
			writeJSON(w, 200, messagePageJSON([]string{"m1", "m2"}, 3, true, 2))
		case "2":
			writeJSON(w, 200, messagePageJSON([]string{"m3"}, 3, false, 3))
		default:
			writeJSON(w, 400, `{"error":"unexpected offset"}`)
		}
	})

	it := env.client.Messages.Iter(context.Background(), &ListMessagesParams{Size: 2, DeviceID: "dev1"})
	var got []string
	for it.Next() {
		got = append(got, it.Message().TID)
	}
	if err := it.Err(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "m1,m2,m3" {
		t.Errorf("tids = %v", got)
	}

	reqs := env.rec.all()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2", len(reqs))
	}
	for _, r := range reqs {
		if r.Query.Get("size") != "2" || r.Query.Get("tid") != "dev1" {
			t.Errorf("query = %v", r.Query)
		}
	}
	if it.Next() {
		t.Error("Next after exhaustion returned true")
	}
}

func TestIterStopsWhenOffsetDoesNotAdvance(t *testing.T) {
	env := newTestEnv(t, respond(200, messagePageJSON([]string{"m1"}, 10, true, 0)))
	it := env.client.Messages.Iter(context.Background(), nil)
	n := 0
	for it.Next() {
		n++
	}
	if n != 1 || it.Err() != nil || env.rec.count() != 1 {
		t.Errorf("n=%d err=%v requests=%d", n, it.Err(), env.rec.count())
	}
}

func TestIterError(t *testing.T) {
	env := newTestEnv(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		if r.URL.Query().Get("offset") == "" {
			writeJSON(w, 200, messagePageJSON([]string{"m1"}, 2, true, 1))
			return
		}
		writeJSON(w, 401, `{"error":"token expired"}`)
	})
	it := env.client.Messages.Iter(context.Background(), nil)
	n := 0
	for it.Next() {
		n++
	}
	if n != 1 || !IsUnauthorized(it.Err()) {
		t.Errorf("n=%d err=%v", n, it.Err())
	}
}

func TestMessageEndpoints(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		response string
		call     func(c *Client) error
		method   string
		path     string
		body     string
	}{
		{
			name: "Get",
			response: `{"tid":"m1","title":"T","message":"M","application":"","device":"","is_read":true,"priority":0,"was_scheduled":false,"created_at":"x",
				"question":{"tid":"q1","status":"answered","answer":{"option":"approve","label":"Approve","text":null},"answered_at":"2026-12-26T10:00:00Z","expires_at":"2026-12-26T11:00:00Z"}}`,
			call: func(c *Client) error {
				m, err := c.Messages.Get(ctx, "m1")
				return expect(err, m != nil && m.Question != nil && m.Question.TID == "q1" &&
					m.Question.Status == QuestionStatusAnswered && m.Question.Answer.Option == "approve", m)
			},
			method: http.MethodGet, path: "/v1/messages/m1",
		},
		{
			name:     "Delete",
			response: `{"data":"success"}`,
			call:     func(c *Client) error { return c.Messages.Delete(ctx, "m1") },
			method:   http.MethodDelete, path: "/v1/messages/m1",
		},
		{
			name:     "MarkRead",
			response: `{"data":"success"}`,
			call:     func(c *Client) error { return c.Messages.MarkRead(ctx, "m1") },
			method:   http.MethodPut, path: "/v1/messages/m1", body: `{"is_read":true}`,
		},
		{
			name:     "MarkAllRead",
			response: `{"data":"success"}`,
			call:     func(c *Client) error { return c.Messages.MarkAllRead(ctx) },
			method:   http.MethodPut, path: "/v1/messages/read-all",
		},
		{
			name:     "Stats",
			response: `[{"date":"2026-09-20","count":42}]`,
			call: func(c *Client) error {
				s, err := c.Messages.Stats(ctx)
				if err == nil && (len(s) != 1 || s[0].Count != 42 || s[0].Date != "2026-09-20") {
					err = fmt.Errorf("stats = %+v", s)
				}
				return err
			},
			method: http.MethodGet, path: "/v1/messages/stat",
		},
		{
			name:     "Usage",
			response: `{"used":3,"limit":null,"unlimited":true,"rejected":0,"resets_at":"2026-09-25T00:00:00Z"}`,
			call: func(c *Client) error {
				u, err := c.Messages.Usage(ctx)
				if err == nil && (u.Limit != nil || !u.Unlimited || u.Used != 3 || u.ResetsAt != "2026-09-25T00:00:00Z") {
					err = fmt.Errorf("usage = %+v", u)
				}
				return err
			},
			method: http.MethodGet, path: "/v1/messages/usage",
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
			if tc.body == "" {
				if len(req.Body) != 0 {
					t.Errorf("unexpected body %s", req.Body)
				}
			} else {
				jsonEqual(t, req.Body, tc.body)
			}
		})
	}
}

func TestUsageWithLimit(t *testing.T) {
	env := newTestEnv(t, respond(200, `{"used":49,"limit":50,"unlimited":false,"rejected":2,"resets_at":"2026-09-25T00:00:00Z"}`))
	u, err := env.client.Messages.Usage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if u.Limit == nil || *u.Limit != 50 || u.Rejected != 2 {
		b, _ := json.Marshal(u)
		t.Errorf("usage = %s", b)
	}
}
