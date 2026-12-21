// Package offpeak is the local idle-time task queue: work the user explicitly
// deferred runs unattended in the session that submitted it once that session
// is idle. The queue is one JSON manifest under a private state directory,
// guarded by a transaction lock and written atomically, so several processes
// agree on who claimed a task.
package offpeak

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"reasonix/internal/base/filelock"
	"reasonix/internal/base/fileutil"
)

const (
	SchemaVersion  = 1
	MaxPromptBytes = 8 << 10
	MaxTitleRunes  = 48
	manifestName   = "queue.json"
	lockName       = "queue.lock"
)

// Status is a task's position in the queue.
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

// Task is one deferred task. SessionPath pins the session it runs in; when the
// session has no persisted path yet, Workspace scopes it to that workspace.
type Task struct {
	ID          string    `json:"id"`
	Title       string    `json:"title,omitempty"`
	Prompt      string    `json:"prompt"`
	Workspace   string    `json:"workspace,omitempty"`
	SessionPath string    `json:"sessionPath,omitempty"`
	Model       string    `json:"model,omitempty"`
	Status      Status    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	StartedAt   time.Time `json:"startedAt,omitzero"`
	EndedAt     time.Time `json:"endedAt,omitzero"`
	Error       string    `json:"error,omitempty"`
	Result      string    `json:"result,omitempty"`
}

// Manifest is the on-disk queue file.
type Manifest struct {
	SchemaVersion int    `json:"schemaVersion"`
	Tasks         []Task `json:"tasks"`
}

// Store is the queue under one directory.
type Store struct {
	dir string
	now func() time.Time
}

// Open prepares dir as the queue store directory.
func Open(dir string) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("offpeak: state directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("offpeak: create store dir: %w", err)
	}
	return &Store{dir: dir, now: time.Now}, nil
}

// Dir is the directory the queue lives in.
func (s *Store) Dir() string { return s.dir }

func (s *Store) manifestPath() string { return filepath.Join(s.dir, manifestName) }

func (s *Store) locked(ctx context.Context, fn func() error) error {
	release, err := filelock.Acquire(ctx, filepath.Join(s.dir, lockName))
	if err != nil {
		return fmt.Errorf("offpeak: transaction lock: %w", err)
	}
	defer release()
	return fn()
}

func (s *Store) load() (Manifest, error) {
	data, err := os.ReadFile(s.manifestPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{SchemaVersion: SchemaVersion}, nil
		}
		return Manifest{}, fmt.Errorf("offpeak: read queue: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("offpeak: decode queue: %w", err)
	}
	if m.SchemaVersion != SchemaVersion {
		return Manifest{}, fmt.Errorf("offpeak: unsupported queue schema %d", m.SchemaVersion)
	}
	return m, nil
}

func (s *Store) write(m Manifest) error {
	m.SchemaVersion = SchemaVersion
	if m.Tasks == nil {
		m.Tasks = []Task{}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := fileutil.AtomicWriteFileStrict(s.manifestPath(), data, 0o600); err != nil {
		return fmt.Errorf("offpeak: write queue: %w", err)
	}
	return nil
}

func (s *Store) update(ctx context.Context, fn func(*Manifest) error) error {
	return s.locked(ctx, func() error {
		m, err := s.load()
		if err != nil {
			return err
		}
		if err := fn(&m); err != nil {
			return err
		}
		return s.write(m)
	})
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("offpeak: crypto/rand unavailable: " + err.Error())
	}
	return "opq_" + hex.EncodeToString(b[:])
}

func normalizeTitle(title, prompt string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = strings.TrimSpace(prompt)
		if i := strings.IndexAny(title, "\r\n"); i >= 0 {
			title = strings.TrimSpace(title[:i])
		}
	}
	runes := []rune(title)
	if len(runes) > MaxTitleRunes {
		runes = runes[:MaxTitleRunes]
	}
	return string(runes)
}

// Enqueue adds a queued task.
func (s *Store) Enqueue(ctx context.Context, task Task) (Task, error) {
	task.Prompt = strings.TrimSpace(task.Prompt)
	if task.Prompt == "" || len(task.Prompt) > MaxPromptBytes {
		return Task{}, fmt.Errorf("offpeak: prompt must be 1..%d bytes", MaxPromptBytes)
	}
	task.Title = normalizeTitle(task.Title, task.Prompt)
	task.ID = newID()
	task.Status = StatusQueued
	task.CreatedAt = s.now().UTC()
	task.StartedAt, task.EndedAt = time.Time{}, time.Time{}
	task.Error, task.Result = "", ""
	err := s.update(ctx, func(m *Manifest) error {
		m.Tasks = append(m.Tasks, task)
		return nil
	})
	if err != nil {
		return Task{}, err
	}
	return task, nil
}

// List returns every task, oldest first.
func (s *Store) List(ctx context.Context) ([]Task, error) {
	var out []Task
	err := s.locked(ctx, func() error {
		m, err := s.load()
		if err != nil {
			return err
		}
		out = append([]Task(nil), m.Tasks...)
		return nil
	})
	return out, err
}

// Cancel marks a queued task cancelled. A task already running or settled is
// refused.
func (s *Store) Cancel(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	return s.update(ctx, func(m *Manifest) error {
		for i := range m.Tasks {
			if m.Tasks[i].ID != id {
				continue
			}
			if m.Tasks[i].Status != StatusQueued {
				return fmt.Errorf("offpeak: task %s is %s, not queued", id, m.Tasks[i].Status)
			}
			m.Tasks[i].Status = StatusCancelled
			m.Tasks[i].EndedAt = s.now().UTC()
			return nil
		}
		return fmt.Errorf("offpeak: task %q not found", id)
	})
}

// ClaimNext atomically claims the oldest queued task for this session (by
// session path when persisted, else by workspace). The caller must Settle it.
func (s *Store) ClaimNext(ctx context.Context, sessionPath, workspace string) (Task, bool, error) {
	sessionPath = strings.TrimSpace(sessionPath)
	workspace = strings.TrimSpace(workspace)
	var claimed Task
	found := false
	err := s.update(ctx, func(m *Manifest) error {
		for i := range m.Tasks {
			t := &m.Tasks[i]
			if t.Status != StatusQueued {
				continue
			}
			matches := false
			if sessionPath != "" {
				matches = t.SessionPath != "" && t.SessionPath == sessionPath
			} else if workspace != "" {
				matches = t.SessionPath == "" && t.Workspace == workspace
			}
			if !matches {
				continue
			}
			t.Status = StatusRunning
			t.StartedAt = s.now().UTC()
			claimed = *t
			found = true
			return nil
		}
		return nil
	})
	if err != nil {
		return Task{}, false, err
	}
	return claimed, found, nil
}

// Settle records the outcome of a claimed task.
func (s *Store) Settle(ctx context.Context, id string, status Status, result, errMsg string) error {
	return s.update(ctx, func(m *Manifest) error {
		for i := range m.Tasks {
			if m.Tasks[i].ID != id {
				continue
			}
			if m.Tasks[i].Status != StatusRunning {
				return fmt.Errorf("offpeak: task %s is %s, not running", id, m.Tasks[i].Status)
			}
			m.Tasks[i].Status = status
			m.Tasks[i].EndedAt = s.now().UTC()
			m.Tasks[i].Result = trimRunes(strings.TrimSpace(result), 4000)
			m.Tasks[i].Error = trimRunes(strings.TrimSpace(errMsg), 2000)
			return nil
		}
		return fmt.Errorf("offpeak: task %q not found", id)
	})
}

func trimRunes(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
