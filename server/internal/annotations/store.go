package annotations

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/charles161/verdictstream/server/internal/corpus"
)

var (
	ErrNotFound        = errors.New("annotation not found")
	ErrVersionConflict = errors.New("version conflict")
	ErrInvalidStatus   = errors.New("invalid status")
)

// Annotation is a versioned human-in-the-loop evidence decision tied to a page bounding box.
type Annotation struct {
	ID         string      `json:"id"`
	ClauseID   string      `json:"clauseId"`
	DocID      string      `json:"docId"`
	Page       int         `json:"page"`
	ClauseCode string      `json:"clauseCode"`
	BBox       corpus.BBox `json:"bbox"`
	Status     string      `json:"status"` // pending | verified | flagged | amended
	Reviewer   string      `json:"reviewer"`
	Note       string      `json:"note"`
	Version    int64       `json:"version"`
	ETag       string      `json:"etag"`
	UpdatedAt  string      `json:"updatedAt"`
}

// AuditEntry logs every versioned state transition for legal compliance.
type AuditEntry struct {
	AnnotationID   string `json:"annotationId"`
	PrevStatus     string `json:"prevStatus"`
	NextStatus     string `json:"nextStatus"`
	PrevVersion    int64  `json:"prevVersion"`
	NextVersion    int64  `json:"nextVersion"`
	Reviewer       string `json:"reviewer"`
	Note           string `json:"note"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	RecordedAt     string `json:"recordedAt"`
}

// CreateInput creates or upserts an annotation for a clause.
type CreateInput struct {
	ID             string      `json:"id"`
	ClauseID       string      `json:"clauseId"`
	DocID          string      `json:"docId"`
	Page           int         `json:"page"`
	ClauseCode     string      `json:"clauseCode"`
	BBox           corpus.BBox `json:"bbox"`
	Status         string      `json:"status"`
	Reviewer       string      `json:"reviewer"`
	Note           string      `json:"note"`
	IdempotencyKey string      `json:"-"`
}

// PatchInput mutates an existing annotation with optimistic concurrency control.
type PatchInput struct {
	Status         string `json:"status"`
	Reviewer       string `json:"reviewer"`
	Note           *string `json:"note,omitempty"`
	ExpectedETag   string `json:"-"`
	IdempotencyKey string `json:"-"`
}

// ConflictError carries the authoritative server state on 409 Conflict for UI diff/rollback.
type ConflictError struct {
	Current Annotation
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("version conflict: server at %s", e.Current.ETag)
}

func (e *ConflictError) Unwrap() error {
	return ErrVersionConflict
}

// Store is an in-memory thread-safe implementation matching the Postgres annotations schema.
type Store struct {
	mu           sync.RWMutex
	byID         map[string]Annotation
	byClauseID   map[string]string
	idempotency  map[string]Annotation
	audit        []AuditEntry
}

// NewStore creates a store seeded with empty initial state.
func NewStore() *Store {
	return &Store{
		byID:        make(map[string]Annotation),
		byClauseID:  make(map[string]string),
		idempotency: make(map[string]Annotation),
	}
}

// List returns all annotations sorted by most recently updated.
func (s *Store) List() []Annotation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Annotation, 0, len(s.byID))
	for _, a := range s.byID {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Get returns a single annotation by ID.
func (s *Store) Get(id string) (Annotation, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.byID[id]
	return a, ok
}

// AuditLog returns all recorded audit transitions.
func (s *Store) AuditLog() []AuditEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AuditEntry, len(s.audit))
	copy(out, s.audit)
	return out
}

// Create creates a new annotation (or updates existing clause annotation if same clauseId)
// honoring Idempotency-Key deduplication.
func (s *Store) Create(in CreateInput) (Annotation, bool, error) {
	if !isValidStatus(in.Status) {
		return Annotation{}, false, ErrInvalidStatus
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if in.IdempotencyKey != "" {
		if existing, ok := s.idempotency[in.IdempotencyKey]; ok {
			return existing, false, nil
		}
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	reviewer := strings.TrimSpace(in.Reviewer)
	if reviewer == "" {
		reviewer = "senior-counsel"
	}

	// If an annotation already exists for this clause, bump its version cleanly
	if existingID, ok := s.byClauseID[in.ClauseID]; ok && in.ClauseID != "" {
		cur := s.byID[existingID]
		prevStatus := cur.Status
		prevVer := cur.Version
		cur.Status = in.Status
		cur.Reviewer = reviewer
		if in.Note != "" {
			cur.Note = in.Note
		}
		cur.Version++
		cur.ETag = formatETag(cur.Version)
		cur.UpdatedAt = now
		s.byID[cur.ID] = cur
		if in.IdempotencyKey != "" {
			s.idempotency[in.IdempotencyKey] = cur
		}
		s.audit = append(s.audit, AuditEntry{
			AnnotationID:   cur.ID,
			PrevStatus:     prevStatus,
			NextStatus:     cur.Status,
			PrevVersion:    prevVer,
			NextVersion:    cur.Version,
			Reviewer:       reviewer,
			Note:           cur.Note,
			IdempotencyKey: in.IdempotencyKey,
			RecordedAt:     now,
		})
		return cur, false, nil
	}

	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = "ann-" + randomHex(6)
	}
	ann := Annotation{
		ID:         id,
		ClauseID:   in.ClauseID,
		DocID:      in.DocID,
		Page:       in.Page,
		ClauseCode: in.ClauseCode,
		BBox:       in.BBox,
		Status:     in.Status,
		Reviewer:   reviewer,
		Note:       in.Note,
		Version:    1,
		ETag:       formatETag(1),
		UpdatedAt:  now,
	}
	s.byID[ann.ID] = ann
	if ann.ClauseID != "" {
		s.byClauseID[ann.ClauseID] = ann.ID
	}
	if in.IdempotencyKey != "" {
		s.idempotency[in.IdempotencyKey] = ann
	}
	s.audit = append(s.audit, AuditEntry{
		AnnotationID:   ann.ID,
		PrevStatus:     "",
		NextStatus:     ann.Status,
		PrevVersion:    0,
		NextVersion:    1,
		Reviewer:       reviewer,
		Note:           ann.Note,
		IdempotencyKey: in.IdempotencyKey,
		RecordedAt:     now,
	})
	return ann, true, nil
}

// Patch updates an existing annotation, enforcing If-Match ETag concurrency and Idempotency-Key.
func (s *Store) Patch(id string, in PatchInput) (Annotation, error) {
	if in.Status != "" && !isValidStatus(in.Status) {
		return Annotation{}, ErrInvalidStatus
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if in.IdempotencyKey != "" {
		if existing, ok := s.idempotency[in.IdempotencyKey]; ok {
			return existing, nil
		}
	}

	cur, ok := s.byID[id]
	if !ok {
		return Annotation{}, ErrNotFound
	}

	if in.ExpectedETag != "" && normalizeETag(in.ExpectedETag) != normalizeETag(cur.ETag) {
		return Annotation{}, &ConflictError{Current: cur}
	}

	prevStatus := cur.Status
	prevVer := cur.Version
	if in.Status != "" {
		cur.Status = in.Status
	}
	if in.Note != nil {
		cur.Note = *in.Note
	}
	if strings.TrimSpace(in.Reviewer) != "" {
		cur.Reviewer = strings.TrimSpace(in.Reviewer)
	}
	cur.Version++
	cur.ETag = formatETag(cur.Version)
	cur.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	s.byID[id] = cur

	if in.IdempotencyKey != "" {
		s.idempotency[in.IdempotencyKey] = cur
	}
	s.audit = append(s.audit, AuditEntry{
		AnnotationID:   cur.ID,
		PrevStatus:     prevStatus,
		NextStatus:     cur.Status,
		PrevVersion:    prevVer,
		NextVersion:    cur.Version,
		Reviewer:       cur.Reviewer,
		Note:           cur.Note,
		IdempotencyKey: in.IdempotencyKey,
		RecordedAt:     cur.UpdatedAt,
	})
	return cur, nil
}

func isValidStatus(s string) bool {
	switch s {
	case "pending", "verified", "flagged", "amended":
		return true
	default:
		return false
	}
}

func formatETag(v int64) string {
	return fmt.Sprintf(`W/"v%d"`, v)
}

func normalizeETag(e string) string {
	e = strings.TrimSpace(e)
	e = strings.TrimPrefix(e, "W/")
	return strings.Trim(e, `"`)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
