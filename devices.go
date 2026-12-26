package pocketalert

import (
	"context"
	"net/http"
)

// DevicesService manages the phones registered to the account.
type DevicesService service

// Device is a phone registered to the account.
type Device struct {
	TID          string `json:"tid"`
	SerialNumber string `json:"serial_number"`
	Name         string `json:"name"`
	IsActive     bool   `json:"is_active"`
	// CreatedAt is a display time (DD.MM.YYYY HH:MM:SS, account timezone).
	CreatedAt string `json:"created_at"`
}

// UpdateDeviceParams are the parameters of DevicesService.Update.
type UpdateDeviceParams struct {
	// Name is the new device name; required. The server ignores an empty name.
	Name string `json:"name"`
}

// List returns all devices.
func (s *DevicesService) List(ctx context.Context) ([]Device, error) {
	var out []Device
	if err := s.client.get(ctx, "/v1/devices", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Get returns one device.
func (s *DevicesService) Get(ctx context.Context, tid string) (*Device, error) {
	path, err := tidPath("/v1/devices/tid/%s", tid)
	if err != nil {
		return nil, err
	}
	var out Device
	if err := s.client.get(ctx, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Update renames a device.
func (s *DevicesService) Update(ctx context.Context, tid string, params UpdateDeviceParams) error {
	path, err := tidPath("/v1/devices/%s", tid)
	if err != nil {
		return err
	}
	return s.client.sendJSON(ctx, http.MethodPut, path, params, nil)
}

// Delete removes a device. Its messages, webhooks and forms are kept and
// detached from it.
func (s *DevicesService) Delete(ctx context.Context, tid string) error {
	path, err := tidPath("/v1/devices/%s", tid)
	if err != nil {
		return err
	}
	return s.client.do(ctx, &request{method: http.MethodDelete, path: path}, nil)
}
