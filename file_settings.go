package stringbrowser

import (
	"context"
	"errors"
	"net/http"
)

// AccountFileService keeps the account's file settings. A session's own files are
// Sessions.Files.
type AccountFileService struct{ c *Client }

// FilesSettings is how the account keeps sessions' files.
type FilesSettings struct {
	// KeepFor is how long each completed download is kept after it completes, KeepFor7d until
	// the account sets it. Under zero data retention it is always KeepForOff.
	KeepFor KeepFor `json:"keepFor"`
}

// KeepFor is how long completed downloads are kept.
type KeepFor string

const (
	KeepForOff KeepFor = "off"
	KeepFor1d  KeepFor = "1d"
	KeepFor7d  KeepFor = "7d"
	KeepFor30d KeepFor = "30d"
	KeepFor90d KeepFor = "90d"
)

// Settings reads the account's file settings.
//
// Not yet served: the API answers 404 until this feature is switched on.
func (s *AccountFileService) Settings(ctx context.Context, opts ...RequestOption) (*FilesSettings, error) {
	var out FilesSettings
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/files/settings", idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateSettings changes the account's file settings and returns them. A change applies to
// sessions created after it.
//
// Not yet served: the API answers 404 until this feature is switched on.
func (s *AccountFileService) UpdateSettings(ctx context.Context, settings *FilesSettings, opts ...RequestOption) (*FilesSettings, error) {
	if settings == nil || settings.KeepFor == "" {
		return nil, errors.New("stringbrowser: FilesSettings.KeepFor is required")
	}
	var out FilesSettings
	if err := s.c.do(ctx, &request{method: http.MethodPatch, path: "/files/settings", json: settings, idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}
