// Package workspace provides opt-in client access to Camp workspaces. It has no
// dependency on the server engine and never persists a delivery queue.
package workspace

import (
	"errors"
)

var (
	ErrInvalid        = errors.New("invalid workspace request")
	ErrReviewRejected = errors.New("comment was not posted")
	ErrDenied         = errors.New("workspace access denied")
	ErrConflict       = errors.New("workspace conflict")
	ErrUnavailable    = errors.New("workspace unavailable; save not confirmed")
)

const MaxCheckpointBytes = 256 << 10

type Binding struct {
	Version        int    `json:"version"`
	ServerID       string `json:"server_id"`
	SpaceID        string `json:"space_id"`
	RootDocumentID string `json:"root_document_id"`
	RootPath       string `json:"root_path"`
	RepoID         string `json:"repo_id"`
	Enabled        bool   `json:"enabled"`
}
type LocalBinding struct {
	Profile  string `json:"profile"`
	Launcher string `json:"launcher"`
}
type TaskRef struct {
	TaskKey     string `json:"task_key"`
	Integration string `json:"integration"`
	ExecutionID string `json:"execution_id"`
}
type SourceRef struct {
	RepoID     string `json:"repo_id,omitempty"`
	Path       string `json:"path,omitempty"`
	Commit     string `json:"commit,omitempty"`
	SHA256     string `json:"sha256"`
	Dirty      bool   `json:"dirty,omitempty"`
	DocumentID string `json:"document_id,omitempty"`
	Revision   string `json:"revision,omitempty"`
}
type Event struct {
	SchemaVersion int            `json:"schema_version"`
	EventID       string         `json:"event_id"`
	TaskRef       TaskRef        `json:"task"`
	Type          string         `json:"type"`
	At            string         `json:"at"`
	Actor         string         `json:"actor"`
	Inputs        []SourceRef    `json:"inputs"`
	Payload       map[string]any `json:"payload"`
}
type BriefUpdate struct {
	DocumentID       string         `json:"document_id,omitempty"`
	ExpectedRevision string         `json:"expected_revision,omitempty"`
	Text             string         `json:"text"`
	Metadata         map[string]any `json:"metadata,omitempty"`
	Create           bool           `json:"create,omitempty"`
}
type Checkpoint struct {
	Event Event        `json:"event"`
	Brief *BriefUpdate `json:"brief,omitempty"`
}
type Result struct {
	SchemaVersion int    `json:"schema_version"`
	Status        string `json:"status"`
	EventID       string `json:"event_id,omitempty"`
	DocumentID    string `json:"document_id,omitempty"`
	Revision      string `json:"revision,omitempty"`
	ErrorCode     string `json:"error_code,omitempty"`
	Message       string `json:"message,omitempty"`
}

// Page retains the server's full bounded response, including coverage and cursors.
type Page = map[string]any
type ReadPage = map[string]any
type MapRequest struct{ Space, Path, Cursor string }
type ReadRequest struct {
	Space, DocumentID, Path, Revision string
	Line, Offset, Limit               int
}

func Decode(data []byte, target any) error { return decodeStrict(data, target) }
func resultError(err error) Result {
	r := Result{SchemaVersion: 1, Status: "failed", ErrorCode: "invalid", Message: ErrInvalid.Error()}
	switch {
	case errors.Is(err, ErrDenied):
		r.Status = "denied"
		r.ErrorCode = "denied"
		r.Message = ErrDenied.Error()
	case errors.Is(err, ErrConflict):
		r.ErrorCode = "conflict"
		r.Message = ErrConflict.Error()
	case errors.Is(err, ErrUnavailable):
		r.Status = "unsaved"
		r.ErrorCode = "unavailable"
		r.Message = ErrUnavailable.Error()
	}
	return r
}
