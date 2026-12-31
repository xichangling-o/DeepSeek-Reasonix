// Package teamboard holds the Team workbench's task board (WS1). It is the
// session-scoped, side-car state the team run writes and the frontend reads:
// the graph nodes are a projection of it, not the source of truth.
//
// The file lives next to the session's own file, following the same side-car
// convention as the usage report (usagereport.Path, "<sessionPath>.telemetry.json"):
// "<sessionPath>.team.json". Writes are atomic (temp file + rename) and happen
// only inside the session lock; the frontend is a reader.
package teamboard

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// State is one task's position on the board.
type State string

const (
	StateQueued  State = "queued"
	StateRunning State = "running"
	StateReview  State = "review"
	StateDone    State = "done"
	StateFailed  State = "failed"
)

// Schema is the board file's format version. A file written by a different
// schema is discarded and rebuilt rather than half-read.
const Schema = 1

// TaskMessage is one bounded steering or member message recorded against a
// board task: the user's guidance or a sibling's note to the coordinator.
type TaskMessage struct {
	From string `json:"from"`
	Text string `json:"text"`
	At   int64  `json:"at,omitempty"`
}

// Task is one delegated item on the board.
type Task struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Role        string   `json:"role"`
	RoleInvalid bool     `json:"roleInvalid,omitempty"`
	Profile     string   `json:"profile"`
	State       State    `json:"state"`
	NodeID      string   `json:"nodeId,omitempty"`
	Attempt     int      `json:"attempt,omitempty"`
	RetryOf     string   `json:"retryOf,omitempty"`
	CheckIDs    []string `json:"checkIds,omitempty"`
	// Ref is the sub-agent reference the role's run persisted; Result is the
	// run's final answer in full (the workbench folds the display), and Error
	// is why a failed run stopped.
	Ref    string `json:"ref,omitempty"`
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
	// Failure is the host failure class; Read, Wrote, Tokens and WallMs are
	// derived from the run's result envelope rather than reported by the worker.
	Failure   string   `json:"failure,omitempty"`
	Read      []string `json:"read,omitempty"`
	Wrote     []string `json:"wrote,omitempty"`
	Tokens    int      `json:"tokens,omitempty"`
	WallMs    int64    `json:"wallMs,omitempty"`
	// Messages keeps the most recent bounded steering/member messages so the
	// workbench shows what was sent without another side channel.
	Messages  []TaskMessage `json:"messages,omitempty"`
	UpdatedAt int64         `json:"updatedAt"`
}

// Board is the whole board for one session.
type Board struct {
	Schema     int    `json:"schema"`
	SessionID  string `json:"sessionId"`
	TemplateID string `json:"templateId"`
	Goal       string `json:"goal"`
	Tasks      []Task `json:"tasks"`
}

// Path is where a session's board lives, given the session's own path.
func Path(sessionPath string) string {
	if sessionPath == "" {
		return ""
	}
	return sessionPath + ".team.json"
}

// Load reads the board for a session. A missing file is an empty board, not an
// error: a session that never ran a team task has no board, and the absence is
// the fact. A file whose schema does not match is discarded and rebuilt.
func Load(sessionPath string) (Board, error) {
	path := Path(sessionPath)
	if path == "" {
		return emptyBoard(), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return emptyBoard(), nil
		}
		return Board{}, err
	}
	var b Board
	if err := json.Unmarshal(data, &b); err != nil {
		return Board{}, fmt.Errorf("teamboard %s: %w", path, err)
	}
	if b.Schema != Schema {
		// A board from a different schema is not half-read: the writer and
		// reader disagree about the shape, so the next Save rebuilds it.
		return emptyBoard(), nil
	}
	if b.Tasks == nil {
		// An empty board answers with [] rather than null so every reader can
		// iterate it without a nil check.
		b.Tasks = []Task{}
	}
	return b, nil
}

func emptyBoard() Board {
	return Board{Schema: Schema, Tasks: []Task{}}
}

// Save writes the board for a session, atomically: a reader never sees a
// half-written file. The temp file sits beside the target so the rename stays
// on one filesystem.
func Save(sessionPath string, b Board) error {
	path := Path(sessionPath)
	if path == "" {
		return nil
	}
	b.Schema = Schema
	if b.Tasks == nil {
		b.Tasks = []Task{}
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".teamboard-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// Touch stamps a task's updated time. Save stamps every task it writes, so
// UpdatedAt is always the writer's now, not whatever a hand-built Board carried.
func touch(t *Task) {
	t.UpdatedAt = time.Now().UnixMilli()
}
