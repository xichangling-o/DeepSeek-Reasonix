package delegation

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/provider"
	"reasonix/internal/contract/tool"
)

func TestMailboxSendReadDrainAndValidation(t *testing.T) {
	box := NewMailbox()
	box.Register("alpha")
	box.Register("beta")
	if err := box.Send("alpha", "beta", "found the caller"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := box.Send("beta", "parent", "summary for parent"); err != nil {
		t.Fatalf("Send parent: %v", err)
	}
	if err := box.Send("alpha", "nobody", "x"); err == nil {
		t.Fatal("Send accepted an unregistered recipient")
	}
	if err := box.Send("alpha", "beta", "   "); err == nil {
		t.Fatal("Send accepted empty text")
	}
	got := box.Read("beta")
	if len(got) != 1 || got[0].From != "alpha" || got[0].Text != "found the caller" {
		t.Fatalf("Read(beta) = %+v", got)
	}
	if again := box.Read("beta"); len(again) != 1 {
		t.Fatalf("Read must not drain: %+v", again)
	}
	if drained := box.Drain("beta"); len(drained) != 1 {
		t.Fatalf("Drain(beta) = %+v", drained)
	}
	if empty := box.Drain("beta"); len(empty) != 0 {
		t.Fatalf("second Drain(beta) = %+v", empty)
	}
	parent := box.Drain("parent")
	if len(parent) != 1 || parent[0].From != "beta" || parent[0].Text != "summary for parent" {
		t.Fatalf("Drain(parent) = %+v", parent)
	}
}

func TestMailboxToolsRoundTrip(t *testing.T) {
	box := NewMailbox()
	box.Register("sibling")
	box.Register("me")
	ctx := WithMailbox(context.Background(), box, "me")
	reg := tool.NewRegistry()
	attachMailboxTools(reg, ctx)
	send, ok := reg.Get("send_subagent_message")
	if !ok {
		t.Fatal("send_subagent_message was not attached")
	}
	read, ok := reg.Get("read_subagent_messages")
	if !ok {
		t.Fatal("read_subagent_messages was not attached")
	}
	if _, err := send.Execute(ctx, json.RawMessage(`{"to":"sibling","message":"hello"}`)); err != nil {
		t.Fatalf("send tool: %v", err)
	}
	if got := box.Read("sibling"); len(got) != 1 || got[0].Text != "hello" || got[0].From != "me" {
		t.Fatalf("sibling inbox = %+v", got)
	}
	if err := box.Send("sibling", "me", "reply"); err != nil {
		t.Fatal(err)
	}
	out, err := read.Execute(ctx, json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("read tool: %v", err)
	}
	if !strings.Contains(out, `"reply"`) {
		t.Fatalf("read output = %s", out)
	}
	out, err = read.Execute(ctx, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `"reply"`) {
		t.Fatalf("second read should be empty, got %s", out)
	}
}

func TestMailboxToolsNotAttachedWithoutGroup(t *testing.T) {
	reg := tool.NewRegistry()
	attachMailboxTools(reg, context.Background())
	if reg.Len() != 0 {
		t.Fatalf("attached %d tools without a mailbox", reg.Len())
	}
}

func TestContinueMessagesLoadsPriorTranscript(t *testing.T) {
	store := NewSubagentStore(testenv.TempDir(t))
	root := testenv.TempDir(t)
	run, err := store.PrepareFresh(SubagentSpec{
		Kind: "task", Name: "worker", ParentSession: "parent-session",
		ExecutionID: "exec-1", WorkspaceRoot: root, SystemPrompt: "system prompt",
	})
	if err != nil {
		t.Fatalf("PrepareFresh: %v", err)
	}
	defer run.Release()
	run.Session.Add(provider.Message{Role: provider.RoleUser, Content: "first question"})
	run.Session.Add(provider.Message{Role: provider.RoleAssistant, Content: "first answer"})
	if err := store.SaveCompleted(run); err != nil {
		t.Fatalf("SaveCompleted: %v", err)
	}
	msgs, err := store.ContinueMessages(run.Ref, "parent-session", root)
	if err != nil {
		t.Fatalf("ContinueMessages: %v", err)
	}
	if len(msgs) != 2 || msgs[0].Content != "first question" || msgs[1].Content != "first answer" {
		t.Fatalf("prior messages = %+v", msgs)
	}
	if _, err := store.ContinueMessages(run.Ref, "other-parent", root); err == nil {
		t.Fatal("ContinueMessages allowed a different parent session")
	}
	if _, err := store.ContinueMessages(run.Ref, "parent-session", "/some/other/workspace"); err == nil {
		t.Fatal("ContinueMessages allowed a different workspace")
	}
	if _, err := store.ContinueMessages("not-a-ref", "parent-session", root); err == nil {
		t.Fatal("ContinueMessages accepted an invalid ref")
	}
	var nilStore *SubagentStore
	if _, err := nilStore.ContinueMessages(run.Ref, "parent-session", root); err == nil {
		t.Fatal("nil store accepted a continuation")
	}
}
