package stringbrowser

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// maxExtensionSize is the largest package the API takes.
const maxExtensionSize = 50 << 20

// ExtensionService keeps the account's browser extensions, to load into sessions
// (SessionCreateParams.Extensions).
type ExtensionService struct{ c *Client }

// Extension is an uploaded browser extension.
type Extension struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	// ChromeID is the id the browser gives the extension.
	ChromeID string `json:"chromeId"`
	// SHA256 is the hex digest of the package as uploaded.
	SHA256          string    `json:"sha256"`
	Size            int64     `json:"size"`
	Permissions     []string  `json:"permissions"`
	HostPermissions []string  `json:"hostPermissions"`
	CreatedAt       time.Time `json:"createdAt"`
}

// Upload adds an extension from its package: a zip of the unpacked extension or a CRX3 file,
// up to 50 MiB.
func (s *ExtensionService) Upload(ctx context.Context, pkg io.Reader, opts ...RequestOption) (*Extension, error) {
	data, err := io.ReadAll(io.LimitReader(pkg, maxExtensionSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxExtensionSize {
		return nil, errors.New("stringbrowser: an extension package is at most 50 MiB")
	}
	var ct string
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		ct = "application/zip"
	case bytes.HasPrefix(data, []byte("Cr24")):
		ct = "application/x-chrome-extension"
	default:
		return nil, errors.New("stringbrowser: an extension package is a zip or a CRX3 file")
	}
	var out Extension
	err = s.c.do(ctx, &request{method: http.MethodPost, path: "/extensions", body: bytes.NewReader(data), contentType: ct}, &out, opts)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// List returns the account's extensions.
func (s *ExtensionService) List(ctx context.Context, opts ...RequestOption) ([]*Extension, error) {
	var out struct {
		Extensions []*Extension `json:"extensions"`
	}
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/extensions", idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return out.Extensions, nil
}

// Get reads an extension.
func (s *ExtensionService) Get(ctx context.Context, id string, opts ...RequestOption) (*Extension, error) {
	var out Extension
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: endpoint("extensions", id), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete deletes an extension.
func (s *ExtensionService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{method: http.MethodDelete, path: endpoint("extensions", id), idempotent: true}, nil, opts)
}
