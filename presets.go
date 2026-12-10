package stringbrowser

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"strconv"
	"time"
)

// PresetService keeps named, versioned session settings. Create a session from one with
// SessionCreateParams.Preset.
type PresetService struct{ c *Client }

// Preset is one version of a named preset.
type Preset struct {
	Name string `json:"name"`
	// Version counts from 1 and is never reused.
	Version int `json:"version"`
	// Config is the preset's settings: a create's, without Preset or a custom
	// proxy URL.
	Config    SessionCreateParams `json:"config"`
	CreatedAt time.Time           `json:"createdAt"`
}

// PresetListParams pages preset lists.
type PresetListParams struct {
	Cursor string
	Limit  int
}

func presetPath(name string, rest ...string) string {
	return endpoint(append([]string{"presets", name}, rest...)...)
}

// Publish saves config as the preset's next version, creating the preset if it is new. A
// config equal to the current version's publishes nothing and returns that version.
func (s *PresetService) Publish(ctx context.Context, name string, config *SessionCreateParams, opts ...RequestOption) (*Preset, error) {
	if config == nil {
		return nil, errors.New("stringbrowser: Publish needs a config")
	}
	body := struct {
		Config *SessionCreateParams `json:"config"`
	}{config}
	var out Preset
	// Publishing the current version's config again makes no new version, so a failed attempt
	// is safe to send again.
	if err := s.c.do(ctx, &request{method: http.MethodPut, path: presetPath(name), json: body, idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// Get reads a preset at its current version.
func (s *PresetService) Get(ctx context.Context, name string, opts ...RequestOption) (*Preset, error) {
	var out Preset
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: presetPath(name), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetVersion reads one version of a preset.
func (s *PresetService) GetVersion(ctx context.Context, name string, version int, opts ...RequestOption) (*Preset, error) {
	var out Preset
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: presetPath(name, "versions", strconv.Itoa(version)), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete deletes a preset and its versions. Sessions already created from it keep running.
func (s *PresetService) Delete(ctx context.Context, name string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{method: http.MethodDelete, path: presetPath(name), idempotent: true}, nil, opts)
}

// List iterates the account's presets, each at its current version.
func (s *PresetService) List(ctx context.Context, params *PresetListParams, opts ...RequestOption) iter.Seq2[*Preset, error] {
	p := deref(params)
	return all(ctx, p.Cursor, func(ctx context.Context, cursor string) (*Page[*Preset], error) {
		page := p
		page.Cursor = cursor
		return s.ListPage(ctx, &page, opts...)
	})
}

// ListPage reads one page of presets.
func (s *PresetService) ListPage(ctx context.Context, params *PresetListParams, opts ...RequestOption) (*Page[*Preset], error) {
	p := deref(params)
	var out struct {
		Presets    []*Preset `json:"presets"`
		NextCursor *string   `json:"nextCursor"`
	}
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/presets", query: pageQuery(p.Cursor, p.Limit), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &Page[*Preset]{Items: out.Presets, NextCursor: deref(out.NextCursor)}, nil
}

// Versions iterates a preset's versions.
func (s *PresetService) Versions(ctx context.Context, name string, params *PresetListParams, opts ...RequestOption) iter.Seq2[*Preset, error] {
	p := deref(params)
	return all(ctx, p.Cursor, func(ctx context.Context, cursor string) (*Page[*Preset], error) {
		page := p
		page.Cursor = cursor
		return s.VersionsPage(ctx, name, &page, opts...)
	})
}

// VersionsPage reads one page of a preset's versions.
func (s *PresetService) VersionsPage(ctx context.Context, name string, params *PresetListParams, opts ...RequestOption) (*Page[*Preset], error) {
	p := deref(params)
	var out struct {
		Versions   []*Preset `json:"versions"`
		NextCursor *string   `json:"nextCursor"`
	}
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: presetPath(name, "versions"), query: pageQuery(p.Cursor, p.Limit), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &Page[*Preset]{Items: out.Versions, NextCursor: deref(out.NextCursor)}, nil
}
