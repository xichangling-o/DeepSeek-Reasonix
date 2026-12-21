package delegation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"reasonix/internal/contract/provider"
	"reasonix/internal/contract/tool"
	"reasonix/internal/state/sessionstore"
)

// SubagentMessage is one coordination message between children of the same
// spawn group (or a child and its parent). It is in-memory only: the mailbox
// lives for the duration of the group call, and messages addressed to "parent"
// are returned in that call's result.
type SubagentMessage struct {
	From string `json:"from"`
	To   string `json:"to"`
	Text string `json:"text"`
	At   int64  `json:"at,omitempty"`
}

// Mailbox is the in-memory message bus for one spawn_agents or workflow group.
// A child addresses a sibling by its task id/title or the parent as "parent".
type Mailbox struct {
	mu     sync.Mutex
	roster map[string]bool
	inbox  map[string][]SubagentMessage
}

// NewMailbox builds an empty mailbox.
func NewMailbox() *Mailbox {
	return &Mailbox{roster: map[string]bool{"parent": true}, inbox: map[string][]SubagentMessage{}}
}

// Register adds an addressable participant (a task id/title).
func (m *Mailbox) Register(name string) {
	name = normalizeMailboxName(name)
	if m == nil || name == "" {
		return
	}
	m.mu.Lock()
	m.roster[name] = true
	m.mu.Unlock()
}

// Send delivers text from one participant to another. The recipient must be a
// registered participant; an unknown recipient is refused so a typo does not
// silently vanish.
func (m *Mailbox) Send(from, to, text string) error {
	if m == nil {
		return fmt.Errorf("sub-agent messaging is not available in this call")
	}
	from, to = normalizeMailboxName(from), normalizeMailboxName(to)
	text = strings.TrimSpace(text)
	if to == "" {
		return fmt.Errorf("send_subagent_message needs a recipient (a sibling task title or \"parent\")")
	}
	if text == "" {
		return fmt.Errorf("send_subagent_message needs message text")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.roster[to] {
		return fmt.Errorf("no participant %q in this spawn group; use a task title from this call or \"parent\"", to)
	}
	m.inbox[to] = append(m.inbox[to], SubagentMessage{From: from, To: to, Text: text, At: time.Now().UnixMilli()})
	return nil
}

// Read returns the messages addressed to name without removing them.
func (m *Mailbox) Read(name string) []SubagentMessage {
	if m == nil {
		return nil
	}
	name = normalizeMailboxName(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]SubagentMessage(nil), m.inbox[name]...)
}

// Drain returns and clears the messages addressed to name.
func (m *Mailbox) Drain(name string) []SubagentMessage {
	if m == nil {
		return nil
	}
	name = normalizeMailboxName(name)
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]SubagentMessage(nil), m.inbox[name]...)
	delete(m.inbox, name)
	return out
}

func normalizeMailboxName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

type mailboxContextKey struct{}
type mailboxIdentityKey struct{}

// WithMailbox attaches a group mailbox and this child's identity to ctx.
func WithMailbox(ctx context.Context, box *Mailbox, self string) context.Context {
	ctx = context.WithValue(ctx, mailboxContextKey{}, box)
	ctx = context.WithValue(ctx, mailboxIdentityKey{}, strings.TrimSpace(self))
	return ctx
}

func mailboxFrom(ctx context.Context) (*Mailbox, string) {
	if ctx == nil {
		return nil, ""
	}
	box, _ := ctx.Value(mailboxContextKey{}).(*Mailbox)
	self, _ := ctx.Value(mailboxIdentityKey{}).(string)
	return box, self
}

// attachMailboxTools gives a child's registry the sibling messaging tools when
// the run is part of a group that carries a mailbox.
func attachMailboxTools(reg *tool.Registry, ctx context.Context) {
	box, self := mailboxFrom(ctx)
	if box == nil || reg == nil {
		return
	}
	reg.Add(newSendSubagentMessageTool(box, self))
	reg.Add(newReadSubagentMessagesTool(box, self))
}

type sendSubagentMessageTool struct {
	box  *Mailbox
	self string
}

func newSendSubagentMessageTool(box *Mailbox, self string) tool.Tool {
	return &sendSubagentMessageTool{box: box, self: self}
}

func (*sendSubagentMessageTool) Name() string { return "send_subagent_message" }

func (*sendSubagentMessageTool) Description() string {
	return "Send a short coordination message to another sub-agent in this same spawn group (address it by the task title it was given) or to \"parent\". This is for sharing a fact or a finding, not for delegating work. Messages are delivered in memory and read by the recipient with read_subagent_messages; messages to \"parent\" are returned in the spawn result."
}

func (*sendSubagentMessageTool) Schema() json.RawMessage {
	return json.RawMessage(`{
"type":"object",
"properties":{
  "to":{"type":"string","description":"Recipient: a sibling task's title as given in the parent's task list, or \"parent\"."},
  "message":{"type":"string","description":"Short message text for the recipient."}
},
"required":["to","message"],
"additionalProperties":false
}`)
}

func (*sendSubagentMessageTool) ReadOnly() bool { return false }

func (*sendSubagentMessageTool) PlanModeSafe() bool { return true }

func (t *sendSubagentMessageTool) Execute(_ context.Context, args json.RawMessage) (string, error) {
	var p struct {
		To      string `json:"to"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", fmt.Errorf("send_subagent_message arguments: %w", err)
	}
	if err := t.box.Send(t.self, p.To, p.Message); err != nil {
		return "", err
	}
	return "Message sent to " + strings.TrimSpace(p.To) + ".", nil
}

type readSubagentMessagesTool struct {
	box  *Mailbox
	self string
}

func newReadSubagentMessagesTool(box *Mailbox, self string) tool.Tool {
	return &readSubagentMessagesTool{box: box, self: self}
}

func (*readSubagentMessagesTool) Name() string { return "read_subagent_messages" }

func (*readSubagentMessagesTool) Description() string {
	return "Read the coordination messages other sub-agents in this spawn group sent to you. Returns JSON {messages:[{from,to,text,at}]}; messages are removed once read, so a second call returns only newer ones."
}

func (*readSubagentMessagesTool) Schema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
}

func (*readSubagentMessagesTool) ReadOnly() bool { return true }

func (*readSubagentMessagesTool) PlanModeSafe() bool { return true }

func (t *readSubagentMessagesTool) Execute(_ context.Context, _ json.RawMessage) (string, error) {
	msgs := t.box.Drain(t.self)
	if msgs == nil {
		msgs = []SubagentMessage{}
	}
	out, err := json.Marshal(map[string]any{"messages": msgs})
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ContinueMessages loads the prior transcript of a persisted sub-agent run
// for a continue_from / fork_from resume. Ownership follows the same lineage
// and workspace rule as read_subagent_result, so a model cannot splice another
// conversation's child into its own.
func (s *SubagentStore) ContinueMessages(ref, parentSession, workspaceRoot string) ([]provider.Message, error) {
	if s == nil {
		return nil, fmt.Errorf("continuing a sub-agent needs the transcript store, which this session does not have")
	}
	ref = strings.TrimSpace(ref)
	if !sessionstore.ValidSubagentRef(ref) {
		return nil, fmt.Errorf("invalid subagent reference %q; use the sa_... ref from a previous result", ref)
	}
	meta, err := s.LoadMeta(ref)
	if err != nil {
		return nil, err
	}
	if err := s.checkOwner(ref, meta, parentSession, workspaceRoot); err != nil {
		return nil, err
	}
	if meta.Status == sessionstore.SubagentRunning && s.held(ref) {
		return nil, fmt.Errorf("subagent %q is still running; wait for it to finish before continuing it", ref)
	}
	sess, err := sessionstore.LoadSession(s.sessionPath(ref))
	if err != nil {
		return nil, fmt.Errorf("load subagent transcript %q: %w", ref, err)
	}
	out := make([]provider.Message, 0)
	for _, m := range sess.Snapshot() {
		if m.Role == provider.RoleSystem {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}
