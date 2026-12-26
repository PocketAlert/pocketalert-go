// Package pocketalert is the official Go client for the Pocket Alert API
// (https://pocketalert.app), which delivers push notifications to iOS and
// Android devices.
//
// Create a client with an API key (or set POCKETALERT_API_KEY) and send a
// message:
//
//	client, err := pocketalert.NewClient(pocketalert.WithAPIKey("pa_..."))
//	if err != nil {
//		log.Fatal(err)
//	}
//	_, err = client.Messages.Send(ctx, pocketalert.SendMessageParams{
//		Title:   "Deploy finished",
//		Message: "v1.4.2 is live",
//	})
//
// Resources are exposed as services on the client: Messages,
// ScheduledMessages, Applications, Devices, Webhooks, APIKeys and Questions.
// Every method takes a context.Context first. Client.Ask asks a question on the
// phone and blocks until it is answered (approvals).
//
// Failed requests return *APIError (any non-2xx response) or *ConnectionError
// (no response at all). Use IsNotFound, IsUnauthorized, IsRateLimited,
// IsPermissionDenied and IsConflict, or errors.As, to inspect them.
//
// Timestamps named created_at and deliver_at are display strings in the
// account timezone (DD.MM.YYYY HH:MM:SS) and are kept as strings; fields
// ending in UTC and ResetsAt are RFC 3339 strings.
package pocketalert
