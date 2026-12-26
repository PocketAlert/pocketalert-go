package pocketalert_test

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"

	"github.com/PocketAlert/pocketalert-go"
)

// TestContract calls every SDK method once against a Prism mock of
// spec/openapi.json (see scripts/contract-test.sh). Prism runs with --errors,
// so a request that drifts from the spec fails with 4xx/422 and a response the
// SDK cannot parse fails here.
func TestContract(t *testing.T) {
	baseURL := os.Getenv("PRISM_URL")
	if baseURL == "" {
		t.Skip("PRISM_URL is not set; run scripts/contract-test.sh")
	}
	client, err := pocketalert.NewClient(
		pocketalert.WithAPIKey("contract-test-key"),
		pocketalert.WithBaseURL(baseURL),
		pocketalert.WithMaxRetries(0),
	)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const tid = "qm47b9pzxzxgqm47b9pzxzxgq"
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 32)...)

	calls := []struct {
		name string
		call func() error
	}{
		{"Messages.Send", func() error {
			res, err := client.Messages.Send(ctx, pocketalert.SendMessageParams{
				Title:         "Deploy finished",
				Message:       "v1.4.2 is live",
				ApplicationID: tid,
				DeviceID:      "all",
				Level:         pocketalert.LevelHigh,
				Actions: []pocketalert.Action{
					{Type: pocketalert.ActionView, Label: "Open", Value: "https://status.example.com"},
					{Type: pocketalert.ActionHTTP, Label: "Ack", Value: `{"url":"https://example.com/ack","method":"POST"}`},
					{Type: pocketalert.ActionCopy, Label: "Copy", Value: "v1.4.2"},
				},
				SendAt:         time.Now().Add(time.Hour),
				Image:          "https://example.com/chart.png",
				IdempotencyKey: "contract-test",
			})
			return check(err, res != nil && res.TID != "")
		}},
		{"Messages.Send delay", func() error {
			res, err := client.Messages.Send(ctx, pocketalert.SendMessageParams{
				Title: "Reminder", Message: "In 30 minutes", Delay: 30 * time.Minute,
			})
			return check(err, res != nil && res.TID != "")
		}},
		{"Messages.Send multipart", func() error {
			res, err := client.Messages.Send(ctx, pocketalert.SendMessageParams{
				Title:         "Chart",
				Message:       "Daily chart",
				Level:         pocketalert.LevelLow,
				Actions:       []pocketalert.Action{{Type: pocketalert.ActionCopy, Label: "Copy", Value: "x"}},
				Delay:         time.Minute,
				ImageFile:     bytes.NewReader(png),
				ImageFileName: "chart.png",
			})
			return check(err, res != nil && res.TID != "")
		}},
		{"Messages.List", func() error {
			page, err := client.Messages.List(ctx, &pocketalert.ListMessagesParams{
				Offset: 0, Size: 50, Sort: pocketalert.SortAsc, DeviceID: tid,
			})
			return check(err, page != nil)
		}},
		{"Messages.Iter", func() error {
			it := client.Messages.Iter(ctx, &pocketalert.ListMessagesParams{Size: 10})
			for i := 0; i < 20 && it.Next(); i++ {
				_ = it.Message()
			}
			return it.Err()
		}},
		{"Messages.Get", func() error {
			m, err := client.Messages.Get(ctx, tid)
			return check(err, m != nil && m.TID != "")
		}},
		{"Messages.MarkRead", func() error { return client.Messages.MarkRead(ctx, tid) }},
		{"Messages.MarkAllRead", func() error { return client.Messages.MarkAllRead(ctx) }},
		{"Messages.Stats", func() error { _, err := client.Messages.Stats(ctx); return err }},
		{"Messages.Usage", func() error {
			u, err := client.Messages.Usage(ctx)
			return check(err, u != nil && u.ResetsAt != "")
		}},
		{"Messages.Delete", func() error { return client.Messages.Delete(ctx, tid) }},

		{"ScheduledMessages.List", func() error {
			_, err := client.ScheduledMessages.List(ctx, &pocketalert.ListScheduledMessagesParams{Status: pocketalert.ScheduledStatusAll})
			return err
		}},
		{"ScheduledMessages.Cancel", func() error { return client.ScheduledMessages.Cancel(ctx, tid) }},

		{"Applications.List", func() error { _, err := client.Applications.List(ctx); return err }},
		{"Applications.Get", func() error {
			a, err := client.Applications.Get(ctx, tid)
			return check(err, a != nil && a.TID != "")
		}},
		{"Applications.Create", func() error {
			a, err := client.Applications.Create(ctx, pocketalert.CreateApplicationParams{
				Name: "Production API", Description: "Alerts from prod", Color: "#FF5733", Icon: "server",
				DefaultLevel: pocketalert.Int(pocketalert.PriorityHigh), IsActive: pocketalert.Bool(true),
			})
			return check(err, a != nil && a.TID != "")
		}},
		{"Applications.Update", func() error {
			return client.Applications.Update(ctx, tid, pocketalert.UpdateApplicationParams{
				Name: pocketalert.String("Staging API"), Description: pocketalert.String("d"), Color: pocketalert.String("#000000"),
				Icon: pocketalert.String("i"), DefaultLevel: pocketalert.Int(-2), IsActive: pocketalert.Bool(false),
			})
		}},
		{"Applications.Delete", func() error { return client.Applications.Delete(ctx, tid) }},

		{"Devices.List", func() error { _, err := client.Devices.List(ctx); return err }},
		{"Devices.Get", func() error {
			d, err := client.Devices.Get(ctx, tid)
			return check(err, d != nil && d.TID != "")
		}},
		{"Devices.Update", func() error {
			return client.Devices.Update(ctx, tid, pocketalert.UpdateDeviceParams{Name: "Work iPhone"})
		}},
		{"Devices.Delete", func() error { return client.Devices.Delete(ctx, tid) }},

		{"Webhooks.List", func() error { _, err := client.Webhooks.List(ctx); return err }},
		{"Webhooks.Get", func() error {
			w, err := client.Webhooks.Get(ctx, tid)
			return check(err, w != nil && w.TID != "")
		}},
		{"Webhooks.Create", func() error {
			w, err := client.Webhooks.Create(ctx, pocketalert.CreateWebhookParams{
				Name: "Grafana", Message: "%title%: %message%", URL: "grafana-alerts",
				ApplicationID: tid, DeviceID: "all", DefaultLevel: pocketalert.Int(pocketalert.PriorityCritical),
				Actions: []pocketalert.Action{{Type: pocketalert.ActionView, Label: "Open", Value: "%ruleUrl%"}},
			})
			return check(err, w != nil && w.TID != "")
		}},
		{"Webhooks.Update", func() error {
			return client.Webhooks.Update(ctx, tid, pocketalert.UpdateWebhookParams{
				Name: pocketalert.String("Grafana"), Message: pocketalert.String("*"), URL: pocketalert.String("grafana"),
				ApplicationID: pocketalert.String(tid), DeviceID: pocketalert.String("all"),
				ActionsJSON: pocketalert.String(`[{"type":"copy","label":"Copy","value":"%id%"}]`), IsActive: pocketalert.Bool(true),
			})
		}},
		{"Webhooks.History", func() error {
			h, err := client.Webhooks.History(ctx, tid, &pocketalert.WebhookHistoryParams{
				Page: 1, Per: 20, Status: pocketalert.WebhookRequestStatusSuccess,
			})
			return check(err, h != nil)
		}},
		{"Webhooks.Delete", func() error { return client.Webhooks.Delete(ctx, tid) }},

		{"APIKeys.List", func() error { _, err := client.APIKeys.List(ctx); return err }},
		{"APIKeys.Create", func() error {
			k, err := client.APIKeys.Create(ctx, pocketalert.CreateAPIKeyParams{Name: "ci-agent"})
			return check(err, k != nil && k.Token != "")
		}},
		{"APIKeys.Delete", func() error { return client.APIKeys.Delete(ctx, tid) }},

		{"Questions.Create", func() error {
			q, err := client.Questions.Create(ctx, pocketalert.CreateQuestionParams{
				Question: "Deploy v1.4.2 to production?", Title: "CI", Details: "Pipeline #812",
				Options: []pocketalert.QuestionOption{
					{ID: "approve", Label: "Approve", Auth: true},
					{Label: "Deny", Destructive: true},
				},
				AllowText: true, TextPlaceholder: "Why?", DefaultAnswer: "deny",
				Timeout: 10 * time.Minute, Wait: 5 * time.Second,
				ApplicationID: tid, DeviceID: tid, Level: pocketalert.LevelHigh,
				CallbackURL: "https://example.com/callback",
			})
			return check(err, q != nil && q.TID != "" && q.Status != "")
		}},
		{"Questions.Get", func() error {
			q, err := client.Questions.Get(ctx, tid, &pocketalert.GetQuestionParams{Wait: 2 * time.Second})
			return check(err, q != nil && q.TID != "")
		}},
		{"Questions.List", func() error {
			_, err := client.Questions.List(ctx, &pocketalert.ListQuestionsParams{Status: pocketalert.QuestionStatusPending})
			return err
		}},
		{"Questions.Cancel", func() error {
			q, err := client.Questions.Cancel(ctx, tid)
			return check(err, q != nil && q.TID != "")
		}},
		{"Ask", func() error {
			q, err := client.Ask(ctx, pocketalert.CreateQuestionParams{Question: "Deploy v1.4.2 to production?"})
			return check(err, q != nil && q.Answer != nil && q.Answer.Option != "")
		}},
	}

	for _, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			if err := c.call(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type contractError string

func (e contractError) Error() string { return string(e) }

func check(err error, ok bool) error {
	if err != nil {
		return err
	}
	if !ok {
		return contractError("response parsed but required fields are empty")
	}
	return nil
}
