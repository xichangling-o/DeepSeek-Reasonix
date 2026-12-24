package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"reasonix/internal/runtime/delegation"
	"reasonix/internal/runtime/team"
	"reasonix/internal/state/teamboard"
)

// Live team-task control: steering a running role, stopping one task without
// cancelling the run, and recording bounded user/member messages on the board.

const (
	teamMessageLimit = 8
	teamMessageRunes = 500
)

type taskCancel struct {
	cancel context.CancelFunc
}

func (s *teamRunState) trackTask(id string, cancel context.CancelFunc) func() {
	id = strings.TrimSpace(id)
	if s == nil || id == "" || cancel == nil {
		return func() {}
	}
	h := &taskCancel{cancel: cancel}
	s.mu.Lock()
	if s.tasks == nil {
		s.tasks = map[string]*taskCancel{}
	}
	s.tasks[id] = h
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		if s.tasks[id] == h {
			delete(s.tasks, id)
		}
		s.mu.Unlock()
	}
}

func (s *teamRunState) cancelTask(id string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	h := s.tasks[strings.TrimSpace(id)]
	s.mu.Unlock()
	if h == nil {
		return false
	}
	h.cancel()
	return true
}

// SteerTeamTask sends mid-run guidance to a running role and records it on the
// board. Delivery is synchronous: when the run already finished it reports
// ErrTeamTaskNotRunning instead of accepting a message nobody will read.
func (c *Controller) SteerTeamTask(taskID, text string) error {
	taskID = strings.TrimSpace(taskID)
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrTeamSteerEmpty
	}
	sessionPath := c.SessionPath()
	board, err := teamboard.Load(sessionPath)
	if err != nil {
		return err
	}
	task := teamTaskOnBoard(board, taskID)
	if task == nil {
		return fmt.Errorf("%w: %s", ErrTeamTaskUnknown, taskID)
	}
	if task.State != teamboard.StateRunning {
		return fmt.Errorf("%w: %s is %s", ErrTeamTaskNotRunning, taskID, task.State)
	}
	c.mu.Lock()
	runner := c.teamRunner
	c.mu.Unlock()
	steerer, ok := runner.(interface{ Steer(string, string) bool })
	if !ok || !steerer.Steer(taskID, text) {
		return fmt.Errorf("%w: %s", ErrTeamTaskNotRunning, taskID)
	}
	if err := c.patchTeamTask(sessionPath, taskID, func(t *teamboard.Task) {
		appendTeamMessage(t, "user", text, time.Now().UnixMilli())
	}); err != nil {
		return err
	}
	return nil
}

// StopTeamTask cancels one running task's run context while leaving the rest
// of the team run alive. The task goroutine marks the card failed/cancelled and
// the card can be retried afterwards.
func (c *Controller) StopTeamTask(taskID string) error {
	taskID = strings.TrimSpace(taskID)
	sessionPath := c.SessionPath()
	board, err := teamboard.Load(sessionPath)
	if err != nil {
		return err
	}
	task := teamTaskOnBoard(board, taskID)
	if task == nil {
		return fmt.Errorf("%w: %s", ErrTeamTaskUnknown, taskID)
	}
	if task.State != teamboard.StateRunning {
		return fmt.Errorf("%w: %s is %s", ErrTeamTaskNotRunning, taskID, task.State)
	}
	if !c.teamRun.cancelTask(taskID) {
		return fmt.Errorf("%w: %s", ErrTeamTaskNotRunning, taskID)
	}
	return nil
}

func teamTaskOnBoard(board teamboard.Board, taskID string) *teamboard.Task {
	if taskID == "" {
		return nil
	}
	for i := range board.Tasks {
		if board.Tasks[i].ID == taskID {
			return &board.Tasks[i]
		}
	}
	return nil
}

func appendTeamMessage(t *teamboard.Task, from, text string, at int64) {
	if t == nil {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if at == 0 {
		at = time.Now().UnixMilli()
	}
	from = strings.TrimSpace(from)
	if from == "" {
		from = "user"
	}
	t.Messages = append(t.Messages, teamboard.TaskMessage{
		From: from,
		Text: truncateTeamText(text, teamMessageRunes),
		At:   at,
	})
	if len(t.Messages) > teamMessageLimit {
		t.Messages = append([]teamboard.TaskMessage(nil), t.Messages[len(t.Messages)-teamMessageLimit:]...)
	}
}

func newTeamMailbox(roles []team.Role) *delegation.Mailbox {
	box := delegation.NewMailbox()
	for _, role := range roles {
		box.Register(role.ID)
		if title := teamRoleTitle(role); title != role.ID {
			box.Register(title)
		}
	}
	return box
}

func teamRolePeers(roles []team.Role, self string) []string {
	peers := make([]string, 0, len(roles))
	for _, role := range roles {
		if strings.EqualFold(strings.TrimSpace(role.ID), strings.TrimSpace(self)) {
			continue
		}
		peers = append(peers, role.ID)
	}
	return peers
}

func teamBoardPeers(board teamboard.Board, self string) []string {
	peers := make([]string, 0, len(board.Tasks))
	for _, task := range board.Tasks {
		if task.Role == "" || strings.EqualFold(strings.TrimSpace(task.Role), strings.TrimSpace(self)) {
			continue
		}
		peers = append(peers, task.Role)
	}
	return peers
}

// recordTeamMessages maps child-to-parent mailbox messages back to the sender's
// board card so the workbench can show what a role reported during the run.
func (c *Controller) recordTeamMessages(sessionPath string, msgs []delegation.SubagentMessage) {
	if len(msgs) == 0 {
		return
	}
	board, err := teamboard.Load(sessionPath)
	if err != nil {
		return
	}
	for _, msg := range msgs {
		from := strings.TrimSpace(msg.From)
		if from == "" {
			continue
		}
		taskID := ""
		for _, task := range board.Tasks {
			if strings.EqualFold(task.Role, from) || strings.EqualFold(task.Title, from) || strings.EqualFold(task.ID, from) {
				taskID = task.ID
				break
			}
		}
		if taskID == "" {
			continue
		}
		_ = c.patchTeamTask(sessionPath, taskID, func(t *teamboard.Task) {
			appendTeamMessage(t, from, msg.Text, msg.At)
		})
	}
}
