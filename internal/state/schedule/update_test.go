package schedule

import (
	"errors"
	"testing"
	"time"
)

func TestUpdateChangesFieldsAndReconfirms(t *testing.T) {
	st, clk, _ := newTestStore(t)
	p := DefaultPolicy()
	sc := mustCreate(t, st, p, everyReq())
	clk.Advance(time.Hour)

	label := "new label"
	prompt := "new prompt"
	model := Model{Provider: "deepseek", Model: "deepseek-reasoner"}
	trig := Trigger{Kind: TriggerEvery, EverySec: 7200}
	got, err := st.Update(t.Context(), p, sc.ID, UpdateRequest{
		Label: &label, Prompt: &prompt, Model: &model, Trigger: &trig,
		ConfirmedBy: ConfirmedByHuman, Via: "test",
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got.ID != sc.ID || got.Label != label || got.Prompt != prompt || got.Model != model {
		t.Fatalf("update did not apply fields: %+v", got)
	}
	if got.Trigger.Kind != TriggerEvery || got.Trigger.EverySec != 7200 || !got.Trigger.Anchor.Equal(clk.Now().UTC().Truncate(time.Second)) {
		t.Fatalf("trigger = %+v, want anchor at update clock", got.Trigger)
	}
	if got.Confirmed.Digest != Digest(got) || got.Confirmed.By != ConfirmedByHuman || got.Confirmed.Via != "test" {
		t.Fatalf("confirmation = %+v, want fresh digest", got.Confirmed)
	}
	if !got.UpdatedAt.Equal(clk.Now().UTC().Truncate(time.Second)) {
		t.Fatalf("updatedAt = %v", got.UpdatedAt)
	}
	// Unchanged fields survive: the target, grant and budget stay as created.
	if got.Target != sc.Target || len(got.Grant.Tools) != len(sc.Grant.Tools) || got.Budget != sc.Budget {
		t.Fatalf("update changed non-editable fields: %+v", got)
	}
}

func TestUpdateValidatesAndRequiresHuman(t *testing.T) {
	st, clk, _ := newTestStore(t)
	p := DefaultPolicy()
	sc := mustCreate(t, st, p, everyReq())

	if _, err := st.Update(t.Context(), p, "sch_missing", UpdateRequest{ConfirmedBy: ConfirmedByHuman}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing id = %v, want ErrNotFound", err)
	}
	if _, err := st.Update(t.Context(), p, sc.ID, UpdateRequest{ConfirmedBy: "model"}); !errors.Is(err, ErrNotHuman) {
		t.Fatalf("non-human = %v, want ErrNotHuman", err)
	}
	tooShort := Trigger{Kind: TriggerEvery, EverySec: 60}
	if _, err := st.Update(t.Context(), p, sc.ID, UpdateRequest{Trigger: &tooShort, ConfirmedBy: ConfirmedByHuman}); !errors.Is(err, ErrIntervalBelowFloor) {
		t.Fatalf("short interval = %v, want ErrIntervalBelowFloor", err)
	}
	empty := "  "
	if _, err := st.Update(t.Context(), p, sc.ID, UpdateRequest{Prompt: &empty, ConfirmedBy: ConfirmedByHuman}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty prompt = %v, want ErrInvalid", err)
	}
	unpinned := Model{Provider: "deepseek"}
	if _, err := st.Update(t.Context(), p, sc.ID, UpdateRequest{Model: &unpinned, ConfirmedBy: ConfirmedByHuman}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unpinned model = %v, want ErrInvalid", err)
	}
	before, _ := st.Get(t.Context(), sc.ID)
	if before.Label != sc.Label || before.Prompt != sc.Prompt {
		t.Fatalf("refused updates must not persist: %+v", before)
	}

	// An expired one-shot schedule cannot be edited back into life.
	oneShot := everyReq()
	oneShot.Trigger = Trigger{Kind: TriggerAt, At: epoch.Add(2 * time.Hour)}
	expired := mustCreate(t, st, p, oneShot)
	clk.Advance(3 * time.Hour)
	if _, err := st.Claim(t.Context(), p, expired.ID, expired.Trigger.At); err != nil {
		t.Fatal(err)
	}
	newPrompt := "revive"
	if _, err := st.Update(t.Context(), p, expired.ID, UpdateRequest{Prompt: &newPrompt, ConfirmedBy: ConfirmedByHuman}); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired update = %v, want ErrExpired", err)
	}
}
