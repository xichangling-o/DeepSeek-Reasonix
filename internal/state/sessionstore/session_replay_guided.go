package sessionstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// eventLogSessionPath derives the transcript an event log belongs to: replay
// finds the index sidecar itself instead of every caller carrying both paths.
// The sidecar naming is the store's own contract (store.SessionEventLog).
func eventLogSessionPath(logPath string) string {
	return strings.TrimSuffix(logPath, ".events.jsonl") + ".jsonl"
}

func replaySessionEventRecords(logPath string, limits sessionReplayLimits) (sessionEventReplay, error) {
	f, err := os.Open(logPath)
	if err != nil {
		return sessionEventReplay{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return sessionEventReplay{}, err
	}
	if info.Size() > limits.maxBytes {
		return sessionEventReplay{size: info.Size()}, sessionReplayLimitError(logPath, "encoded_bytes", info.Size(), limits.maxBytes)
	}
	// Guided start: the index names where the newest replace begins, and a
	// replace rewrites the whole transcript, so the records before it are
	// discarded state. LogSize must match or another writer moved the log.
	start := int64(0)
	if strings.HasSuffix(logPath, ".events.jsonl") {
		if idx, err := readSessionEventIndex(eventLogSessionPath(logPath)); err == nil && idx != nil &&
			idx.LogSize == info.Size() && idx.LastReplaceOffset > 0 && idx.LastReplaceOffset < info.Size() {
			start = idx.LastReplaceOffset
		}
	}
	if start > 0 {
		replay, replaceFirst, err := replayFrom(f, logPath, info.Size(), start, true, limits)
		if err != nil {
			// A real decode or budget failure: the same bytes lie ahead of a
			// full replay, so falling back would only re-read them.
			return replay, err
		}
		if replaceFirst {
			return replay, nil
		}
		// The offset lied; the whole log is the truth.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return sessionEventReplay{}, err
		}
	}
	replay, _, err := replayFrom(f, logPath, info.Size(), 0, false, limits)
	return replay, err
}

// replayFrom replays records from byte offset. With requireReplaceFirst the
// first record must be a replace — a guided start that lands anywhere else
// means the index lied, and the caller falls back to the whole log.
func replayFrom(f *os.File, logPath string, size int64, start int64, requireReplaceFirst bool, limits sessionReplayLimits) (sessionEventReplay, bool, error) {
	replay := sessionEventReplay{size: size}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return replay, false, err
	}
	// start is also the byte budget's base: a guided replay reads less of the
	// same file, so its offsets stay absolute and its budget untouched.
	reader := newSessionRecordReaderAt(limits.reader(f), logPath, limits.maxBytes, start)
	requireReplace := requireReplaceFirst
	for {
		if err := limits.err(); err != nil {
			return replay, true, err
		}
		raw, _, err := reader.next()
		if err != nil {
			if err := limits.err(); err != nil {
				return replay, true, err
			}
			if errors.Is(err, ErrSessionReplayLimitExceeded) {
				return replay, true, err
			}
			if errors.Is(err, io.EOF) {
				return replay, true, nil
			}
			replay.damaged = true
			return replay, true, nil
		}
		var rec sessionEventWireRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			replay.damaged = true
			return replay, true, nil
		}
		if requireReplace {
			// A guided start that lands on anything but a replace means the
			// index lied about its own log; only the whole log is the truth.
			if rec.Type != sessionEventTypeReplace {
				return replay, false, nil
			}
			requireReplace = false
		}
		if !nativeSessionEventSchema(rec.SchemaVersion) {
			return replay, true, fmt.Errorf("decode session event log %s: unsupported schema version %d", logPath, rec.SchemaVersion)
		}
		if replay.records >= limits.maxRecords {
			return replay, true, sessionReplayLimitError(logPath, "event_records", int64(replay.records+1), int64(limits.maxRecords))
		}
		switch rec.Type {
		case sessionEventTypeReplace:
			if limits.tailBudget == 0 {
				if err := limits.payloadErr(logPath, int64(len(rec.Messages))); err != nil {
					return replay, true, err
				}
			}
			replay.dropped, replay.sizes = 0, nil
			msgs, collectionItems, err := decodeSessionEventMessages(logPath, rec.Messages, 0, 0, limits)
			if err == nil {
				collectionItems, err = resolveSessionEventImages(logPath, msgs, rec.ImageBlobs, collectionItems, limits)
			}
			if err != nil {
				if errors.Is(err, ErrSessionReplayLimitExceeded) || limits.err() != nil {
					return replay, true, err
				}
				replay.damaged = true
				return replay, true, nil
			}
			replay.msgs = msgs
			replay.payloadBytes = int64(len(rec.Messages))
			replay.collectionItems = collectionItems
			replay.times = make([]time.Time, len(replay.msgs))
			replay.trimToTail(limits)
		case sessionEventTypeAppend:
			if rec.MessageIndex != replay.dropped+len(replay.msgs) {
				replay.damaged = true
				return replay, true, nil
			}
			if limits.tailBudget == 0 {
				if err := limits.payloadErr(logPath, replay.payloadBytes+int64(len(rec.Messages))); err != nil {
					return replay, true, err
				}
			}
			msgs, collectionItems, err := decodeSessionEventMessages(
				logPath, rec.Messages, len(replay.msgs), replay.collectionItems, limits,
			)
			if err == nil {
				collectionItems, err = resolveSessionEventImages(logPath, msgs, rec.ImageBlobs, collectionItems, limits)
			}
			if err != nil {
				if errors.Is(err, ErrSessionReplayLimitExceeded) || limits.err() != nil {
					return replay, true, err
				}
				replay.damaged = true
				return replay, true, nil
			}
			replay.msgs = append(replay.msgs, msgs...)
			replay.payloadBytes += int64(len(rec.Messages))
			replay.collectionItems = collectionItems
			for range msgs {
				replay.times = append(replay.times, rec.CreatedAt)
			}
			replay.trimToTail(limits)
		default:
			return replay, true, fmt.Errorf("decode session event log %s: unsupported event type %q", logPath, rec.Type)
		}
		replay.records++
		replay.lastGoodEnd = reader.offset
	}
}
