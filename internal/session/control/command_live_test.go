package control

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"reasonix/internal/base/testenv"
	"reasonix/internal/contract/agentcomposition"
	"reasonix/internal/contract/event"
	"reasonix/internal/contract/tool"
	"reasonix/internal/ext/command"
	"reasonix/internal/runtime/agent"
	"reasonix/internal/runtime/agent/testutil"
	"reasonix/internal/state/sessionstore"
)

func liveBinding(def agentcomposition.Definition) *agentcomposition.Binding {
	b := &agentcomposition.Binding{
		FormatVersion: agentcomposition.LiveBindingVersion,
		ResourceMode:  agentcomposition.LiveResources,
		Resolved:      def,
		Version:       agentcomposition.Version{Definition: def, Revision: agentcomposition.Revision(def)},
	}
	b.Seal()
	return b
}

func commandNames(cmds []command.Command) []string {
	out := make([]string, 0, len(cmds))
	for _, cmd := range cmds {
		out = append(out, cmd.Name)
	}
	return out
}

func hasCommand(cmds []command.Command, name string) bool {
	for _, cmd := range cmds {
		if cmd.Name == name {
			return true
		}
	}
	return false
}

func TestLiveCommandsCacheHonorsWindowAndBinding(t *testing.T) {
	home := testenv.TempDir(t)
	t.Setenv("REASONIX_HOME", home)
	root := testenv.TempDir(t)
	write := func(name string) {
		dir := filepath.Join(root, ".reasonix", "commands")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		body := "---\ndescription: " + name + "\n---\nbody\n"
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("one")
	dir := testenv.TempDir(t)
	sess := sessionstore.NewSession("sys")
	exec := agent.New(testutil.NewMock("exec"), tool.NewRegistry(), sess, agent.Options{}, event.Discard)
	sink, _, _ := collectSink()
	c := New(Options{
		Runner: exec, Executor: exec, Sink: sink, WorkspaceRoot: root,
		SessionDir: dir, SessionPath: filepath.Join(dir, "s.jsonl"),
	})
	t.Cleanup(func() { c.Close(); c.autosaveWG.Wait() })
	now := time.Unix(1000, 0)
	c.liveCmds.now = func() time.Time { return now }

	defs := agentcomposition.Builtins()
	c.BindComposition(liveBinding(defs[0]))
	if cmds := c.Commands(); !hasCommand(cmds, "one") {
		t.Fatalf("Commands() = %v, want one", commandNames(cmds))
	}
	write("two")
	if cmds := c.Commands(); hasCommand(cmds, "two") {
		t.Fatalf("Commands() = %v, want the walk cached inside its window", commandNames(cmds))
	}
	now = now.Add(liveCommandCacheTTL)
	if cmds := c.Commands(); !hasCommand(cmds, "two") {
		t.Fatalf("Commands() = %v, want two after the window", commandNames(cmds))
	}

	write("three")
	next := liveBinding(defs[0])
	next.Version.Revision = "other-revision"
	next.Seal()
	c.BindComposition(next)
	if cmds := c.Commands(); !hasCommand(cmds, "three") {
		t.Fatalf("Commands() = %v, want a binding change to miss the cache", commandNames(cmds))
	}
}

func TestCompletionDataForSharesArgDataAcrossConcurrentCallers(t *testing.T) {
	c := completionController(t)
	done := make(chan struct{}, 8)
	for range 8 {
		go func() {
			defer func() { done <- struct{}{} }()
			for range 20 {
				_ = c.CompletionDataFor("", "/model ", len("/model "))
				_ = c.CompletionDataFor("", "/skills dis", len("/skills dis"))
				_ = c.CompletionDataFor("", "看一下 @sk", len("看一下 @sk"))
			}
		}()
	}
	for range 8 {
		<-done
	}
}
