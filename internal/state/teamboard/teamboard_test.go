package teamboard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reasonix/internal/base/testenv"
	"testing"
)

func TestLoadMissingFileIsEmptyBoard(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "session.jsonl")
	b, err := Load(path)
	if err != nil {
		t.Fatalf("Load on missing file: %v", err)
	}
	if len(b.Tasks) != 0 || b.Schema != Schema {
		t.Fatalf("missing file loaded %+v, want an empty board", b)
	}
}

// The board is a side-car beside the session file, the same convention the
// usage report uses: "<sessionPath>.team.json".
func TestPathIsASideCarOfTheSessionFile(t *testing.T) {
	if got := Path("/tmp/sess.jsonl"); got != "/tmp/sess.jsonl.team.json" {
		t.Fatalf("Path = %q, want /tmp/sess.jsonl.team.json", got)
	}
	if got := Path(""); got != "" {
		t.Fatalf("Path(empty) = %q, want empty", got)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "session.jsonl")
	want := Board{
		Schema:     Schema,
		SessionID:  "sess-1",
		TemplateID: "default",
		Goal:       "ship it",
		Tasks: []Task{
			{ID: "t1", Title: "audit", Role: "review", Profile: "review", State: StateQueued, UpdatedAt: 1},
			{ID: "t2", Title: "fix", Role: "coder", Profile: "coder", State: StateRunning, NodeID: "call/2", Attempt: 2, RetryOf: "t1", CheckIDs: []string{"c1"}, UpdatedAt: 2},
		},
	}
	if err := Save(path, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Save stamps every task's UpdatedAt with the writer's now, so only the
	// fields the writer chose are compared here.
	if got.SessionID != want.SessionID || got.TemplateID != want.TemplateID || got.Goal != want.Goal {
		t.Fatalf("board header = %+v, want %+v", got, want)
	}
	if len(got.Tasks) != 2 || got.Tasks[0].ID != "t1" || got.Tasks[1].RetryOf != "t1" || got.Tasks[1].Attempt != 2 || len(got.Tasks[1].CheckIDs) != 1 {
		t.Fatalf("tasks = %+v, want the saved pair", got.Tasks)
	}
}

// A reader must never see a half-written file: Save writes a temp file beside
// the target and renames, so an interrupted write leaves the old file intact.
func TestSaveIsAtomic(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "session.jsonl")
	if err := Save(path, Board{Schema: Schema, Tasks: []Task{{ID: "a"}}}); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	// A board that cannot marshal is impossible here (MarshalIndent of a
	// struct), so the atomicity contract is checked structurally: no temp
	// files are left behind and the target still parses after a Save.
	if err := Save(path, Board{Schema: Schema, Tasks: []Task{{ID: "b"}}}); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	var leftovers []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "session.jsonl" && filepath.Ext(e.Name()) == ".tmp" {
			leftovers = append(leftovers, e.Name())
		}
	}
	if len(leftovers) != 0 {
		t.Fatalf("Save left temp files: %v", leftovers)
	}
	b, err := Load(path)
	if err != nil || len(b.Tasks) != 1 || b.Tasks[0].ID != "b" {
		t.Fatalf("after second Save: %+v, err=%v, want the new board", b, err)
	}
}

// A board written by a different schema is not half-read: the reader drops it
// and the next Save rebuilds it.
func TestLoadDiscardsSchemaMismatch(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "session.jsonl")
	if err := os.WriteFile(path, []byte(`{"schema":99,"sessionId":"x","tasks":[{"id":"stale"}]}`), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	b, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(b.Tasks) != 0 {
		t.Fatalf("schema-mismatched board loaded %+v, want it dropped", b.Tasks)
	}
}

func TestLoadNormalizesNilTasksToEmptySlice(t *testing.T) {
	dir := testenv.TempDir(t)
	path := filepath.Join(dir, "session.jsonl")
	if err := os.WriteFile(path, []byte(`{"schema":1,"sessionId":"s","tasks":null}`), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	b, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if b.Tasks == nil || len(b.Tasks) != 0 {
		t.Fatalf("tasks = %#v, want a non-nil empty slice", b.Tasks)
	}
	missing, err := Load(filepath.Join(dir, "missing.jsonl"))
	if err != nil {
		t.Fatalf("Load missing: %v", err)
	}
	if missing.Tasks == nil {
		t.Fatal("missing board tasks is nil, want an empty slice for JSON []")
	}
}

// The file on disk carries the schema stamp and the exact shape the frontend
// reads: field names stay as the wire contract names them. The board is a
// side-car beside the session file, so it lives at Path(sessionPath).
func TestSavedFileShape(t *testing.T) {
	dir := testenv.TempDir(t)
	sessionPath := filepath.Join(dir, "session.jsonl")
	if err := Save(sessionPath, Board{Schema: Schema, SessionID: "s", Tasks: []Task{{ID: "t", Role: "coder", RoleInvalid: true, State: StateReview}}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	raw, err := os.ReadFile(Path(sessionPath))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var v map[string]json.RawMessage
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("saved file is not JSON: %v", err)
	}
	for _, key := range []string{"schema", "sessionId", "templateId", "goal", "tasks"} {
		if _, ok := v[key]; !ok {
			t.Fatalf("saved file is missing key %q", key)
		}
	}
}
