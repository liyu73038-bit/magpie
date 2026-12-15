package memdistill

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

func TestSetBudgetAndRunLimit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("APPDATA", home)
	oldPath := Path
	Path = func() string { return home + "/distill.json" }
	t.Cleanup(func() { Path = oldPath })

	if _, err := SetBudget(12345); err == nil {
		t.Fatal("expected invalid budget to fail")
	}
	st, err := SetBudget(64_000)
	if err != nil || st.Budget != 64_000 {
		t.Fatalf("SetBudget(64000) = %+v, %v", st, err)
	}
	st, err = SetBudget(budget)
	if err != nil || st.Budget != 0 {
		t.Fatalf("SetBudget(default) should store 0, got %+v, %v", st, err)
	}
	st, err = SetBudget(Whole)
	if err != nil || st.Budget != Whole {
		t.Fatalf("SetBudget(Whole) = %+v, %v", st, err)
	}

	// Build a ~40 KB transcript: default 24 KB splits it, Whole sends it in one pass.
	var parts []sessions.Part
	chunk := strings.Repeat("a", 3000)
	for i := 0; i < 14; i++ {
		parts = append(parts,
			sessions.Part{Role: "user", Kind: "text", Text: chunk},
			sessions.Part{Role: "assistant", Kind: "text", Text: "ok"},
		)
	}
	_, _, usedDefault := upToLimit(parts, budgetOf(0))
	if usedDefault >= len(parts) {
		t.Fatalf("default 24KB budget should split 42KB transcript, used=%d/%d", usedDefault, len(parts))
	}
	_, _, used64 := upToLimit(parts, budgetOf(64_000))
	if used64 != len(parts) {
		t.Fatalf("64KB budget should send all %d parts, used=%d", len(parts), used64)
	}
	_, _, usedWhole := upToLimit(parts, budgetOf(Whole))
	if usedWhole != len(parts) {
		t.Fatalf("Whole budget should send all %d parts, used=%d", len(parts), usedWhole)
	}

	// End-to-end Run with Whole sends the entire transcript in a single model call and marks Done.
	oldList, oldRead, oldAfter, oldNow := list, read, readAfter, now
	t.Cleanup(func() { list, read, readAfter, now = oldList, oldRead, oldAfter, oldNow })
	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return t0 }
	sess := sessions.Session{Agent: "claude", ID: "s-whole", Transcript: true, Last: t0.Add(-time.Hour)}
	list = func() []sessions.Session { return []sessions.Session{sess} }
	read = func(sessions.Session) (sessions.Transcript, error) { return sessions.Transcript{Parts: parts}, nil }
	readAfter = func(s sessions.Session, from int) (sessions.Transcript, error) {
		if from >= len(parts) {
			return sessions.Transcript{From: from}, nil
		}
		return sessions.Transcript{From: from, Parts: parts[from:]}, nil
	}
	if _, err := Set(true, "p/m"); err != nil {
		t.Fatal(err)
	}
	if _, err := SetBudget(Whole); err != nil {
		t.Fatal(err)
	}
	calls := 0
	complete := func(_ context.Context, _, _, _, user string) (string, error) {
		calls++
		if len(user) < 40_000 {
			t.Errorf("Whole budget sent truncated prompt (%d bytes)", len(user))
		}
		return "[]", nil
	}
	if _, err := Run(context.Background(), "p/m", complete); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 model call, got %d", calls)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.Done["claude/s-whole"]; !ok {
		t.Fatalf("Whole pass should mark session Done immediately")
	}
}
