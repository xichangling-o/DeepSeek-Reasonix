package sessionstore

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/provider"
	"reasonix/internal/state/store"
)

// The event index guides replay from the last replace record: the bytes
// before it are discarded state. These tests pin the writer's offset
// bookkeeping, the guided read, the lying-index fallback, and torn tails.

func guidedDigest() [sha256.Size]byte { return sha256.Sum256([]byte("guided")) }

func mustIndex(t *testing.T, path string) *sessionEventIndex {
	t.Helper()
	idx, err := readSessionEventIndex(path)
	if err != nil {
		t.Fatalf("read event index: %v", err)
	}
	if idx == nil {
		t.Fatal("event index missing")
	}
	return idx
}

func turnMessages(prefix string, turns int) []provider.Message {
	var msgs []provider.Message
	for range turns {
		msgs = append(msgs,
			provider.Message{Role: provider.RoleUser, Content: prefix + " prompt"},
			provider.Message{Role: provider.RoleAssistant, Content: prefix + " reply"},
		)
	}
	return msgs
}

func logSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(store.SessionEventLog(path))
	if err != nil {
		t.Fatalf("stat event log: %v", err)
	}
	return info.Size()
}

func TestEventIndexTracksLastReplaceOffset(t *testing.T) {
	path := filepath.Join(testenv.TempDir(t), "session.jsonl")
	s := sessionWithTurns(t, path, 1)
	if idx := mustIndex(t, path); idx.LastReplaceOffset != 0 {
		t.Fatalf("first snapshot replace offset = %d, want 0", idx.LastReplaceOffset)
	}

	s.Add(provider.Message{Role: provider.RoleUser, Content: "second prompt"})
	s.Add(provider.Message{Role: provider.RoleAssistant, Content: "second reply"})
	if err := s.SaveSnapshot(path); err != nil {
		t.Fatalf("append save: %v", err)
	}
	if idx := mustIndex(t, path); idx.LastReplaceOffset != 0 {
		t.Fatalf("append save moved last replace offset to %d, want 0 (inherited)", idx.LastReplaceOffset)
	}

	sizeBefore := logSize(t, path)
	// A mid-history edit is not append-shaped: the save must land a full
	// replace record, appended at the former log end.
	edited := turnMessages("first", 1)
	edited[0].Content = "edited prompt"
	edited = append(edited, turnMessages("second", 1)...)
	s.Replace(edited)
	if err := s.SaveRewrite(path); err != nil {
		t.Fatalf("rewrite save: %v", err)
	}
	if idx := mustIndex(t, path); idx.LastReplaceOffset != sizeBefore {
		t.Fatalf("last replace offset = %d, want %d (the rewrite replace appends at the former log end)", idx.LastReplaceOffset, sizeBefore)
	}
}

func TestGuidedReplaySkipsRecordsBeforeLastReplace(t *testing.T) {
	path := filepath.Join(testenv.TempDir(t), "session.jsonl")
	first := turnMessages("first", 1)
	if err := appendSessionReplaceEvent(path, first, guidedDigest(), 0, "snapshot"); err != nil {
		t.Fatalf("seed replace: %v", err)
	}
	// A record a newer binary wrote: un-decodable by this build, parked in the
	// state the last replace discards anyway.
	future, err := os.OpenFile(store.SessionEventLog(path), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	if _, err := future.Write([]byte(`{"schema_version":999,"type":"append","message_index":1,"messages":[]}` + "\n")); err != nil {
		t.Fatalf("write future record: %v", err)
	}
	future.Close()

	final := append(append([]provider.Message{}, first...), turnMessages("second", 1)...)
	sizeBefore := logSize(t, path)
	if err := appendSessionReplaceEvent(path, final, guidedDigest(), 1, "rewrite"); err != nil {
		t.Fatalf("final replace: %v", err)
	}
	if err := writeSessionEventIndex(path, final, guidedDigest(), 2, sizeBefore); err != nil {
		t.Fatalf("write index: %v", err)
	}

	msgs, fromEvents, damaged, err := loadSessionMessages(path)
	if err != nil {
		t.Fatalf("guided load: %v", err)
	}
	if !fromEvents || damaged {
		t.Fatalf("fromEvents=%v damaged=%v, want true false", fromEvents, damaged)
	}
	if len(msgs) != len(final) {
		t.Fatalf("guided replay = %d messages, want %d", len(msgs), len(final))
	}
}

func TestGuidedReplayFallsBackWhenOffsetLies(t *testing.T) {
	path := filepath.Join(testenv.TempDir(t), "session.jsonl")
	first := turnMessages("first", 1)
	if err := appendSessionReplaceEvent(path, first, guidedDigest(), 0, "snapshot"); err != nil {
		t.Fatalf("seed replace: %v", err)
	}
	second := turnMessages("second", 1)
	appendOffset := logSize(t, path)
	if err := appendSessionAppendEvent(path, len(first), second, guidedDigest(), 1); err != nil {
		t.Fatalf("append event: %v", err)
	}
	full := append(append([]provider.Message{}, first...), second...)
	if err := appendSessionReplaceEvent(path, full, guidedDigest(), 2, "rewrite"); err != nil {
		t.Fatalf("final replace: %v", err)
	}
	// A lie: the offset names the append record, whose first record is not a
	// replace, so the guided read must fall back to the whole log.
	if err := writeSessionEventIndex(path, full, guidedDigest(), 3, appendOffset); err != nil {
		t.Fatalf("write index: %v", err)
	}

	msgs, _, damaged, err := loadSessionMessages(path)
	if err != nil {
		t.Fatalf("load with lying offset: %v", err)
	}
	if damaged {
		t.Fatal("fallback replay reported damage the full log does not have")
	}
	if len(msgs) != len(full) {
		t.Fatalf("fallback replay = %d messages, want %d", len(msgs), len(full))
	}
}

func TestSessionImageBlobCacheSkipsRereadWhileFileExists(t *testing.T) {
	dir := filepath.Join(testenv.TempDir(t), "blobs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	content := "image payload for the cache test"
	key := sessionImageKey(content)
	name := strings.TrimPrefix(key, sessionImageBlobScheme)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	url, ok := readSessionImageBlob(dir, key)
	if !ok {
		t.Fatal("blob read failed before any caching")
	}
	// The key names these exact bytes, so a cached hit is the answer even
	// after the file's contents were damaged; the first read verified them.
	if err := os.WriteFile(filepath.Join(dir, name), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, ok := readSessionImageBlob(dir, key)
	if !ok || again != url {
		t.Fatalf("cached read = %q, %v; want the first read's data URL", again, ok)
	}
}

func TestGuidedReplayPreservesTornTailSemantics(t *testing.T) {
	path := filepath.Join(testenv.TempDir(t), "session.jsonl")
	first := turnMessages("first", 1)
	if err := appendSessionReplaceEvent(path, first, guidedDigest(), 0, "snapshot"); err != nil {
		t.Fatalf("seed replace: %v", err)
	}
	second := turnMessages("second", 1)
	if err := appendSessionAppendEvent(path, len(first), second, guidedDigest(), 1); err != nil {
		t.Fatalf("append event: %v", err)
	}
	full := append(append([]provider.Message{}, first...), second...)
	rewriteOffset := logSize(t, path)
	if err := appendSessionReplaceEvent(path, full, guidedDigest(), 2, "rewrite"); err != nil {
		t.Fatalf("final replace: %v", err)
	}
	clean := logSize(t, path)
	if err := writeSessionEventIndex(path, full, guidedDigest(), 3, rewriteOffset); err != nil {
		t.Fatalf("write index: %v", err)
	}

	logPath := store.SessionEventLog(path)
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	if _, err := f.Write([]byte(`{"schema_version":1,"type":"append","message_index":4,"mess`)); err != nil {
		t.Fatalf("write torn tail: %v", err)
	}
	f.Close()

	msgs, _, damaged, err := loadSessionMessages(path)
	if err != nil {
		t.Fatalf("load with torn tail: %v", err)
	}
	if !damaged {
		t.Fatal("torn tail must report damage")
	}
	if len(msgs) != len(full) {
		t.Fatalf("messages with torn tail = %d, want %d", len(msgs), len(full))
	}

	if err := repairSessionEventLogTail(path); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if got := logSize(t, path); got != clean {
		t.Fatalf("log size after repair = %d, want %d (torn bytes truncated at the damage offset)", got, clean)
	}
}
