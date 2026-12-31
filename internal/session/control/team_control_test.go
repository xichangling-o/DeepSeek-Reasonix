package control

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"reasonix/internal/runtime/delegation"
	"reasonix/internal/state/teamboard"
)

type steerCall struct {
	ref  string
	text string
}

type steerableTeamRunner struct {
	fakeTeamRunner
	steerMu sync.Mutex
	steers  []steerCall
	accept  func(ref string) bool
}

func (s *steerableTeamRunner) Steer(ref, text string) bool {
	if s.accept != nil && !s.accept(ref) {
		return false
	}
	s.steerMu.Lock()
	s.steers = append(s.steers, steerCall{ref: ref, text: text})
	s.steerMu.Unlock()
	return true
}

func (s *steerableTeamRunner) recordedSteers() []steerCall {
	s.steerMu.Lock()
	defer s.steerMu.Unlock()
	return append([]steerCall(nil), s.steers...)
}

func startedRole(t *testing.T, ch chan string) string {
	t.Helper()
	select {
	case role := <-ch:
		return role
	case <-time.After(2 * time.Second):
		t.Fatal("team role never started")
		return ""
	}
}

func TestSteerTeamTaskRecordsGuidanceAndDeliversByTaskID(t *testing.T) {
	c := teamController(t)
	block := make(chan struct{})
	started := make(chan string, 1)
	fake := &steerableTeamRunner{fakeTeamRunner: fakeTeamRunner{block: block, started: started}}
	c.teamRunner = fake
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "g", TemplateID: "default", Roles: []string{"review"}}); err != nil {
		t.Fatalf("StartTeamRun: %v", err)
	}
	startedRole(t, started)
	waitTeamBoard(t, c, func(b teamboard.Board) bool {
		return len(b.Tasks) == 1 && b.Tasks[0].State == teamboard.StateRunning && b.Tasks[0].Ref == "sa_live_review"
	})

	if err := c.SteerTeamTask("task/review", "  focus on tests  "); err != nil {
		t.Fatalf("SteerTeamTask: %v", err)
	}
	got := fake.recordedSteers()
	if len(got) != 1 || got[0].ref != "task/review" || got[0].text != "focus on tests" {
		t.Fatalf("steers = %+v, want trimmed guidance by task id", got)
	}
	board := c.TeamBoard()
	if len(board.Tasks[0].Messages) != 1 || board.Tasks[0].Messages[0].From != "user" || board.Tasks[0].Messages[0].Text != "focus on tests" {
		t.Fatalf("task messages = %+v", board.Tasks[0].Messages)
	}
	fake.mu.Lock()
	spec := fake.calls[0]
	fake.mu.Unlock()
	if spec.SteerKey != "task/review" {
		t.Fatalf("run spec steer key = %q, want task/review", spec.SteerKey)
	}

	if err := c.SteerTeamTask("task/review", "   "); !errors.Is(err, ErrTeamSteerEmpty) {
		t.Fatalf("empty steer = %v, want ErrTeamSteerEmpty", err)
	}
	if err := c.SteerTeamTask("task/missing", "x"); !errors.Is(err, ErrTeamTaskUnknown) {
		t.Fatalf("unknown task steer = %v, want ErrTeamTaskUnknown", err)
	}
	close(block)
	waitTeamBoard(t, c, func(b teamboard.Board) bool {
		for _, task := range b.Tasks {
			if task.ID == "task/review" {
				return task.State == teamboard.StateDone
			}
		}
		return false
	})
	if err := c.SteerTeamTask("task/review", "too late"); !errors.Is(err, ErrTeamTaskNotRunning) {
		t.Fatalf("late steer = %v, want ErrTeamTaskNotRunning", err)
	}
}

func TestSteerTeamTaskRefusesUndeliveredGuidance(t *testing.T) {
	c := teamController(t)
	block := make(chan struct{})
	started := make(chan string, 1)
	fake := &steerableTeamRunner{
		fakeTeamRunner: fakeTeamRunner{block: block, started: started},
		accept:         func(string) bool { return false },
	}
	c.teamRunner = fake
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "g", TemplateID: "default", Roles: []string{"review"}}); err != nil {
		t.Fatalf("StartTeamRun: %v", err)
	}
	startedRole(t, started)
	waitTeamBoard(t, c, func(b teamboard.Board) bool {
		return len(b.Tasks) == 1 && b.Tasks[0].State == teamboard.StateRunning
	})
	if err := c.SteerTeamTask("task/review", "nobody home"); !errors.Is(err, ErrTeamTaskNotRunning) {
		t.Fatalf("undelivered steer = %v, want ErrTeamTaskNotRunning", err)
	}
	if msgs := c.TeamBoard().Tasks[0].Messages; len(msgs) != 0 {
		t.Fatalf("undelivered steer was recorded: %+v", msgs)
	}
	close(block)
	waitTeamBoard(t, c, func(b teamboard.Board) bool {
		for _, task := range b.Tasks {
			if task.ID == "task/review" {
				return task.State == teamboard.StateDone
			}
		}
		return false
	})
}

func TestStopTeamTaskCancelsOnlyThatTask(t *testing.T) {
	c := teamController(t)
	block := make(chan struct{})
	started := make(chan string, 2)
	fake := &steerableTeamRunner{fakeTeamRunner: fakeTeamRunner{block: block, started: started}}
	c.teamRunner = fake
	if err := c.StartTeamRun(t.Context(), TeamRunSpec{Goal: "g", TemplateID: "default", Roles: []string{"explore", "review"}}); err != nil {
		t.Fatalf("StartTeamRun: %v", err)
	}
	startedRole(t, started)
	startedRole(t, started)
	waitTeamBoard(t, c, func(b teamboard.Board) bool {
		if len(b.Tasks) != 2 {
			return false
		}
		for _, task := range b.Tasks {
			if task.State != teamboard.StateRunning {
				return false
			}
		}
		return true
	})
	if err := c.StopTeamTask("task/explore"); err != nil {
		t.Fatalf("StopTeamTask: %v", err)
	}
	board := waitTeamBoard(t, c, func(b teamboard.Board) bool {
		for _, task := range b.Tasks {
			if task.ID == "task/explore" {
				return task.State == teamboard.StateFailed
			}
		}
		return false
	})
	var explore, review teamboard.Task
	for _, task := range board.Tasks {
		switch task.ID {
		case "task/explore":
			explore = task
		case "task/review":
			review = task
		}
	}
	if explore.Error != "stopped by user" || explore.Failure != string(delegation.FailureCancelled) {
		t.Fatalf("stopped task = %+v, want cancelled by user", explore)
	}
	if review.State != teamboard.StateRunning {
		t.Fatalf("sibling task = %+v, want still running", review)
	}
	if err := c.StopTeamTask("task/explore"); !errors.Is(err, ErrTeamTaskNotRunning) {
		t.Fatalf("second stop = %v, want ErrTeamTaskNotRunning", err)
	}
	if err := c.StopTeamTask("task/missing"); !errors.Is(err, ErrTeamTaskUnknown) {
		t.Fatalf("unknown stop = %v, want ErrTeamTaskUnknown", err)
	}
	close(block)
	waitTeamBoard(t, c, func(b teamboard.Board) bool {
		for _, task := range b.Tasks {
			if task.ID == "task/review" {
				return task.State == teamboard.StateDone
			}
		}
		return false
	})
}

func TestTeamTaskMessagesAreBounded(t *testing.T) {
	var task teamboard.Task
	for i := 0; i < teamMessageLimit+4; i++ {
		appendTeamMessage(&task, "user", fmt.Sprintf("m%d", i), int64(i+1))
	}
	if len(task.Messages) != teamMessageLimit {
		t.Fatalf("messages = %d, want %d", len(task.Messages), teamMessageLimit)
	}
	if task.Messages[0].Text != "m4" {
		t.Fatalf("oldest kept message = %q, want m4", task.Messages[0].Text)
	}
	appendTeamMessage(&task, "user", strings.Repeat("x", teamMessageRunes+50), 0)
	last := task.Messages[len(task.Messages)-1].Text
	if !strings.HasSuffix(last, "…") || utf8.RuneCountInString(last) > teamMessageRunes+1 {
		t.Fatalf("long message = %d runes ending %q, want bounded with ellipsis", utf8.RuneCountInString(last), last[len(last)-3:])
	}
}

func TestRecordTeamMessagesLandsOnSenderCard(t *testing.T) {
	c := teamController(t)
	board := teamboard.Board{
		Schema: teamboard.Schema, TemplateID: "default", Goal: "g",
		Tasks: []teamboard.Task{{ID: "task/review", Title: "评审", Role: "review", State: teamboard.StateRunning}},
	}
	if err := teamboard.Save(c.SessionPath(), board); err != nil {
		t.Fatalf("Save: %v", err)
	}
	c.recordTeamMessages(c.SessionPath(), []delegation.SubagentMessage{{From: "review", To: "parent", Text: "found a bug", At: 42}})
	got, err := teamboard.Load(c.SessionPath())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.Tasks[0].Messages) != 1 {
		t.Fatalf("messages = %+v", got.Tasks[0].Messages)
	}
	msg := got.Tasks[0].Messages[0]
	if msg.From != "review" || msg.Text != "found a bug" || msg.At != 42 {
		t.Fatalf("message = %+v, want the child's report on its own card", msg)
	}
}
