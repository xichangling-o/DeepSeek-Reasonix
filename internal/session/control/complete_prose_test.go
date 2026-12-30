package control

import (
	"strings"
	"testing"
)

func proseNames() []SlashItem {
	return []SlashItem{
		{Label: "/compact", Insert: "/compact ", Kind: "builtin"},
		{Label: "/review", Insert: "/review ", Kind: "subagent"},
		{Label: "/use_capability", Insert: "/use_capability ", Kind: "skill"},
	}
}

func accepted(line string, c Completion, insert string) string {
	return line[:c.From] + insert + line[c.To:]
}

func TestCompleteLeadingSlashBeforeProseKeepsTheProse(t *testing.T) {
	names := proseNames()
	for _, line := range []string{"/你才测", "/ 你才测"} {
		got := Complete(line, len(line), CompletionData{Names: names})
		if got.Kind != CompleteSlash || got.From != 0 || got.To != 1 || got.Query != "/" {
			t.Fatalf("line %q: got %+v, want a slash menu replacing only the slash", line, got)
		}
		if len(got.Items) != len(names) {
			t.Fatalf("line %q: items = %v, want the whole catalogue", line, inserts(got.Items))
		}
		if next := accepted(line, got, "/review "); !strings.HasPrefix(next, "/review ") || !strings.HasSuffix(next, "你才测") {
			t.Fatalf("line %q: accepting /review produced %q", line, next)
		}
	}
}

func TestCompleteSlashStemGluedToProseKeepsTheProse(t *testing.T) {
	names := proseNames()
	line := "/use你才测"
	got := Complete(line, len(line), CompletionData{Names: names})
	if got.Kind != CompleteSlash || got.From != 0 || got.To != 4 || got.Query != "/use" {
		t.Fatalf("got %+v, want /use replaced before the prose", got)
	}
	if !hasInsert(got.Items, "/use_capability ") || hasInsert(got.Items, "/compact ") {
		t.Fatalf("items = %v, want the matching skill only", inserts(got.Items))
	}
	if next := accepted(line, got, "/use_capability "); next != "/use_capability 你才测" {
		t.Fatalf("accepted = %q, want the prose kept after the skill", next)
	}

	full := "/use_capability你才测"
	got = Complete(full, len(full), CompletionData{Names: names})
	if got.To != len("/use_capability") || got.Query != "/use_capability" {
		t.Fatalf("full skill stem got %+v, want the stem replaced", got)
	}
	if next := accepted(full, got, "/use_capability "); next != "/use_capability 你才测" {
		t.Fatalf("accepted = %q, want one space before the prose", next)
	}
}

func TestCompleteSlashWithArgsIsNotProse(t *testing.T) {
	names := proseNames()
	for _, line := range []string{"/review 你才测", "/conpact 你才测"} {
		got := Complete(line, len(line), CompletionData{Names: names})
		if len(got.Items) != 0 || got.Kind != "" {
			t.Fatalf("line %q: got %+v, want no command menu once the word is arguments", line, got)
		}
	}
	if got := Complete("/conpact", 8, CompletionData{Names: names}); len(got.Items) != 0 {
		t.Fatalf("ASCII typo got %v, want no fallback catalogue", inserts(got.Items))
	}
}

func TestCompleteProseSlashLeavesDoubleSlashAlone(t *testing.T) {
	if got := Complete("// 说明", 5, CompletionData{Names: proseNames()}); len(got.Items) != 0 || got.Kind != "" {
		t.Fatalf("got %+v, want no menu for a double slash", got)
	}
}

func TestCompleteProseFallbackEncodesEmptyItemsAsArray(t *testing.T) {
	got := Complete("/你才测", 4, CompletionData{})
	if got.Kind != CompleteSlash || got.Items == nil {
		t.Fatalf("got %+v, want a slash completion with non-nil empty items", got)
	}
}

func TestCompletionNeedsForFollowsTheBranch(t *testing.T) {
	cases := []struct {
		line string
		want completionNeeds
	}{
		{line: "/", want: completionNeeds{names: true}},
		{line: "/你才测", want: completionNeeds{names: true}},
		{line: "/ 你才测", want: completionNeeds{names: true}},
		{line: "/use你才测", want: completionNeeds{names: true}},
		{line: "/model ", want: completionNeeds{args: true}},
		{line: "/skills dis", want: completionNeeds{args: true}},
		{line: "/unknown x", want: completionNeeds{}},
		{line: "看一下 @no", want: completionNeeds{ref: true}},
		{line: "看看 #旧会话", want: completionNeeds{sessions: true}},
		{line: "普通文字", want: completionNeeds{}},
	}
	for _, tt := range cases {
		if got := completionNeedsFor(tt.line, len(tt.line)); got != tt.want {
			t.Errorf("line %q: needs = %+v, want %+v", tt.line, got, tt.want)
		}
	}
}
