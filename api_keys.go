package pocketalert

import (
	"context"
	"net/http"
)

// APIKeysService manages the credentials used in the Token header.
type APIKeysService service

// APIKey is a credential for the Token header.
type APIKey struct {
	TID  string `json:"tid"`
	Name string `json:"name"`
	// Token is the plaintext API key.
	Token    string `json:"token"`
	IsActive bool   `json:"is_active"`
	// CreatedAt is a display time (DD.MM.YYYY HH:MM:SS, account timezone).
	CreatedAt string `json:"created_at"`
}

// APIKeyCreated is the result of APIKeysService.Create.
type APIKeyCreated struct {
	TID  string `json:"tid"`
	Name string `json:"name"`
	// Token is the plaintext API key.
	Token string `json:"token"`
}

// CreateAPIKeyParams are the parameters of APIKeysService.Create.
type CreateAPIKeyParams struct {
	Name string `json:"name,omitempty"`
}

// List returns all API keys.
func (s *APIKeysService) List(ctx context.Context) ([]APIKey, error) {
	var out []APIKey
	if err := s.client.get(ctx, "/v1/apikeys", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Create creates an API key.
func (s *APIKeysService) Create(ctx context.Context, params CreateAPIKeyParams) (*APIKeyCreated, error) {
	var out APIKeyCreated
	if err := s.client.sendJSON(ctx, http.MethodPost, "/v1/apikeys", params, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete revokes an API key.
func (s *APIKeysService) Delete(ctx context.Context, tid string) error {
	path, err := tidPath("/v1/apikeys/%s", tid)
	if err != nil {
		return err
	}
	return s.client.do(ctx, &request{method: http.MethodDelete, path: path}, nil)
}
