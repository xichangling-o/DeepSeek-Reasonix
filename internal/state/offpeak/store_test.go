package offpeak

import (
	"context"
	"testing"

	"reasonix/internal/base/testenv"
)

func TestEnqueueClaimSettleAndCancel(t *testing.T) {
	store, err := Open(testenv.TempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := store.Enqueue(ctx, Task{Prompt: "   "}); err == nil {
		t.Fatal("Enqueue accepted an empty prompt")
	}
	task, err := store.Enqueue(ctx, Task{Title: "nightly cleanup", Prompt: "clean up", Workspace: "/w", SessionPath: "session-a"})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if task.ID == "" || task.Status != StatusQueued || task.Title != "nightly cleanup" {
		t.Fatalf("enqueued task = %+v", task)
	}
	if _, ok, err := store.ClaimNext(ctx, "session-b", "/w"); err != nil || ok {
		t.Fatalf("ClaimNext for another session = ok=%v err=%v, want none", ok, err)
	}
	claimed, ok, err := store.ClaimNext(ctx, "session-a", "/w")
	if err != nil || !ok || claimed.ID != task.ID || claimed.Status != StatusRunning {
		t.Fatalf("ClaimNext = %+v ok=%v err=%v", claimed, ok, err)
	}
	if _, ok, _ := store.ClaimNext(ctx, "session-a", "/w"); ok {
		t.Fatal("a running task was claimed twice")
	}
	if err := store.Cancel(ctx, task.ID); err == nil {
		t.Fatal("Cancel accepted a running task")
	}
	if err := store.Settle(ctx, task.ID, StatusCompleted, "all done", ""); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	tasks, err := store.List(ctx)
	if err != nil || len(tasks) != 1 || tasks[0].Status != StatusCompleted || tasks[0].Result != "all done" || tasks[0].EndedAt.IsZero() {
		t.Fatalf("List after settle = %+v err=%v", tasks, err)
	}
	if err := store.Settle(ctx, task.ID, StatusFailed, "", "late"); err == nil {
		t.Fatal("Settle accepted a settled task")
	}
}

func TestWorkspaceFallbackAndCancelQueued(t *testing.T) {
	store, err := Open(testenv.TempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	task, err := store.Enqueue(ctx, Task{Prompt: "no session path yet", Workspace: "/w2"})
	if err != nil {
		t.Fatal(err)
	}
	if task.Title == "" {
		t.Fatal("title should default to the prompt's first line")
	}
	if _, ok, _ := store.ClaimNext(ctx, "session-x", "/other"); ok {
		t.Fatal("claimed a task for another workspace")
	}
	if err := store.Cancel(ctx, task.ID); err != nil {
		t.Fatalf("Cancel queued: %v", err)
	}
	if _, ok, _ := store.ClaimNext(ctx, "", "/w2"); ok {
		t.Fatal("claimed a cancelled task")
	}
	second, err := store.Enqueue(ctx, Task{Prompt: "run me", Workspace: "/w2"})
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := store.ClaimNext(ctx, "", "/w2")
	if err != nil || !ok || claimed.ID != second.ID {
		t.Fatalf("workspace claim = %+v ok=%v err=%v", claimed, ok, err)
	}
}
