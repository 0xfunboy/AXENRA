package taskboard

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func populatedTask(n int) Task {
	now := time.Date(2026, 12, 1, 1, 2, 3, 0, time.UTC)
	task := Task{
		Definition: def(),
		VerifiedAt: &now,
		Evidence:   []Evidence{{Check: def().Checks[0], Passed: true, At: now}},
		History:    []Verification{{At: now, Evidence: []Evidence{{Detail: "first"}}}},
	}
	for i := 0; i < n; i++ {
		task.Receipts = append(task.Receipts, Receipt{ID: "receipt", Action: "call", State: "done", Started: now, Finished: &now})
	}
	return task
}

func TestCloneOwnsAllMutableTaskState(t *testing.T) {
	original := populatedTask(2)
	copy := clone(original)
	if !reflect.DeepEqual(copy, original) {
		t.Fatal("clone changed values")
	}
	copy.Checks[0].Expected = "changed"
	copy.Evidence[0].Passed = false
	copy.History[0].Generation++
	copy.History[0].Evidence[0].Detail = "changed"
	copy.Receipts[0].Action = "changed"
	*copy.Receipts[1].Finished = time.Time{}
	*copy.VerifiedAt = time.Time{}
	if !reflect.DeepEqual(original, populatedTask(2)) {
		t.Fatal("clone aliases source task")
	}
	if copy.Receipts[0].Finished.IsZero() {
		t.Fatal("clone aliases separate receipt timestamps")
	}
}

func TestClonePreservesTaskWireFormat(t *testing.T) {
	for _, task := range []Task{{}, {Definition: Definition{Checks: []Check{}}, Receipts: []Receipt{}, Evidence: []Evidence{}}, {Receipts: []Receipt{{State: "pending"}}}, populatedTask(4)} {
		before, err := json.Marshal(task)
		if err != nil {
			t.Fatal(err)
		}
		after, err := json.Marshal(clone(task))
		if err != nil || string(before) != string(after) {
			t.Fatalf("before %s after %s: %v", before, after, err)
		}
	}
}

func TestFinishTruncatedErrorPreservesUTF8(t *testing.T) {
	m, _ := registry(t)
	v := create(t, m)
	l, _, err := m.Begin(v.ID, v.Revision, "open-one", "open", nil)
	if err != nil {
		t.Fatal(err)
	}
	prefix := strings.Repeat("a", 598)
	v, err = m.Finish(l, Outcome{Err: errors.New(prefix + "€")})
	if err != nil {
		t.Fatal(err)
	}
	// The 600-byte limit leaves two bytes of the three-byte character.
	if got := v.Receipts[0].Error; got != prefix+"\uFFFD\uFFFD…" {
		t.Fatalf("unexpected truncated error suffix: %q", strings.TrimPrefix(got, prefix))
	}
}

func BenchmarkTaskClone(b *testing.B) {
	task := populatedTask(128)
	b.ReportAllocs()
	for b.Loop() {
		_ = clone(task)
	}
}
