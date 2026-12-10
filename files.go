package stringbrowser

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"hash"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultDownloadPoll    = time.Second
	defaultDownloadTimeout = 2 * time.Minute
)

// FileService moves files in and out of a session: uploads for file inputs, and the browser's
// downloads.
type FileService struct{ c *Client }

// SessionFile is one of a session's files.
type SessionFile struct {
	// Path is where the file is in the session's files, "uploads/<name>" or
	// "downloads/<guid>"; it is what Download and Delete take. It is empty for a download that
	// was canceled, has not started writing, or was not kept.
	Path string `json:"path"`
	// BrowserPath is where the browser sees a completed file, for DOM.setFileInputFiles.
	BrowserPath       string `json:"browserPath,omitempty"`
	GUID              string `json:"guid,omitempty"`
	SuggestedFilename string `json:"suggestedFilename,omitempty"`
	// Size is the file's bytes; for a download in progress, the bytes so far.
	Size      int64     `json:"size"`
	TotalSize int64     `json:"totalSize,omitempty"`
	SHA256    string    `json:"sha256,omitempty"`
	State     FileState `json:"state"`
	// Reason says why a FileFailed download was not kept.
	Reason FileReason `json:"reason,omitempty"`
	// KeptUntil is when a kept download stops being kept; zero until it is kept, and for an
	// upload.
	KeptUntil time.Time `json:"keptUntil,omitzero"`
}

// FileState is where a file is.
type FileState string

const (
	FileInProgress FileState = "in_progress"
	FileCompleted  FileState = "completed"
	FileCanceled   FileState = "canceled"
	// FileFailed is a download that was not kept, in an ended session's list: there is
	// nothing of it to fetch, and SessionFile.Reason says why.
	FileFailed FileState = "failed"
)

// FileReason is why a download was not kept after its session ended.
type FileReason string

const (
	// FileIncomplete had not finished when the session ended.
	FileIncomplete FileReason = "incomplete"
	// FileSessionLimit would have taken the session's kept downloads past 1 GiB.
	FileSessionLimit FileReason = "session_limit"
	// FileCopyFailed was not copied to storage.
	FileCopyFailed FileReason = "failed"
)

func filesQuery(path string) url.Values {
	return url.Values{"path": {path}}
}

// List returns the session's files: uploads and downloads, finished or not.
//
// The kept files of an ended session: Not yet served: the API answers 404 until this feature is switched on.
func (s *FileService) List(ctx context.Context, sessionID string, opts ...RequestOption) ([]*SessionFile, error) {
	var out struct {
		Files []*SessionFile `json:"files"`
	}
	if err := s.c.do(ctx, &request{method: http.MethodGet, path: sessionPath(sessionID, "files"), idempotent: true}, &out, opts); err != nil {
		return nil, err
	}
	return out.Files, nil
}

// Upload puts a file in the session under name, a plain file name such as "report.pdf", and
// returns it: the session keeps it at SessionFile.Path ("uploads/<name>") and the browser sees
// it at SessionFile.BrowserPath, for a file input. A body that is both an io.ReaderAt and an
// io.Seeker, such as an *os.File, *bytes.Reader or *strings.Reader, is sent from its current
// position with its length and retried after a failure; others are sent once. Upload never
// closes the body.
func (s *FileService) Upload(ctx context.Context, sessionID, name string, body io.Reader, opts ...RequestOption) (*SessionFile, error) {
	if body == nil {
		return nil, errors.New("stringbrowser: Upload needs a body")
	}
	var out SessionFile
	err := s.c.do(ctx, &request{
		method:      http.MethodPut,
		path:        sessionPath(sessionID, "files"),
		query:       url.Values{"name": {name}},
		body:        body,
		contentType: "application/octet-stream",
		idempotent:  true,
	}, &out, opts)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Delete deletes one of the session's files by its path, and its kept copy.
func (s *FileService) Delete(ctx context.Context, sessionID, path string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{
		method:     http.MethodDelete,
		path:       sessionPath(sessionID, "files"),
		query:      filesQuery(path),
		idempotent: true,
	}, nil, opts)
}

// DeleteAll deletes every kept download of an ended session, and clears the list's entries for
// downloads that were not kept. It works only on an ended session; delete a live session's
// files one by one with Delete.
//
// Not yet served: the API answers 404 until this feature is switched on.
func (s *FileService) DeleteAll(ctx context.Context, sessionID string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{
		method:     http.MethodDelete,
		path:       sessionPath(sessionID, "files"),
		query:      url.Values{"all": {"true"}},
		idempotent: true,
	}, nil, opts)
}

// DownloadParams reads part of a file.
type DownloadParams struct {
	// Offset skips this many bytes from the file's start, to resume a download that broke off.
	Offset int64
	// Length reads at most this many bytes from Offset; zero reads to the file's end.
	Length int64
	// IfRange is the ETag the earlier part came with. The part is served only if the file
	// still has it; otherwise the whole file is, from its start.
	IfRange string
}

// Download reads one of the session's files by its path; params may be nil for the whole file.
// Close the reader when done. When the API sends the file's digest with a whole file, the
// final Read checks it and returns ErrIntegrity on a mismatch; a part is not checked. An ended
// session's kept download is read from storage the same way.
//
// The kept files of an ended session: Not yet served: the API answers 404 until this feature is switched on.
func (s *FileService) Download(ctx context.Context, sessionID, path string, params *DownloadParams, opts ...RequestOption) (io.ReadCloser, error) {
	p := deref(params)
	if p.Offset < 0 || p.Length < 0 {
		return nil, errors.New("stringbrowser: DownloadParams.Offset and Length cannot be negative")
	}
	h := http.Header{}
	if p.Offset > 0 || p.Length > 0 {
		r := "bytes=" + strconv.FormatInt(p.Offset, 10) + "-"
		if p.Length > 0 {
			r += strconv.FormatInt(p.Offset+p.Length-1, 10)
		}
		h.Set("Range", r)
		if p.IfRange != "" {
			h.Set("If-Range", p.IfRange)
		}
	}
	resp, err := s.c.send(ctx, &request{
		method:     http.MethodGet,
		path:       sessionPath(sessionID, "files"),
		query:      filesQuery(path),
		header:     h,
		idempotent: true,
		stream:     true,
		accept:     "application/octet-stream",
	}, opts)
	if err != nil {
		return nil, err
	}
	want, ok := sha256Digest(resp.Header.Get("Repr-Digest"))
	if !ok || resp.StatusCode == http.StatusPartialContent {
		return resp.Body, nil
	}
	return &verifyingReader{rc: resp.Body, h: sha256.New(), want: want}, nil
}

// DownloadZip reads every completed download of the session as one zip, each file under the
// name the page suggested for it. Close the reader when done.
func (s *FileService) DownloadZip(ctx context.Context, sessionID string, opts ...RequestOption) (io.ReadCloser, error) {
	resp, err := s.c.send(ctx, &request{
		method:     http.MethodGet,
		path:       sessionPath(sessionID, "files", "downloads.zip"),
		idempotent: true,
		stream:     true,
		accept:     "application/zip",
	}, opts)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// sha256Digest reads the sha-256 member of an RFC 9530 digest field: sha-256=:<base64>:.
func sha256Digest(field string) ([]byte, bool) {
	for member := range strings.SplitSeq(field, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(member), "=")
		if !ok || !strings.EqualFold(k, "sha-256") {
			continue
		}
		v = strings.Trim(v, ":")
		sum, err := base64.StdEncoding.DecodeString(v)
		if err == nil && len(sum) == sha256.Size {
			return sum, true
		}
	}
	return nil, false
}

type verifyingReader struct {
	rc   io.ReadCloser
	h    hash.Hash
	want []byte
}

func (v *verifyingReader) Read(p []byte) (int, error) {
	n, err := v.rc.Read(p)
	v.h.Write(p[:n])
	if err == io.EOF && !bytes.Equal(v.h.Sum(nil), v.want) {
		return n, ErrIntegrity
	}
	return n, err
}

func (v *verifyingReader) Close() error { return v.rc.Close() }

// WaitDownloadParams configures WaitForDownload.
type WaitDownloadParams struct {
	// GUID waits for the download with this GUID (from the browser's download events). Without
	// it, WaitForDownload waits for the first download that completes after the call.
	GUID string
	// Timeout bounds the wait (2m by default); the context can end it sooner.
	Timeout time.Duration
	// PollInterval is the time between reads (1s by default).
	PollInterval time.Duration
}

// WaitForDownload polls the session's files until a download completes and returns it. A
// download that is canceled or was not kept is an error. When the Timeout or the context ends first the error
// is ErrWaitTimeout (or context.Canceled).
func (s *FileService) WaitForDownload(ctx context.Context, sessionID string, params *WaitDownloadParams, opts ...RequestOption) (*SessionFile, error) {
	p := deref(params)
	every := cmp.Or(max(p.PollInterval, 0), defaultDownloadPoll)
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(max(p.Timeout, 0), defaultDownloadTimeout))
	defer cancel()

	var before map[string]bool
	if p.GUID == "" {
		files, err := s.List(ctx, sessionID, opts...)
		if err != nil {
			return nil, waitErr(ctx, err)
		}
		before = map[string]bool{}
		for _, f := range files {
			if f.State != FileInProgress {
				before[f.key()] = true
			}
		}
	}
	return poll(ctx, every, func() (*SessionFile, bool, error) {
		files, err := s.List(ctx, sessionID, opts...)
		if err != nil {
			return nil, false, err
		}
		for _, f := range files {
			if f.GUID == "" || (p.GUID != "" && f.GUID != p.GUID) || before[f.key()] {
				continue
			}
			switch f.State {
			case FileCompleted:
				return f, true, nil
			case FileCanceled:
				return nil, false, errors.New("stringbrowser: download " + f.GUID + " was canceled")
			case FileFailed:
				return nil, false, errors.New("stringbrowser: download " + f.GUID + " was not kept: " + string(f.Reason))
			}
		}
		return nil, false, nil
	})
}

func (f *SessionFile) key() string {
	if f.GUID != "" {
		return f.GUID
	}
	return f.Path
}
