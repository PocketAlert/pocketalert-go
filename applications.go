package pocketalert

import (
	"context"
	"net/http"
)

// ApplicationsService manages applications, the channels that group
// notifications.
type ApplicationsService service

// Application is a channel that groups notifications.
type Application struct {
	TID   string `json:"tid"`
	Name  string `json:"name"`
	Color string `json:"color"`
	// DefaultLevel is the priority (-2..2) used when neither the message nor its
	// webhook sets one; nil when not set.
	DefaultLevel *int `json:"default_level"`
	IsActive     bool `json:"is_active"`
	// CreatedAt is a display time (DD.MM.YYYY HH:MM:SS, account timezone).
	CreatedAt string `json:"created_at"`
}

// CreateApplicationParams are the parameters of ApplicationsService.Create.
// Name is required; zero values of the other fields are omitted.
type CreateApplicationParams struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Color is a hex color such as "#FF5733".
	Color string `json:"color,omitempty"`
	Icon  string `json:"icon,omitempty"`
	// DefaultLevel is the priority (-2..2) used when a message sets no level.
	DefaultLevel *int  `json:"default_level,omitempty"`
	IsActive     *bool `json:"is_active,omitempty"`
}

// UpdateApplicationParams are the parameters of ApplicationsService.Update.
// Nil fields are left unchanged. The server also skips zero values: String("")
// clears nothing and IsActive Bool(false) does not deactivate the application.
type UpdateApplicationParams struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Color       *string `json:"color,omitempty"`
	Icon        *string `json:"icon,omitempty"`
	// DefaultLevel is the priority (-2..2) used when a message sets no level.
	DefaultLevel *int  `json:"default_level,omitempty"`
	IsActive     *bool `json:"is_active,omitempty"`
}

// List returns all applications.
func (s *ApplicationsService) List(ctx context.Context) ([]Application, error) {
	var out []Application
	if err := s.client.get(ctx, "/v1/applications", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns one application.
func (s *ApplicationsService) Get(ctx context.Context, tid string) (*Application, error) {
	path, err := tidPath("/v1/applications/%s", tid)
	if err != nil {
		return nil, err
	}
	var out Application
	if err := s.client.get(ctx, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Create creates an application.
func (s *ApplicationsService) Create(ctx context.Context, params CreateApplicationParams) (*Application, error) {
	var out Application
	if err := s.client.sendJSON(ctx, http.MethodPost, "/v1/applications", params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Update changes the non-nil fields of an application.
func (s *ApplicationsService) Update(ctx context.Context, tid string, params UpdateApplicationParams) error {
	path, err := tidPath("/v1/applications/%s", tid)
	if err != nil {
		return err
	}
	return s.client.sendJSON(ctx, http.MethodPut, path, params, nil)
}

// Delete deletes an application. Its messages, webhooks and forms are kept
// and detached from it.
func (s *ApplicationsService) Delete(ctx context.Context, tid string) error {
	path, err := tidPath("/v1/applications/%s", tid)
	if err != nil {
		return err
	}
	return s.client.do(ctx, &request{method: http.MethodDelete, path: path}, nil)
}
