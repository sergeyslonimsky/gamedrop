package rollback

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUndoesInReverseOrder(t *testing.T) {
	t.Parallel()

	var order []string
	var p Plan
	p.Add("first", func() error { order = append(order, "first"); return nil })
	p.Add("second", func() error { order = append(order, "second"); return nil })
	p.Add("third", func() error { order = append(order, "third"); return nil })

	if err := p.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []string{"third", "second", "first"}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
}

// A rollback that stops at the first failure leaves more behind than it
// removes, so every step must be attempted.
func TestRunsEveryStepDespiteFailures(t *testing.T) {
	t.Parallel()

	ran := 0
	var p Plan
	p.Add("ok", func() error { ran++; return nil })
	p.Add("broken", func() error { ran++; return errors.New("disk on fire") })
	p.Add("also ok", func() error { ran++; return nil })

	err := p.Run()
	if ran != 3 {
		t.Errorf("ran %d steps, want 3", ran)
	}
	if err == nil {
		t.Fatal("failure was not reported")
	}
	if !strings.Contains(err.Error(), "disk on fire") {
		t.Errorf("error lost the cause: %v", err)
	}
}

func TestCommitDisarms(t *testing.T) {
	t.Parallel()

	ran := false
	var p Plan
	p.Add("should not run", func() error { ran = true; return nil })
	p.Commit()

	if !p.Empty() {
		t.Error("committed plan reports pending work")
	}
	if len(p.Describe()) != 0 {
		t.Error("committed plan still describes steps")
	}
	if err := p.Run(); err != nil {
		t.Errorf("Run on committed plan: %v", err)
	}
	if ran {
		t.Error("committed plan undid its steps")
	}
}

func TestEmptyPlan(t *testing.T) {
	t.Parallel()

	var p Plan
	if !p.Empty() {
		t.Error("fresh plan is not empty")
	}
	if err := p.Run(); err != nil {
		t.Errorf("Run on empty plan: %v", err)
	}
}

func TestAddRemoveDir(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	ours := filepath.Join(base, "ours")
	theirs := filepath.Join(base, "theirs")
	for _, d := range []string{ours, theirs} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	var p Plan
	p.AddRemoveDir(ours, true)
	// A directory that already existed is not ours to delete.
	p.AddRemoveDir(theirs, false)

	if err := p.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, err := os.Stat(ours); !os.IsNotExist(err) {
		t.Error("directory we created was not removed")
	}
	if _, err := os.Stat(theirs); err != nil {
		t.Error("pre-existing directory was removed")
	}
}

func TestDescribeListsUndoOrder(t *testing.T) {
	t.Parallel()

	var p Plan
	p.Add("create prefix", nil)
	p.Add("create game dir", nil)

	got := p.Describe()
	if len(got) != 2 || got[0] != "create game dir" || got[1] != "create prefix" {
		t.Errorf("Describe = %v, want reverse order", got)
	}
}

// A nil Undo must be skipped rather than panic: Describe-only steps are useful
// for showing intent.
func TestNilUndoIsSkipped(t *testing.T) {
	t.Parallel()

	var p Plan
	p.Add("nothing to do", nil)
	if err := p.Run(); err != nil {
		t.Errorf("Run: %v", err)
	}
}
