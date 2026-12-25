package stringbrowser

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// AccountFileService keeps the account's file settings. A session's own files are
// Sessions.Files.
type AccountFileService struct{ c *Client }

// FilesSettings is how the account keeps sessions' files.
type FilesSettings struct {
	// KeepFor is how long each completed download is kept after it completes: MaxKeepFor until
	// the account sets less. Under zero data retention it is always KeepForOff.
	KeepFor KeepFor `json:"keepFor"`
	// MaxKeepFor is the longest KeepFor the account's plan allows. Setting a longer one is
	// refused with CodeNotInPlan.
	MaxKeepFor KeepFor `json:"maxKeepFor,omitempty"`
	// Destination is the bucket kept downloads are pushed to, with its check's state; nil for
	// none, and where the API does not push downloads.
	Destination *FilesDestination `json:"destination,omitempty"`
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

// DestinationKind is the kind of store kept downloads are pushed to.
type DestinationKind string

const (
	// DestinationS3 is a bucket of an S3-compatible store.
	DestinationS3 DestinationKind = "s3"
	// DestinationAzure is an Azure Blob Storage container.
	DestinationAzure DestinationKind = "azure"
)

// DestinationState is where a destination's check stands.
type DestinationState string

const (
	// DestinationVerifying is from the destination's save until a check object has been
	// written to it. Files are pushed only once it is DestinationOK.
	DestinationVerifying DestinationState = "verifying"
	DestinationOK        DestinationState = "ok"
	// DestinationFailed is a destination whose check failed, or whose store refused three
	// pushes in a row for its credentials or its bucket. Reason says why.
	DestinationFailed DestinationState = "failed"
)

// FilesDestination is the account's destination as the API shows it: the key id masked, and
// each secret as "…" and its last four characters.
type FilesDestination struct {
	Kind DestinationKind `json:"kind"`
	// Bucket, Region, Endpoint, AccessKeyID and SecretAccessKey are a DestinationS3's.
	Bucket          string `json:"bucket,omitempty"`
	Region          string `json:"region,omitempty"`
	Endpoint        string `json:"endpoint,omitempty"`
	AccessKeyID     string `json:"accessKeyId,omitempty"`
	SecretAccessKey string `json:"secretAccessKey,omitempty"`
	// ContainerURL and SAS are a DestinationAzure's.
	ContainerURL string `json:"containerUrl,omitempty"`
	SAS          string `json:"sas,omitempty"`
	// Prefix starts each object's name: <prefix><session id>/<guid>/<suggested filename>.
	Prefix string           `json:"prefix,omitempty"`
	State  DestinationState `json:"state"`
	// Reason says why a DestinationFailed destination failed.
	Reason string `json:"reason,omitempty"`
	// CheckedAt is when the destination was last checked.
	CheckedAt *time.Time `json:"checkedAt,omitempty"`
}

// FilesDestinationParams sets the account's destination. Each kind takes its own fields, and
// the API refuses another kind's.
type FilesDestinationParams struct {
	Kind DestinationKind `json:"kind"`
	// Bucket, Region, AccessKeyID and SecretAccessKey are a DestinationS3's. Endpoint is the
	// store's https base URL, for a store other than the protocol's original service.
	Bucket          string `json:"bucket,omitempty"`
	Region          string `json:"region,omitempty"`
	Endpoint        string `json:"endpoint,omitempty"`
	AccessKeyID     string `json:"accessKeyId,omitempty"`
	SecretAccessKey string `json:"secretAccessKey,omitempty"`
	// ContainerURL is a DestinationAzure's container, https://<account host>/<container>; SAS
	// is a container SAS token that allows create and write.
	ContainerURL string `json:"containerUrl,omitempty"`
	SAS          string `json:"sas,omitempty"`
	// Prefix starts each object's name: <prefix><session id>/<guid>/<suggested filename>.
	Prefix string `json:"prefix,omitempty"`
}

// FilesSettingsUpdateParams changes the account's file settings. Set at least one field.
type FilesSettingsUpdateParams struct {
	// KeepFor is how long each completed download is kept; empty leaves it as it is.
	KeepFor KeepFor `json:"keepFor,omitempty"`
	// Destination sets the bucket kept downloads are pushed to. It is saved
	// DestinationVerifying and checked afterwards; the API refuses one while KeepFor is
	// KeepForOff.
	Destination *FilesDestinationParams `json:"destination,omitempty"`
	// RemoveDestination removes the destination.
	RemoveDestination bool `json:"-"`
}

func (p FilesSettingsUpdateParams) MarshalJSON() ([]byte, error) {
	if p.RemoveDestination && p.Destination != nil {
		return nil, errors.New("stringbrowser: FilesSettingsUpdateParams sets both Destination and RemoveDestination")
	}
	type alias FilesSettingsUpdateParams
	if !p.RemoveDestination {
		return json.Marshal(alias(p))
	}
	return json.Marshal(struct {
		alias
		Destination *FilesDestinationParams `json:"destination"`
	}{alias: alias(p)})
}

// Settings reads the account's file settings.
func (s *AccountFileService) Settings(ctx context.Context, opts ...RequestOption) (*FilesSettings, error) {
	var out FilesSettings
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: "/files/settings", idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateSettings changes the account's file settings and returns them. A KeepFor change
// applies to sessions created after it. Where the API does not push downloads, a Destination
// is refused with CodeUnknownField.
func (s *AccountFileService) UpdateSettings(ctx context.Context, params *FilesSettingsUpdateParams, opts ...RequestOption) (*FilesSettings, error) {
	if params == nil || (params.KeepFor == "" && params.Destination == nil && !params.RemoveDestination) {
		return nil, errors.New("stringbrowser: FilesSettingsUpdateParams needs KeepFor, Destination or RemoveDestination")
	}
	var out FilesSettings
	if err := s.c.do(ctx, &request{method: http.MethodPatch, path: "/files/settings", json: params, idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return &out, nil
}
