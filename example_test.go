package pocketalert_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/PocketAlert/pocketalert-go"
)

func Example() {
	client, err := pocketalert.NewClient(pocketalert.WithAPIKey("YOUR_API_KEY"))
	if err != nil {
		log.Fatal(err)
	}
	res, err := client.Messages.Send(context.Background(), pocketalert.SendMessageParams{
		Title:   "Deploy finished",
		Message: "v1.4.2 is live",
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("sent", res.TID)
}

func ExampleNewClient() {
	// With POCKETALERT_API_KEY set, NewClient() needs no options.
	client, err := pocketalert.NewClient(
		pocketalert.WithAPIKey(os.Getenv("POCKETALERT_API_KEY")),
		pocketalert.WithTimeout(10*time.Second),
		pocketalert.WithMaxRetries(3),
	)
	if err != nil {
		log.Fatal(err)
	}
	_ = client
}

func ExampleMessagesService_Send() {
	client, _ := pocketalert.NewClient()
	_, err := client.Messages.Send(context.Background(), pocketalert.SendMessageParams{
		Title:   "Disk almost full",
		Message: "db-1: 92% used",
		Level:   pocketalert.LevelHigh,
		Actions: []pocketalert.Action{
			{Type: pocketalert.ActionView, Label: "Open Grafana", Value: "https://grafana.example.com/d/disk"},
			{Type: pocketalert.ActionCopy, Label: "Copy host", Value: "db-1"},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

func ExampleMessagesService_Send_scheduled() {
	client, _ := pocketalert.NewClient()
	res, err := client.Messages.Send(context.Background(), pocketalert.SendMessageParams{
		Title:   "Stand-up",
		Message: "Starts in 5 minutes",
		Delay:   25 * time.Minute, // or SendAt: time.Date(...)
	})
	if err != nil {
		log.Fatal(err)
	}
	if res.Scheduled {
		fmt.Println("will be delivered at", res.DeliverAtUTC)
	}
}

func ExampleMessagesService_Send_image() {
	client, _ := pocketalert.NewClient()
	f, err := os.Open("chart.png")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()

	_, err = client.Messages.Send(context.Background(), pocketalert.SendMessageParams{
		Title:     "Daily chart",
		Message:   "Signups are up 12%",
		ImageFile: f,
	})
	if err != nil {
		log.Fatal(err)
	}
}

func ExampleMessagesService_Iter() {
	client, _ := pocketalert.NewClient()
	it := client.Messages.Iter(context.Background(), &pocketalert.ListMessagesParams{Size: 200})
	for it.Next() {
		m := it.Message()
		fmt.Println(m.CreatedAt, m.Title)
	}
	if err := it.Err(); err != nil {
		log.Fatal(err)
	}
}

func ExampleScheduledMessagesService_Cancel() {
	client, _ := pocketalert.NewClient()
	err := client.ScheduledMessages.Cancel(context.Background(), "SCHEDULED_TID")
	switch {
	case pocketalert.IsConflict(err):
		fmt.Println("too late: already sent or canceled")
	case err != nil:
		log.Fatal(err)
	}
}

func ExampleWebhooksService_Create() {
	client, _ := pocketalert.NewClient()
	wh, err := client.Webhooks.Create(context.Background(), pocketalert.CreateWebhookParams{
		Name:         "Grafana",
		Message:      "%title%: %message%",
		DefaultLevel: pocketalert.Int(pocketalert.PriorityHigh),
		Actions: []pocketalert.Action{
			{Type: pocketalert.ActionView, Label: "Open", Value: "%ruleUrl%"},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("post alerts to https://p4a.me/wh/" + wh.URL)
}

func ExampleApplicationsService_Update() {
	client, _ := pocketalert.NewClient()
	err := client.Applications.Update(context.Background(), "APP_TID", pocketalert.UpdateApplicationParams{
		Color:        pocketalert.String("#1E88E5"),
		DefaultLevel: pocketalert.Int(pocketalert.PriorityLow),
	})
	if err != nil {
		log.Fatal(err)
	}
}

func ExampleAPIError() {
	client, _ := pocketalert.NewClient()
	_, err := client.Messages.Send(context.Background(), pocketalert.SendMessageParams{Title: "T", Message: "M"})

	var apiErr *pocketalert.APIError
	var connErr *pocketalert.ConnectionError
	switch {
	case pocketalert.IsRateLimited(err):
		errors.As(err, &apiErr)
		fmt.Printf("daily limit %d reached, resets at %s\n", apiErr.Limit, apiErr.ResetsAt)
	case errors.As(err, &apiErr):
		fmt.Println("API error", apiErr.StatusCode, apiErr.Message)
	case errors.As(err, &connErr):
		fmt.Println("network problem, timeout:", connErr.Timeout())
	}
}

func ExampleIsNotFound() {
	client, _ := pocketalert.NewClient()
	_, err := client.Devices.Get(context.Background(), "DEVICE_TID")
	if pocketalert.IsNotFound(err) {
		fmt.Println("no such device")
	}
}

func ExampleClient_Ask() {
	client, _ := pocketalert.NewClient()
	q, err := client.Ask(context.Background(), pocketalert.CreateQuestionParams{
		Question: "Deploy v1.4.2 to production?",
		Timeout:  15 * time.Minute,
	})
	if errors.Is(err, pocketalert.ErrQuestionTimeout) {
		log.Fatal("no answer, deploy skipped")
	}
	if err != nil {
		log.Fatal(err)
	}
	if q.Answer.Option == "approve" {
		fmt.Println("deploying")
	}
}
